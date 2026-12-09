package models

import (
	"errors"
	"math"
)

// Car is a car weighed by the car cost tool. Prices are in the tool's
// currency, rates percentages.
type Car struct {
	Fuel  TripFuel
	Price float64
	// Per100 is its consumption per 100 km (liters, kWh when electric),
	// EnergyPrice a liter's (a kWh's).
	Per100, EnergyPrice float64
	// Maintenance and Licensing are a year's (the first, growing after),
	// InsurancePct a year's insurance as a share of its value then.
	Maintenance, InsurancePct, Licensing float64
	// DepreciationPct is what it loses of its value a year.
	DepreciationPct float64
	// Upfront is paid once on top of the price (e.g. a home charger).
	Upfront float64
}

// Electric tells it charges rather than fuels.
func (c Car) Electric() bool { return c.Fuel == TripElectric }

// CarCosts is what both cars are weighed over.
type CarCosts struct {
	KmPerYear float64
	Years     int
	// EnergyGrowth is how much fuel and electricity prices rise a year,
	// CostGrowth the other running costs (both % a year).
	EnergyGrowth, CostGrowth float64
	// Discount is what the money could earn instead (% a year): the costs'
	// worth today counts what a pricier car's money would have earned.
	Discount float64
	// Plan finances the cars, nil for cash.
	Plan *InstallmentPlan
}

// CarYear is a year of a car's costs.
type CarYear struct {
	Year int
	// Running is its maintenance, insurance and license fees.
	Energy, Running, Financing, Depreciation float64
	// Value is what it's worth at the year's end.
	Value float64
}

// Total is the year's costs.
func (y CarYear) Total() float64 {
	return y.Energy + y.Running + y.Financing + y.Depreciation
}

// CarTCO is what owning a car costs over the years.
type CarTCO struct {
	Car   Car
	Years []CarYear
	// Energy, Running, Financing and Depreciation are the years' totals.
	Energy, Running, Financing, Depreciation float64
	// Total is everything it costs, Upfront and what it loses of its value
	// included; PerKm by the km driven.
	Total, PerKm float64
	// PV is the money paid out less the resale, worth today at the
	// discount rate: PVDay paid the day it's bought, PVRunning the energy
	// and running costs, PVLoan the loan's payments (and what's owed when
	// sold), less PVResale.
	PV                                 float64
	PVDay, PVRunning, PVLoan, PVResale float64
	// Resale is its value at the end.
	Resale float64
	// Sold is what it has cost by each year's end if sold then (Sold[0]:
	// the day it's bought).
	Sold []float64
}

var (
	ErrCarYears = errors.New("pick how many years to weigh")
	ErrCarPrice = errors.New("fill in the car's price")
)

