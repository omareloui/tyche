package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/formatters"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/queries"
	"go.uber.org/zap"
)

// Sub transactions (see models/sub_transactions.go): lines of a purchase
// moved out of it into transactions of their own. They never move a balance
// (applyTxToAccountWithTxn skips them), mirror their parent's account and
// dates, and their amounts are their lines' at the purchase's rate: every
// write to a parent ends with resyncSubsWithTxn, which keeps all of it true
// or refuses the write.

// SubFields are what a new sub transaction takes besides its lines.
type SubFields struct {
	Category     *models.Category
	Counterparty *models.Counterparty
	// Description is the items' names when empty.
	Description string
	// ForOthers marks it bought for someone (ForPerson, nil when unnamed).
	ForOthers bool
	ForPerson *models.Counterparty
}

// txWithItemsWithTxn is the transaction id with its lines (and its split's
// people for an expense), within a write.
func (r *Repository) txWithItemsWithTxn(ctx context.Context, qtx *queries.Queries, id string) (*models.Transaction, error) {
	tx, err := r.getTransactionWithTxn(ctx, qtx, id)
	if err != nil {
		return nil, err
	}
	one := []models.Transaction{*tx}
	if err := loadTxItems(ctx, qtx, one); err != nil {
		return nil, err
	}
	tx = &one[0]
	if tx.Kind == models.ExpenseTxKind {
		n, err := qtx.CountTxSplitPeople(ctx, id)
		if err != nil {
			logger.FromCtx(ctx).Error("counting split people", zap.Error(err), zap.String("id", id))
			return nil, err
		}
		tx.SplitPeople = int(n)
	}
	return tx, nil
}

// subsWithItemsWithTxn is the parent's sub transactions with their lines.
func (r *Repository) subsWithItemsWithTxn(ctx context.Context, qtx *queries.Queries, parentID string) ([]models.Transaction, error) {
	ids, err := qtx.GetSubTransactionIDs(ctx, sql.NullString{String: parentID, Valid: true})
	if err != nil {
		logger.FromCtx(ctx).Error("querying sub transactions", zap.Error(err), zap.String("id", parentID))
		return nil, err
	}
	subs := make([]models.Transaction, 0, len(ids))
	for _, id := range ids {
		s, err := r.getTransactionWithTxn(ctx, qtx, id)
		if err != nil {
			return nil, err
		}
		subs = append(subs, *s)
	}
	if err := loadTxItems(ctx, qtx, subs); err != nil {
		return nil, err
	}
	return subs, nil
}

// CreateSubTransaction moves the picked lines of the expense parentID into
// a new sub transaction (f), or into its sub transaction intoID, with the
// rated charges' shares. It returns the sub's id.
func (r *Repository) CreateSubTransaction(ctx context.Context, parentID, intoID string, picks []models.SubPick, f SubFields) (string, error) {
	var subID string
	err := r.transact(ctx, func(qtx *queries.Queries) error {
		l := logger.FromCtx(ctx)
		parent, err := r.txWithItemsWithTxn(ctx, qtx, parentID)
		if err != nil {
			return err
		}
		if !parent.CanHaveSubs() {
			return models.ErrSubNotAllowed
		}

		var sub *models.Transaction
		if intoID != "" {
			if sub, err = r.txWithItemsWithTxn(ctx, qtx, intoID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return models.ErrSubInto
				}
				return err
			}
			if sub.ParentID != parent.ID {
				return models.ErrSubInto
			}
		}

		cur := models.TxItemsCurrency(parent.Items, &parent.Account.Currency)
		var subItems []models.TxItem
		if sub != nil {
			subItems = sub.Items
		}
		np, ns, err := models.MoveLines(parent.Items, subItems, picks, cur)
		if err != nil {
			return err
		}

		if sub == nil {
			tags, err := r.txTagsWithTxn(ctx, qtx, parent.ID)
			if err != nil {
				return err
			}
			desc := f.Description
			if desc == "" {
				desc = models.SubDescription(ns)
			}
			sub = &models.Transaction{
				ID:           idgen.New(),
				ParentID:     parent.ID,
				Account:      parent.Account,
				Kind:         models.ExpenseTxKind,
				Category:     f.Category,
				Counterparty: f.Counterparty,
				Description:  desc,
				ScheduledTo:  parent.ScheduledTo,
				FulfilledAt:  parent.FulfilledAt,
				Historical:   parent.Historical,
				Tags:         tags,
			}
			// Its amount is its lines' (resyncSubsWithTxn).
			if err := r.createTransactionWithTxn(qtx, ctx, sub); err != nil {
				return err
			}
		}

		// The parent's first: the lines moving keep their ids.
		if err := replaceItemsWithTxn(ctx, qtx, itemOwner{txID: parent.ID}, np); err != nil {
			return err
		}
		if err := replaceItemsWithTxn(ctx, qtx, itemOwner{txID: sub.ID}, ns); err != nil {
			return err
		}
		if err := r.resyncSubsWithTxn(ctx, qtx, parent.ID); err != nil {
			return err
		}
		if intoID == "" && f.ForOthers {
			fresh, err := r.getTransactionWithTxn(ctx, qtx, sub.ID)
			if err != nil {
				return err
			}
			if err := r.setForOthersWithTxn(ctx, qtx, fresh, true, f.ForPerson, false, fresh.ScheduledTo); err != nil {
				return err
			}
		}
		subID = sub.ID
		l.Info("moved lines to a sub transaction", zap.String("id", parent.ID), zap.String("sub_id", sub.ID), zap.Int("lines", len(picks)))
		return nil
	})
	return subID, err
}

