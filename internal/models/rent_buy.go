package models

import (
	"errors"
	"math"
)

// RentBuyIn is a home to buy against renting one like it and investing what
// buying would have taken. Rates are percentages a year, amounts in the
// tool's currency.
type RentBuyIn struct {
	Price float64
	// Plan pays the price off (a developer's installments or a mortgage),
	// nil for cash.
	Plan *InstallmentPlan
	// DeliveryMonths is the wait until the home is handed over: the buyer
	// keeps renting until then.
	DeliveryMonths int
	// DepositPct is the maintenance deposit, a share of the price paid on
	// handover and not got back.
	DepositPct float64
	// UpkeepPct is a year's upkeep as a share of the home's value, once
	// lived in.
	UpkeepPct float64
	// GrowthPct is how much the home's value rises a year.
	GrowthPct float64
	// SellPct is what selling costs, a share of the value then.
	SellPct float64
	// Rent is a month's rent now, RentGrowthPct how much it rises a year.
	Rent, RentGrowthPct float64
	// ReturnPct is what the money not put in the home earns (a deposit's,
	// gold's…).
	ReturnPct float64
	Years     int
	// Inflation deflates the results to today's buying power.
	Inflation float64
}

// RentBuyYear is where both stand at a year's end (Year 0: the day it's
// bought), if the home were sold then.
type RentBuyYear struct {
	Year int
	// Buyer is the home's value less selling costs and what's owed, plus
	// what the buyer invested; Renter what the renter invested.
	Buyer, Renter float64
	// BuyerReal and RenterReal are in today's buying power.
	BuyerReal, RenterReal float64
	Value, Owed           float64
	// BuyerInvested is the buyer's investments (when renting costs more
	// than owning).
	BuyerInvested float64
}

// RentBuy is buying against renting worked out.
type RentBuy struct {
	In    RentBuyIn
	Years []RentBuyYear
	// Start is what both have on the day: what buying takes then (the down
	// payment, fees, the price when cash), the renter investing it.
	Start float64
	// Rent is the rent paid by the renter, BuyerRent by the buyer until
	// handover; Installments the plan's payments, Deposit and Upkeep.
	Rent, BuyerRent, Installments, Deposit, Upkeep float64
	// Crossover is when the buyer gets ahead (fractional years), when
	// HasCrossover.
	Crossover    float64
	HasCrossover bool
}

// End is where both stand at the end.
func (r *RentBuy) End() RentBuyYear { return r.Years[len(r.Years)-1] }

var (
	ErrRentBuyYears = errors.New("pick 1 to 40 years")
	ErrRentBuyPrice = errors.New("fill in the home's price and the rent")
)

// Compute works both out month by month. Each month, whoever pays out less
// invests the difference at the return rate, so both spend the same: the
// renter starts with what buying takes on the day invested.
func (in RentBuyIn) Compute() (*RentBuy, error) {
	if in.Years <= 0 || in.Years > 40 {
		return nil, ErrRentBuyYears
	}
	if in.Price <= 0 || in.Rent <= 0 {
		return nil, ErrRentBuyPrice
	}
	var s *InstallmentSchedule
	payments := map[int]float64{}
	if in.Plan != nil {
		var err error
		if s, err = in.Plan.Schedule(in.Price); err != nil {
			return nil, err
		}
		for _, row := range s.Rows {
			payments[row.Month] += row.Payment
		}
	}

	monthly := func(yearlyPct float64) float64 { return math.Pow(1+yearlyPct/100, 1.0/12) - 1 }
	ret, grow, infl := monthly(in.ReturnPct), monthly(in.GrowthPct), monthly(in.Inflation)
	deposit := in.Price * in.DepositPct / 100

	res := &RentBuy{In: in}
	if s != nil {
		res.Start = s.PaidOnDay()
	} else {
		res.Start = in.Price
	}
	if in.DeliveryMonths == 0 {
		res.Start += deposit
		res.Deposit = deposit
	}

	value := in.Price
	renter, buyer := res.Start, 0.0
	owed := func(m int) float64 {
		if s == nil {
			return 0
		}
		return s.OwedAfter(m)
	}
	snap := func(year, m int) {
		o := owed(m)
		y := RentBuyYear{
			Year: year, Value: value, Owed: o, BuyerInvested: buyer,
			Buyer:  value*(1-in.SellPct/100) - o + buyer,
			Renter: renter,
		}
		deflate := math.Pow(1+infl, float64(m))
		y.BuyerReal, y.RenterReal = y.Buyer/deflate, y.Renter/deflate
		res.Years = append(res.Years, y)
	}
	snap(0, 0)

	months := in.Years * 12
	for m := 1; m <= months; m++ {
		rent := in.Rent * math.Pow(1+in.RentGrowthPct/100, float64((m-1)/12))
		renter *= 1 + ret
		buyer *= 1 + ret
		value *= 1 + grow

		buyOut := payments[m]
		res.Installments += payments[m]
		if m <= in.DeliveryMonths {
			buyOut += rent
			res.BuyerRent += rent
		} else {
			up := value * in.UpkeepPct / 100 / 12
			buyOut += up
			res.Upkeep += up
		}
		if m == in.DeliveryMonths && deposit > 0 {
			buyOut += deposit
			res.Deposit += deposit
		}
		res.Rent += rent

		// Whoever pays less invests the difference.
		if d := buyOut - rent; d > 0 {
			renter += d
		} else {
			buyer -= d
		}
		if m%12 == 0 {
			snap(m/12, m)
		}
	}

	for i := 1; i < len(res.Years); i++ {
		a, b := res.Years[i-1], res.Years[i]
		d0, d1 := a.Buyer-a.Renter, b.Buyer-b.Renter
		if d0 < 0 && d1 >= 0 {
			res.Crossover, res.HasCrossover = float64(a.Year)+(-d0)/(d1-d0), true
			break
		}
	}
	return res, nil
}

// BreakEvenGrowth is how much the home's value must rise a year (%) for
// buying to end level with renting, false when no rate from -50% to 200%
// does.
func (in RentBuyIn) BreakEvenGrowth() (float64, bool) {
	diff := func(g float64) (float64, bool) {
		in := in
		in.GrowthPct = g
		r, err := in.Compute()
		if err != nil {
			return 0, false
		}
		e := r.End()
		return e.Buyer - e.Renter, true
	}
	lo, hi := -50.0, 200.0
	dlo, ok1 := diff(lo)
	dhi, ok2 := diff(hi)
	if !ok1 || !ok2 || dlo > 0 || dhi < 0 {
		return 0, false
	}
	for range 80 {
		mid := (lo + hi) / 2
		d, _ := diff(mid)
		if d < 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2, true
}
