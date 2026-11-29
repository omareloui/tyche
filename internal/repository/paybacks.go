package repository

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/queries"
	"go.uber.org/zap"
)

// matchPaybackWithTxn makes the income incomeID reimburse the expense
// expenseID in the place of its paybacks still pending
// (models.AbsorbPaybacks: targetID first, then the income's person's):
// the ones it covers are deleted, the next lowered; settle drops the rest
// of the first one's person's. What it took is kept on the income
// (models.MatchedPayback) for unlinking. An income without a counterparty
// takes the payback's person. auto marks it matched by itself.
func (r *Repository) matchPaybackWithTxn(ctx context.Context, qtx *queries.Queries, incomeID, expenseID, targetID string, settle, auto bool) error {
	l := logger.FromCtx(ctx)

	income, err := qtx.GetTransaction(ctx, incomeID)
	if err != nil {
		l.Error("querying income to reimburse with", zap.Error(err), zap.String("id", incomeID))
		return err
	}
	expense, err := qtx.GetTransaction(ctx, expenseID)
	if err != nil {
		l.Error("querying expense to reimburse", zap.Error(err), zap.String("id", expenseID))
		return err
	}

	if models.TxKind(income.Transaction.Kind) != models.IncomeTxKind ||
		models.TxKind(expense.Transaction.Kind) != models.ExpenseTxKind {
		return models.ErrReimbursementKinds
	}
	if income.Transaction.TransferPairID.Valid || expense.Transaction.TransferPairID.Valid {
		return models.ErrReimbursementTransferPair
	}
	if expense.GoalID.Valid {
		return models.ErrReimbursementGoal
	}
	if income.Account.CurrencyID != expense.Account.CurrencyID {
		return models.ErrReimbursementCurrency
	}

	// The paybacks still pending are what it replaces, so only the incomes
	// received count against the expense.
	received, err := qtx.GetFulfilledReimbursedTotal(ctx, queries.GetFulfilledReimbursedTotalParams{
		ID:        sql.NullString{String: expenseID, Valid: true},
		ExcludeID: incomeID,
	})
	if err != nil {
		l.Error("querying reimbursed total", zap.Error(err), zap.String("id", expenseID))
		return err
	}
	// Its sub transactions are reimbursed apart.
	if received+income.Transaction.Amount > expense.Transaction.Amount-expense.SubsTotal+amountEpsilon {
		return models.ErrReimbursementExceeds
	}

	rows, err := qtx.GetPendingPaybacksOf(ctx, sql.NullString{String: expenseID, Valid: true})
	if err != nil {
		l.Error("querying pending paybacks", zap.Error(err), zap.String("id", expenseID))
		return err
	}
	pending := make([]models.PendingPayback, 0, len(rows))
	byID := map[string]models.PendingPayback{}
	for _, row := range rows {
		if row.ID == incomeID {
			continue
		}
		p := models.PendingPayback{
			ID:          row.ID,
			Amount:      row.Amount,
			PersonID:    row.CounterpartyID.String,
			Description: row.Description.String,
			ScheduledTo: row.ScheduledTo,
		}
		pending = append(pending, p)
		byID[p.ID] = p
	}

	personID := income.Transaction.CounterpartyID.String
	taken := models.AbsorbPaybacks(pending, income.Transaction.Amount, personID, targetID, settle)
	for _, t := range taken {
		if t.Deleted {
			if err := qtx.DeleteTransaction(ctx, t.ID); err != nil {
				l.Error("deleting a payback", zap.Error(err), zap.String("id", t.ID))
				return err
			}
			continue
		}
		if err := qtx.SetTransactionAmount(ctx, queries.SetTransactionAmountParams{
			ID:     t.ID,
			Amount: math.Round((byID[t.ID].Amount-t.Taken)*1e6) / 1e6,
		}); err != nil {
			l.Error("lowering a payback", zap.Error(err), zap.String("id", t.ID))
			return err
		}
	}

	if err := qtx.SetTransactionReimburses(ctx, queries.SetTransactionReimbursesParams{
		ID:           incomeID,
		ReimbursesID: sql.NullString{String: expenseID, Valid: true},
	}); err != nil {
		l.Error("linking reimbursement", zap.Error(err), zap.String("income_id", incomeID), zap.String("expense_id", expenseID))
		return err
	}

	var matched sql.NullString
	if len(taken) > 0 {
		m := models.MatchedPayback{Auto: auto, Paybacks: taken}
		if personID == "" && taken[0].PersonID != "" {
			if err := qtx.SetTransactionCounterpartyID(ctx, queries.SetTransactionCounterpartyIDParams{
				ID:             incomeID,
				CounterpartyID: sql.NullString{String: taken[0].PersonID, Valid: true},
			}); err != nil {
				l.Error("giving a payment its person", zap.Error(err), zap.String("id", incomeID))
				return err
			}
			m.SetCounterparty = true
		}
		matched = sql.NullString{String: m.JSON(), Valid: true}
	}
	if err := qtx.SetTransactionMatchedPayback(ctx, queries.SetTransactionMatchedPaybackParams{
		ID: incomeID, MatchedPayback: matched,
	}); err != nil {
		l.Error("keeping what a payment took", zap.Error(err), zap.String("id", incomeID))
		return err
	}
	l.Info("linked reimbursement", zap.String("income_id", incomeID), zap.String("expense_id", expenseID),
		zap.Int("paybacks", len(taken)), zap.Bool("settle", settle), zap.Bool("auto", auto))
	return nil
}

