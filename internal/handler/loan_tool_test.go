package handler

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/config"
	"github.com/omareloui/tyche/internal/costofliving"
	"github.com/omareloui/tyche/internal/gemini"
	"github.com/omareloui/tyche/internal/marketguess"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/web/views"
)

type fakeMarketGuess struct {
	calls int
	in    marketguess.In
	m     *models.MarketDefaults
}

func (f *fakeMarketGuess) Estimate(ctx context.Context, in marketguess.In) (*models.MarketDefaults, gemini.Usage, error) {
	f.calls++
	f.in = in
	m := *f.m
	m.Country, m.Currency, m.AsOf = in.Code, in.Currency, time.Now().UTC()
	return &m, gemini.Usage{InputTokens: 10, OutputTokens: 5, SearchQueries: 2}, nil
}

func (f *fakeMarketGuess) Model() string { return "fake" }

func loanEnv(t *testing.T) *pickEnv {
	t.Helper()
	e := newPickEnv(t)
	getClaims(e.ctx).Timezone = "Africa/Cairo"
	y := time.Now().Year()
	t.Cleanup(costofliving.SetData(nil, map[string]map[int]float64{"EGY": {y - 1: 30, y: 14, y + 1: 10}}))
	return e
}

func TestLoanTool(t *testing.T) {
	e := loanEnv(t)

	// A first visit: an example car loan at the built in flat rate.
	d, err := e.h.loanData(e.ctx, url.Values{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if d.S == nil || d.Error != "" {
		t.Fatalf("no result: %q %q", d.Error, d.Hint)
	}
	if d.Market.M == nil || !d.Market.M.BuiltIn || d.Market.Country.ISO2 != "EG" {
		t.Errorf("market = %+v", d.Market)
	}
	if d.S.Plan.Strategy != models.StrategyFlat || d.S.Plan.Rate != 12 || d.S.APR < 20 {
		t.Errorf("plan %+v, APR %v", d.S.Plan, d.S.APR)
	}
	// The deposit's and the inflation's rates default to the market's.
	if !d.HasOpp || d.Opp != 18 || !d.HasInfl || d.Infl != 12 {
		t.Errorf("opp %v %v, infl %v %v", d.Opp, d.HasOpp, d.Infl, d.HasInfl)
	}
	if d.Prepaid != nil || len(d.Years) != 5 {
		t.Errorf("prepaid %v, years %d", d.Prepaid, len(d.Years))
	}
	var page strings.Builder
	if err := views.LoanTool(getClaims(e.ctx), nil, d).Render(e.ctx, &page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Quoted 12% flat a year", "Market numbers", "Rough figures", "Each year"} {
		if !strings.Contains(page.String(), want) {
			t.Errorf("page lacks %q", want)
		}
	}

	// Typed: a reducing loan paid off early, the rates given.
	v := url.Values{
		"amount": {"E£ 500,000"}, "strategy": {"reducing"}, "installments": {"36"}, "rate": {"24"},
		"lump": {"100,000"}, "lump_month": {"12"}, "penalty": {"2"}, "opp": {"30"}, "infl": {""},
	}
	d, err = e.h.loanData(e.ctx, v, false)
	if err != nil || d.S == nil {
		t.Fatalf("err %v, result %v (%q)", err, d.S, d.Error)
	}
	if d.Opp != 30 || d.Prepaid == nil || d.Prepaid.MonthsSaved <= 0 || d.Prepaid.Saved <= 0 {
		t.Errorf("opp %v, prepaid %+v", d.Opp, d.Prepaid)
	}
	var res strings.Builder
	if err := views.LoanResult(d).Render(e.ctx, &res); err != nil {
		t.Fatal(err)
	}
	// 30% beats a 24% loan: installments win.
	for _, want := range []string{"Installments win", "Paying it off early", "Quoted flat, it would be"} {
		if !strings.Contains(res.String(), want) {
			t.Errorf("result lacks %q", want)
		}
	}
	if u := views.LoanURL(v); strings.Contains(u, "infl=") || !strings.Contains(u, "lump_month=12") {
		t.Errorf("url = %s", u)
	}

	// Problems.
	if d, _ := e.h.loanData(e.ctx, url.Values{"amount": {"1000"}, "strategy": {"flat"}, "installments": {"12"}, "rate": {"150"}}, false); !strings.Contains(d.Error, "Interest") {
		t.Errorf("rate over 100: %q", d.Error)
	}
	if d, _ := e.h.loanData(e.ctx, url.Values{"strategy": {"flat"}}, false); d.S != nil || d.Hint == "" {
		t.Errorf("no price: %+v", d)
	}
}

func TestLoanURLOf(t *testing.T) {
	plan := models.InstallmentPlan{Strategy: models.StrategyFlat, Months: 24, Rate: 9.5, DownPayment: 20, DownPaymentPct: true}
	u := views.LoanURLOf(80000, plan)
	q, err := url.ParseQuery(strings.TrimPrefix(u, "/tools/loan?"))
	if err != nil {
		t.Fatal(err)
	}
	if q.Get("amount") != "80000" || q.Get("strategy") != "flat" || q.Get("installments") != "24" || q.Get("rate") != "9.5" ||
		q.Get("down_payment") != "20" || q.Get("down_payment_unit") != views.UnitPct || q.Has("admin_fee") {
		t.Errorf("url = %s", u)
	}
}

func TestMarketFetch(t *testing.T) {
	e := loanEnv(t)
	fake := &fakeMarketGuess{m: &models.MarketDefaults{CD1y: 22, CarLoanFlat: 11, PolicyRate: 24, Petrol: 21}}
	e.h.SetMarketGuess(fake)

	fetch := func() (string, string) {
		w, r := e.put("/tools/market/fetch", url.Values{}, nil)
		r.Method = "POST"
		c, err := e.h.FetchMarket(w, r)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		if err := c.Render(e.ctx, &b); err != nil {
			t.Fatal(err)
		}
		return b.String(), w.Header().Get("HX-Trigger")
	}

	// Over the limit: told so, nothing asked.
	e.h.SetReceiptOCR(nil, config.ReceiptOCR{MarketLookupsPerMonth: 0})
	if body, trig := fetch(); !strings.Contains(body, "the most you can") || trig != "" || fake.calls != 0 {
		t.Fatalf("over the limit: calls %d, trigger %q", fake.calls, trig)
	}

	e.h.SetReceiptOCR(nil, config.ReceiptOCR{MarketLookupsPerMonth: 1})
	body, trig := fetch()
	if fake.calls != 1 || trig != views.MarketUpdatedEvent || !strings.Contains(body, "Looked up on the web") {
		t.Fatalf("calls %d, trigger %q", fake.calls, trig)
	}
	if fake.in.Code != "EG" || fake.in.Currency != "EGP" || fake.in.Country != "Egypt" {
		t.Errorf("in = %+v", fake.in)
	}

	// Kept for the month: asking again is free, and the tools use it.
	if _, trig := fetch(); fake.calls != 1 || trig != views.MarketUpdatedEvent {
		t.Errorf("again: calls %d, trigger %q", fake.calls, trig)
	}
	d, err := e.h.loanData(e.ctx, url.Values{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if d.Market.M.BuiltIn || d.Opp != 22 || d.S.Plan.Rate != 11 {
		t.Errorf("market %+v, opp %v, rate %v", d.Market.M, d.Opp, d.S.Plan.Rate)
	}
}
