package handler

import (
	"errors"
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

var errTxNotHistorical = resperr.New(http.StatusUnprocessableEntity,
	"Only a fulfilled transaction of yours, not a recurring one's or a balance correction, can be past data.")

// SetTransactionHistorical marks a transaction past data (on=1: its balance
// effect undone, the account already holding it) or counts it in the
// balance again (on=0); answers its details, the list and the balances out
// of band.
func (h Handler) SetTransactionHistorical(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	id := r.PathValue("id")
	tx, err := h.repo.GetTransaction(ctx, id)
	if err != nil {
		return nil, err
	}
	on := r.FormValue("on") == "1"
	if on != tx.Historical && !tx.CanBeHistorical() {
		return nil, errTxNotHistorical
	}
	if err := h.repo.SetTransactionHistorical(ctx, tx.ID, on); err != nil {
		if errors.Is(err, repository.ErrTxNotHistorical) {
			return nil, errTxNotHistorical
		}
		l.Error("setting transaction historical", zap.Error(err), zap.String("id", tx.ID))
		return nil, err
	}
	l.Info("set transaction historical", zap.String("id", tx.ID), zap.Bool("on", on))

	if err := h.txListChangedOOB(w, r, []*models.Transaction{tx}, tx.ID); err != nil {
		return nil, err
	}
	if err := h.getAndRenderBalancesOOB(w, r); err != nil {
		return nil, err
	}
	d, err := h.txDetails(ctx, tx.ID)
	if err != nil {
		return nil, err
	}
	return views.TxDetailsPanel(d, &getClaims(ctx).DefaultCurrency), nil
}
