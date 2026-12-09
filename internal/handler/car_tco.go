package handler

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/formatters"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/web/views"
)

const (
	carDefaultKm     = 15000
	carDefaultYears  = 5
	carDefaultMonths = 60
	carDefaultDown   = 20
	// carDefaultFlat is a car loan's flat rate when the market's is unknown.
	carDefaultFlat = 12
)

// carLocal are rough local amounts by fuel (a car's price, a year's
// maintenance, upfront extras), in the market's currency: only for Egypt,
// like the built in market numbers.
var carLocal = map[string]map[models.TripFuel][3]float64{
	"EGP": {
		models.TripPetrol:   {1300000, 15000, 0},
		models.TripDiesel:   {1500000, 16000, 0},
		models.TripHybrid:   {1600000, 13000, 0},
		models.TripElectric: {1700000, 6000, 40000},
	},
}

// CarTool is the car cost calculator, its form filled from the query
// string, else a petrol car against an electric one on the market's numbers.
func (h Handler) CarTool(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	b, err := h.repo.GetBalances(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.carData(ctx, r.URL.Query())
	if err != nil {
		return nil, err
	}
	return views.CarTool(getClaims(ctx), b, d), nil
}

// CarToolResult is the calculator's result, worked out on every change of
// the form, keeping the form in the page's url.
func (h Handler) CarToolResult(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	v := r.URL.Query()
	d, err := h.carData(r.Context(), v)
	if err != nil {
		return nil, err
	}
	w.Header().Set("HX-Replace-Url", views.CarURL(v))
	return views.CarResult(d), nil
}

// CarToolHow is how the calculator's result is worked out, in a drawer,
// with the form's numbers.
func (h Handler) CarToolHow(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	d, err := h.carData(r.Context(), r.URL.Query())
	if err != nil {
		return nil, err
	}
	return views.CarHow(d), nil
}

// carFuelDefaults are a car's values by fuel when left empty: the market's
// numbers, its local amounts only when they're in the user's currency.
func carFuelDefaults(m *models.MarketDefaults, cur string) map[models.TripFuel]models.Car {
	out := map[models.TripFuel]models.Car{}
	local := m != nil && strings.EqualFold(m.Currency, cur)
	for _, f := range models.TripFuels {
		c := models.Car{Fuel: f.Fuel, Per100: f.Per100}
		if m != nil {
			c.InsurancePct = m.CarInsurance
			c.DepreciationPct = m.CarDepreciation
			if f.Fuel == models.TripElectric {
				c.DepreciationPct = m.EVDepreciation
			}
		}
		if local {
			c.Licensing = m.CarLicensing
			switch f.Fuel {
			case models.TripElectric:
				c.EnergyPrice = m.KWhHome
			case models.TripDiesel:
				c.EnergyPrice = m.Diesel
			default:
				c.EnergyPrice = m.Petrol
			}
			if l, ok := carLocal[strings.ToUpper(cur)][f.Fuel]; ok {
				c.Price, c.Maintenance, c.Upfront = l[0], l[1], l[2]
			}
		}
		out[f.Fuel] = c
	}
	return out
}

// carPlaceholders are the defaults as the form shows them.
func carPlaceholders(defs map[models.TripFuel]models.Car) map[string]map[string]string {
	money := func(v float64) string {
		if v <= 0 {
			return ""
		}
		return formatters.FormatNum(v)
	}
	pct := func(v float64) string {
		if v <= 0 {
			return ""
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	out := map[string]map[string]string{}
	for f, c := range defs {
		out[string(f)] = map[string]string{
			"price": money(c.Price), "per100": pct(c.Per100), "energy": money(c.EnergyPrice), "maint": money(c.Maintenance),
			"ins": pct(c.InsurancePct), "lic": money(c.Licensing), "dep": pct(c.DepreciationPct), "upfront": money(c.Upfront),
		}
	}
	return out
}

func carFuelLabel(f models.TripFuel) string {
	for _, tf := range models.TripFuels {
		if tf.Fuel == f {
			return tf.Label
		}
	}
	return "Petrol"
}

// carData works the calculator out of the query, empty fields at their
// defaults.
func (h Handler) carData(ctx context.Context, v url.Values) (*views.CarData, error) {
	today := h.userToday(ctx)
	market, err := h.marketInfo(ctx, today)
	if err != nil {
		return nil, err
	}
	d := &views.CarData{Values: v, Market: market}
	if claims := getClaims(ctx); claims != nil {
		d.Cur = claims.DefaultCurrency
	}

	roundPct := func(x float64) float64 { return math.Round(x*10) / 10 }
	infl := 0.0
	if market.HasInflation {
		infl = roundPct(market.Inflation)
	}
	cd, _ := market.CD1y()
	flat := float64(carDefaultFlat)
	if market.M != nil && market.M.CarLoanFlat > 0 {
		flat = market.M.CarLoanFlat
	}
	pctStr := func(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }
	d.Defaults = map[string]string{
		"km": formatters.FormatNum(carDefaultKm), "years": strconv.Itoa(carDefaultYears),
		"egrowth": pctStr(infl), "cgrowth": pctStr(infl), "opp": pctStr(cd),
		"fin_rate": pctStr(flat), "fin_months": strconv.Itoa(carDefaultMonths), "fin_down": strconv.Itoa(carDefaultDown),
	}
	defs := carFuelDefaults(market.M, d.Cur.String)
	d.FuelDefaults = carPlaceholders(defs)

	bad := false
	num := func(s string, def float64) float64 {
		if strings.TrimSpace(s) == "" {
			return def
		}
		x, err := parseFloatIfExists(s)
		if err != nil {
			bad = true
		}
		return x
	}

	in := models.CarCosts{
		KmPerYear:    num(v.Get("km"), carDefaultKm),
		Years:        int(num(v.Get("years"), carDefaultYears)),
		EnergyGrowth: num(v.Get("egrowth"), infl),
		CostGrowth:   num(v.Get("cgrowth"), infl),
		Discount:     num(v.Get("opp"), cd),
	}
	if parseBoolean(v.Get("financed")) {
		in.Plan = &models.InstallmentPlan{
			Strategy:    models.StrategyFlat,
			Rate:        num(v.Get("fin_rate"), flat),
			Months:      int(num(v.Get("fin_months"), carDefaultMonths)),
			DownPayment: num(v.Get("fin_down"), carDefaultDown), DownPaymentPct: true,
		}
	}

	var cars [2]models.Car
	for i, side := range views.CarSides {
		f := models.TripFuel(v.Get(side + "_fuel"))
		if _, ok := defs[f]; !ok {
			f = models.TripPetrol
			if i == 1 {
				f = models.TripElectric
			}
		}
		def := defs[f]
		get := func(k string) string { return v.Get(side + "_" + k) }
		cars[i] = models.Car{
			Fuel: f, Price: num(get("price"), def.Price), Per100: num(get("per100"), def.Per100),
			EnergyPrice: num(get("energy"), def.EnergyPrice), Maintenance: num(get("maint"), def.Maintenance),
			InsurancePct: num(get("ins"), def.InsurancePct), Licensing: num(get("lic"), def.Licensing),
			DepreciationPct: num(get("dep"), def.DepreciationPct), Upfront: num(get("upfront"), def.Upfront),
		}
		d.Names[i] = strings.TrimSpace(get("name"))
		if d.Names[i] == "" {
			d.Names[i] = carFuelLabel(f) + " car"
		}
	}
	if d.Names[0] == d.Names[1] {
		d.Names[0], d.Names[1] = d.Names[0]+" A", d.Names[1]+" B"
	}
	d.In = in

	switch {
	case bad:
		d.Error = "Check the numbers, some aren't valid."
		return d, nil
	case in.Years <= 0 || in.Years > 30:
		d.Error = "Pick 1 to 30 years."
		return d, nil
	case in.KmPerYear <= 0:
		d.Hint = "Fill in how many km a year you drive."
		return d, nil
	case in.Plan != nil && (in.Plan.Months <= 0 || in.Plan.Rate > 100 || in.Plan.DownPayment > 100):
		d.Error = "Check the loan: its months, rate (up to 100%) and down payment (up to 100%)."
		return d, nil
	}
	for i, c := range cars {
		var missing []string
		if c.Price <= 0 {
			missing = append(missing, "price")
		}
		if c.Per100 <= 0 {
			missing = append(missing, "consumption")
		}
		if c.EnergyPrice <= 0 {
			missing = append(missing, "energy price")
		}
		if len(missing) > 0 {
			d.Hint = fmt.Sprintf("Fill in the %s of %s.", strings.Join(missing, " and "), d.Names[i])
			return d, nil
		}
		if c.DepreciationPct > 100 || c.InsurancePct > 100 {
			d.Error = "A car can't lose or cost in insurance more than 100% of its value."
			return d, nil
		}
	}
	for i, c := range cars {
		if d.Cars[i], err = in.TCO(c); err != nil {
			d.Error = err.Error()
			d.Cars = [2]*models.CarTCO{}
			return d, nil
		}
	}
	d.BreakEven, d.HasBreakEven = models.CarBreakEven(d.Cars[0], d.Cars[1])
	d.Sensitivity = carSensitivity(d, in, cars)
	return d, nil
}

// carSensitivity says what would flip the verdict: the fuel price against
// an electric car, and the km a year.
func carSensitivity(d *views.CarData, in models.CarCosts, cars [2]models.Car) []string {
	var out []string
	if cars[0].Electric() != cars[1].Electric() {
		e, o := 1, 0
		if cars[0].Electric() {
			e, o = 0, 1
		}
		if p, ok := in.BreakEvenEnergyPrice(cars[o], cars[e]); ok {
			unit := "a liter"
			cheaper := d.Cars[e].PV < d.Cars[o].PV
			fuel := strings.ToLower(carFuelLabel(cars[o].Fuel))
			if cheaper {
				out = append(out, fmt.Sprintf("%s stays the cheaper one unless %s drops below %s %s (%s now).",
					d.Names[e], fuel, d.Cur.Format(p), unit, d.Cur.Format(cars[o].EnergyPrice)))
			} else {
				out = append(out, fmt.Sprintf("%s becomes the cheaper one once %s costs over %s %s (%s now).",
					d.Names[e], fuel, d.Cur.Format(p), unit, d.Cur.Format(cars[o].EnergyPrice)))
			}
		}
	}
	if km, ok := in.BreakEvenKm(cars[0], cars[1]); ok && km >= 1000 && km <= 200000 {
		more := in
		more.KmPerYear = km * 2
		a, errA := more.TCO(cars[0])
		b, errB := more.TCO(cars[1])
		if errA == nil && errB == nil {
			high, low := 0, 1
			if b.PV < a.PV {
				high, low = 1, 0
			}
			out = append(out, fmt.Sprintf("Driving over %s km a year, %s is the cheaper one; under it, %s.",
				formatters.FormatNum(math.Round(km/100)*100), d.Names[high], d.Names[low]))
		}
	}
	return out
}
