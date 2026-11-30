package repository

import (
	"context"
	"time"

	"github.com/omareloui/tyche/internal/models"
)

// GetReceiptTxCandidates are the expenses a shared receipt can be attached
// to (Transaction.CanTakeReceipt), newest first: matching q when set, else
// dated within models.ReceiptCandidateDays of day. Their lines are counted
// and their receipts loaded.
func (r *Repository) GetReceiptTxCandidates(ctx context.Context, q string, day time.Time, limit int) ([]models.Transaction, error) {
	f := models.TxFilter{Q: q, Kind: models.ExpenseTxKind}
	if q == "" {
		f.From = day.AddDate(0, 0, -models.ReceiptCandidateDays)
		f.To = day.AddDate(0, 0, models.ReceiptCandidateDays)
	}
	p := txFilterParams(&f)
	p.Lim = int64(limit * 2)
	txs, err := r.listTransactions(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]models.Transaction, 0, limit)
	for _, t := range txs {
		if t.CanTakeReceipt() && len(out) < limit {
			out = append(out, t)
		}
	}
	_, dbq, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	if err := loadTxItemCounts(ctx, dbq, out); err != nil {
		return nil, err
	}
	return out, nil
}
