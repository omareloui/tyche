package handler

import (
	"errors"
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

var linkReimbursementErrs = []error{
	models.ErrReimbursementKinds,
	models.ErrReimbursementGoal,
	models.ErrReimbursementCurrency,
	models.ErrReimbursementExceeds,
	models.ErrReimbursementTransferPair,
}

func (h Handler) GetReimbursePicker(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	return h.renderReimbursePicker(r, "")
}

func (h Handler) LinkReimbursement(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	expenseID := r.FormValue("expense_id")
	if id == "" || expenseID == "" {
		return nil, errs.ErrInvalidID
	}

	l := logger.FromCtx(r.Context())

	// The income, the expense it now pays back and the one it did before.
	before, err := h.txSnapshots(r, id, expenseID)
	if err != nil {
		return nil, err
	}
	settle := r.FormValue("settle") == "1"
	if err := h.repo.LinkReimbursement(r.Context(), id, expenseID, settle); err != nil {
		for _, e := range linkReimbursementErrs {
			if errors.Is(err, e) {
				return h.renderReimbursePicker(r, e.Error())
			}
		}
		l.Error("linking reimbursement", zap.Error(err))
		return nil, err
	}
	// The income moves under its expense, the paybacks it takes go.
	if err := h.txListChangedOOB(w, r, before, id, expenseID); err != nil {
		return nil, err
	}
	return nil, nil
}

func (h Handler) UnlinkReimbursement(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}

	l := logger.FromCtx(r.Context())

	// The income and its expense: the paybacks it took come back under it.
	before, err := h.txSnapshots(r, id)
	if err != nil {
		return nil, err
	}
	if err := h.repo.UnlinkReimbursement(r.Context(), id); err != nil {
		return nil, err
	}
	l.Info("unlinked reimbursement")

	// The income goes back to its own day, the paybacks it took pending.
	return h.answerBoughtForLink(w, r, before, id)
}

func (h Handler) renderReimbursePicker(r *http.Request, errMsg string) (templ.Component, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}

	l := logger.FromCtx(r.Context())

	tx, err := h.repo.GetTransaction(r.Context(), id)
	if err != nil {
		l.Error("fetching transaction", zap.Error(err))
		return nil, err
	}

	exps, err := h.repo.GetReimbursableExpenses(r.Context(), tx)
	if err != nil {
		return nil, err
	}
	return views.ReimbursePicker(tx, exps, errMsg), nil
}

// GetPaybackMatchPicker lists the incomes received that may be the payment of
// the payback pending id, to take its place.
func (h Handler) GetPaybackMatchPicker(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	return h.renderPaybackMatchPicker(r, "")
}

// MatchPayment makes the income income_id the payment of the payback pending
// id: it reimburses the expense in its place (settle=1 drops the rest when
// it pays less).
func (h Handler) MatchPayment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	tx, p, expense, err := h.pendingPayback(r)
	if err != nil {
		return nil, err
	}
	incomeID := r.FormValue("income_id")
	if incomeID == "" {
		return nil, errs.ErrInvalidID
	}
	l := logger.FromCtx(r.Context())
	// The payback (dropped or lowered) and its expense loaded, the income
	// moving under it.
	before, err := h.txSnapshots(r, incomeID)
	if err != nil {
		return nil, err
	}
	if onTxPage(r) {
		before = append(before, tx, expense)
	}
	if err := h.repo.MatchPayment(r.Context(), tx.ID, p.ExpenseID, incomeID, r.FormValue("settle") == "1"); err != nil {
		for _, e := range linkReimbursementErrs {
			if errors.Is(err, e) {
				return h.renderPaybackMatchPicker(r, e.Error())
			}
		}
		l.Error("matching a payment", zap.Error(err))
		return nil, err
	}
	if err := h.txListChangedOOB(w, r, before, tx.ID, expense.ID, incomeID); err != nil {
		return nil, err
	}
	return nil, nil
}

func (h Handler) renderPaybackMatchPicker(r *http.Request, errMsg string) (templ.Component, error) {
	tx, p, expense, err := h.pendingPayback(r)
	if err != nil {
		return nil, err
	}
	cands, err := h.repo.GetPaybackCandidates(r.Context(), expense, p)
	if err != nil {
		return nil, err
	}
	return views.PaybackMatchPicker(tx, expense, cands, errMsg), nil
}

// pendingPayback is the path's transaction, a payback still pending, with
// its expense.
func (h Handler) pendingPayback(r *http.Request) (*models.Transaction, *models.PendingPayback, *models.Transaction, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, nil, nil, errs.ErrInvalidID
	}
	tx, err := h.repo.GetTransaction(r.Context(), id)
	if err != nil {
		logger.FromCtx(r.Context()).Error("fetching transaction", zap.Error(err))
		return nil, nil, nil, err
	}
	p, expense, err := h.repo.GetPendingPayback(r.Context(), tx)
	if err != nil {
		return nil, nil, nil, err
	}
	if p == nil {
		return nil, nil, nil, resperr.New(http.StatusUnprocessableEntity, "Only a payback still pending can be matched to a payment.")
	}
	return tx, p, expense, nil
}
