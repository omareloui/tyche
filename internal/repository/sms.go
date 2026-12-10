package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/queries"
	"go.uber.org/zap"
)

func (r *Repository) GetSMSMessageByHash(ctx context.Context, hash string) (*models.SMSMessage, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	dbMsg, err := q.GetSMSMessageByHash(ctx, hash)
	if err != nil {
		return nil, err
	}
	return dbSMSMessageToSMSMessage(&dbMsg.SmsMessage), nil
}

func (r *Repository) GetSMSMessage(ctx context.Context, id string) (*models.SMSMessage, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	dbMsg, err := q.GetSMSMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	return dbSMSMessageToSMSMessage(&dbMsg.SmsMessage), nil
}

func (r *Repository) GetSMSMessagesByStatus(ctx context.Context, statuses ...models.SMSStatus) ([]models.SMSMessage, error) {
	l := logger.FromCtx(ctx)

	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	sts := make([]string, len(statuses))
	for i, s := range statuses {
		sts[i] = string(s)
	}

	dbMsgs, err := q.GetSMSMessagesByStatus(ctx, sts)
	if err != nil {
		l.Error("fetching sms messages", zap.Error(err))
		return nil, err
	}

	msgs := make([]models.SMSMessage, len(dbMsgs))
	for i, m := range dbMsgs {
		msgs[i] = *dbSMSMessageToSMSMessage(&m.SmsMessage)
	}
	return msgs, nil
}

// IgnoreSMSMessagesByStatus ignores every sms with one of the statuses,
// returning how many got ignored.
func (r *Repository) IgnoreSMSMessagesByStatus(ctx context.Context, statuses ...models.SMSStatus) (int64, error) {
	l := logger.FromCtx(ctx)

	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return 0, err
	}

	sts := make([]string, len(statuses))
	for i, s := range statuses {
		sts[i] = string(s)
	}

	n, err := q.IgnoreSMSMessagesByStatus(ctx, sts)
	if err != nil {
		l.Error("ignoring sms messages", zap.Error(err))
		return 0, err
	}
	return n, nil
}

// CreateSMSMessage stores the sms and, if passed, creates its transaction in
// the same database transaction.
func (r *Repository) CreateSMSMessage(ctx context.Context, msg *models.SMSMessage, tx *models.Transaction) error {
	return r.transact(ctx, func(qtx *queries.Queries) error {
		l := logger.FromCtx(ctx)

		if tx != nil {
			if err := r.createSMSTransactionWithTxn(ctx, qtx, msg, tx); err != nil {
				return err
			}
		}

		if err := qtx.CreateSMSMessage(ctx, queries.CreateSMSMessageParams{
			ID:            msg.ID,
			Sender:        msg.Sender,
			Body:          msg.Body,
			ReceivedAt:    msg.ReceivedAt,
			Hash:          msg.Hash,
			Status:        string(msg.Status),
			Error:         nullString(msg.Error),
			TransactionID: nullString(msg.TransactionID),
			DeviceID:      nullString(msg.DeviceID),
			TemplateID:    nullString(msg.TemplateID),
		}); err != nil {
			l.Error("creating sms message", zap.Error(err))
			return err
		}
		l.Debug("created sms message", zap.String("id", msg.ID), zap.String("status", string(msg.Status)))
		return nil
	})
}

// UpdateSMSMessageResult updates the sms status and, if passed, creates its
// transaction in the same database transaction.
func (r *Repository) UpdateSMSMessageResult(ctx context.Context, msg *models.SMSMessage, tx *models.Transaction) error {
	return r.transact(ctx, func(qtx *queries.Queries) error {
		l := logger.FromCtx(ctx)

		if tx != nil {
			if err := r.createSMSTransactionWithTxn(ctx, qtx, msg, tx); err != nil {
				return err
			}
		}

		if err := qtx.UpdateSMSMessageResult(ctx, queries.UpdateSMSMessageResultParams{
			ID:            msg.ID,
			Status:        string(msg.Status),
			Error:         nullString(msg.Error),
			TransactionID: nullString(msg.TransactionID),
			TemplateID:    nullString(msg.TemplateID),
		}); err != nil {
			l.Error("updating sms message", zap.Error(err), zap.String("id", msg.ID))
			return err
		}
		l.Debug("updated sms message", zap.String("id", msg.ID), zap.String("status", string(msg.Status)))
		return nil
	})
}

