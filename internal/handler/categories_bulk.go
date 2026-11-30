package handler

import (
	"context"
	"io"
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// DeleteCategories deletes the selected categories (bulkIDs) after the undo
// delay, their transactions left uncategorized.
func (h Handler) DeleteCategories(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return nil, err
	}
	l := logger.FromCtx(r.Context())
	for _, id := range ids {
		if err := h.repo.DeleteCategory(r.Context(), id); err != nil {
			l.Error("deleting category", zap.Error(err), zap.String("id", id))
			return nil, err
		}
	}
	l.Info("deleted categories", zap.Int("count", len(ids)))
	oob := templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		for _, id := range ids {
			if err := views.CategoryDeleteOOB(id).Render(ctx, w); err != nil {
				return err
			}
		}
		return nil
	})
	return bulkDeleted(w, hxEvents{views.BudgetChangedEvent: map[string]any{}}, nil, "", oob)
}
