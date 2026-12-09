package models_test

import (
	"errors"
	"math"
	"testing"

	"github.com/omareloui/tyche/internal/models"
)

func TestRentBuyRentsSaved(t *testing.T) {
	// Cash, the home growing as fast as the money: the buyer is ahead by
	// the rents not paid, invested.
	in := models.RentBuyIn{Price: 1000000, Rent: 5000, GrowthPct: 12, ReturnPct: 12, Years: 3}
	r, err := in.Compute()
	if err != nil {
		t.Fatal(err)
	}
	m := math.Pow(1.12, 1.0/12) - 1
	fv := 0.0
	for k := 1; k <= 36; k++ {
		fv += 5000 * math.Pow(1+m, float64(36-k))
	}
	e := r.End()
	if !approx(e.Buyer-e.Renter, fv, 0.01) || !approx(e.Renter, 1000000*math.Pow(1.12, 3), 0.01) {
		t.Errorf("buyer %v, renter %v, lead %v want %v", e.Buyer, e.Renter, e.Buyer-e.Renter, fv)
	}
	if len(r.Years) != 4 || r.Years[0].Buyer != 1000000 || r.Start != 1000000 || !approx(r.Rent, 180000, 0.01) {
		t.Errorf("years %d, start %v, rent %v", len(r.Years), r.Start, r.Rent)
	}
}

func TestRentBuyDelivery(t *testing.T) {
	// Renting on until the handover, then the deposit: nothing grows.
	in := models.RentBuyIn{Price: 1000000, Rent: 1000, DeliveryMonths: 12, DepositPct: 10, Years: 2}
	r, err := in.Compute()
	if err != nil {
		t.Fatal(err)
	}
	e := r.End()
	// The buyer saves the second year's rent; the renter invested the deposit.
	if !approx(e.Buyer, 1000000+12000, 0.01) || !approx(e.Renter, 1000000+100000, 0.01) {
		t.Errorf("buyer %v, renter %v", e.Buyer, e.Renter)
	}
	if !approx(r.BuyerRent, 12000, 0.01) || !approx(r.Deposit, 100000, 0.01) {
		t.Errorf("buyer rent %v, deposit %v", r.BuyerRent, r.Deposit)
	}
}

func TestRentBuyDeveloperPlan(t *testing.T) {
	// 10% down, the rest over 10 years at 0%: what's owed is what's left.
	plan := &models.InstallmentPlan{Strategy: models.StrategyKnownAmount, Months: 120, DownPayment: 10, DownPaymentPct: true}
	in := models.RentBuyIn{Price: 1200000, Plan: plan, Rent: 8000, Years: 2}
	r, err := in.Compute()
	if err != nil {
		t.Fatal(err)
	}
	if r.Start != 120000 || !approx(r.Years[1].Owed, 1080000-12*9000, 0.01) {
		t.Errorf("start %v, owed after a year %v", r.Start, r.Years[1].Owed)
	}
	// The installments (9,000) are more than the rent: the renter invests
	// the 1,000 a month difference.
	if !approx(r.End().Renter, 120000+24*1000, 0.01) || !approx(r.Installments, 24*9000, 0.01) {
		t.Errorf("renter %v, installments %v", r.End().Renter, r.Installments)
	}
}

func TestRentBuyBreakEvenAndCrossover(t *testing.T) {
	in := models.RentBuyIn{
		Price: 3000000, Rent: 12000, RentGrowthPct: 10, GrowthPct: 15, ReturnPct: 18, SellPct: 3,
		UpkeepPct: 0.5, DepositPct: 8, Years: 15, Inflation: 12,
		Plan: &models.InstallmentPlan{Strategy: models.StrategyKnownAmount, Months: 96, DownPayment: 10, DownPaymentPct: true},
	}
	g, ok := in.BreakEvenGrowth()
	if !ok {
		t.Fatal("no break even growth")
	}
	in2 := in
	in2.GrowthPct = g
	r, _ := in2.Compute()
	if e := r.End(); !approx(e.Buyer, e.Renter, 1) {
		t.Errorf("at %v%%: buyer %v, renter %v", g, e.Buyer, e.Renter)
	}

	// Growing faster than that, the buyer gets ahead at some point.
	in3 := in
	in3.GrowthPct = g + 5
	r, _ = in3.Compute()
	if e := r.End(); e.Buyer <= e.Renter {
		t.Errorf("faster growth: buyer %v, renter %v", e.Buyer, e.Renter)
	}
	if r.Years[0].Buyer < r.Years[0].Renter && (!r.HasCrossover || r.Crossover <= 0 || r.Crossover > 15) {
		t.Errorf("crossover %v %v", r.Crossover, r.HasCrossover)
	}
	// Real terms are smaller with inflation.
	if e := r.End(); e.BuyerReal >= e.Buyer {
		t.Errorf("real %v, nominal %v", e.BuyerReal, e.Buyer)
	}
}

func TestRentBuyErrors(t *testing.T) {
	if _, err := (models.RentBuyIn{Price: 1, Rent: 1}).Compute(); !errors.Is(err, models.ErrRentBuyYears) {
		t.Errorf("no years: %v", err)
	}
	if _, err := (models.RentBuyIn{Price: 1, Years: 5}).Compute(); !errors.Is(err, models.ErrRentBuyPrice) {
		t.Errorf("no rent: %v", err)
	}
}
