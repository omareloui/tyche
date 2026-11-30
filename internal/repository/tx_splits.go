package repository

import (
	"context"
	"database/sql"
	"math"
	"slices"
	"time"

	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/queries"
	"go.uber.org/zap"
)

// itemSharesOf is who share each line of the transaction, by line id.
func itemSharesOf(ctx context.Context, q *queries.Queries, txID string) (map[string][]models.ItemShare, error) {
	rows, err := q.GetTxItemShares(ctx, sql.NullString{String: txID, Valid: true})
	if err != nil {
		logger.FromCtx(ctx).Error("querying item shares", zap.Error(err), zap.String("transaction_id", txID))
		return nil, err
	}
	shares := map[string][]models.ItemShare{}
	for _, row := range rows {
		id := models.SplitMe
		if row.CounterpartyID.Valid {
			id = row.CounterpartyID.String
		}
		shares[row.ItemID] = append(shares[row.ItemID], models.ItemShare{Person: id, Units: row.Units, Rest: row.Rest})
	}
	return shares, nil
}

// keepItemSharesWithTxn gives the lines about to replace the transaction's
// the shares (and charges' split modes) the ones with their ids had, unless
// they come with their own.
func keepItemSharesWithTxn(ctx context.Context, qtx *queries.Queries, txID string, items []models.TxItem) error {
	old, err := qtx.GetTransactionItemsOf(ctx, sql.NullString{String: txID, Valid: true})
	if err != nil {
		logger.FromCtx(ctx).Error("querying items", zap.Error(err), zap.String("transaction_id", txID))
		return err
	}
	if len(old) == 0 {
		return nil
	}
	shares, err := itemSharesOf(ctx, qtx, txID)
	if err != nil {
		return err
	}
	byID := make(map[string]queries.TransactionItem, len(old))
	for _, it := range old {
		byID[it.ID] = it
	}
	for i := range items {
		it := &items[i]
		prev, ok := byID[it.ID]
		if it.ID == "" || !ok {
			continue
		}
		if it.SplitMode == models.ChargeSplitDefault {
			it.SplitMode = models.ChargeSplitModeOf(prev.SplitMode)
		}
		if it.SharedByAll || it.SharedWith != nil {
			continue
		}
		it.SharedByAll = prev.SharedByAll
		it.SharedWith = shares[it.ID]
	}
	return nil
}

// createItemSharesWithTxn writes who share the line.
func createItemSharesWithTxn(ctx context.Context, qtx *queries.Queries, itemID string, with []models.ItemShare) error {
	for _, sh := range with {
		if err := qtx.CreateTxItemShare(ctx, queries.CreateTxItemShareParams{
			ItemID:         itemID,
			CounterpartyID: sql.NullString{String: sh.Person, Valid: sh.Person != models.SplitMe},
			Units:          sh.Units,
			Rest:           sh.Rest,
		}); err != nil {
			logger.FromCtx(ctx).Error("creating item share", zap.Error(err), zap.String("item_id", itemID))
			return err
		}
	}
	return nil
}

// GetTxSplit is the transaction's bill split: its lines with their shares
// and the people it's split with.
func (r *Repository) GetTxSplit(ctx context.Context, txID string) (*models.TxSplit, error) {
	tx, err := r.GetTransaction(ctx, txID)
	if err != nil {
		return nil, err
	}
	return r.TxSplitOf(ctx, tx)
}

// TxSplitOf is the split of tx (loaded with its lines): their shares are set
// on them, People empty when it isn't split.
func (r *Repository) TxSplitOf(ctx context.Context, tx *models.Transaction) (*models.TxSplit, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	shares, err := itemSharesOf(ctx, q, tx.ID)
	if err != nil {
		return nil, err
	}
	for i := range tx.Items {
		tx.Items[i].SharedWith = shares[tx.Items[i].ID]
	}

	rows, err := q.GetTxSplitPeople(ctx, tx.ID)
	if err != nil {
		logger.FromCtx(ctx).Error("querying split people", zap.Error(err), zap.String("transaction_id", tx.ID))
		return nil, err
	}
	s := &models.TxSplit{Tx: tx, People: make([]models.SplitPerson, len(rows))}
	for i, row := range rows {
		s.People[i] = models.SplitPerson{ID: row.ID, Name: row.Name, Icon: row.Icon.String, Color: row.Color.String}
	}
	return s, nil
}

