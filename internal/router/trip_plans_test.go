package router_test

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/config"
	"github.com/omareloui/tyche/internal/costofliving"
	"github.com/omareloui/tyche/internal/fxrate"
	"github.com/omareloui/tyche/internal/gemini"
	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/jwt"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/router"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/tripguess"
	"github.com/omareloui/tyche/internal/valid"
)

// fakeTripEstimator prices every leg and stop alike.
type fakeTripEstimator struct {
	calls  int
	lastIn tripguess.In
}

func (f *fakeTripEstimator) Model() string { return "fake-flash" }

func (f *fakeTripEstimator) Estimate(ctx context.Context, in tripguess.In) (*models.TripEstimate, gemini.Usage, error) {
	f.calls++
	f.lastIn = in
	e := &models.TripEstimate{VisaPerPerson: 4000, InsurancePerPerson: 600, Notes: "Spring"}
	for range len(in.Stops) + 1 {
		e.Legs = append(e.Legs, models.TripLegEstimate{Km: 2000, TicketPerPerson: 10000})
	}
	for range in.Stops {
		e.Stops = append(e.Stops, models.TripStopEstimate{LodgingPerRoomNight: 100, FoodPerPersonDay: 60, LocalPerPersonDay: 10, ActivitiesPerPersonDay: 20})
	}
	return e, gemini.Usage{InputTokens: 1200, OutputTokens: 400, SearchQueries: 2}, nil
}

