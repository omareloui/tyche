package repository

import (
	"context"
	"database/sql"
	"encoding/json"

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
			if err := r.createIngestedTransactionWithTxn(ctx, qtx, tx); err != nil {
				return err
			}
			msg.TransactionID = tx.ID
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
			if err := r.createIngestedTransactionWithTxn(ctx, qtx, tx); err != nil {
				return err
			}
			msg.TransactionID = tx.ID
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
