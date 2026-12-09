package models_test

import (
	"errors"
	"testing"

	"github.com/omareloui/tyche/internal/models"
)

func petrolCar() models.Car {
	return models.Car{
		Fuel: models.TripPetrol, Price: 1000000, Per100: 7.5, EnergyPrice: 20,
		Maintenance: 15000, InsurancePct: 2.5, Licensing: 3000, DepreciationPct: 8,
	}
}

func evCar() models.Car {
	return models.Car{
		Fuel: models.TripElectric, Price: 1400000, Per100: 17, EnergyPrice: 2.5,
		Maintenance: 5000, InsurancePct: 2.5, Licensing: 3000, DepreciationPct: 12, Upfront: 40000,
	}
}

func TestCarTCOSimple(t *testing.T) {
	in := models.CarCosts{KmPerYear: 10000, Years: 1}
	c := models.Car{Fuel: models.TripPetrol, Price: 100000, Per100: 10, EnergyPrice: 2, Maintenance: 1000, DepreciationPct: 10, Upfront: 500}
	tco, err := in.TCO(c)
	if err != nil {
		t.Fatal(err)
	}
	if !approx(tco.Energy, 2000, 1e-9) || !approx(tco.Running, 1000, 1e-9) || !approx(tco.Depreciation, 10000, 1e-9) {
		t.Errorf("energy %v, running %v, depreciation %v", tco.Energy, tco.Running, tco.Depreciation)
	}
	if !approx(tco.Total, 13500, 1e-9) || !approx(tco.PerKm, 1.35, 1e-9) || !approx(tco.Resale, 90000, 1e-9) {
		t.Errorf("total %v, per km %v, resale %v", tco.Total, tco.PerKm, tco.Resale)
	}
	if len(tco.Sold) != 2 || tco.Sold[0] != 500 || !approx(tco.Sold[1], 13500, 1e-9) {
		t.Errorf("sold = %v", tco.Sold)
	}

	if _, err := (models.CarCosts{KmPerYear: 1, Years: 0}).TCO(c); !errors.Is(err, models.ErrCarYears) {
		t.Errorf("no years: %v", err)
	}
	if _, err := in.TCO(models.Car{}); !errors.Is(err, models.ErrCarPrice) {
		t.Errorf("no price: %v", err)
	}
}

func TestCarTCOToday(t *testing.T) {
	// Without a discount, today's money is the total: cash, a loan paid
	// within the years, and one still running when sold.
	for name, plan := range map[string]*models.InstallmentPlan{
		"cash":          nil,
		"short loan":    {Strategy: models.StrategyFlat, Months: 24, Rate: 12, DownPayment: 20, DownPaymentPct: true, AdminFee: 1, AdminFeePct: true},
		"loan sold off": {Strategy: models.StrategyReducing, Months: 84, Rate: 20, DownPayment: 300000},
	} {
		in := models.CarCosts{KmPerYear: 15000, Years: 5, EnergyGrowth: 15, CostGrowth: 12, Plan: plan}
		tco, err := in.TCO(petrolCar())
		if err != nil {
			t.Fatal(err)
		}
		if !approx(tco.PV, tco.Total, 1) {
			t.Errorf("%s: PV %v, total %v", name, tco.PV, tco.Total)
		}
		if parts := tco.PVDay + tco.PVRunning + tco.PVLoan - tco.PVResale; !approx(parts, tco.PV, 1e-6) || !approx(tco.PVResale, tco.Resale, 1e-6) {
			t.Errorf("%s: parts %v, PV %v", name, parts, tco.PV)
		}
		if (plan == nil) != (tco.Financing == 0) {
			t.Errorf("%s: financing %v", name, tco.Financing)
		}
	}

	// A discount makes the later costs worth less, the resale too.
	in := models.CarCosts{KmPerYear: 15000, Years: 5, Discount: 20}
	tco, _ := in.TCO(petrolCar())
	if tco.PV <= 0 || approx(tco.PV, tco.Total, 1) {
		t.Errorf("discounted PV %v, total %v", tco.PV, tco.Total)
	}
}

func TestCarSameCars(t *testing.T) {
	in := models.CarCosts{KmPerYear: 15000, Years: 5, Discount: 18}
	a, _ := in.TCO(petrolCar())
	b, _ := in.TCO(petrolCar())
	if a.Total != b.Total || a.PV != b.PV {
		t.Errorf("totals %v %v", a.Total, b.Total)
	}
	if _, ok := models.CarBreakEven(a, b); ok {
		t.Error("identical cars cross")
	}
}

func TestCarBreakEvens(t *testing.T) {
	in := models.CarCosts{KmPerYear: 25000, Years: 8, EnergyGrowth: 10, CostGrowth: 10, Discount: 15}
	p, e := petrolCar(), evCar()

	// The EV costs more if sold early, less later: they cross.
	tp, _ := in.TCO(p)
	te, _ := in.TCO(e)
	if y, ok := models.CarBreakEven(te, tp); ok && (y <= 0 || y > 8) {
		t.Errorf("break even year %v", y)
	}

	// At the break even petrol price, both cost the same today.
	price, ok := in.BreakEvenEnergyPrice(p, e)
	if !ok {
		t.Fatal("no break even petrol price")
	}
	p2 := p
	p2.EnergyPrice = price
	tp2, _ := in.TCO(p2)
	if !approx(tp2.PV, te.PV, 1) {
		t.Errorf("at %v: petrol %v, EV %v", price, tp2.PV, te.PV)
	}

	km, ok := in.BreakEvenKm(p, e)
	if !ok {
		t.Fatal("no break even km")
	}
	in2 := in
	in2.KmPerYear = km
	tp3, _ := in2.TCO(p)
	te3, _ := in2.TCO(e)
	if !approx(tp3.PV, te3.PV, 1) {
		t.Errorf("at %v km: petrol %v, EV %v", km, tp3.PV, te3.PV)
	}
}