func TestTripPlanner(t *testing.T) {
	repo, ctx, usr := setupTenant(t)
	egp, err := repo.GetCurrencyByString(ctx, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	usr.Email, usr.DefaultCurrency, usr.Timezone = "e2e@example.com", *egp, "Africa/Cairo"
	if err := repo.CreateUser(ctx, usr); err != nil {
		t.Fatal(err)
	}
	pair, err := jwt.NewPair(usr)
	if err != nil {
		t.Fatal(err)
	}
	// 1 EGP = 0.02 EUR at the market; Italy's prices 0.07 EUR per EGP of
	// Egypt's.
	t.Cleanup(fxrate.SetRates(map[string]map[string]float64{"usd": {"egp": 50, "eur": 1}}))
	year := time.Now().Year()
	t.Cleanup(costofliving.SetData(map[string]map[string]map[int]float64{
		"EGY": {models.ColAverageSeries: {year: 10}},
		"ITA": {models.ColAverageSeries: {year: 0.7}},
	}, nil))

	// 3,043.75 EGP of groceries a month: 100 a day.
	cats, err := repo.GetCategories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var groceries *models.Category
	for i := range cats {
		if cats[i].Name == "Groceries" {
			groceries = &cats[i]
		}
	}
	if groceries == nil {
		t.Fatal("no Groceries category")
	}
	kinds, err := repo.GetAccountKinds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	acc := models.Account{ID: idgen.New(), Name: "Bank", Amount: 100_000, Currency: *egp}
	for _, k := range kinds {
		if k.Enum == models.AccKindBankAcc {
			acc.Kind = k
		}
	}
	if err := repo.CreateAccount(ctx, &acc); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i := 1; i <= 2; i++ {
		day := time.Date(now.Year(), now.Month(), 10, 12, 0, 0, 0, time.UTC).AddDate(0, -i, 0)
		tx := &models.Transaction{ID: idgen.New(), Account: acc, Amount: 3043.75, Kind: models.ExpenseTxKind, Category: groceries, ScheduledTo: day, FulfilledAt: day}
		if err := repo.CreateTransaction(ctx, tx, nil, nil); err != nil {
			t.Fatal(err)
		}
	}

	newServer := func(g *fakeTripEstimator, limit int) *httptest.Server {
		h := handler.New(repo, valid.New(), sanitizer.New(), nil, sharedTemplates(t), nil)
		h.SetReceiptOCR(nil, config.ReceiptOCR{TripEstimatesPerMonth: limit})
		if g != nil {
			h.SetTripGuess(g)
		}
		srv := httptest.NewServer(router.New(h))
		t.Cleanup(srv.Close)
		return srv
	}
	do := func(srv *httptest.Server, method, path string, form url.Values) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("HX-Request", "true")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	tripScans := func() (billed, cached int) {
		t.Helper()
		scans, err := repo.ReceiptScansSince(ctx, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range scans {
			if s.Kind != models.ScanTripEstimate {
				continue
			}
			if s.Cached {
				cached++
			} else {
				billed++
			}
		}
		return billed, cached
	}
	plan := func(id string) *models.TripPlan {
		t.Helper()
		p, err := repo.GetTripPlan(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	lineOf := func(p *models.TripPlan, stopID string, k models.TripLineKind) *models.TripLine {
		for i := range p.Lines {
			if p.Lines[i].StopID == stopID && p.Lines[i].Kind == k {
				return &p.Lines[i]
			}
		}
		return nil
	}

	g := &fakeTripEstimator{}
	srv := newServer(g, 5)
	starts := now.AddDate(0, 3, 0).Format(time.DateOnly)
	ends := now.AddDate(0, 3, 4).Format(time.DateOnly)

	// A bad form answers the form again.
	res, body := do(srv, "POST", "/tools/trips", url.Values{"name": {""}, "starts_on": {starts}, "ends_on": {ends}, "origin_country": {"EG"}, "country": {"IT"}, "adults": {"2"}, "rooms": {"1"}})
	if res.StatusCode != 200 || !strings.Contains(body, "Give the trip a name") {
		t.Fatalf("bad form: %d %s", res.StatusCode, body)
	}

	res, _ = do(srv, "POST", "/tools/trips", url.Values{
		"name": {"Rome"}, "starts_on": {starts}, "ends_on": {ends}, "origin_city": {"Cairo"}, "origin_country": {"EG"},
		"city": {"Rome"}, "country": {"IT"}, "by": {"flight"}, "return_by": {"flight"},
		"adults": {"2"}, "rooms": {"1"}, "style": {"mid"}, "contingency": {"10"}, "currency_id": {egp.ID},
	})
	redirect := res.Header.Get("HX-Redirect")
	if !strings.HasPrefix(redirect, "/tools/trips/") {
		t.Fatalf("created: %d, redirect %q", res.StatusCode, redirect)
	}
	id := strings.TrimPrefix(redirect, "/tools/trips/")
	p := plan(id)
	rome := p.Stops[0].ID
	if len(p.Stops) != 1 || p.Stops[0].Nights != 4 {
		t.Fatalf("stops = %+v", p.Stops)
	}
	// Food from the user's spending: 100 EGP a day at Italy's prices, 7 EUR.
	food := lineOf(p, rome, models.TripFood)
	if food == nil || food.Source != models.TripByPrices || math.Abs(food.Amount-7) > 0.01 || food.CurrencyCode != "EUR" {
		t.Fatalf("food = %+v", food)
	}

	res, body = do(srv, "GET", "/tools/trips/"+id, nil)
	if res.StatusCode != 200 || !strings.Contains(body, "Estimate the costs") {
		t.Fatalf("page: %d", res.StatusCode)
	}
	// The food's pill tells how it was worked out.
	if !strings.Contains(body, "Your own spending, at the place") || !strings.Contains(body, "over the last 2 months") {
		t.Errorf("no calc details in the page")
	}

	// The AI fills the rest, the prices' food kept.
	res, _ = do(srv, "POST", "/tools/trips/"+id+"/estimate", nil)
	if res.StatusCode != 200 || g.calls != 1 {
		t.Fatalf("estimate: %d, calls %d", res.StatusCode, g.calls)
	}
	if g.lastIn.Stops[0].Daily || g.lastIn.Stops[0].Ref == nil || g.lastIn.Currency != "EGP" {
		t.Errorf("asked = %+v", g.lastIn.Stops[0])
	}
	p = plan(id)
	if l := lineOf(p, rome, models.TripLodging); l == nil || l.Amount != 100 || l.Source != models.TripByAI {
		t.Errorf("lodging = %+v", l)
	}
	if l := lineOf(p, rome, models.TripFood); l.Source != models.TripByPrices {
		t.Errorf("food replaced: %+v", l)
	}
	// There and back by air: one round trip.
	if l := lineOf(p, "", models.TripFlights); l == nil || l.Amount != 10000 || l.Label != "Round trip" {
		t.Errorf("round trip = %+v", l)
	}
	if l := lineOf(p, rome, models.TripFlights); l != nil {
		t.Errorf("a flight there apart: %+v", l)
	}
	if billed, _ := tripScans(); billed != 1 {
		t.Errorf("billed = %d", billed)
	}
	// Each flight and the lodging link to their real prices.
	_, body = do(srv, "GET", "/tools/trips/"+id, nil)
	if !strings.Contains(body, "https://www.google.com/travel/flights?q=Flights+from+Cairo+to+Rome+on+"+starts+"+through+"+ends+"+for+2+passengers") ||
		!strings.Contains(body, "https://www.booking.com/searchresults.html?") {
		t.Error("no price links")
	}

	// The user's amount stays through another estimate (the month's, free).
	lodging := lineOf(p, rome, models.TripLodging)
	eur, _ := repo.GetCurrencyByString(ctx, "EUR")
	res, _ = do(srv, "PUT", "/tools/trips/"+id+"/lines/"+lodging.ID, url.Values{
		"kind": {"lodging"}, "stop_id": {rome}, "amount": {"80"}, "currency_id": {eur.ID}, "unit": {"room_night"},
	})
	if res.StatusCode != 200 {
		t.Fatalf("edit line: %d", res.StatusCode)
	}
	do(srv, "POST", "/tools/trips/"+id+"/estimate", nil)
	p = plan(id)
	if l := lineOf(p, rome, models.TripLodging); l.Amount != 80 || l.Source != models.TripByUser || l.Suggested != 100 {
		t.Errorf("user's lodging = %+v", l)
	}
	if billed, cached := tripScans(); g.calls != 1 || billed != 1 || cached != 1 {
		t.Errorf("cache: calls %d, billed %d, cached %d", g.calls, billed, cached)
	}

	// A tag of its days, budgeted at its total.
	total := p.Totals().Total
	res, _ = do(srv, "POST", "/tools/trips/"+id+"/tag", nil)
	p = plan(id)
	if res.StatusCode != 200 || p.TagID == "" {
		t.Fatalf("tag: %d %+v", res.StatusCode, p.TagID)
	}
	tag, err := repo.GetTag(ctx, p.TagID)
	if err != nil {
		t.Fatal(err)
	}
	if !tag.AutoTag || !tag.IsTrip() || tag.Budget == nil || *tag.Budget != total || tag.BudgetCurrency.ID != egp.ID {
		t.Errorf("tag = %+v", tag)
	}
	if res, _ = do(srv, "POST", "/tools/trips/"+id+"/tag", nil); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("second tag: %d", res.StatusCode)
	}
	res, body = do(srv, "GET", "/tags/"+tag.ID+"/details", nil)
	if res.StatusCode != 200 || !strings.Contains(body, "/tools/trips/"+id) {
		t.Errorf("tag details link the plan: %d", res.StatusCode)
	}

	// A new cost, then the tag's budget follows on asking.
	do(srv, "POST", "/tools/trips/"+id+"/lines", url.Values{"kind": {"shopping"}, "amount": {"5000"}, "currency_id": {egp.ID}, "unit": {"trip"}})
	p = plan(id)
	if p.Totals().Total <= total {
		t.Fatalf("total %v after a cost, was %v", p.Totals().Total, total)
	}
	do(srv, "PUT", "/tools/trips/"+id+"/tag/budget", nil)
	if tag, _ = repo.GetTag(ctx, p.TagID); *tag.Budget != p.Totals().Total {
		t.Errorf("budget = %v, want %v", *tag.Budget, p.Totals().Total)
	}

	// A goal saving its total by the first day.
	res, _ = do(srv, "POST", "/tools/trips/"+id+"/goal", nil)
	p = plan(id)
	if res.StatusCode != 200 || p.GoalID == "" {
		t.Fatalf("goal: %d", res.StatusCode)
	}
	gl, err := repo.GetGoal(ctx, p.GoalID)
	if err != nil {
		t.Fatal(err)
	}
	if gl.Price != p.Totals().Total || gl.Plan == nil || gl.Plan.Months < 3 || gl.Plan.Monthly <= 0 {
		t.Errorf("goal = %+v, plan %+v", gl, gl.Plan)
	}

	// A copy to try driving, without the tag nor goal.
	res, _ = do(srv, "POST", "/tools/trips/"+id+"/duplicate", nil)
	cp := plan(strings.TrimPrefix(res.Header.Get("HX-Redirect"), "/tools/trips/"))
	if cp.ID == id || cp.TagID != "" || cp.GoalID != "" || len(cp.Lines) != len(p.Lines) || cp.Lines[0].StopID != cp.Stops[0].ID {
		t.Errorf("copy = %+v", cp)
	}

	// Deleting the tag unlinks the plan.
	if err := repo.DeleteTag(ctx, p.TagID); err != nil {
		t.Fatal(err)
	}
	if p = plan(id); p.TagID != "" {
		t.Errorf("tag still linked: %q", p.TagID)
	}

	// Out of estimates: the prices' daily costs only, no call.
	g2 := &fakeTripEstimator{}
	srv2 := newServer(g2, 1)
	res, body = do(srv2, "POST", "/tools/trips/"+cp.ID+"/estimate", url.Values{"refresh": {"1"}})
	if res.StatusCode != 200 || g2.calls != 0 || !strings.Contains(body, "the most you can") {
		t.Errorf("limit: %d, calls %d", res.StatusCode, g2.calls)
	}

	// The AI off: the daily costs from the prices, the rest by hand.
	srv3 := newServer(nil, 5)
	if res, body = do(srv3, "POST", "/tools/trips/"+cp.ID+"/estimate", nil); res.StatusCode != 200 || !strings.Contains(body, "AI estimates are off") {
		t.Errorf("AI off: %d", res.StatusCode)
	}

	res, _ = do(srv, "DELETE", "/tools/trips/"+cp.ID, nil)
	if res.Header.Get("HX-Redirect") != "/tools/trips" {
		t.Errorf("delete: %d", res.StatusCode)
	}
	if _, err := repo.GetTripPlan(ctx, cp.ID); err == nil {
		t.Error("plan not deleted")
	}
}
