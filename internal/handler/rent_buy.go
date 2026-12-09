package handler

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/formatters"
	"github.com/omareloui/tyche/internal/fxrate"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"github.com/omareloui/tyche/web/views/form"
	"go.uber.org/zap"
)

const (
	rentBuyYears = 10
	// rentBuyUpkeep and rentBuySell are a year's upkeep and the selling
	// costs (e.g. a broker's 2.5% and Egypt's 2.5% sale tax), % of the value.
	rentBuyUpkeep = 0.5
	rentBuySell   = 5
	// rentBuyGoldYears is how far back gold's growth is measured.
	rentBuyGoldYears = 10
	// rentBuyGoldTimeout bounds looking gold's old price up.
	rentBuyGoldTimeout = 5 * time.Second
)

// rentBuyExample fills a first visit, in the market's currency: an
// apartment bought off-plan from a developer, 10% down, eight years at 0%,
// handed over in three, with its maintenance deposit.
var rentBuyExample = map[string]url.Values{
	"EGP": {
		"amount": {"4,000,000"}, "mode": {views.PayInstallments}, "strategy": {models.StrategyKnownAmount.String()},
		"installments": {"96"}, "down_payment": {"10"}, "down_payment_unit": {views.UnitPct},
		"delivery": {"36"}, "deposit": {"8"},
	},
}

