package models

import (
	"math"
	"time"
)

// MarketDefaults are a country's market numbers the big purchase tools start
// from (loan, car, rent vs buy): energy prices, interest rates, property and
// car figures. Rates are percentages a year; prices are in Currency. A zero
// is unknown.
type MarketDefaults struct {
	// Country is the ISO 3166 alpha-2 code, Currency the ISO 4217 one.
	Country  string `json:"country"`
	Currency string `json:"currency"`

	// Petrol (the common grade, e.g. Egypt's 92) and Diesel are per liter,
	// KWhHome and KWhPublic per kWh (home and public fast charging).
	Petrol    float64 `json:"petrol"`
	Diesel    float64 `json:"diesel"`
	KWhHome   float64 `json:"kwh_home"`
	KWhPublic float64 `json:"kwh_public"`

	// PolicyRate is the central bank's overnight deposit rate.
	PolicyRate float64 `json:"policy_rate"`
	// CD1y and CD3y are what banks' 1 and 3 year certificates pay.
	CD1y float64 `json:"cd_1y"`
	CD3y float64 `json:"cd_3y"`
	// Mortgage is a bank's mortgage rate (reducing), MortgageSubsidized a
	// government program's when there's one.
	Mortgage           float64 `json:"mortgage"`
	MortgageSubsidized float64 `json:"mortgage_subsidized"`
	// CarLoanFlat is the flat rate banks quote for a new car loan.
	CarLoanFlat float64 `json:"car_loan_flat"`

	// PropertyGrowth is how much homes' prices rose over the last year,
	// RentYield a year's rent as a share of a home's price.
	PropertyGrowth float64 `json:"property_growth"`
	RentYield      float64 `json:"rent_yield"`

	// CarDepreciation and EVDepreciation are how much a car loses of its
	// value a year (in the local money), CarInsurance a year's full
	// insurance as a share of its value, CarLicensing a year's license fees.
	CarDepreciation float64 `json:"car_depreciation"`
	EVDepreciation  float64 `json:"ev_depreciation"`
	CarInsurance    float64 `json:"car_insurance"`
	CarLicensing    float64 `json:"car_licensing"`

	Notes   string      `json:"notes,omitempty"`
	Sources []ColSource `json:"sources,omitempty"`
	// AsOf is when they were looked up (built in ones: when written).
	AsOf     time.Time `json:"as_of"`
	Model    string    `json:"model,omitempty"`
	Searched bool      `json:"searched,omitempty"`
	// BuiltIn tells they're the app's rough figures, not a lookup.
	BuiltIn bool `json:"-"`
}

// builtInMarket are rough figures per country, for when nothing was looked
// up yet: the tools work, saying to refresh them.
var builtInMarket = map[string]MarketDefaults{
	"EG": {
		Country: "EG", Currency: "EGP",
		Petrol: 19.25, Diesel: 17.5, KWhHome: 2.4, KWhPublic: 4,
		PolicyRate: 21, CD1y: 18, CD3y: 17,
		Mortgage: 24, MortgageSubsidized: 8, CarLoanFlat: 12,
		PropertyGrowth: 25, RentYield: 5,
		CarDepreciation: 8, EVDepreciation: 15, CarInsurance: 2.5, CarLicensing: 3000,
		AsOf: time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC),
	},
}

// BuiltInMarket is the app's rough figures for the country (ISO 3166
// alpha-2), false when it has none.
func BuiltInMarket(country string) (MarketDefaults, bool) {
	m, ok := builtInMarket[country]
	if ok {
		m.BuiltIn = true
	}
	return m, ok
}

// inflationAhead is how many years ahead of this one ExpectedInflation
// averages (the IMF's projections).
const inflationAhead = 4

// ExpectedInflation is the yearly inflation (%) to expect: the average of
// the year's and the next years' figures (the IMF's projections), else the
// latest one before it. False without any.
func ExpectedInflation(rates map[int]float64, year int) (float64, bool) {
	sum, n := 0.0, 0
	for y := year; y <= year+inflationAhead; y++ {
		if v, ok := rates[y]; ok {
			sum += v
			n++
		}
	}
	if n > 0 {
		return sum / float64(n), true
	}
	latest, found := 0, false
	for y := range rates {
		if y < year && (!found || y > latest) {
			latest, found = y, true
		}
	}
	if !found {
		return 0, false
	}
	return rates[latest], true
}

// ExpectedInflationYears are the years (and their inflation, %) that
// ExpectedInflation averages, none when it falls back to a past year.
func ExpectedInflationYears(rates map[int]float64, year int) []InflationPoint {
	var out []InflationPoint
	for y := year; y <= year+inflationAhead; y++ {
		if v, ok := rates[y]; ok {
			out = append(out, InflationPoint{Year: y, Pct: v})
		}
	}
	return out
}

// InflationPoint is a year's inflation (%).
type InflationPoint struct {
	Year int
	Pct  float64
}

// RealRate is a yearly rate (%) after inflation (%): what it earns or costs
// in buying power.
func RealRate(nominal, inflation float64) float64 {
	if math.IsInf(nominal, 1) {
		return nominal
	}
	return ((1+nominal/100)/(1+inflation/100) - 1) * 100
}