// GetSMSBalanceSync tells the user turned syncing balances from the sms'
// available balance on (off without a user row yet).
func (r *Repository) GetSMSBalanceSync(ctx context.Context) (bool, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return false, err
	}
	on, err := q.GetSMSBalanceSync(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return on, err
}

// SetSMSBalanceSync turns syncing balances from the sms on or off.
func (r *Repository) SetSMSBalanceSync(ctx context.Context, on bool) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	return q.SetSMSBalanceSync(ctx, on)
}

// createSMSTransactionWithTxn creates the sms' transaction and syncs its
// account's balance to the sms'. With balances synced from sms, a transaction
// dated before a later balance correction is folded into it: the bank's
// balance the correction set already held it.
func (r *Repository) createSMSTransactionWithTxn(ctx context.Context, qtx *queries.Queries, msg *models.SMSMessage, tx *models.Transaction) error {
	sync, err := qtx.GetSMSBalanceSync(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	before := map[string]float64{}
	if sync {
		ids := []string{tx.Account.ID}
		if tx.ToAccount != nil {
			ids = append(ids, tx.ToAccount.ID)
		}
		for _, id := range ids {
			if id == "" {
				continue
			}
			if before[id], err = qtx.GetAccountAmount(ctx, id); err != nil {
				return err
			}
		}
	}

	if err := r.createIngestedTransactionWithTxn(ctx, qtx, tx); err != nil {
		return err
	}
	msg.TransactionID = tx.ID

	if !tx.FulfilledAt.IsZero() {
		for id, was := range before {
			now, err := qtx.GetAccountAmount(ctx, id)
			if err != nil {
				return err
			}
			if delta := math.Round((now-was)*1e6) / 1e6; delta != 0 {
				if err := r.foldIntoLaterCorrectionWithTxn(ctx, qtx, id, delta, tx.FulfilledAt); err != nil {
					return err
				}
			}
		}
	}
	return r.applySMSBalanceFix(ctx, qtx, tx, msg.BalanceFix)
}

// foldIntoLaterCorrectionWithTxn takes delta, what a transaction at `at`
// moved account id's balance, out of the account's first balance correction
// after it (deleting it when it comes to nothing) and out of the balance.
// Nothing changes without such a correction.
func (r *Repository) foldIntoLaterCorrectionWithTxn(ctx context.Context, qtx *queries.Queries, id string, delta float64, at time.Time) error {
	l := logger.FromCtx(ctx)
	c, err := qtx.GetBalanceCorrectionAfter(ctx, queries.GetBalanceCorrectionAfterParams{
		AccountID: id, Kind: int64(models.AdjustmentTxKind), Description: nullString(models.BalanceFixDescription), At: at,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		l.Error("getting a later balance correction", zap.Error(err), zap.String("id", id))
		return err
	}
	if amount := math.Round((c.Amount-delta)*1e6) / 1e6; amount == 0 {
		err = qtx.DeleteTransaction(ctx, c.ID)
	} else {
		err = qtx.SetTransactionAmount(ctx, queries.SetTransactionAmountParams{ID: c.ID, Amount: amount})
	}
	if err != nil {
		l.Error("folding into a balance correction", zap.Error(err), zap.String("tx_id", c.ID))
		return err
	}
	l.Debug("folded a late sms into a balance correction", zap.String("account_id", id), zap.String("tx_id", c.ID))
	return r.addToAccountWithTxn(qtx, ctx, id, -delta)
}

// applySMSBalanceFix corrects the balance of the account of tx, just created
// from an sms, to what the sms says it is, unless money moved in it after tx
// (the sms' balance is then stale).
func (r *Repository) applySMSBalanceFix(ctx context.Context, qtx *queries.Queries, tx *models.Transaction, fix *models.BalanceFix) error {
	if fix == nil || tx.FulfilledAt.IsZero() {
		return nil
	}
	l := logger.FromCtx(ctx)
	stale, err := qtx.HasAccountTxAfter(ctx, queries.HasAccountTxAfterParams{
		AccountID: fix.AccountID, ExcludeID: tx.ID, At: tx.FulfilledAt,
	})
	if err != nil {
		l.Error("checking later account transactions", zap.Error(err), zap.String("id", fix.AccountID))
		return err
	}
	if stale {
		l.Debug("skipped a stale sms balance", zap.String("account_id", fix.AccountID), zap.String("tx_id", tx.ID))
		return nil
	}
	fixed, err := r.fixBalanceWithTxn(ctx, qtx, *fix, tx.FulfilledAt)
	if err != nil {
		return err
	}
	l.Debug("synced the balance from sms", zap.String("account_id", fix.AccountID), zap.Bool("balance_fixed", fixed))
	return nil
}

func nullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

func dbSMSMessageToSMSMessage(m *queries.SmsMessage) *models.SMSMessage {
	return &models.SMSMessage{
		ID:            m.ID,
		Sender:        m.Sender,
		Body:          m.Body,
		ReceivedAt:    m.ReceivedAt,
		Hash:          m.Hash,
		Status:        models.SMSStatus(m.Status),
		Error:         m.Error.String,
		TransactionID: m.TransactionID.String,
		DeviceID:      m.DeviceID.String,
		TemplateID:    m.TemplateID.String,
		TemplateGuess: smsTemplateGuess(m),
		CreatedAt:     m.CreatedAt,
	}
}

// smsTemplateGuess reads the sms' stored guess, nil without one (or when it
// doesn't read, so it's asked for again).
func smsTemplateGuess(m *queries.SmsMessage) *models.SMSTemplateGuess {
	if !m.TemplateGuess.Valid || m.TemplateGuess.String == "" {
		return nil
	}
	var g models.SMSTemplateGuess
	if err := json.Unmarshal([]byte(m.TemplateGuess.String), &g); err != nil {
		return nil
	}
	return &g
}

// SetSMSTemplateGuess keeps the template the AI guessed for the sms.
func (r *Repository) SetSMSTemplateGuess(ctx context.Context, id string, g *models.SMSTemplateGuess) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(g)
	if err != nil {
		return err
	}
	return q.SetSMSTemplateGuess(ctx, queries.SetSMSTemplateGuessParams{ID: id, TemplateGuess: nullString(string(raw))})
}

// createIngestedTransactionWithTxn saves an SMS's (or a CSV row's)
// transaction: the occurrence of a recurrent tx it likely pays becomes it (tx
// then being that one), else it's created; then paired with the other leg of
// a transfer.
func (r *Repository) createIngestedTransactionWithTxn(ctx context.Context, qtx *queries.Queries, tx *models.Transaction) error {
	var occ *models.Transaction
	var err error
	// Past data never pays an occurrence: paying it would move the balance.
	if !tx.Historical {
		if occ, err = r.mergeSMSIntoOccurrenceWithTxn(ctx, qtx, tx); err != nil {
			return err
		}
	}
	if occ != nil {
		// the occurrence keeps its own counterparty
		*tx = *occ
	} else if err := r.createTransactionAndApplyToAccountIfNeededWithTxn(ctx, qtx, tx); err != nil {
		return err
	} else if err := autoTagWithTxn(ctx, qtx, tx); err != nil {
		return err
	} else if tx.MerchantGuessID != "" {
		if err := qtx.SetTransactionMerchantGuess(ctx, queries.SetTransactionMerchantGuessParams{
			ID: tx.ID, MerchantGuessID: sql.NullString{String: tx.MerchantGuessID, Valid: true},
		}); err != nil {
			return err
		}
	}
	paired, err := r.pairTransferWithTxn(ctx, qtx, tx)
	if err != nil || paired || occ != nil {
		return err
	}
	// Someone paying back what the user bought for them, a split's share.
	return r.autoMatchPaybackWithTxn(ctx, qtx, tx)
}