// RentBuyTool is the rent vs buy calculator, its form filled from the query
// string, else an off-plan apartment on a developer's plan.
func (h Handler) RentBuyTool(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	b, err := h.repo.GetBalances(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.rentBuyData(ctx, r.URL.Query(), true)
	if err != nil {
		return nil, err
	}
	return views.RentBuyTool(getClaims(ctx), b, d), nil
}

// RentBuyResult is the calculator's result, worked out on every change of
// the form, keeping the form in the page's url.
func (h Handler) RentBuyResult(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	v := r.URL.Query()
	d, err := h.rentBuyData(r.Context(), v, false)
	if err != nil {
		return nil, err
	}
	w.Header().Set("HX-Replace-Url", views.RentBuyURL(v))
	return views.RentBuyResult(d), nil
}

// RentBuyHow is how the result is worked out, in a drawer, with the form's
// numbers.
func (h Handler) RentBuyHow(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	d, err := h.rentBuyData(r.Context(), r.URL.Query(), false)
	if err != nil {
		return nil, err
	}
	return views.RentBuyHow(d), nil
}

// goldGrowth is how much gold's price in cur rose a year over the last
// years, false when its old price can't be had.
func (h Handler) goldGrowth(ctx context.Context, cur string, today time.Time) (float64, bool) {
	if h.fxJob == nil {
		return 0, false
	}
	ctx, cancel := context.WithTimeout(ctx, rentBuyGoldTimeout)
	defer cancel()
	then, dated, err := h.fxJob.RateOn(ctx, today.AddDate(-rentBuyGoldYears, 0, 0), "xau", cur)
	if err != nil || !dated || then <= 0 {
		if err != nil {
			logger.FromCtx(ctx).Warn("gold's old price for rent vs buy", zap.Error(err))
		}
		return 0, false
	}
	now, err := fxrate.GetFxRate("xau", cur)
	if err != nil || now <= 0 {
		return 0, false
	}
	return (math.Pow(now/then, 1.0/rentBuyGoldYears) - 1) * 100, true
}

// rentBuyData works the calculator out of the query, empty fields at their
// defaults. page (the full page) fills a first visit with an example and
// offers the rate chips.
func (h Handler) rentBuyData(ctx context.Context, v url.Values, page bool) (*views.RentBuyData, error) {
	today := h.userToday(ctx)
	market, err := h.marketInfo(ctx, today)
	if err != nil {
		return nil, err
	}
	d := &views.RentBuyData{Market: market}
	if claims := getClaims(ctx); claims != nil {
		d.Cur = claims.DefaultCurrency
	}
	local := market.M != nil && strings.EqualFold(market.M.Currency, d.Cur.String)
	if page && len(v) == 0 && local {
		if ex, ok := rentBuyExample[strings.ToUpper(d.Cur.String)]; ok {
			v = url.Values{}
			for k, vs := range ex {
				v[k] = append([]string{}, vs...)
			}
		}
	}
	d.Values = v
	d.Plan = loanPlanFD(v)
	d.Real = parseBoolean(v.Get("real"))

	infl := 0.0
	if market.HasInflation {
		infl = math.Round(market.Inflation*10) / 10
	}
	cd, _ := market.CD1y()
	pct := func(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }
	d.Defaults = map[string]string{
		"delivery": "0", "deposit": "0", "upkeep": pct(rentBuyUpkeep), "growth": pct(infl), "sell": pct(rentBuySell),
		"rent_growth": pct(infl), "ret": pct(cd), "years": strconv.Itoa(rentBuyYears), "infl": pct(infl),
	}
	if page {
		if market.HasInflation {
			d.GrowthChips = append(d.GrowthChips, views.RentBuyChip{Label: "Inflation", Value: infl})
			d.ReturnChips = append(d.ReturnChips, views.RentBuyChip{Label: "Inflation", Value: infl})
		}
		if market.M != nil && market.M.PropertyGrowth > 0 {
			d.GrowthChips = append(d.GrowthChips, views.RentBuyChip{Label: "Last year", Value: market.M.PropertyGrowth})
		}
		if cd > 0 {
			d.ReturnChips = append(d.ReturnChips, views.RentBuyChip{Label: "Deposit", Value: cd})
		}
		if g, ok := h.goldGrowth(ctx, d.Cur.String, today); ok {
			d.ReturnChips = append(d.ReturnChips, views.RentBuyChip{Label: "Gold, last 10 years", Value: math.Round(g*10) / 10})
		}
	}

	bad := false
	num := func(k string, def float64) float64 {
		s := strings.TrimSpace(v.Get(k))
		if s == "" {
			return def
		}
		x, err := parseSignedFloatIfExists(s)
		if err != nil {
			bad = true
		}
		return x
	}
	in := models.RentBuyIn{
		Price:          num("amount", 0),
		DeliveryMonths: int(num("delivery", 0)),
		DepositPct:     num("deposit", 0),
		UpkeepPct:      num("upkeep", rentBuyUpkeep),
		GrowthPct:      num("growth", infl),
		SellPct:        num("sell", rentBuySell),
		RentGrowthPct:  num("rent_growth", infl),
		ReturnPct:      num("ret", cd),
		Years:          int(num("years", rentBuyYears)),
		Inflation:      num("infl", infl),
	}
	// The rent defaults to the market's yield on the price.
	if market.M != nil && market.M.RentYield > 0 && in.Price > 0 && local {
		def := math.Round(in.Price*market.M.RentYield/100/12/100) * 100
		d.Defaults["rent"] = formatters.FormatNum(def)
		in.Rent = num("rent", def)
	} else {
		in.Rent = num("rent", 0)
	}
	if v.Get("mode") == views.PayInstallments {
		plan, err := mapFDToInstallmentPlan(&http.Request{Form: v})
		if err != nil {
			bad = true
		} else {
			in.Plan = plan
		}
	}

	switch {
	case bad:
		d.Error = "Check the numbers, some aren't valid."
		return d, nil
	case in.Years <= 0 || in.Years > 40:
		d.Error = "Pick 1 to 40 years."
		return d, nil
	case in.DeliveryMonths < 0 || in.DeliveryMonths > 120:
		d.Error = "The handover can be up to 120 months away."
		return d, nil
	case in.DepositPct < 0 || in.DepositPct > 100 || in.SellPct < 0 || in.SellPct > 100 || in.UpkeepPct < 0 || in.UpkeepPct > 100:
		d.Error = "The deposit, upkeep and selling costs go from 0% to 100%."
		return d, nil
	case in.GrowthPct <= -100 || in.ReturnPct <= -100 || in.Inflation <= -100 || in.RentGrowthPct <= -100:
		d.Error = "A rate can't be −100% or lower."
		return d, nil
	case in.Price <= 0:
		d.Hint = "Fill in the home's price."
		return d, nil
	case in.Rent <= 0:
		d.Hint = "Fill in the rent of a home like it."
		return d, nil
	}
	if in.Plan != nil {
		if ve := in.Plan.Validate(in.Price); len(ve) > 0 {
			if msg := planProblem(ve); msg != "" {
				d.Error = msg
			} else {
				d.Hint = "Fill in how the home is paid off."
			}
			return d, nil
		}
	}
	if d.R, err = in.Compute(); err != nil {
		d.Error = err.Error()
		d.R = nil
		return d, nil
	}
	d.BreakEven, d.HasBreakEven = in.BreakEvenGrowth()
	return d, nil
}

const (
	rentBuyGoalName   = "Home"
	rentBuyGoalMonths = 24
)

// rentBuyGoal is what a goal for the home saves, worked out of the tool's
// query (no result when the tool can't be worked out).
func (h Handler) rentBuyGoal(ctx context.Context, q url.Values) (*views.RentBuyGoalData, error) {
	d, err := h.rentBuyData(ctx, q, false)
	if err != nil {
		return nil, err
	}
	g := &views.RentBuyGoalData{D: d, Query: q.Encode()}
	if d.R == nil {
		return g, nil
	}
	g.Target = d.R.In.Price
	if p := d.R.In.Plan; p != nil {
		s, err := p.Schedule(d.R.In.Price)
		if err != nil {
			return nil, err
		}
		g.Target = s.PaidOnDay()
	}
	return g, nil
}

// GetRentBuyGoal is the form making a goal saving for the home, in a
// drawer, with the tool's numbers.
func (h Handler) GetRentBuyGoal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	g, err := h.rentBuyGoal(r.Context(), r.URL.Query())
	if err != nil {
		return nil, err
	}
	if g.D.R == nil {
		return nil, resperr.New(http.StatusUnprocessableEntity, "Fill in the home and the rent first")
	}
	g.FD = views.RentBuyGoalFD{
		Name:   form.FDInput{Value: rentBuyGoalName},
		Months: form.FDInput{Value: strconv.Itoa(rentBuyGoalMonths)},
	}
	return views.RentBuyGoalDrawer(g), nil
}