// MoveSubLinesBack moves the sub transaction's item lines lineIDs back to its
// parent; a sub left without items goes (mergeSubBackWithTxn). It returns
// the parent's id and whether the sub went.
func (r *Repository) MoveSubLinesBack(ctx context.Context, subID string, lineIDs []string) (parentID string, gone bool, err error) {
	err = r.transact(ctx, func(qtx *queries.Queries) error {
		sub, err := r.txWithItemsWithTxn(ctx, qtx, subID)
		if err != nil {
			return err
		}
		if !sub.IsSub() {
			return models.ErrSubBadPick
		}
		parentID = sub.ParentID
		gone, err = r.moveBackWithTxn(ctx, qtx, sub, lineIDs)
		return err
	})
	return parentID, gone, err
}

// mergeSubBackWithTxn puts every line of the sub transaction back in its
// parent, which takes its reimbursements and wishes, and deletes it.
func (r *Repository) mergeSubBackWithTxn(ctx context.Context, qtx *queries.Queries, subID string) error {
	sub, err := r.txWithItemsWithTxn(ctx, qtx, subID)
	if err != nil {
		return err
	}
	if !sub.IsSub() {
		return models.ErrSubBadPick
	}
	_, err = r.moveBackWithTxn(ctx, qtx, sub, nil)
	return err
}

func (r *Repository) moveBackWithTxn(ctx context.Context, qtx *queries.Queries, sub *models.Transaction, lineIDs []string) (bool, error) {
	l := logger.FromCtx(ctx)
	parent, err := r.txWithItemsWithTxn(ctx, qtx, sub.ParentID)
	if err != nil {
		return false, err
	}
	cur := models.TxItemsCurrency(sub.Items, &sub.Account.Currency)
	np, ns, empty, err := models.MoveLinesBack(parent.Items, sub.Items, lineIDs, cur)
	if err != nil {
		return false, err
	}

	from := sql.NullString{String: sub.ID, Valid: true}
	to := sql.NullString{String: parent.ID, Valid: true}
	if empty {
		// What reimbursed it now reimburses the purchase, as do its wishes.
		if err := qtx.RetargetReimbursements(ctx, queries.RetargetReimbursementsParams{ToID: to, FromID: from}); err != nil {
			l.Error("moving reimbursements to the parent", zap.Error(err), zap.String("id", sub.ID))
			return false, err
		}
		if err := qtx.RetargetWishes(ctx, queries.RetargetWishesParams{ToID: to, FromID: from}); err != nil {
			l.Error("moving wishes to the parent", zap.Error(err), zap.String("id", sub.ID))
			return false, err
		}
		// Its lines go with it, freeing their ids.
		if err := qtx.DeleteTransaction(ctx, sub.ID); err != nil {
			l.Error("deleting sub transaction", zap.Error(err), zap.String("id", sub.ID))
			return false, err
		}
	} else if err := replaceItemsWithTxn(ctx, qtx, itemOwner{txID: sub.ID}, ns); err != nil {
		return false, err
	}
	if err := replaceItemsWithTxn(ctx, qtx, itemOwner{txID: parent.ID}, np); err != nil {
		return false, err
	}
	if err := r.resyncSubsWithTxn(ctx, qtx, parent.ID); err != nil {
		return false, err
	}
	l.Info("moved lines back from a sub transaction", zap.String("id", parent.ID), zap.String("sub_id", sub.ID), zap.Bool("gone", empty))
	return empty, nil
}

