package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/queries"
	"github.com/omareloui/tyche/internal/sharedqueries"
	"go.uber.org/zap"
)

// tripCurrencies are the currencies by id and by code.
type tripCurrencies struct {
	byID, byCode map[string]models.Currency
}

func (r *Repository) tripCurrencies(ctx context.Context) (*tripCurrencies, error) {
	curs, err := r.GetAllCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	c := &tripCurrencies{byID: map[string]models.Currency{}, byCode: map[string]models.Currency{}}
	for _, cur := range curs {
		c.byID[cur.ID] = cur
		c.byCode[cur.String] = cur
	}
	return c, nil
}

func dbTripPlanToTripPlan(row queries.TripPlan, curs *tripCurrencies) (*models.TripPlan, error) {
	p := &models.TripPlan{
		ID:        row.ID,
		Name:      row.Name,
		StartsOn:  row.StartsOn.UTC(),
		EndsOn:    row.EndsOn.UTC(),
		Currency:  curs.byID[row.CurrencyID],
		TagID:     row.TagID.String,
		GoalID:    row.GoalID.String,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	}
	if p.Currency.ID == "" {
		p.Currency = models.Currency{ID: row.CurrencyID}
	}
	if len(row.Plan) > 0 {
		if err := json.Unmarshal(row.Plan, &p.TripDetails); err != nil {
			return nil, err
		}
	}
	for i := range p.Lines {
		l := &p.Lines[i]
		if c, ok := curs.byCode[l.CurrencyCode]; ok {
			l.Currency = c
		} else {
			l.Currency = models.Currency{String: l.CurrencyCode}
		}
	}
	return p, nil
}

// GetTripPlans is every trip plan: the ones not over yet (today in the
// user's time zone) first, soonest first, then the past ones, latest first.
func (r *Repository) GetTripPlans(ctx context.Context, today time.Time) ([]*models.TripPlan, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	curs, err := r.tripCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.GetTripPlans(ctx)
	if err != nil {
		logger.FromCtx(ctx).Error("querying trip plans", zap.Error(err))
		return nil, err
	}
	out := make([]*models.TripPlan, 0, len(rows))
	for _, row := range rows {
		p, err := dbTripPlanToTripPlan(row, curs)
		if err != nil {
			logger.FromCtx(ctx).Error("reading a trip plan", zap.Error(err), zap.String("id", row.ID))
			continue
		}
		out = append(out, p)
	}
	// The trips not over yet first, soonest first; then the past ones.
	slices.SortStableFunc(out, func(a, b *models.TripPlan) int {
		ap, bp := a.EndsOn.Before(today), b.EndsOn.Before(today)
		switch {
		case ap != bp && ap:
			return 1
		case ap != bp:
			return -1
		case ap:
			return b.StartsOn.Compare(a.StartsOn)
		}
		return a.StartsOn.Compare(b.StartsOn)
	})
	return out, nil
}

// GetTripPlan is one trip plan (sql.ErrNoRows when gone).
func (r *Repository) GetTripPlan(ctx context.Context, id string) (*models.TripPlan, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	curs, err := r.tripCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	row, err := q.GetTripPlan(ctx, id)
	if err != nil {
		return nil, err
	}
	return dbTripPlanToTripPlan(row, curs)
}

// GetTripPlanByTag is the tag's plan (its latest), nil when none.
func (r *Repository) GetTripPlanByTag(ctx context.Context, tagID string) (*models.TripPlan, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	row, err := q.GetTripPlanByTag(ctx, sql.NullString{String: tagID, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	curs, err := r.tripCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	return dbTripPlanToTripPlan(row, curs)
}

// SaveTripPlan creates the plan (no ID yet) or updates it.
func (r *Repository) SaveTripPlan(ctx context.Context, p *models.TripPlan) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	return saveTripPlanWithTxn(ctx, q, p)
}

func saveTripPlanWithTxn(ctx context.Context, q *queries.Queries, p *models.TripPlan) error {
	b, err := json.Marshal(p.TripDetails)
	if err != nil {
		return err
	}
	if p.ID == "" {
		p.ID = idgen.New()
		err = q.CreateTripPlan(ctx, queries.CreateTripPlanParams{
			ID: p.ID, Name: p.Name, StartsOn: p.StartsOn, EndsOn: p.EndsOn, CurrencyID: p.Currency.ID,
			TagID: nullString(p.TagID), GoalID: nullString(p.GoalID), Plan: b,
		})
	} else {
		err = q.UpdateTripPlan(ctx, queries.UpdateTripPlanParams{
			ID: p.ID, Name: p.Name, StartsOn: p.StartsOn, EndsOn: p.EndsOn, CurrencyID: p.Currency.ID,
			TagID: nullString(p.TagID), GoalID: nullString(p.GoalID), Plan: b,
		})
	}
	if err != nil {
		logger.FromCtx(ctx).Error("saving trip plan", zap.Error(err), zap.String("id", p.ID))
	}
	return err
}

// DeleteTripPlan deletes the plan (its tag and goal stay).
func (r *Repository) DeleteTripPlan(ctx context.Context, id string) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	return q.DeleteTripPlan(ctx, id)
}

// CreateTripTag creates the tag tracking the plan's trip and links it, at
// once (ErrTagTaken when its name is another tag's).
func (r *Repository) CreateTripTag(ctx context.Context, p *models.TripPlan, t *models.Tag) error {
	return r.transact(ctx, func(qtx *queries.Queries) error {
		if err := saveTagWithTxn(ctx, qtx, t); err != nil {
			return err
		}
		p.TagID = t.ID
		return saveTripPlanWithTxn(ctx, qtx, p)
	})
}

// CreateTripGoal creates the goal saving for the plan's trip, with its
// saving plan, and links it, at once.
func (r *Repository) CreateTripGoal(ctx context.Context, p *models.TripPlan, gl *models.Goal) error {
	return r.transact(ctx, func(qtx *queries.Queries) error {
		if err := createGoalWithTxn(ctx, qtx, gl); err != nil {
			return err
		}
		if gl.Plan != nil {
			if err := setGoalPlanWithTxn(ctx, qtx, gl.ID, gl.Plan); err != nil {
				return err
			}
		}
		p.GoalID = gl.ID
		return saveTripPlanWithTxn(ctx, qtx, p)
	})
}

// CategoryColGroups are every category's cost of living group: the one
// picked, else the one its name suggests.
func (r *Repository) CategoryColGroups(ctx context.Context) (map[string]models.ColGroup, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	picked, err := r.getCategoryColGroups(ctx, q)
	if err != nil {
		return nil, err
	}
	cats, err := r.GetCategories(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]models.ColGroup, len(cats))
	for _, c := range cats {
		if g, ok := picked[c.ID]; ok {
			out[c.ID] = g
		} else {
			out[c.ID] = models.GuessColGroup(c.Name)
		}
	}
	return out, nil
}

// GetTripEstimate is the AI estimate kept under key, nil when none.
func (r *Repository) GetTripEstimate(ctx context.Context, key string) (*models.TripEstimate, error) {
	row, err := r.shared.GetTripEstimate(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var e models.TripEstimate
	if err := json.Unmarshal([]byte(row.Estimate), &e); err != nil {
		return nil, nil
	}
	e.Model = row.Model
	return &e, nil
}

// SetTripEstimate keeps the AI estimate under key.
func (r *Repository) SetTripEstimate(ctx context.Context, key string, e *models.TripEstimate) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return r.shared.SetTripEstimate(ctx, sharedqueries.SetTripEstimateParams{
		Key: key, Estimate: string(b), Model: e.Model, CreatedAt: time.Now().UTC(),
	})
}
