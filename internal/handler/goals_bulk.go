package handler

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// DeleteGoals deletes the selected goals (bulkIDs) after the undo delay;
// the ones with money in them are kept, as deleting one asks where it goes.
func (h Handler) DeleteGoals(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	var kept, deleted []string
	for _, id := range ids {
		gl, err := h.repo.GetGoal(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			l.Error("fetching goal", zap.Error(err), zap.String("id", id))
			return nil, err
		}
		if len(gl.Funded()) > 0 {
			kept = append(kept, id)
			continue
		}
		if err := h.repo.DeleteGoal(ctx, gl, nil); err != nil {
			l.Error("deleting goal", zap.Error(err), zap.String("id", id))
			return nil, err
		}
		deleted = append(deleted, id)
	}
	l.Info("deleted goals", zap.Int("count", len(deleted)), zap.Int("kept", len(kept)))
	gls, err := h.repo.GetGoals(ctx)
	if err != nil {
		return nil, err
	}
	def := &getClaims(ctx).DefaultCurrency
	oob := templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		for _, id := range deleted {
			if err := views.GoalDeleteOOB(id).Render(ctx, w); err != nil {
				return err
			}
		}
		return views.GoalsSummaryOOB(gls, def).Render(ctx, w)
	})
	return bulkDeleted(w, hxEvents{}, kept, "they have money in them, delete each to say where it goes", oob)
}
