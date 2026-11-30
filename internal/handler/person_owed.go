package handler

import (
	"net/http"

	"github.com/a-h/templ"
	"go.uber.org/zap"

	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
)

// SettlePersonOwed marks every payback the person still owes received
// today ("Mark all paid" in their details' "Owes you"), answering the
// section again.
func (h Handler) SettlePersonOwed(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}
	l := logger.FromCtx(r.Context())

	cp, err := h.repo.GetCounterparty(r.Context(), id)
	if err != nil {
		l.Error("fetching counterparty", zap.Error(err))
		return nil, err
	}
	if cp.IsMerchant {
		return nil, resperr.New(http.StatusNotFound, "Only people owe you paybacks.")
	}
	owed, err := h.repo.GetPersonOwed(r.Context(), cp, models.PersonSettledBills)
	if err != nil {
		return nil, err
	}
	n, err := h.repo.SettlePersonPaybacks(r.Context(), owed.PendingIDs())
	if err != nil {
		return nil, err
	}
	l.Info("settled a person's paybacks", zap.Int("count", n))

	if owed, err = h.repo.GetPersonOwed(r.Context(), cp, models.PersonSettledBills); err != nil {
		return nil, err
	}
	return views.PersonOwedSection(owed), nil
}
