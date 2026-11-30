package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// bulkAccounts are the selected live accounts (bulkIDs): goals' and
// deleted ones are only touched by their own actions, so skipped.
func (h *Handler) bulkAccounts(ctx context.Context, ids []string) ([]*models.Account, error) {
	out := make([]*models.Account, 0, len(ids))
	for _, id := range ids {
		a, err := h.repo.GetAccount(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			logger.FromCtx(ctx).Error("fetching account", zap.Error(err), zap.String("id", id))
			return nil, err
		}
		if a.IsGoal() || a.IsDeleted() {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

// accountsOOB moves the accounts' cards to their sections out of band
// (removed, then added on top of the one they're in now), removes the
// cards of gone, and the balances.
func (h *Handler) accountsOOB(ctx context.Context, changed, gone []string) (templ.Component, error) {
	def := &getClaims(ctx).DefaultCurrency
	var comps []templ.Component
	for _, id := range gone {
		comps = append(comps, views.AccountDeleteOOB(id))
	}
	for _, id := range changed {
		a, err := h.repo.GetAccount(ctx, id)
		if err != nil {
			return nil, err
		}
		comps = append(comps, views.AccountDeleteOOB(id), views.AccountOOB(a, def))
	}
	balances, err := h.repo.GetBalances(ctx)
	if err != nil {
		return nil, err
	}
	return joinComponents(append(comps, views.BalanceOOB(balances, def))...), nil
}

// DeleteAccounts soft deletes the selected accounts (bulkIDs) after the
// undo delay; the ones with money in them are kept, as deleting one asks
// where it goes.
func (h *Handler) DeleteAccounts(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	accs, err := h.bulkAccounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	var kept, gone []string
	for _, a := range accs {
		if a.Amount > 0 {
			kept = append(kept, a.ID)
			continue
		}
		if err := h.repo.DeleteAccount(ctx, a.ID, nil); err != nil {
			l.Error("deleting account", zap.Error(err), zap.String("id", a.ID))
			return nil, err
		}
		gone = append(gone, a.ID)
	}
	l.Info("deleted accounts", zap.Int("count", len(gone)), zap.Int("kept", len(kept)))
	oob, err := h.accountsOOB(ctx, nil, gone)
	if err != nil {
		return nil, err
	}
	return bulkDeleted(w, hxEvents{views.AccountsChangedEvent: map[string]any{}}, kept,
		"they have money in them, delete each to say where it goes", oob)
}

// BulkEditAccounts archives (archived=1) or unarchives (0) the selected
// accounts; the default one isn't archived.
func (h *Handler) BulkEditAccounts(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return bulkNotice(w, respMsg(err))
	}
	if !r.PostForm.Has("archived") {
		return bulkNotice(w, errBulkNoChange.Message)
	}
	archived := r.PostForm.Get("archived") == "1"
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	accs, err := h.bulkAccounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	var changed []string
	skipped := 0
	for _, a := range accs {
		if a.IsArchive == archived || (archived && a.IsDefault) {
			skipped++
			continue
		}
		a.IsArchive = archived
		if err := h.repo.UpdateAccount(ctx, a); err != nil {
			l.Error("archiving account", zap.Error(err), zap.String("id", a.ID))
			return nil, err
		}
		changed = append(changed, a.ID)
	}
	l.Info("archived accounts", zap.Int("count", len(changed)), zap.Bool("archived", archived))
	oob, err := h.accountsOOB(ctx, changed, nil)
	if err != nil {
		return nil, err
	}
	ev := hxEvents{views.AccountsChangedEvent: map[string]any{}}
	if skipped > 0 {
		ev.done(len(changed), skipped)
	} else {
		ev.doneMsg(bulkArchivedMsg(len(changed), archived, "account", "accounts"))
	}
	return bulkAnswer(w, ev, oob)
}
