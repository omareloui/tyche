package models_test

import (
	"testing"

	"github.com/omareloui/tyche/internal/models"
)

func flat10(t *testing.T) *models.InstallmentSchedule {
	t.Helper()
	s, err := models.InstallmentPlan{Strategy: models.StrategyFlat, Months: 60, Rate: 10}.Schedule(100000)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFlatRateTrueAPR(t *testing.T) {
	// Flat 10% over 5 years: 2,500 a month, 50,000 of interest, about 18.8%
	// a year in effect.
	s := flat10(t)
	if !approx(s.FirstPayment(), 2500, 0.01) || !approx(s.TotalInterest, 50000, 0.01) {
		t.Fatalf("payment %v, interest %v", s.FirstPayment(), s.TotalInterest)
	}
	if !approx(s.APR, 18.8, 0.15) {
		t.Errorf("APR = %v, want ≈ 18.8", s.APR)
	}
	// And back: the effective rate quoted flat is the flat rate.
	if f := models.EquivalentFlat(s.APR, 60); !approx(f, 10, 0.01) {
		t.Errorf("EquivalentFlat = %v, want 10", f)
	}
}

func TestZeroRatePlanHasNoAPR(t *testing.T) {
	s, err := models.InstallmentPlan{Strategy: models.StrategyKnownAmount, Months: 10}.Schedule(10000)
	if err != nil {
		t.Fatal(err)
	}
	if s.APR != 0 {
		t.Errorf("APR = %v", s.APR)
	}
	res := s.WithPrepay(models.Prepay{LumpSum: 5000, LumpMonth: 2})
	if res.Months != 5 || !approx(res.TotalInterest, 0, 0.001) || !approx(res.Saved, 0, 0.01) {
		t.Errorf("months %d, interest %v, saved %v", res.Months, res.TotalInterest, res.Saved)
	}
}

func TestWithPrepay(t *testing.T) {
	t.Run("nothing early is the plan", func(t *testing.T) {
		for _, plan := range []models.InstallmentPlan{
			{Strategy: models.StrategyFlat, Months: 60, Rate: 10},
			{Strategy: models.StrategyReducing, Months: 24, Rate: 20, MonthlyFee: 50},
			{Strategy: models.StrategyDecreasing, Months: 12, Rate: 12},
			{Strategy: models.StrategyReducing, Months: 12, Rate: 12, GraceMonths: 3},
		} {
			s, err := plan.Schedule(100000)
			if err != nil {
				t.Fatal(err)
			}
			res := s.WithPrepay(models.Prepay{})
			// A reducing plan's grace months add their interest to the
			// balance, out of its TotalInterest: it's counted here.
			interestOK := approx(res.TotalInterest, s.TotalInterest, 0.05) || (plan.GraceMonths > 0 && res.TotalInterest > s.TotalInterest)
			if res.MonthsSaved != 0 || !approx(res.TotalPaid, s.TotalPaid, 0.05) || !interestOK {
				t.Errorf("%v: saved %d months, paid %v (plan %v), interest %v (plan %v)",
					plan.Strategy, res.MonthsSaved, res.TotalPaid, s.TotalPaid, res.TotalInterest, s.TotalInterest)
			}
		}
	})

	t.Run("a lump sum shortens a flat loan", func(t *testing.T) {
		s := flat10(t)
		res := s.WithPrepay(models.Prepay{LumpSum: 30000, LumpMonth: 12, PenaltyPct: 2})
		if res.MonthsSaved <= 0 || res.Saved <= 0 || res.TotalInterest >= s.TotalInterest {
			t.Errorf("saved %d months, %v, interest %v", res.MonthsSaved, res.Saved, res.TotalInterest)
		}
		if !approx(res.Penalties, 600, 0.01) {
			t.Errorf("penalties = %v", res.Penalties)
		}
		if l := res.Rows[len(res.Rows)-1].Left; !approx(l, 0, 0.01) {
			t.Errorf("left = %v", l)
		}
	})

	t.Run("paying it all off at once", func(t *testing.T) {
		s := flat10(t)
		res := s.WithPrepay(models.Prepay{LumpSum: 1e9, LumpMonth: 1})
		if res.Months != 1 || res.MonthsSaved != 59 {
			t.Errorf("months %d, saved %d", res.Months, res.MonthsSaved)
		}
		// A month of the true rate, not the flat interest left.
		if res.TotalInterest > 1600 {
			t.Errorf("interest = %v", res.TotalInterest)
		}
	})

	t.Run("an extra amount a month", func(t *testing.T) {
		s, err := models.InstallmentPlan{Strategy: models.StrategyReducing, Months: 120, Rate: 24}.Schedule(1000000)
		if err != nil {
			t.Fatal(err)
		}
		res := s.WithPrepay(models.Prepay{ExtraMonthly: 5000})
		if res.MonthsSaved < 24 || res.Saved <= 0 {
			t.Errorf("saved %d months, %v", res.MonthsSaved, res.Saved)
		}
	})
}

func TestLoanByYear(t *testing.T) {
	s, err := models.InstallmentPlan{Strategy: models.StrategyReducing, Months: 30, Rate: 12, GraceMonths: 12}.Schedule(100000)
	if err != nil {
		t.Fatal(err)
	}
	ys := s.ByYear()
	if len(ys) != 4 {
		t.Fatalf("years = %d", len(ys))
	}
	if ys[0].Total() != 0 || ys[0].Left != s.Financed {
		t.Errorf("grace year = %+v", ys[0])
	}
	sum := 0.0
	for _, y := range ys {
		sum += y.Total()
	}
	if !approx(sum, s.TotalPaid, 0.01) || !approx(ys[3].Left, 0, 0.01) {
		t.Errorf("sum %v (paid %v), last left %v", sum, s.TotalPaid, ys[3].Left)
	}
}

func TestPresentValue(t *testing.T) {
	s := flat10(t)
	// At 0% it's what's paid; at the plan's own rate it's the price.
	if !approx(s.PresentValue(0), s.TotalPaid, 0.01) {
		t.Errorf("PV(0) = %v", s.PresentValue(0))
	}
	if !approx(s.PresentValue(s.APR), 100000, 1) {
		t.Errorf("PV(APR) = %v", s.PresentValue(s.APR))
	}
	// A deposit paying more than the loan costs: financing is cheaper.
	if s.PresentValue(25) >= 100000 {
		t.Errorf("PV(25) = %v", s.PresentValue(25))
	}
}

func TestExpectedInflation(t *testing.T) {
	rates := map[int]float64{2024: 30, 2025: 20, 2026: 14, 2027: 12, 2028: 10}
	if v, ok := models.ExpectedInflation(rates, 2026); !ok || !approx(v, 12, 0.001) {
		t.Errorf("ExpectedInflation = %v, %v", v, ok)
	}
	if v, ok := models.ExpectedInflation(rates, 2030); !ok || v != 10 {
		t.Errorf("after the data = %v, %v", v, ok)
	}
	if _, ok := models.ExpectedInflation(nil, 2026); ok {
		t.Error("no data is ok")
	}
	if r := models.RealRate(21, 10); !approx(r, 10, 0.001) {
		t.Errorf("RealRate = %v", r)
	}
}