// CreateRentBuyGoal makes the goal saving for the home: its price, saved
// down payment first then the plan's installments (the price when cash),
// over the months asked; the tool then tells it's made.
func (h Handler) CreateRentBuyGoal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	q, err := url.ParseQuery(r.FormValue("q"))
	if err != nil {
		return nil, resperr.New(http.StatusBadRequest, "The tool's numbers are missing")
	}
	g, err := h.rentBuyGoal(ctx, q)
	if err != nil {
		return nil, err
	}
	if g.D.R == nil {
		return nil, resperr.New(http.StatusUnprocessableEntity, "Fill in the home and the rent first")
	}
	g.FD = views.RentBuyGoalFD{
		Name:   form.FDInput{Value: strings.TrimSpace(r.FormValue("name"))},
		Months: form.FDInput{Value: strings.TrimSpace(r.FormValue("months"))},
	}
	months, mErr := strconv.Atoi(g.FD.Months.Value)
	if mErr != nil || months < 1 || months > 240 {
		g.FD.Months.Error = "From 1 to 240 months"
	}
	if g.FD.Name.Value == "" {
		g.FD.Name.Error = "Give it a name"
	}
	if g.FD.Name.Error != "" || g.FD.Months.Error != "" {
		return views.RentBuyGoalForm(g), nil
	}

	in := g.D.R.In
	gl := &models.Goal{ID: idgen.New(), Name: g.FD.Name.Value, Price: in.Price, Currency: g.D.Cur}
	if err := gl.SanitizeAndValidate(h.sani, h.valid); err != nil {
		g.Error = "Couldn't make the goal: " + respMsg(err)
		return views.RentBuyGoalForm(g), nil
	}
	plan := &models.GoalPlan{Mode: models.GoalPlanSave, StartsOn: time.Now(), Months: months}
	if in.Plan != nil {
		loan := *in.Plan
		plan.Mode, plan.Loan = models.GoalPlanInstallments, &loan
	}
	plan.Monthly = plan.Sized(in.Price).Monthly
	gl.Plan = plan
	if err := h.repo.CreateGoalWithPlan(ctx, gl); err != nil {
		return nil, err
	}
	logger.FromCtx(ctx).Info("created rent vs buy goal", zap.String("goal_id", gl.ID), zap.Int("months", months), zap.String("mode", plan.Mode.String()))
	drawerSaved(w, "#"+views.RentBuyGoalSlot, "innerHTML")
	return views.RentBuyGoalSaved(gl, plan.Monthly, months), nil
}
