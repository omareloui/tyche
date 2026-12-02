package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/brandicons"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// counterpartyDetailsAnswer answers the counterparty's details again
// (patched in place, patch.js) with its card out of band: moved to the list
// it's in now when moved (archived, (un)marked as a merchant), else
// replaced. edit sets the details' errors, if any.
func (h Handler) counterpartyDetailsAnswer(r *http.Request, cp *models.Counterparty, moved bool, edit ...func(*views.CounterpartyDetailsData)) (templ.Component, error) {
	d, err := h.counterpartyDetailsData(r, cp)
	if err != nil {
		return nil, err
	}
	for _, f := range edit {
		f(d)
	}
	card := views.CounterpartyReplaceOOB(cp)
	if moved {
		card = joinComponents(views.CounterpartyDeleteOOB(cp.ID), views.CounterpartyOOB(cp))
	}
	return joinComponents(views.CounterpartyDetails(d), card), nil
}

// detailsMerchant is the merchant of the request's id: 422 for another
// counterparty.
func (h Handler) detailsMerchant(r *http.Request) (*models.Counterparty, error) {
	cp, err := h.detailsCounterparty(r)
	if err != nil {
		return nil, err
	}
	if !cp.IsMerchant {
		return nil, resperr.New(http.StatusUnprocessableEntity, "Only merchants have one.")
	}
	return cp, nil
}

// SetCounterpartyMerchant marks the counterparty as a merchant
// (is_merchant=1, detecting its logo when it has none) or not (0, dropping
// the merchant only fields: category, logo, rating, price, return window and
// locations), from its details.
func (h Handler) SetCounterpartyMerchant(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	cp, err := h.detailsCounterparty(r)
	if err != nil {
		return nil, err
	}
	merchant := r.FormValue("is_merchant") == "1"
	if cp.IsMerchant == merchant {
		return h.counterpartyDetailsAnswer(r, cp, false)
	}
	cp.IsMerchant = merchant
	clearNonMerchantFields(cp)
	if merchant && cp.Icon == "" {
		cp.Icon = brandicons.Default().Detect(cp.Name, cp.Aliases)
	}
	cp.Color = brandicons.Default().ColorFor(cp.Icon, cp.Color)

	l := logger.FromCtx(r.Context())
	if err := h.repo.UpdateCounterparty(r.Context(), cp); err != nil {
		l.Error("setting counterparty merchant", zap.Error(err), zap.String("id", cp.ID))
		return nil, err
	}
	l.Info("set counterparty merchant", zap.String("id", cp.ID), zap.Bool("is_merchant", merchant))
	addHXTrigger(w, views.CounterpartiesChangedEvent)
	return h.counterpartyDetailsAnswer(r, cp, true)
}

// SetCounterpartyReturnDays sets a merchant's return window from its
// details (return_days, blank or 0 clearing it).
func (h Handler) SetCounterpartyReturnDays(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	cp, err := h.detailsMerchant(r)
	if err != nil {
		return nil, err
	}
	days := 0
	if raw := strings.TrimSpace(r.FormValue("return_days")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > models.MaxReturnDays {
			return h.counterpartyDetailsAnswer(r, cp, false, func(d *views.CounterpartyDetailsData) {
				d.ReturnDaysError = "Type a number of days, up to " + strconv.Itoa(models.MaxReturnDays) + "."
			})
		}
		days = n
	}
	if days == cp.ReturnDays {
		return h.counterpartyDetailsAnswer(r, cp, false)
	}

	l := logger.FromCtx(r.Context())
	if err := h.repo.SetCounterpartyReturnDays(r.Context(), cp.ID, days); err != nil {
		l.Error("setting counterparty return days", zap.Error(err), zap.String("id", cp.ID))
		return nil, err
	}
	cp.ReturnDays = days
	l.Info("set counterparty return days", zap.String("id", cp.ID))
	return h.counterpartyDetailsAnswer(r, cp, false)
}

// SetCounterpartyIcon sets a merchant's logo from its details: icon, a
// brand icon's slug (simpleicons.org's or the app's own), blank for none,
// with its brand color.
func (h Handler) SetCounterpartyIcon(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	cp, err := h.detailsMerchant(r)
	if err != nil {
		return nil, err
	}
	icon := strings.ToLower(strings.TrimSpace(r.FormValue("icon")))
	if validateCounterpartyIcon(&models.Counterparty{Icon: icon}) != nil {
		return h.counterpartyDetailsAnswer(r, cp, false, func(d *views.CounterpartyDetailsData) {
			d.Icon = icon
			d.IconError = "No such logo: try its simpleicons.org slug."
		})
	}
	if icon == cp.Icon {
		return h.counterpartyDetailsAnswer(r, cp, false)
	}
	cp.Icon, cp.Color = icon, brandicons.Default().ColorFor(icon, cp.Color)

	l := logger.FromCtx(r.Context())
	if err := h.repo.SetCounterpartyAppearance(r.Context(), cp.ID, cp.Icon, cp.Color); err != nil {
		l.Error("setting counterparty icon", zap.Error(err), zap.String("id", cp.ID))
		return nil, err
	}
	l.Info("set counterparty icon", zap.String("id", cp.ID))
	return h.counterpartyDetailsAnswer(r, cp, false)
}
