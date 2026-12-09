package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/sharedqueries"
)

// GetLatestMarketDefaults is the latest market numbers looked up for the
// country (ISO 3166 alpha-2) in the currency, nil when none.
func (r *Repository) GetLatestMarketDefaults(ctx context.Context, country, currency string) (*models.MarketDefaults, error) {
	row, err := r.shared.GetLatestMarketDefaults(ctx, sharedqueries.GetLatestMarketDefaultsParams{
		Country: strings.ToUpper(country), Currency: strings.ToUpper(currency),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m models.MarketDefaults
	if err := json.Unmarshal([]byte(row.Defaults), &m); err != nil {
		return nil, nil
	}
	m.Model = row.Model
	if m.AsOf.IsZero() {
		m.AsOf = row.CreatedAt
	}
	return &m, nil
}

// SetMarketDefaults keeps the market numbers under key.
func (r *Repository) SetMarketDefaults(ctx context.Context, key string, m *models.MarketDefaults) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return r.shared.SetMarketDefaults(ctx, sharedqueries.SetMarketDefaultsParams{
		Key: key, Country: strings.ToUpper(m.Country), Currency: strings.ToUpper(m.Currency),
		Defaults: string(b), Model: m.Model, CreatedAt: time.Now().UTC(),
	})
}
