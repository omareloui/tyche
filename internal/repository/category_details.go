package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/queries"
)

// GetCategoryDetails is the category's money over its last
// models.CategoryHistoryMonths user months, in def at today's rates.
func (r *Repository) GetCategoryDetails(ctx context.Context, cat *models.Category, def *models.Currency) (*models.CategoryDetails, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	start := monthStartFromCtx(ctx)
	dbRows, err := q.GetCategoryFlow(ctx, queries.GetCategoryFlowParams{
		CategoryID: sql.NullString{String: cat.ID, Valid: true},
		FromDate:   models.CategoryHistoryFrom(start, now),
	})
	if err != nil {
		return nil, err
	}

	rows := make([]models.CategoryFlowRow, 0, len(dbRows))
	for _, row := range dbRows {
		day, err := time.Parse(dayLayout, row.Day)
		if err != nil {
			continue
		}
		rows = append(rows, models.CategoryFlowRow{
			Day: day,
			Counterparty: models.Counterparty{
				ID:         row.CounterpartyID,
				Name:       row.CounterpartyName,
				Icon:       row.CounterpartyIcon.String,
				Color:      row.CounterpartyColor.String,
				IsMerchant: row.CounterpartyIsMerchant,
			},
			Currency: *dbCurrencyToCurrency(&row.Currency, false),
			Spent:    row.Spent,
			Earned:   row.Earned,
			Count:    int(row.Count),
		})
	}
	return models.NewCategoryDetails(*cat, rows, start, now, *def), nil
}

// GetCategoryRecentTransactions are the category's last n fulfilled
// transactions, newest first.
func (r *Repository) GetCategoryRecentTransactions(ctx context.Context, id string, n int) ([]models.Transaction, error) {
	p := txFilterParams(&models.TxFilter{CategoryID: id})
	p.Fulfilled = true
	p.Lim = int64(n)
	return r.listTransactions(ctx, p)
}
