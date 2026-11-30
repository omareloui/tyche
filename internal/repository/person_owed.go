package repository

import (
	"context"
	"database/sql"
	"time"

	"go.uber.org/zap"

	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/queries"
)

// GetPersonOwed is what the person owes the user: every bill with a payback
// of theirs still scheduled (their share's lines when split, the lines when
// bought for them), the last settledLimit bills they paid back in full, and
// their Debt accounts' balances.
func (r *Repository) GetPersonOwed(ctx context.Context, person *models.Counterparty, settledLimit int) (*models.PersonOwed, error) {
	l := logger.FromCtx(ctx)
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	rows, err := q.GetPaybackExpensesOfPerson(ctx, sql.NullString{String: person.ID, Valid: true})
	if err != nil {
		l.Error("querying a person's payback expenses", zap.Error(err), zap.String("counterparty_id", person.ID))
		return nil, err
	}

	o := &models.PersonOwed{Person: person}
	for _, row := range rows {
		pending := row.Pending != 0
		if !pending && len(o.Settled) >= settledLimit {
			continue
		}
		tx, err := r.GetTransaction(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		var split *models.TxSplit
		if tx.SplitPeople > 0 {
			if split, err = r.TxSplitOf(ctx, tx); err != nil {
				return nil, err
			}
		}
		b := models.NewPersonOwedBill(tx, split, person.ID)
		if pending && len(b.Pending) > 0 {
			o.Pending = append(o.Pending, b)
		} else if !pending {
			o.Settled = append(o.Settled, b)
		}
	}

	accs, err := r.GetAccounts(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range accs {
		if a.Kind.Enum == models.AccKindDebt && a.Counterparty != nil && a.Counterparty.ID == person.ID &&
			!a.IsDeleted() && a.Currency.Round(a.Amount) != 0 {
			o.Debts = append(o.Debts, a)
		}
	}
	return o, nil
}

// SettlePersonPaybacks marks the payback incomes ids (the person's scheduled
// ones, PersonOwed.PendingIDs) received now, in one transaction, moving the
// accounts they pay into. It returns how many it marked.
func (r *Repository) SettlePersonPaybacks(ctx context.Context, ids []string) (int, error) {
	txs := make([]*models.Transaction, 0, len(ids))
	for _, id := range ids {
		tx, err := r.GetTransaction(ctx, id)
		if err != nil {
			return 0, err
		}
		if !tx.FulfilledAt.IsZero() || tx.Kind != models.IncomeTxKind || !tx.IsReimbursement() || tx.IsSub() {
			continue
		}
		tx.FulfilledAt = time.Now()
		txs = append(txs, tx)
	}
	err := r.transact(ctx, func(qtx *queries.Queries) error {
		l := logger.FromCtx(ctx)
		for _, tx := range txs {
			if err := qtx.FulfillTransaction(ctx, tx.ID); err != nil {
				l.Error("fulfilling payback", zap.Error(err), zap.String("id", tx.ID))
				return err
			}
			if err := r.applyTxToAccountWithTxn(qtx, ctx, tx); err != nil {
				l.Error("applying payback to account", zap.Error(err), zap.String("id", tx.ID))
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(txs), nil
}