// SaveTxSplit writes who the transaction's bill is split with (counterparty
// ids, in order) and how each of its lines is shared (by line id; lines left
// out are the user's; a charge's are who it's split between equally, none
// = everyone) and each charge's mode (by line id; left out, kept).
func (r *Repository) SaveTxSplit(ctx context.Context, txID string, people []string, shares map[string]models.SplitItemShare, charges map[string]models.ChargeSplitMode) error {
	return r.transact(ctx, func(qtx *queries.Queries) error {
		l := logger.FromCtx(ctx)

		items, err := qtx.GetTransactionItemsOf(ctx, sql.NullString{String: txID, Valid: true})
		if err != nil {
			l.Error("querying items", zap.Error(err), zap.String("transaction_id", txID))
			return err
		}

		if err := qtx.DeleteTxSplitPeople(ctx, txID); err != nil {
			l.Error("deleting split people", zap.Error(err), zap.String("transaction_id", txID))
			return err
		}
		for i, id := range people {
			if err := qtx.AddTxSplitPerson(ctx, queries.AddTxSplitPersonParams{
				TransactionID: txID, CounterpartyID: id, Position: int64(i),
			}); err != nil {
				l.Error("adding split person", zap.Error(err), zap.String("transaction_id", txID))
				return err
			}
		}

		tx := sql.NullString{String: txID, Valid: true}
		if err := qtx.DeleteTxItemShares(ctx, tx); err != nil {
			l.Error("deleting item shares", zap.Error(err), zap.String("transaction_id", txID))
			return err
		}
		if err := qtx.ClearTxItemsSharedByAll(ctx, tx); err != nil {
			l.Error("clearing items shared by all", zap.Error(err), zap.String("transaction_id", txID))
			return err
		}
		for _, it := range items {
			if mode, ok := charges[it.ID]; ok && models.TxItemKindOf(it.Kind).IsCharge() {
				if err := qtx.SetTxItemSplitMode(ctx, queries.SetTxItemSplitModeParams{
					SplitMode: int64(mode), ID: it.ID, TransactionID: tx,
				}); err != nil {
					l.Error("setting charge split mode", zap.Error(err), zap.String("item_id", it.ID))
					return err
				}
			}
			sh, ok := shares[it.ID]
			if !ok {
				continue
			}
			// A charge shared by everyone is one picked for nobody.
			if sh.All && models.TxItemKindOf(it.Kind).IsCharge() {
				continue
			}
			if sh.All {
				if err := qtx.SetTxItemSharedByAll(ctx, queries.SetTxItemSharedByAllParams{
					SharedByAll: true, ID: it.ID, TransactionID: tx,
				}); err != nil {
					l.Error("sharing item by all", zap.Error(err), zap.String("item_id", it.ID))
					return err
				}
				continue
			}
			with := slices.DeleteFunc(slices.Clone(sh.With), func(sh models.ItemShare) bool {
				return sh.Person != models.SplitMe && !slices.Contains(people, sh.Person)
			})
			if err := createItemSharesWithTxn(ctx, qtx, it.ID, with); err != nil {
				return err
			}
		}
		l.Debug("saved split", zap.String("transaction_id", txID), zap.Int("people", len(people)))
		return nil
	})
}

// RequestSplitPayments brings each share's pending paybacks to what they
// owe (SplitShare.Target): the person's pending payback raised or lowered to
// it (their others deleted, all of them when nothing's left), else an income
// scheduled on day from them into the expense's account, reimbursing it. It's
// how many paybacks were created or changed.
func (r *Repository) RequestSplitPayments(ctx context.Context, expense *models.Transaction, shares []models.SplitShare, day time.Time) (int, error) {
	changes, err := r.syncSplitPaybacks(ctx, expense, shares, day, true)
	return len(changes), err
}

// SyncSplitPaybacks is RequestSplitPayments for the shares with a payback
// already pending only (the split saved): none is created. It's what changed.
func (r *Repository) SyncSplitPaybacks(ctx context.Context, expense *models.Transaction, shares []models.SplitShare) ([]models.PaybackChange, error) {
	return r.syncSplitPaybacks(ctx, expense, shares, time.Time{}, false)
}

