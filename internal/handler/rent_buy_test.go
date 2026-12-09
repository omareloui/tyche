package handler

import (
	"math"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/web/views"
)


func TestRentBuyTool(t *testing.T) {
	e := carEnv(t)

	// A first visit: an off-plan apartment on a developer's plan.
	d, err := e.h.rentBuyData(e.ctx, url.Values{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if d.R == nil {
		t.Fatalf("no result: %q %q", d.Error, d.Hint)
	}
	in := d.R.In
	if in.Price != 4000000 || in.Plan == nil || in.Plan.Months != 96 || in.DeliveryMonths != 36 || in.DepositPct != 8 {
		t.Errorf("in = %+v, plan %+v", in, in.Plan)
	}
	// Rent at the market's 5% yield, growth and rent rises at inflation
	// ahead (12%), the money at a deposit's 18%.
	if in.Rent != 16700 || in.GrowthPct != 12 || in.RentGrowthPct != 12 || in.ReturnPct != 18 || in.Years != 10 {
		t.Errorf("rent %v, growth %v, rent growth %v, return %v, years %d", in.Rent, in.GrowthPct, in.RentGrowthPct, in.ReturnPct, in.Years)
	}
	if !d.HasBreakEven || len(d.GrowthChips) != 2 || len(d.ReturnChips) < 2 {
		t.Errorf("break even %v, chips %v / %v", d.HasBreakEven, d.GrowthChips, d.ReturnChips)
	}
	var page strings.Builder
	if err := views.RentBuyTool(getClaims(e.ctx), nil, d).Render(e.ctx, &page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Buying wins if the home", "What each pays and ends with", "Last year · 25%", "Market numbers"} {
		if !strings.Contains(page.String(), want) {
			t.Errorf("page lacks %q", want)
		}
	}
	var how strings.Builder
	if err := views.RentBuyHow(d).Render(e.ctx, &how); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The idea", "Handed over after 36 months", "maintenance deposit of 8%", "Year by year", "Year 10", "free loan", "below the 12%"} {
		if !strings.Contains(how.String(), want) {
			t.Errorf("how lacks %q", want)
		}
	}

	// Typed: cash, in today's buying power.
	v := url.Values{"amount": {"E£ 2,000,000"}, "rent": {"10,000"}, "growth": {"20"}, "years": {"5"}, "real": {"on"}}
	d, err = e.h.rentBuyData(e.ctx, v, false)
	if err != nil || d.R == nil {
		t.Fatalf("err %v, %q %q", err, d.Error, d.Hint)
	}
	if d.R.In.Plan != nil || d.R.In.Rent != 10000 || !d.Real || d.GrowthChips != nil || len(d.R.Years) != 6 {
		t.Errorf("in %+v, real %v", d.R.In, d.Real)
	}
	var res strings.Builder
	if err := views.RentBuyResult(d).Render(e.ctx, &res); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.String(), "in today") {
		t.Error("real terms not told")
	}
	if u := views.RentBuyURL(v); !strings.Contains(u, "real=on") || strings.Contains(u, "ret=") {
		t.Errorf("url = %s", u)
	}

	// Problems.
	if d, _ := e.h.rentBuyData(e.ctx, url.Values{"amount": {"100"}, "years": {"50"}}, false); d.Error == "" {
		t.Error("50 years accepted")
	}
	if d, _ := e.h.rentBuyData(e.ctx, url.Values{"rent": {"100"}}, false); d.R != nil || !strings.Contains(d.Hint, "price") {
		t.Errorf("no price: %q", d.Hint)
	}
	if d, _ := e.h.rentBuyData(e.ctx, url.Values{"amount": {"100"}, "rent": {"1"}, "mode": {"installments"}, "strategy": {"flat"}, "installments": {"12"}, "rate": {"150"}}, false); !strings.Contains(d.Error, "Interest") {
		t.Errorf("bad plan: %q", d.Error)
	}
}

func TestRentBuyGoal(t *testing.T) {
	e := carEnv(t)
	example := url.Values{
		"amount": {"4,000,000"}, "mode": {views.PayInstallments}, "strategy": {models.StrategyKnownAmount.String()},
		"installments": {"96"}, "down_payment": {"10"}, "down_payment_unit": {views.UnitPct},
		"delivery": {"36"}, "deposit": {"8"},
	}

	// The drawer, with the tool's numbers.
	r := httptest.NewRequest("GET", "/tools/rent-vs-buy/goal?"+example.Encode(), nil).WithContext(e.ctx)
	c, err := e.h.GetRentBuyGoal(httptest.NewRecorder(), r)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := c.Render(e.ctx, &b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Save for the home", "E£ 400,000", "Not in it: the 8% maintenance deposit", `value="Home"`, `value="24"`} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("drawer lacks %q", want)
		}
	}

	post := func(form url.Values) (*httptest.ResponseRecorder, string) {
		w, r := e.put("/tools/rent-vs-buy/goal", form, nil)
		r.Method = "POST"
		c, err := e.h.CreateRentBuyGoal(w, r)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		if err := c.Render(e.ctx, &b); err != nil {
			t.Fatal(err)
		}
		return w, b.String()
	}

	// Wrong fields: the form again.
	if w, body := post(url.Values{"q": {example.Encode()}, "name": {""}, "months": {"0"}}); !strings.Contains(body, "Give it a name") || !strings.Contains(body, "From 1 to 240 months") || w.Header().Get("HX-Retarget") != "" {
		t.Errorf("errors not shown:\n%s", body)
	}

	// Made: the down payment saved over 24 months, then the plan.
	w, body := post(url.Values{"q": {example.Encode()}, "name": {"our flat"}, "months": {"24"}})
	if w.Header().Get("HX-Retarget") != "#"+views.RentBuyGoalSlot || !strings.Contains(w.Header().Get("HX-Trigger"), "drawer-saved") {
		t.Errorf("headers = %v", w.Header())
	}
	if !strings.Contains(body, "Open the goal") || !strings.Contains(body, "16,666.67") {
		t.Errorf("saved = %s", body)
	}
	goals, err := e.repo.GetGoals(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var gl *models.Goal
	for i := range goals {
		if strings.EqualFold(goals[i].Name, "our flat") {
			gl = &goals[i]
		}
	}
	if gl == nil {
		t.Fatalf("no goal among %d", len(goals))
	}
	if gl.Price != 4000000 || gl.Plan == nil || !gl.Plan.IsInstallments() || gl.Plan.Months != 24 || gl.Plan.Loan.Months != 96 || math.Abs(gl.Plan.Monthly-16666.67) > 0.01 {
		t.Fatalf("goal = %+v, plan %+v", gl, gl.Plan)
	}

	// Cash: the whole price saved.
	cash := url.Values{"amount": {"1,200,000"}, "rent": {"5,000"}}
	_, body = post(url.Values{"q": {cash.Encode()}, "name": {"Cash home"}, "months": {"60"}})
	if !strings.Contains(body, "20,000") {
		t.Errorf("cash saved = %s", body)
	}
}
