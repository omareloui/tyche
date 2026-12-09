package handler

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/web/views"
	"github.com/omareloui/tyche/web/views/form"
)

const (
	// loanExamplePrice, loanExampleMonths and loanExampleFlat fill a first
	// visit: a car loan quoted flat, the market's rate when known.
	loanExamplePrice  = "1,000,000"
	loanExampleMonths = "60"
	loanExampleFlat   = 12.0
)

// LoanTool is the loan calculator, its form filled from the query string,
// else an example car loan quoted flat.
func (h Handler) LoanTool(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	b, err := h.repo.GetBalances(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.loanData(ctx, r.URL.Query(), true)
	if err != nil {
		return nil, err
	}
	return views.LoanTool(getClaims(ctx), b, d), nil
}

// LoanToolResult is the calculator's result, worked out on every change of
// the form, keeping the form in the page's url.
func (h Handler) LoanToolResult(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	v := r.URL.Query()
	d, err := h.loanData(r.Context(), v, false)
	if err != nil {
		return nil, err
	}
	w.Header().Set("HX-Replace-Url", views.LoanURL(v))
	return views.LoanResult(d), nil
}

// loanPlanFD echoes the plan's fields as typed.
func loanPlanFD(v url.Values) views.InstallmentPlanFD {
	in := func(k string) form.FDInput { return form.FDInput{Value: strings.TrimSpace(v.Get(k))} }
	return views.InstallmentPlanFD{
		Strategy: in("strategy"), Installments: in("installments"), InstallmentAmount: in("installment_amount"),
		TermBy: in("term_by"), Total: in("installments_total"), Rate: in("rate"), RatePeriod: in("rate_period"),
		DownPayment: in("down_payment"), DownPaymentUnit: in("down_payment_unit"),
		AdminFee: in("admin_fee"), AdminFeeUnit: in("admin_fee_unit"), AdminFeeFinanced: in("admin_fee_financed"),
		MonthlyFee: in("monthly_fee"), InsuranceRate: in("insurance_rate"), BalloonPct: in("balloon_pct"),
		GraceMonths: in("grace_months"),
	}
}

// loanRate is a typed rate (%), else the default when there's one.
func loanRate(s string, def float64, hasDef bool) (float64, bool, error) {
	if strings.TrimSpace(s) == "" {
		return def, hasDef, nil
	}
	v, err := parseFloatIfExists(s)
	return v, err == nil, err
}

// loanData works the calculator out of the query. defaults fills a first
// visit (no query) with an example.
func (h Handler) loanData(ctx context.Context, v url.Values, defaults bool) (*views.LoanData, error) {
	today := h.userToday(ctx)
	market, err := h.marketInfo(ctx, today)
	if err != nil {
		return nil, err
	}
	d := &views.LoanData{Market: market, Today: today}
	if claims := getClaims(ctx); claims != nil {
		d.Cur = claims.DefaultCurrency
	}

	if defaults && len(v) == 0 {
		rate := loanExampleFlat
		if market.M != nil && market.M.CarLoanFlat > 0 {
			rate = market.M.CarLoanFlat
		}
		v = url.Values{
			"amount": {loanExamplePrice}, "strategy": {models.StrategyFlat.String()},
			"installments": {loanExampleMonths}, "rate": {strconv.FormatFloat(rate, 'f', -1, 64)},
		}
	}
	d.Plan = loanPlanFD(v)
	get := func(k string) string { return strings.TrimSpace(v.Get(k)) }
	d.Form = views.LoanForm{
		Price: get("amount"), Extra: get("extra"), Lump: get("lump"), LumpMonth: get("lump_month"),
		Penalty: get("penalty"), Opp: get("opp"), Infl: get("infl"),
	}

	bad := "Check the numbers, some aren't valid."
	cd, hasCD := market.CD1y()
	if d.Opp, d.HasOpp, err = loanRate(d.Form.Opp, cd, hasCD); err != nil {
		d.Error = bad
		return d, nil
	}
	if d.Infl, d.HasInfl, err = loanRate(d.Form.Infl, market.Inflation, market.HasInflation); err != nil {
		d.Error = bad
		return d, nil
	}

	price, err := parseFloatIfExists(d.Form.Price)
	if err != nil {
		d.Error = bad
		return d, nil
	}
	// The plan's fields read through the form, like the other plan forms.
	r := &http.Request{Form: v}
	plan, err := mapFDToInstallmentPlan(r)
	if err != nil {
		d.Error = bad
		return d, nil
	}
	if price <= 0 {
		d.Hint = "Fill in the price and how the loan is quoted."
		return d, nil
	}
	if ve := plan.Validate(price); len(ve) > 0 {
		if msg := planProblem(ve); msg != "" {
			d.Error = msg
		} else {
			d.Hint = "Fill in how the loan is quoted."
		}
		return d, nil
	}
	s, err := plan.Schedule(price)
	if err != nil {
		d.Error = err.Error()
		return d, nil
	}
	d.S, d.Years = s, s.ByYear()
	d.Base = s.WithPrepay(models.Prepay{})

	var pp models.Prepay
	var e1, e2, e3, e4 error
	pp.ExtraMonthly, e1 = parseFloatIfExists(d.Form.Extra)
	pp.LumpSum, e2 = parseFloatIfExists(d.Form.Lump)
	pp.LumpMonth, e3 = parseIntIfExists(d.Form.LumpMonth)
	pp.PenaltyPct, e4 = parseFloatIfExists(d.Form.Penalty)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || pp.PenaltyPct > 100 {
		d.Error = bad
		return d, nil
	}
	if pp.LumpSum > 0 && pp.LumpMonth == 0 {
		pp.LumpMonth = 1
	}
	if pp.Any() {
		d.Prepaid = s.WithPrepay(pp)
	}
	return d, nil
}