// resyncSubsWithTxn keeps the parent's sub transactions true to it after any
// write to it or them: their account, dates and past data flag mirror its,
// their amounts are their lines' at the purchase's rate, and they still fit
// in it (models.ValidateSubs). Any of it failing refuses the write.
func (r *Repository) resyncSubsWithTxn(ctx context.Context, qtx *queries.Queries, parentID string) error {
	l := logger.FromCtx(ctx)
	subs, err := r.subsWithItemsWithTxn(ctx, qtx, parentID)
	if err != nil || len(subs) == 0 {
		return err
	}
	parent, err := r.txWithItemsWithTxn(ctx, qtx, parentID)
	if err != nil {
		return err
	}
	if !parent.KeepsSubs() {
		return models.ErrSubParent
	}
	lines := make([][]models.TxItem, len(subs))
	for i := range subs {
		lines[i] = subs[i].Items
	}
	if !models.PurchaseLinesUniform(parent.Items, lines) {
		return models.ErrSubCurrency
	}

	if err := qtx.SyncSubTransactions(ctx, queries.SyncSubTransactionsParams{
		AccountID:   parent.Account.ID,
		ScheduledTo: parent.ScheduledTo,
		FulfilledAt: sql.NullTime{Time: parent.FulfilledAt, Valid: !parent.FulfilledAt.IsZero()},
		Historical:  parent.Historical,
		ParentID:    sql.NullString{String: parent.ID, Valid: true},
	}); err != nil {
		l.Error("syncing sub transactions", zap.Error(err), zap.String("id", parent.ID))
		return err
	}

	acc := &parent.Account.Currency
	rate := models.PurchaseRate(parent.Items, lines, parent.Amount, acc)
	for i := range subs {
		amount := models.SubAmount(subs[i].Items, rate, acc)
		if amount != subs[i].Amount {
			if err := qtx.SetTransactionAmount(ctx, queries.SetTransactionAmountParams{ID: subs[i].ID, Amount: amount}); err != nil {
				l.Error("setting sub transaction amount", zap.Error(err), zap.String("id", subs[i].ID))
				return err
			}
			subs[i].Amount = amount
		}
	}

	reimbursed, err := qtx.GetReimbursedTotal(ctx, queries.GetReimbursedTotalParams{
		ID: sql.NullString{String: parent.ID, Valid: true},
	})
	if err != nil {
		l.Error("querying reimbursed total", zap.Error(err), zap.String("id", parent.ID))
		return err
	}
	return models.ValidateSubs(parent.Amount, reimbursed, subs)
}