func (r *Repository) syncSplitPaybacks(ctx context.Context, expense *models.Transaction, shares []models.SplitShare, day time.Time, create bool) ([]models.PaybackChange, error) {
	var changes []models.PaybackChange
	err := r.transact(ctx, func(qtx *queries.Queries) error {
		l := logger.FromCtx(ctx)
		expenseID := sql.NullString{String: expense.ID, Valid: true}

		reimbursed, err := qtx.GetReimbursedTotal(ctx, queries.GetReimbursedTotalParams{ID: expenseID})
		if err != nil {
			l.Error("querying reimbursed total", zap.Error(err), zap.String("id", expense.ID))
			return err
		}
		rows, err := qtx.GetPendingPaybacksOf(ctx, expenseID)
		if err != nil {
			l.Error("querying pending paybacks", zap.Error(err), zap.String("id", expense.ID))
			return err
		}
		pending := map[string][]queries.GetPendingPaybacksOfRow{}
		for _, row := range rows {
			if row.CounterpartyID.Valid {
				pending[row.CounterpartyID.String] = append(pending[row.CounterpartyID.String], row)
			}
		}

		cur := &expense.Account.Currency
		for _, s := range shares {
			if s.Person.IsMe() {
				continue
			}
			target := cur.Round(s.Target())
			mine := pending[s.Person.ID]
			if len(mine) == 0 {
				if !create || target <= 0 {
					continue
				}
				if err := r.scheduleReimbursementWithTxn(ctx, qtx, expense, s.Person.ID, target, day, splitIncomeDescription(expense)); err != nil {
					return err
				}
				reimbursed += target
				changes = append(changes, models.PaybackChange{PersonID: s.Person.ID, To: target})
				continue
			}

			current := 0.0
			for _, p := range mine {
				current += p.Amount
			}
			if math.Abs(target-current) < amountEpsilon {
				continue
			}
			for i, p := range mine {
				if i == 0 && target > 0 {
					if err := qtx.SetTransactionAmount(ctx, queries.SetTransactionAmountParams{ID: p.ID, Amount: target}); err != nil {
						l.Error("changing a payback", zap.Error(err), zap.String("id", p.ID))
						return err
					}
					continue
				}
				if err := qtx.DeleteTransaction(ctx, p.ID); err != nil {
					l.Error("deleting a payback", zap.Error(err), zap.String("id", p.ID))
					return err
				}
			}
			reimbursed += target - current
			changes = append(changes, models.PaybackChange{PersonID: s.Person.ID, From: cur.Round(current), To: target})
		}
		if reimbursed > expense.Amount+amountEpsilon {
			return models.ErrReimbursementExceeds
		}
		l.Info("synced split payments", zap.String("transaction_id", expense.ID), zap.Int("count", len(changes)), zap.Bool("create", create))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return changes, nil
}

// scheduleReimbursementWithTxn schedules an income of amount from personID
// (none when empty) on day, into the expense's account, reimbursing it: what
// they owe shows as upcoming until they pay, fulfilling it then.
func (r *Repository) scheduleReimbursementWithTxn(ctx context.Context, qtx *queries.Queries, expense *models.Transaction, personID string, amount float64, day time.Time, description string) error {
	return r.createReimbursementWithTxn(ctx, qtx, idgen.New(), expense, personID, amount, day, description)
}

// createReimbursementWithTxn is scheduleReimbursementWithTxn with its id.
func (r *Repository) createReimbursementWithTxn(ctx context.Context, qtx *queries.Queries, id string, expense *models.Transaction, personID string, amount float64, day time.Time, description string) error {
	income := &models.Transaction{
		ID:          id,
		Account:     expense.Account,
		Amount:      amount,
		Kind:        models.IncomeTxKind,
		Description: description,
		ScheduledTo: day,
	}
	if personID != "" {
		income.Counterparty = &models.Counterparty{ID: personID}
	}
	if err := r.createTransactionWithTxn(qtx, ctx, income); err != nil {
		return err
	}
	if err := qtx.SetTransactionReimburses(ctx, queries.SetTransactionReimbursesParams{
		ID:           income.ID,
		ReimbursesID: sql.NullString{String: expense.ID, Valid: true},
	}); err != nil {
		logger.FromCtx(ctx).Error("linking a reimbursement", zap.Error(err), zap.String("id", income.ID))
		return err
	}
	return nil
}

// splitIncomeDescription names a share's income after its bill.
func splitIncomeDescription(expense *models.Transaction) string {
	switch {
	case expense.Description != "":
		return "Share of " + expense.Description
	case expense.Counterparty != nil:
		return "Share of " + expense.Counterparty.Name
	default:
		return "Share of the bill"
	}
}
