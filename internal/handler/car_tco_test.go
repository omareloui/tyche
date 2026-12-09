package handler

import (
	"net/url"
	"strings"
	"testing"

	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/web/views"
)

// carEnv is loanEnv with the user's money in Egyptian pounds.
func carEnv(t *testing.T) *pickEnv {
	t.Helper()
	e := loanEnv(t)
	curs, err := e.repo.GetAllCurrencies(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range curs {
		if c.String == "EGP" {
			getClaims(e.ctx).DefaultCurrency = c
			return e
		}
	}
	t.Fatal("no EGP")
	return nil
}

func TestCarTool(t *testing.T) {
	e := carEnv(t)

	// A first visit: petrol against electric on the market's numbers.
	d, err := e.h.carData(e.ctx, url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Cars[0] == nil || d.Cars[1] == nil {
		t.Fatalf("no result: %q %q", d.Error, d.Hint)
	}
	if d.Names != [2]string{"Petrol car", "Electric car"} || d.Cars[1].Car.Upfront != 40000 || d.Cars[0].Car.EnergyPrice != 19.25 {
		t.Errorf("names %v, cars %+v / %+v", d.Names, d.Cars[0].Car, d.Cars[1].Car)
	}
	// The rates default to the market's: a deposit's 18%, inflation ahead 12%.
	if d.In.Discount != 18 || d.In.EnergyGrowth != 12 || d.In.Years != 5 || d.In.Plan != nil {
		t.Errorf("in = %+v", d.In)
	}
	if len(d.Sensitivity) == 0 || !strings.Contains(d.Sensitivity[0], "petrol") {
		t.Errorf("sensitivity = %v", d.Sensitivity)
	}
	var page strings.Builder
	if err := views.CarTool(getClaims(e.ctx), nil, d).Render(e.ctx, &page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Where the money goes", "What it has cost if sold", "costs", "Market numbers"} {
		if !strings.Contains(page.String(), want) {
			t.Errorf("page lacks %q", want)
		}
	}

	// How it's calculated, with the same numbers.
	var how strings.Builder
	if err := views.CarHow(d).Render(e.ctx, &how); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Value lost", "resale = price × (1 − loses a year)", "1,300,000 × (1 − 8%)", "After year 5", "In today", "built-in guess", "2026: 14%"} {
		if !strings.Contains(how.String(), want) {
			t.Errorf("how lacks %q", want)
		}
	}

	// Typed: two named diesel cars, financed.
	v := url.Values{
		"a_fuel": {"diesel"}, "b_fuel": {"diesel"}, "a_price": {"E£ 900,000"}, "b_price": {"1,100,000"},
		"b_per100": {"5"}, "financed": {"on"}, "fin_months": {"36"}, "years": {"7"}, "km": {"20,000"},
	}
	d, err = e.h.carData(e.ctx, v)
	if err != nil || d.Cars[0] == nil {
		t.Fatalf("err %v, hint %q, error %q", err, d.Hint, d.Error)
	}
	if d.Names != [2]string{"Diesel car A", "Diesel car B"} || d.In.Plan == nil || d.In.Plan.Months != 36 || d.In.Plan.Rate != 12 {
		t.Errorf("names %v, plan %+v", d.Names, d.In.Plan)
	}
	if d.Cars[0].Financing <= 0 || d.Cars[1].Car.Per100 != 5 || d.In.KmPerYear != 20000 || len(d.Cars[0].Years) != 7 {
		t.Errorf("cars %+v", d.Cars[0])
	}
	var res strings.Builder
	if err := views.CarResult(d).Render(e.ctx, &res); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.String(), "Financing") {
		t.Error("financing not shown")
	}
	if u := views.CarURL(v); !strings.Contains(u, "a_fuel=diesel") || !strings.Contains(u, "financed=on") || strings.Contains(u, "opp=") {
		t.Errorf("url = %s", u)
	}

	// Problems.
	if d, _ := e.h.carData(e.ctx, url.Values{"years": {"40"}}); d.Error == "" {
		t.Error("40 years accepted")
	}
	if d, _ := e.h.carData(e.ctx, url.Values{"a_dep": {"150"}}); d.Error == "" {
		t.Error("150% depreciation accepted")
	}
}

func TestCarToolOtherCurrency(t *testing.T) {
	e := loanEnv(t)
	if getClaims(e.ctx).DefaultCurrency.String == "EGP" {
		t.Skip("seeded in EGP")
	}
	// The market's prices are in EGP: the cars' prices must be typed.
	d, err := e.h.carData(e.ctx, url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Cars[0] != nil || !strings.Contains(d.Hint, "price") {
		t.Errorf("hint %q", d.Hint)
	}
	// Its percentages still apply.
	if d.FuelDefaults[string(models.TripElectric)]["dep"] != "15" || d.FuelDefaults[string(models.TripPetrol)]["energy"] != "" {
		t.Errorf("defaults = %v", d.FuelDefaults)
	}
}
