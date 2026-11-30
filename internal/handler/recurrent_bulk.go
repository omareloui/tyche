package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// bulkRecurrentTxs are the selected recurring transactions (bulkIDs), the
// ones gone skipped.
func (h Handler) bulkRecurrentTxs(ctx context.Context, ids []string) ([]*models.RecurrentTx, error) {
	out := make([]*models.RecurrentTx, 0, len(ids))
	for _, id := range ids {
		rt, err := h.repo.GetRecurrentTx(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			logger.FromCtx(ctx).Error("fetching recurrent tx", zap.Error(err), zap.String("id", id))
			return nil, err
		}
		out = append(out, rt)
	}
	return out, nil
}

// rtxListOOB is the recurring page's list (and summary) swapped out of band.
func (h Handler) rtxListOOB(ctx context.Context) (templ.Component, error) {
	rts, err := h.repo.GetRecurrentTxs(ctx)
	if err != nil {
		logger.FromCtx(ctx).Error("fetching recurrent txs", zap.Error(err))
		return nil, err
	}
	return views.RecurrentTxsListOOB(rts, &getClaims(ctx).DefaultCurrency), nil
}

// DeleteRecurrentTxs deletes the selected recurring transactions (with
// their upcoming scheduled ones) after the undo delay; a gam'yaa's are kept.
func (h Handler) DeleteRecurrentTxs(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	rts, err := h.bulkRecurrentTxs(ctx, ids)
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, rt := range rts {
		if rt.IsGamyaa() {
			kept = append(kept, rt.ID)
			continue
		}
		if err := h.repo.DeleteRecurrentTx(ctx, rt.ID); err != nil {
			l.Error("deleting recurrent transaction", zap.Error(err), zap.String("id", rt.ID))
			return nil, err
		}
	}
	l.Info("deleted recurrent transactions", zap.Int("count", len(rts)-len(kept)), zap.Int("kept", len(kept)))
	oob, err := h.rtxListOOB(ctx)
	if err != nil {
		return nil, err
	}
	return bulkDeleted(w, hxEvents{views.RecurrentChangedEvent: map[string]any{}}, kept,
		"a gam'yaa's installments change through its transactions", oob)
}

// RecurrentTxsBulkPicker is the selection bar's picker of the selected
// recurring transactions' category or counterparty.
func (h Handler) RecurrentTxsBulkPicker(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	field := r.PathValue("field")
	if field != views.QuickPickCategory && field != views.QuickPickCounterparty {
		return nil, resperr.New(http.StatusNotFound, "Unknown field.")
	}
	if _, err := bulkIDs(r); err != nil {
		return bulkNotice(w, respMsg(err))
	}
	if field == views.QuickPickCategory {
		cats, err := h.repo.GetCategories(r.Context())
		if err != nil {
			return nil, err
		}
		return views.RecurrentTxsBulkPicker(field, cats, nil), nil
	}
	cps, err := h.repo.GetCounterparties(r.Context())
	if err != nil {
		return nil, err
	}
	return views.RecurrentTxsBulkPicker(field, nil, cps), nil
}

// BulkEditRecurrentTxs pauses (paused=1) or resumes (0) the selected
// recurring transactions, or sets their category (category_id) or
// counterparty (counterparty_id; none = remove it), as their own actions
// do; the ones it doesn't fit (a gam'yaa's, a category of another kind…)
// are skipped.
func (h Handler) BulkEditRecurrentTxs(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return bulkNotice(w, respMsg(err))
	}
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	f := r.PostForm
	if !f.Has("paused") && !f.Has("category_id") && !f.Has("counterparty_id") {
		return bulkNotice(w, errBulkNoChange.Message)
	}
	rts, err := h.bulkRecurrentTxs(ctx, ids)
	if err != nil {
		return nil, err
	}
	noneToEmpty := func(v string) string {
		if v == models.TxFilterNone {
			return ""
		}
		return v
	}
	var cp *models.Counterparty
	if f.Has("counterparty_id") {
		var ok bool
		if cp, ok, err = h.pickedCounterparty(ctx, noneToEmpty(f.Get("counterparty_id"))); err != nil {
			return nil, err
		} else if !ok {
			return bulkNotice(w, "Counterparty not found.")
		}
	}
	today := dateOnly(time.Now())
	updated, skipped := 0, 0
	for _, rt := range rts {
		if rt.IsGamyaa() {
			skipped++
			continue
		}
		switch {
		case f.Has("paused"):
			pause := f.Get("paused") == "1"
			if pause == rt.IsPaused() || (pause && (rt.HasEnded(today) || rt.FullyScheduled())) {
				skipped++
				continue
			}
			if pause {
				err = h.repo.PauseRecurrentTx(ctx, rt)
			} else {
				err = h.repo.ResumeRecurrentTx(ctx, rt)
			}
		default:
			if !views.RecurrentRefsEditable(rt) {
				skipped++
				continue
			}
			next := *rt
			// Its lines stay as they are.
			next.Items = nil
			if f.Has("category_id") {
				cat, ok, err := h.pickedCategory(ctx, noneToEmpty(f.Get("category_id")), rt.Kind)
				if err != nil {
					return nil, err
				}
				if !ok {
					skipped++
					continue
				}
				next.Category = cat
			} else {
				next.Counterparty = cp
				if cp != nil && (rt.Category == nil || rt.Category.ID == "") {
					next.Category = cp.DefaultCategoryFor(rt.Kind)
				}
			}
			err = h.repo.UpdateRecurrentTx(ctx, rt, &next)
		}
		if err != nil {
			l.Error("bulk editing recurrent tx", zap.Error(err), zap.String("id", rt.ID))
			return nil, err
		}
		updated++
	}
	l.Info("bulk edited recurrent txs", zap.Int("updated", updated), zap.Int("skipped", skipped))
	oob, err := h.rtxListOOB(ctx)
	if err != nil {
		return nil, err
	}
	return bulkAnswer(w, hxEvents{views.RecurrentChangedEvent: map[string]any{}}.done(updated, skipped), oob)
}
