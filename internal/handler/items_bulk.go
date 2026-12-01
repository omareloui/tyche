package handler

import (
	"database/sql"
	"errors"
	"net/http"
	"slices"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// DeleteItems deletes the selected items (bulkIDs) after the undo delay;
// the ones on transactions are kept (merged rather than deleted).
func (h Handler) DeleteItems(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return nil, err
	}
	l := logger.FromCtx(r.Context())
	var kept []string
	for _, id := range ids {
		err := h.repo.DeleteItem(r.Context(), id)
		if errors.Is(err, repository.ErrItemInUse) {
			kept = append(kept, id)
			continue
		}
		if err != nil {
			l.Error("deleting item", zap.Error(err), zap.String("id", id))
			return nil, err
		}
	}
	l.Info("deleted items", zap.Int("count", len(ids)-len(kept)), zap.Int("kept", len(kept)))
	return bulkDeleted(w, hxEvents{views.ItemsChangedEvent: map[string]any{}}, kept, "on transactions, merge them instead", nil)
}

// ItemsBulkPicker is the selection bar's picker of the selected items'
// category or the item to merge them into (views.ItemsBulkPicker).
func (h Handler) ItemsBulkPicker(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	field := r.PathValue("field")
	if field != views.ItemsPickCategory && field != views.ItemsPickMerge {
		return nil, resperr.New(http.StatusNotFound, "Unknown field.")
	}
	ids, err := bulkIDs(r)
	if err != nil {
		return bulkNotice(w, respMsg(err))
	}
	if field == views.ItemsPickCategory {
		cats, err := h.itemCategories(r)
		if err != nil {
			return nil, err
		}
		return views.ItemsBulkPicker(field, cats, nil), nil
	}
	all, err := h.repo.GetItems(r.Context(), getClaims(r.Context()).DefaultCurrency, models.ItemsRange{})
	if err != nil {
		return nil, err
	}
	targets := make([]models.Item, 0, len(all))
	for _, s := range all {
		if !slices.Contains(ids, s.Item.ID) {
			targets = append(targets, s.Item)
		}
	}
	return views.ItemsBulkPicker(field, nil, targets), nil
}

// BulkEditItems sets the selected items' category (category_id, none =
// remove it), their rows re-rendered out of band, or merges them into one
// (into_id), the list re-rendered.
func (h Handler) BulkEditItems(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return bulkNotice(w, respMsg(err))
	}
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	updated, skipped := 0, 0
	switch {
	case r.PostForm.Has("into_id"):
		into := r.PostForm.Get("into_id")
		if _, err := h.repo.GetItem(ctx, into); err != nil {
			return bulkNotice(w, "Item not found.")
		}
		for _, id := range ids {
			if id == into {
				continue
			}
			_, err := h.repo.MergeItems(ctx, id, into)
			if errors.Is(err, repository.ErrItemTaken) || errors.Is(err, sql.ErrNoRows) {
				skipped++
				continue
			}
			if err != nil {
				l.Error("merging items", zap.Error(err), zap.String("from", id))
				return nil, err
			}
			updated++
		}
		l.Info("merged items", zap.Int("count", updated), zap.String("into", into))
	case r.PostForm.Has("category_id"):
		catID := r.PostForm.Get("category_id")
		if catID == models.TxFilterNone {
			catID = ""
		}
		if catID != "" {
			cats, err := h.itemCategories(r)
			if err != nil {
				return nil, err
			}
			if !slices.ContainsFunc(cats, func(c models.ItemCategory) bool { return c.ID == catID }) {
				return bulkNotice(w, "Category not found.")
			}
		}
		for _, id := range ids {
			if err := h.repo.SetItemCategory(ctx, id, catID); err != nil {
				l.Error("setting item category", zap.Error(err), zap.String("id", id))
				return nil, err
			}
			updated++
		}
		l.Info("set items category", zap.Int("count", updated))
		oob, err := h.itemsChangedOOB(r, ids...)
		if err != nil {
			return nil, err
		}
		return bulkAnswer(w, hxEvents{}.done(updated, skipped), oob)
	default:
		return bulkNotice(w, errBulkNoChange.Message)
	}
	return bulkAnswer(w, hxEvents{views.ItemsChangedEvent: map[string]any{}}.done(updated, skipped), nil)
}
