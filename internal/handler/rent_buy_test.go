package handler

import (
	"net/url"
	"strings"
	"testing"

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