// TCO works out what owning the car costs.
func (in CarCosts) TCO(c Car) (*CarTCO, error) {
	if in.Years <= 0 || in.Years > 30 {
		return nil, ErrCarYears
	}
	if c.Price <= 0 {
		return nil, ErrCarPrice
	}
	t := &CarTCO{Car: c, Sold: []float64{c.Upfront}}

	var s *InstallmentSchedule
	var loanYears []LoanYear
	if in.Plan != nil {
		var err error
		if s, err = in.Plan.Schedule(c.Price); err != nil {
			return nil, err
		}
		loanYears = s.ByYear()
	}

	r := in.Discount / 100
	disc := func(years float64) float64 { return math.Pow(1+r, years) }
	// Paid on the day: the price (its down payment and fees when financed)
	// and the upfront costs.
	if s != nil {
		t.PVDay = c.Upfront + s.PaidOnDay()
	} else {
		t.PVDay = c.Upfront + c.Price
	}

	keep := 1 - c.DepreciationPct/100
	value := c.Price
	sold := c.Upfront
	for y := 1; y <= in.Years; y++ {
		energyGrow := math.Pow(1+in.EnergyGrowth/100, float64(y-1))
		costGrow := math.Pow(1+in.CostGrowth/100, float64(y-1))
		yr := CarYear{Year: y}
		yr.Energy = in.KmPerYear / 100 * c.Per100 * c.EnergyPrice * energyGrow
		yr.Running = (c.Maintenance+c.Licensing)*costGrow + value*c.InsurancePct/100
		if y <= len(loanYears) {
			yr.Financing = loanYears[y-1].Interest + loanYears[y-1].Fees
		}
		if y == 1 && s != nil {
			yr.Financing += s.UpfrontFees
		}
		end := value * keep
		yr.Depreciation = value - end
		yr.Value = end
		value = end

		t.Energy += yr.Energy
		t.Running += yr.Running
		t.Financing += yr.Financing
		t.Depreciation += yr.Depreciation
		sold += yr.Total()
		t.Sold = append(t.Sold, sold)
		t.Years = append(t.Years, yr)
		// Running costs paid through the year: counted at its middle.
		t.PVRunning += (yr.Energy + yr.Running) / disc(float64(y)-0.5)
	}
	if s != nil {
		rm := math.Pow(1+r, 1.0/12) - 1
		last := in.Years * 12
		for _, row := range s.Rows {
			if row.Month > last {
				break
			}
			t.PVLoan += row.Payment / math.Pow(1+rm, float64(row.Month))
		}
		// Sold with the loan running: what's owed is settled then.
		t.PVLoan += s.OwedAfter(last) / disc(float64(in.Years))
	}
	t.Resale = value
	t.PVResale = value / disc(float64(in.Years))
	t.PV = t.PVDay + t.PVRunning + t.PVLoan - t.PVResale
	t.Total = c.Upfront + t.Energy + t.Running + t.Financing + t.Depreciation
	if km := in.KmPerYear * float64(in.Years); km > 0 {
		t.PerKm = t.Total / km
	}
	return t, nil
}

// CarBreakEven is when the pricier car to buy becomes the cheaper to own:
// the year (fractional) its cost if sold then crosses the other's, false
// when they don't cross.
func CarBreakEven(a, b *CarTCO) (float64, bool) {
	n := min(len(a.Sold), len(b.Sold))
	for i := 1; i < n; i++ {
		d0, d1 := a.Sold[i-1]-b.Sold[i-1], a.Sold[i]-b.Sold[i]
		if d0 == 0 || d0*d1 >= 0 {
			continue
		}
		return float64(i-1) + d0/(d0-d1), true
	}
	return 0, false
}

// BreakEvenEnergyPrice is car a's energy price (a liter or a kWh) at which
// both cost the same in today's money, false when none (0 to 100 times the
// current one).
func (in CarCosts) BreakEvenEnergyPrice(a, b Car) (float64, bool) {
	tb, err := in.TCO(b)
	if err != nil {
		return 0, false
	}
	diff := func(p float64) float64 {
		a := a
		a.EnergyPrice = p
		ta, err := in.TCO(a)
		if err != nil {
			return math.NaN()
		}
		return ta.PV - tb.PV
	}
	lo, hi := 0.0, math.Max(a.EnergyPrice, 1)*100
	if diff(lo) > 0 || diff(hi) < 0 {
		return 0, false
	}
	for range 80 {
		mid := (lo + hi) / 2
		if diff(mid) < 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2, true
}

// BreakEvenKm is the km a year at which both cost the same in today's
// money, false when there's none (a costs are linear in the km).
func (in CarCosts) BreakEvenKm(a, b Car) (float64, bool) {
	diff := func(km float64) (float64, bool) {
		in := in
		in.KmPerYear = km
		ta, errA := in.TCO(a)
		tb, errB := in.TCO(b)
		if errA != nil || errB != nil {
			return 0, false
		}
		return ta.PV - tb.PV, true
	}
	d0, ok0 := diff(0)
	d1, ok1 := diff(10000)
	if !ok0 || !ok1 || d0 == d1 {
		return 0, false
	}
	km := -d0 / (d1 - d0) * 10000
	if km <= 0 || km > 500000 {
		return 0, false
	}
	return km, true
}