// unlinkReimbursementWithTxn makes the income id a plain income again: the
// paybacks it took the place of are scheduled again (a lowered one still
// pending gets back what it took, a deleted one is written again), never
// over what's left of the expense, and the person it took is cleared.
func (r *Repository) unlinkReimbursementWithTxn(ctx context.Context, qtx *queries.Queries, id string) error {
	l := logger.FromCtx(ctx)

	income, err := r.getTransactionWithTxn(ctx, qtx, id)
	if err != nil {
		return err
	}
	if err := qtx.SetTransactionReimburses(ctx, queries.SetTransactionReimbursesParams{ID: id}); err != nil {
		l.Error("unlinking reimbursement", zap.Error(err), zap.String("id", id))
		return err
	}
	m := income.MatchedPayback
	if m == nil || income.ReimbursesID == "" {
		l.Debug("unlinked reimbursement", zap.String("id", id))
		return nil
	}

	expense, err := r.getTransactionWithTxn(ctx, qtx, income.ReimbursesID)
	if err != nil {
		return err
	}
	// The income no longer counts (unlinked above), so this is what the
	// other incomes and paybacks leave to schedule again.
	reimbursed, err := qtx.GetReimbursedTotal(ctx, queries.GetReimbursedTotalParams{
		ID: sql.NullString{String: expense.ID, Valid: true},
	})
	if err != nil {
		l.Error("querying reimbursed total", zap.Error(err), zap.String("id", expense.ID))
		return err
	}
	cur := &expense.Account.Currency
	left := cur.Round(expense.Amount - expense.SubsTotal - reimbursed)

	restored := 0
	for _, p := range m.Paybacks {
		amount := math.Min(p.Taken, left)
		if amount <= amountEpsilon {
			break
		}
		left -= amount

		cur2, err := r.getTransactionWithTxn(ctx, qtx, p.ID)
		switch {
		case err == nil && cur2.FulfilledAt.IsZero() && cur2.ReimbursesID == expense.ID:
			if err := qtx.SetTransactionAmount(ctx, queries.SetTransactionAmountParams{
				ID: p.ID, Amount: cur.Round(cur2.Amount + amount),
			}); err != nil {
				l.Error("raising a payback back", zap.Error(err), zap.String("id", p.ID))
				return err
			}
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		default:
			newID := p.ID
			if err == nil { // the id is another tx's now (paid, moved)
				newID = idgen.New()
			}
			if err := r.createReimbursementWithTxn(ctx, qtx, newID, expense, p.PersonID, cur.Round(amount), p.ScheduledTo, p.Description); err != nil {
				return err
			}
		}
		restored++
	}

	if m.SetCounterparty && len(m.Paybacks) > 0 && income.Counterparty != nil &&
		income.Counterparty.ID == m.Paybacks[0].PersonID {
		if err := qtx.SetTransactionCounterpartyID(ctx, queries.SetTransactionCounterpartyIDParams{ID: id}); err != nil {
			l.Error("clearing a payment's person", zap.Error(err), zap.String("id", id))
			return err
		}
	}
	if err := qtx.SetTransactionMatchedPayback(ctx, queries.SetTransactionMatchedPaybackParams{ID: id}); err != nil {
		l.Error("clearing what a payment took", zap.Error(err), zap.String("id", id))
		return err
	}
	l.Info("unlinked a payment, paybacks scheduled again", zap.String("id", id), zap.Int("count", restored))
	return nil
}

