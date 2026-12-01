package models

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/fxrate"
)

func tripIDs() func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("id%d", n) }
}

func tripNear(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// testTrip is 2 adults in 1 room, 5 nights (6 days): 3 in Rome, then 2 in
// Florence, in EUR, planned in EGP.
func testTrip() *TripPlan {
	day := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	return &TripPlan{
		ID: "p", Name: "Italy", StartsOn: day, EndsOn: day.AddDate(0, 0, 5),
		Currency: Currency{ID: "egp", String: "EGP"},
		TripDetails: TripDetails{
			OriginCity: "Cairo", OriginCountry: "EG", Adults: 2, Rooms: 1, Style: TripMid, ReturnBy: TripFlight,
			Contingency: 10,
			Stops: []TripStop{
				{ID: "rome", City: "Rome", Country: "IT", Nights: 3, By: TripFlight},
				{ID: "flo", City: "Florence", Country: "IT", Nights: 2, By: TripTrain},
			},
		},
	}
}

func TestTripQty(t *testing.T) {
	p := testTrip()
	five := 5.0
	cases := []struct {
		l    TripLine
		want float64
	}{
		{TripLine{StopID: "rome", Unit: TripPerRoomNight}, 3},
		{TripLine{StopID: "rome", Unit: TripPerPersonDay}, 6},
		// The last stop counts the day the trip ends.
		{TripLine{StopID: "flo", Unit: TripPerPersonDay}, 6},
		{TripLine{Unit: TripPerPersonDay}, 12},
		{TripLine{Unit: TripPerPerson}, 2},
		{TripLine{Unit: TripPerTrip}, 1},
		{TripLine{Unit: TripPerNight}, 5},
		{TripLine{Unit: TripPerDay, Qty: &five}, 5},
	}
	for _, c := range cases {
		if got := p.Qty(&c.l); got != c.want {
			t.Errorf("%s of %q = %v, want %v", c.l.Unit, c.l.StopID, got, c.want)
		}
	}

	// Driving: 400 km there, 400 back, 6 L per 100 km.
	p.Stops[0].By, p.Stops[0].Km = TripCar, 400
	p.ReturnBy, p.ReturnKm = TripCar, 400
	p.Vehicle = &TripVehicle{Fuel: TripDiesel}
	if got := p.Qty(&TripLine{Unit: TripPerLiter}); got != 48 {
		t.Errorf("liters = %v, want 48", got)
	}
	p.Vehicle.Per100 = 5
	if got := p.Qty(&TripLine{Unit: TripPerLiter}); got != 40 {
		t.Errorf("liters = %v, want 40", got)
	}
}

func TestTripTotals(t *testing.T) {
	t.Cleanup(fxrate.SetRates(map[string]map[string]float64{"usd": {"egp": 50, "eur": 0.5}}))
	p := testTrip()
	eur := Currency{ID: "eur", String: "EUR"}
	p.Lines = []TripLine{
		{ID: "a", StopID: "rome", Kind: TripLodging, Amount: 100, CurrencyCode: "EUR", Currency: eur, Unit: TripPerRoomNight},
		{ID: "b", Kind: TripFlights, Amount: 5000, CurrencyCode: "EGP", Currency: p.Currency, Unit: TripPerPerson},
		{ID: "c", Kind: TripOther, Amount: 10, CurrencyCode: "XXX", Unit: TripPerTrip},
	}
	tt := p.Totals()
	// 300 EUR = 30,000 EGP; 10,000 EGP of flights.
	if !tripNear(tt.Lines["a"], 30000) || !tripNear(tt.Subtotal, 40000) || !tripNear(tt.Total, 44000) {
		t.Fatalf("totals = %+v", tt)
	}
	if !tt.Partial || !tripNear(tt.Buckets[TripBucketStay], 30000) || !tripNear(tt.Stops[""], 10000) {
		t.Errorf("totals = %+v", tt)
	}
}

func TestTripFill(t *testing.T) {
	p := testTrip()
	ids := tripIDs()
	eur := &Currency{ID: "eur", String: "EUR"}
	fill := func(src TripSource, amount float64) {
		p.Fill(TripFill{StopID: "rome", Kind: TripFood, Amount: amount, Currency: eur, Unit: TripPerPersonDay, Source: src}, ids)
	}

	fill(TripByPrices, 40)
	if len(p.Lines) != 1 || p.Lines[0].Amount != 40 || p.Lines[0].Source != TripByPrices {
		t.Fatalf("lines = %+v", p.Lines)
	}
	// The AI doesn't replace the prices' estimate; the prices' own do.
	fill(TripByAI, 70)
	if p.Lines[0].Amount != 40 {
		t.Errorf("AI replaced the prices': %+v", p.Lines[0])
	}
	fill(TripByPrices, 45)
	if p.Lines[0].Amount != 45 {
		t.Errorf("not refreshed: %+v", p.Lines[0])
	}

	// The user's amount stays, the estimate suggested beside it, then put back.
	p.Lines[0].Override(30, eur)
	if p.Lines[0].Source != TripByUser || p.Lines[0].Suggested != 45 {
		t.Fatalf("override = %+v", p.Lines[0])
	}
	fill(TripByPrices, 50)
	if p.Lines[0].Amount != 30 || p.Lines[0].Suggested != 50 {
		t.Errorf("user's line = %+v", p.Lines[0])
	}
	if !p.Lines[0].Reset(eur) || p.Lines[0].Amount != 50 || p.Lines[0].Source != TripByPrices {
		t.Errorf("reset = %+v", p.Lines[0])
	}

	// A deleted estimate isn't made again.
	p.DeleteLine(p.Lines[0].ID)
	fill(TripByPrices, 50)
	if len(p.Lines) != 0 {
		t.Errorf("made again: %+v", p.Lines)
	}
}

func TestTripFillFromPrices(t *testing.T) {
	p := testTrip()
	eur := &Currency{ID: "eur", String: "EUR"}
	// 0.02 EUR per EGP; restaurants twice as pricey there.
	r := &ColRatios{Avg: 0.02, Groups: map[ColGroup]float64{ColRestaurants: 0.04}}
	monthly := map[ColGroup]float64{ColRestaurants: 30437.5, ColFood: 0, ColTransport: 3043.75}
	sp := TripSpending{Monthly: monthly, Currency: "EGP", Months: 12}
	filled := p.FillFromPrices(sp, map[string]TripPrices{"rome": {Ratios: r, Currency: eur, Basis: "Italy's prices"}}, tripIDs())
	if !filled["rome"] || filled["flo"] {
		t.Fatalf("filled = %v", filled)
	}
	// 1,000 EGP a day eating out at 0.04 = 40 EUR; 100 EGP of transport at 0.02 = 2 EUR.
	got := map[TripLineKind]float64{}
	for _, l := range p.Lines {
		got[l.Kind] = l.Amount
	}
	if got[TripFood] != 40 || got[TripLocalTransport] != 2 || len(p.Lines) != 2 {
		t.Errorf("lines = %+v", p.Lines)
	}
	// How it was worked out, for the line's details.
	if c := p.Lines[0].Calc; c == nil || len(c.Groups) != 1 || !tripNear(c.HomeDaily(), 1000) || !tripNear(c.There(), 40) || c.Months != 12 {
		t.Errorf("calc = %+v", p.Lines[0].Calc)
	}

	// A luxury trip spends twice.
	p.Style = TripLuxury
	p.FillFromPrices(sp, map[string]TripPrices{"rome": {Ratios: r, Currency: eur}}, tripIDs())
	if p.Lines[0].Amount != 80 {
		t.Errorf("luxury food = %v", p.Lines[0].Amount)
	}
}

func TestTripApplyEstimate(t *testing.T) {
	p := testTrip()
	eur := &Currency{ID: "eur", String: "EUR"}
	e := &TripEstimate{
		Legs:          []TripLegEstimate{{Km: 2100, TicketPerPerson: 9000}, {Km: 270, TicketPerPerson: 30}, {Km: 2400, TicketPerPerson: 9500}},
		Stops:         []TripStopEstimate{{LodgingPerRoomNight: 120, FoodPerPersonDay: 50}, {LodgingPerRoomNight: 100, FoodPerPersonDay: 45}},
		VisaPerPerson: 4500, InsurancePerPerson: 800, Notes: "Easter week",
	}
	p.ApplyEstimate(e, map[string]*Currency{"rome": eur, "flo": eur}, time.Now(), tripIDs())
	byKey := map[string]TripLine{}
	for _, l := range p.Lines {
		byKey[TripFillKey(l.StopID, l.Kind)] = l
	}
	checks := map[string]float64{
		"rome|flight": 9000, "flo|tickets": 30, "|flight": 9500,
		"rome|lodging": 120, "flo|food": 45, "|visa": 4500, "|insurance": 800,
	}
	for k, want := range checks {
		if l, ok := byKey[k]; !ok || l.Amount != want || l.Source != TripByAI {
			t.Errorf("%s = %+v, want %v", k, l, want)
		}
	}
	if byKey["rome|lodging"].CurrencyCode != "EUR" || byKey["|visa"].CurrencyCode != "EGP" {
		t.Errorf("currencies: %+v", byKey)
	}
	if _, ok := byKey["|fuel"]; ok {
		t.Error("fuel for a flown trip")
	}
	if p.Stops[0].Km != 2100 || p.Estimate == nil || p.Estimate.Notes != "Easter week" {
		t.Errorf("stop = %+v, estimate = %+v", p.Stops[0], p.Estimate)
	}

	// A road trip fuels (or charges) and keeps the user's distance.
	p = testTrip()
	p.Stops = p.Stops[:1]
	p.Stops[0].By, p.Stops[0].Km, p.Stops[0].KmBy = TripCar, 500, TripByUser
	p.ReturnBy = TripCar
	p.Vehicle = &TripVehicle{Fuel: TripElectric, Rental: true}
	e = &TripEstimate{
		Legs:      []TripLegEstimate{{Km: 520, Tolls: 30}, {Km: 520, Tolls: 30}},
		Stops:     []TripStopEstimate{{ParkingPerDay: 20}},
		FuelPrice: 0.4, CarRentalPerDay: 60, Per100: 15,
	}
	p.ApplyEstimate(e, nil, time.Now(), tripIDs())
	kinds := map[TripLineKind]bool{}
	for _, l := range p.Lines {
		kinds[l.Kind] = true
	}
	if !kinds[TripCharging] || kinds[TripFuelCost] || !kinds[TripCarRental] || !kinds[TripTolls] || !kinds[TripParking] {
		t.Errorf("kinds = %v", kinds)
	}
	if p.Stops[0].Km != 500 || p.ReturnKm != 520 || p.Vehicle.Per100 != 15 {
		t.Errorf("km = %v, %v, per100 = %v", p.Stops[0].Km, p.ReturnKm, p.Vehicle.Per100)
	}
}

func TestTripVsActual(t *testing.T) {
	t.Cleanup(fxrate.SetRates(map[string]map[string]float64{"usd": {"egp": 50}}))
	p := testTrip()
	p.Lines = []TripLine{
		{ID: "a", Kind: TripFlights, Amount: 5000, CurrencyCode: "EGP", Currency: p.Currency, Unit: TripPerPerson},
		{ID: "b", Kind: TripActivities, Amount: 1000, CurrencyCode: "EGP", Currency: p.Currency, Unit: TripPerTrip, CategoryID: "fun"},
	}
	tt := p.Totals()
	cats := map[string]*Category{
		"air":   {ID: "air", Name: "Airlines"},
		"hotel": {ID: "hotel", Name: "Hotels"},
		"fun":   {ID: "fun", Name: "Misc"},
	}
	groups := map[string]ColGroup{"air": ColTransport, "hotel": ColRestaurants, "fun": ColMisc}
	s := &TagSummary{Currency: p.Currency, ByCategory: []TagCategorySpend{
		{Category: cats["air"], Amount: 9000},
		{Category: cats["hotel"], Amount: 4000},
		{Category: cats["fun"], Amount: 1500},
		{Category: nil, Amount: 500},
	}}
	a := p.VsActual(tt, s, groups)
	got := map[TripBucket]TripActual{}
	for _, r := range a.Rows {
		got[r.Bucket] = r
	}
	if got[TripBucketTransport].Spent != 9000 || got[TripBucketTransport].Planned != 10000 {
		t.Errorf("transport = %+v", got[TripBucketTransport])
	}
	if got[TripBucketStay].Spent != 4000 || !got[TripBucketStay].Over() {
		t.Errorf("stay = %+v", got[TripBucketStay])
	}
	if got[TripBucketActivities].Spent != 1500 || got[TripBucketOther].Spent != 500 || a.Spent != 15000 {
		t.Errorf("rows = %+v", a.Rows)
	}
}

func TestTripGoalMonths(t *testing.T) {
	p := testTrip() // starts 1 Apr 2027
	today := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	if got := p.GoalMonths(1, today); got != 3 {
		t.Errorf("calendar months = %d, want 3", got)
	}
	// Months starting on the 25th: Dec 25–Jan 25, …, Mar 25–Apr 25 holds
	// the trip.
	if got := p.GoalMonths(25, today); got != 3 {
		t.Errorf("months from the 25th = %d, want 3", got)
	}
	if got := p.GoalMonths(1, p.StartsOn); got != 1 {
		t.Errorf("this month = %d, want 1", got)
	}
}

func TestTripValidate(t *testing.T) {
	p := testTrip()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.EndsOn = p.StartsOn.AddDate(0, 0, -1)
	if err := p.Validate(); err != ErrTripDays {
		t.Errorf("err = %v", err)
	}
	p = testTrip()
	p.Stops[0].By = TripCar
	if err := p.Validate(); err != nil || p.Vehicle == nil {
		t.Errorf("driving without a car: %v, %v", err, p.Vehicle)
	}
	l := &TripLine{Kind: TripFood, Label: "Food & drinks", Unit: "bogus"}
	if err := l.Validate(); err != nil || l.Unit != TripPerPersonDay || l.Label != "" {
		t.Errorf("line = %+v, %v", l, err)
	}
}

func TestNewTripSpending(t *testing.T) {
	sp := NewTripSpending([]ColCategory{
		{Name: "Groceries", Group: ColFood, Monthly: 3000},
		{Name: "Eating out", Group: ColRestaurants, Monthly: 1000},
		{Name: "Hotel", Group: ColRestaurants, Monthly: 5000},
		{Name: "Electronics", Group: ColRecreation, Monthly: 9000},
		{Name: "Entertainment", Group: ColRecreation, Monthly: 500},
		{Name: "Flight", Group: ColTransport, Monthly: 2000},
		{Name: "Transportation", Group: ColTransport, Monthly: 800},
	}, "EGP", 12)
	if sp.Monthly[ColRestaurants] != 1000 || sp.Monthly[ColRecreation] != 500 || sp.Monthly[ColTransport] != 800 {
		t.Errorf("monthly = %v", sp.Monthly)
	}
	if len(sp.Skipped) != 3 || len(sp.Categories[ColRecreation]) != 1 {
		t.Errorf("skipped = %v, categories = %v", sp.Skipped, sp.Categories)
	}
}

func TestTripStopDays(t *testing.T) {
	p := testTrip()
	in, out := p.StopDays("flo")
	if !in.Equal(p.StartsOn.AddDate(0, 0, 3)) || !out.Equal(p.EndsOn) {
		t.Errorf("Florence %v – %v", in, out)
	}
	if p.RoundTrip() {
		t.Error("two stops are no round trip")
	}
	p.Stops = p.Stops[:1]
	if !p.RoundTrip() {
		t.Error("there and back by air is a round trip")
	}
}

func TestTripApplyRoundTrip(t *testing.T) {
	p := testTrip()
	p.Stops = p.Stops[:1] // Rome by air, back by air
	eur := &Currency{ID: "eur", String: "EUR"}
	// Two one way flights from before.
	p.Lines = []TripLine{
		{ID: "out", StopID: "rome", Kind: TripFlights, Amount: 5800, CurrencyCode: "EGP", Currency: p.Currency, Unit: TripPerPerson, Source: TripByAI},
		{ID: "back", Kind: TripFlights, Amount: 5800, CurrencyCode: "EGP", Currency: p.Currency, Unit: TripPerPerson, Source: TripByAI},
	}
	p.Filled = []string{"rome|flight", "|flight"}
	e := &TripEstimate{Legs: []TripLegEstimate{{Km: 2100, TicketPerPerson: 9800}}, Stops: []TripStopEstimate{{LodgingPerRoomNight: 100}}}
	p.ApplyEstimate(e, map[string]*Currency{"rome": eur}, time.Now(), tripIDs())
	var flights []TripLine
	for _, l := range p.Lines {
		if l.Kind == TripFlights {
			flights = append(flights, l)
		}
	}
	if len(flights) != 1 || flights[0].StopID != "" || flights[0].Amount != 9800 || flights[0].Label != "Round trip" {
		t.Fatalf("flights = %+v", flights)
	}
	if p.Stops[0].Km != 2100 || p.ReturnKm != 2100 {
		t.Errorf("km = %v, %v", p.Stops[0].Km, p.ReturnKm)
	}

	// The user's own leg stays.
	p.Lines = append(p.Lines, TripLine{ID: "mine", StopID: "rome", Kind: TripFlights, Amount: 4000, Source: TripByUser})
	p.ApplyEstimate(e, nil, time.Now(), tripIDs())
	if p.Line("mine") == nil {
		t.Error("the user's leg dropped")
	}
}
