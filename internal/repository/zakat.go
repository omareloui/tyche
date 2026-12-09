package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/queries"
)

// GetZakatSettings is the zakat calculator's settings, the defaults when
// none were saved.
func (r *Repository) GetZakatSettings(ctx context.Context) (models.ZakatSettings, error) {
	s := models.DefaultZakatSettings()
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return s, err
	}
	row, err := q.GetZakatSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	s.Nisab = models.ParseNisabBasis(row.NisabBasis)
	s.HawlMonth, s.HawlDay = int(row.HawlMonth), int(row.HawlDay)
	s.CategoryID = row.CategoryID.String
	if len(row.Prefs) > 0 {
		if err := json.Unmarshal(row.Prefs, &s.Prefs); err != nil {
			return s, err
		}
	}
	return s, nil
}

// SaveZakatSettings saves the zakat calculator's settings.
func (r *Repository) SaveZakatSettings(ctx context.Context, s models.ZakatSettings) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	prefs, err := json.Marshal(s.Prefs)
	if err != nil {
		return err
	}
	return q.SaveZakatSettings(ctx, queries.SaveZakatSettingsParams{
		NisabBasis: string(models.ParseNisabBasis(string(s.Nisab))),
		HawlMonth:  int64(s.HawlMonth),
		HawlDay:    int64(s.HawlDay),
		CategoryID: sql.NullString{String: s.CategoryID, Valid: s.CategoryID != ""},
		Prefs:      prefs,
	})
}

// GetZakatYears are the locked years, oldest first.
func (r *Repository) GetZakatYears(ctx context.Context) ([]models.ZakatYear, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.GetZakatYears(ctx)
	if err != nil {
		return nil, err
	}
	years := make([]models.ZakatYear, 0, len(rows))
	for _, row := range rows {
		y := models.ZakatYear{
			ID:        row.ZakatYear.ID,
			HijriYear: int(row.ZakatYear.HijriYear),
			DueOn:     row.ZakatYear.DueOn.UTC(),
			Currency:  *dbCurrencyToCurrency(&row.Currency, false),
			Wealth:    row.ZakatYear.Wealth,
			Nisab:     row.ZakatYear.Nisab,
			Due:       row.ZakatYear.Due,
			CreatedAt: row.ZakatYear.CreatedAt,
		}
		if len(row.ZakatYear.Lines) > 0 {
			if err := json.Unmarshal(row.ZakatYear.Lines, &y.Lines); err != nil {
				return nil, err
			}
		}
		years = append(years, y)
	}
	return years, nil
}

// ErrZakatYearLocked is locking a Hijri year locked already.
var ErrZakatYearLocked = errors.New("zakat year locked already")

// CreateZakatYear locks a year's zakat.
func (r *Repository) CreateZakatYear(ctx context.Context, y *models.ZakatYear) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	years, err := q.GetZakatYears(ctx)
	if err != nil {
		return err
	}
	for _, row := range years {
		if int(row.ZakatYear.HijriYear) == y.HijriYear {
			return ErrZakatYearLocked
		}
	}
	lines, err := json.Marshal(y.Lines)
	if err != nil {
		return err
	}
	return q.CreateZakatYear(ctx, queries.CreateZakatYearParams{
		ID:         y.ID,
		HijriYear:  int64(y.HijriYear),
		DueOn:      y.DueOn,
		CurrencyID: y.Currency.ID,
		Wealth:     y.Wealth,
		Nisab:      y.Nisab,
		Due:        y.Due,
		Lines:      lines,
	})
}

// DeleteZakatYear unlocks a year.
func (r *Repository) DeleteZakatYear(ctx context.Context, id string) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	return q.DeleteZakatYear(ctx, id)
}

// ZakatSum is an amount per currency.
type ZakatSum struct {
	Currency models.Currency
	Total    float64
	Count    int
}

// GetZakatPaid is the zakat paid (the category's expenses) from the day
// from on, per currency.
func (r *Repository) GetZakatPaid(ctx context.Context, categoryID string, from time.Time) ([]ZakatSum, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.GetZakatPaid(ctx, queries.GetZakatPaidParams{
		CategoryID: sql.NullString{String: categoryID, Valid: true},
		FromDate:   from,
	})
	if err != nil {
		return nil, err
	}
	sums := make([]ZakatSum, 0, len(rows))
	for _, row := range rows {
		sums = append(sums, ZakatSum{Currency: *dbCurrencyToCurrency(&row.Currency, false), Total: row.Total})
	}
	return sums, nil
}

// GetZakatReceivables is the money others owe the user (pending paybacks),
// per currency.
func (r *Repository) GetZakatReceivables(ctx context.Context) ([]ZakatSum, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.GetZakatReceivables(ctx)
	if err != nil {
		return nil, err
	}
	sums := make([]ZakatSum, 0, len(rows))
	for _, row := range rows {
		sums = append(sums, ZakatSum{Currency: *dbCurrencyToCurrency(&row.Currency, false), Total: row.Total, Count: int(row.N)})
	}
	return sums, nil
}

// GetZakatLoanDue is the goals' loan payments not paid yet scheduled before
// to, per currency.
func (r *Repository) GetZakatLoanDue(ctx context.Context, to time.Time) ([]ZakatSum, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.GetZakatLoanDue(ctx, to)
	if err != nil {
		return nil, err
	}
	sums := make([]ZakatSum, 0, len(rows))
	for _, row := range rows {
		sums = append(sums, ZakatSum{Currency: *dbCurrencyToCurrency(&row.Currency, false), Total: row.Total, Count: int(row.N)})
	}
	return sums, nil
}