// syncSubsOnUpdateWithTxn keeps an edit of a parent (oldTx → tx) right by its
// sub transactions, refusing what would break them as the form's errors.
func (r *Repository) syncSubsOnUpdateWithTxn(ctx context.Context, qtx *queries.Queries, oldTx, tx *models.Transaction) error {
	ids, err := qtx.GetSubTransactionIDs(ctx, sql.NullString{String: tx.ID, Valid: true})
	if err != nil {
		logger.FromCtx(ctx).Error("querying sub transactions", zap.Error(err), zap.String("id", tx.ID))
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if tx.Kind != oldTx.Kind {
		return subsFieldError("Kind", "has_subs", "")
	}
	if tx.Account.Currency.ID != "" && tx.Account.Currency.ID != oldTx.Account.Currency.ID {
		return subsFieldError("AccountID", "has_subs", "")
	}
	err = r.resyncSubsWithTxn(ctx, qtx, tx.ID)
	switch {
	case errors.Is(err, models.ErrSubExceeds):
		total, terr := qtx.GetSubsTotal(ctx, sql.NullString{String: tx.ID, Valid: true})
		if terr != nil {
			return terr
		}
		return subsFieldError("Amount", "lt_subs", formatters.FormatAmount(total, oldTx.Account.Currency.Symbol))
	case errors.Is(err, models.ErrSubParent):
		return subsFieldError("Kind", "has_subs", "")
	case errors.Is(err, models.ErrSubCurrency):
		return subsFieldError("Amount", "subs_currency", "")
	}
	return err
}

func subsFieldError(field, tag, param string) *errs.ValidationError {
	return &errs.ValidationError{Errors: errs.ValidationErrors{field: {Tag: tag, Param: param}}}
}

// hasSubsWithTxn tells the transaction id has sub transactions.
func hasSubsWithTxn(ctx context.Context, qtx *queries.Queries, id string) (bool, error) {
	ids, err := qtx.GetSubTransactionIDs(ctx, sql.NullString{String: id, Valid: true})
	if err != nil {
		logger.FromCtx(ctx).Error("querying sub transactions", zap.Error(err), zap.String("id", id))
		return false, err
	}
	return len(ids) > 0, nil
}

// txTagsWithTxn is the transaction's tags.
func (r *Repository) txTagsWithTxn(ctx context.Context, qtx *queries.Queries, id string) ([]models.Tag, error) {
	one := []models.Transaction{{ID: id}}
	if err := loadTxTags(ctx, qtx, one); err != nil {
		return nil, err
	}
	tags := one[0].Tags
	for i := range tags {
		// Only their ids are written.
		tags[i] = models.Tag{ID: tags[i].ID, Name: tags[i].Name}
	}
	if tags == nil {
		tags = []models.Tag{}
	}
	return tags, nil
}

// loadSubs nests each listed parent's sub transactions under it, with their
// own reimbursements, line counts, tags, people and wishes.
func (r *Repository) loadSubs(ctx context.Context, q *queries.Queries, lists ...[]models.Transaction) error {
	var ids []string
	for _, txs := range lists {
		for _, t := range txs {
			if t.HasSubs() {
				ids = append(ids, t.ID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	subs, err := subTransactionsOf(ctx, q, ids)
	if err != nil {
		return err
	}
	if err := r.loadReimbursements(ctx, q, subs); err != nil {
		return err
	}
	if err := loadTxItemCounts(ctx, q, subs); err != nil {
		return err
	}
	if err := loadTxTags(ctx, q, subs); err != nil {
		return err
	}
	if err := loadForPersons(ctx, q, subs); err != nil {
		return err
	}
	if err := loadTxWishes(ctx, q, subs); err != nil {
		return err
	}
	byParent := make(map[string][]models.Transaction, len(ids))
	for _, s := range subs {
		byParent[s.ParentID] = append(byParent[s.ParentID], s)
	}
	for _, txs := range lists {
		for i := range txs {
			if txs[i].HasSubs() {
				txs[i].Subs = byParent[txs[i].ID]
			}
		}
	}
	return nil
}

// subTransactionsOf is the sub transactions of the parents ids, in the order
// they were made.
func subTransactionsOf(ctx context.Context, q *queries.Queries, ids []string) ([]models.Transaction, error) {
	b, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := q.GetSubTransactionsOfMany(ctx, string(b))
	if err != nil {
		logger.FromCtx(ctx).Error("querying sub transactions", zap.Error(err))
		return nil, err
	}
	subs := make([]models.Transaction, len(rows))
	for i := range rows {
		subs[i] = *dbTransactionRowToTransaction(&rows[i])
	}
	return subs, nil
}

// dropCascadedSubs leaves out of txs the sub transactions whose parent is in
// txs too: deleting it deletes them.
func dropCascadedSubs(txs []*models.Transaction) []*models.Transaction {
	in := make(map[string]bool, len(txs))
	for _, t := range txs {
		in[t.ID] = true
	}
	out := txs[:0:0]
	for _, t := range txs {
		if t.IsSub() && in[t.ParentID] {
			continue
		}
		out = append(out, t)
	}
	return out
}