// autoMatchPaybackWithTxn matches an income just come in (SMS, import,
// quick add) to the payback pending it surely pays (models.MatchesPayback),
// when exactly one does: from its person, about its amount.
func (r *Repository) autoMatchPaybackWithTxn(ctx context.Context, qtx *queries.Queries, tx *models.Transaction) error {
	if tx.Kind != models.IncomeTxKind || tx.FulfilledAt.IsZero() || tx.IsReimbursement() ||
		tx.TransferPairID != "" || tx.Counterparty == nil || tx.Counterparty.ID == "" {
		return nil
	}
	rows, err := qtx.GetPendingPaybacks(ctx, tx.Account.ID)
	if err != nil {
		logger.FromCtx(ctx).Error("querying pending paybacks", zap.Error(err))
		return err
	}
	var match *models.PendingPayback
	for _, row := range rows {
		p := models.PendingPayback{
			ID:         row.ID,
			Amount:     row.Amount,
			PersonID:   row.CounterpartyID.String,
			ExpenseID:  row.ExpenseID.String,
			ExpenseDay: row.ExpenseScheduledTo,
		}
		if !models.MatchesPayback(tx, &p) {
			continue
		}
		if match != nil {
			return nil // which one is unclear: left to the user
		}
		match = &p
	}
	if match == nil {
		return nil
	}
	err = r.matchPaybackWithTxn(ctx, qtx, tx.ID, match.ExpenseID, match.ID, false, true)
	if errors.Is(err, models.ErrReimbursementExceeds) {
		return nil
	}
	if err == nil {
		tx.ReimbursesID = match.ExpenseID
	}
	return err
}

// GetPaybackCandidates are the incomes received that may be the payment of
// the payback pending p (or of the expense's paybacks), from the expense's
// day on, flagged likely (models.PaybackLikely) first.
func (r *Repository) GetPaybackCandidates(ctx context.Context, expense *models.Transaction, p *models.PendingPayback) ([]models.PaybackCandidate, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	day := startOfDay(expense.ScheduledTo)
	rows, err := q.GetPaybackCandidates(ctx, queries.GetPaybackCandidatesParams{
		CurrencyID: expense.Account.Currency.ID,
		Since:      day.UTC(),
		Until:      day.Add(models.PaybackMatchWindow).UTC(),
	})
	if err != nil {
		logger.FromCtx(ctx).Error("querying payback candidates", zap.Error(err))
		return nil, err
	}
	var likely, others []models.PaybackCandidate
	for i := range rows {
		tx := dbTransactionRowToTransaction(&rows[i])
		c := models.PaybackCandidate{Tx: *tx, Likely: models.PaybackLikely(tx, p)}
		if c.Likely {
			likely = append(likely, c)
		} else {
			others = append(others, c)
		}
	}
	return append(likely, others...), nil
}

// GetPendingPayback reads the payback still pending id as matching does,
// nil when it isn't one.
func (r *Repository) GetPendingPayback(ctx context.Context, tx *models.Transaction) (*models.PendingPayback, *models.Transaction, error) {
	if !tx.IsReimbursement() || !tx.FulfilledAt.IsZero() {
		return nil, nil, nil
	}
	expense, err := r.GetTransaction(ctx, tx.ReimbursesID)
	if err != nil {
		return nil, nil, err
	}
	var personID string
	if tx.Counterparty != nil {
		personID = tx.Counterparty.ID
	}
	return &models.PendingPayback{
		ID:          tx.ID,
		Amount:      tx.Amount,
		PersonID:    personID,
		Description: tx.Description,
		ScheduledTo: tx.ScheduledTo,
		ExpenseID:   expense.ID,
		ExpenseDay:  expense.ScheduledTo,
	}, expense, nil
}

// MatchPayment makes the income incomeID the payment of the payback pending
// paybackID (see matchPaybackWithTxn).
func (r *Repository) MatchPayment(ctx context.Context, paybackID, expenseID, incomeID string, settle bool) error {
	return r.transact(ctx, func(qtx *queries.Queries) error {
		return r.matchPaybackWithTxn(ctx, qtx, incomeID, expenseID, paybackID, settle, false)
	})
}
