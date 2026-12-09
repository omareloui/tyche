package models

import "math"

// Prepay is paying a loan off early: an extra amount with every payment
// and/or a lump sum on a month (counted from the purchase), each charged a
// penalty (a percentage of what's paid early).
type Prepay struct {
	ExtraMonthly float64
	LumpSum      float64
	LumpMonth    int
	PenaltyPct   float64
}

// Any tells something is paid early.
func (p Prepay) Any() bool {
	return p.ExtraMonthly > 0 || (p.LumpSum > 0 && p.LumpMonth > 0)
}

// PrepayResult is a schedule paid off early.
type PrepayResult struct {
	Rows []InstallmentRow
	// TotalPaid is everything paid, on the day and the penalties included.
	TotalPaid, TotalInterest, TotalFees, Penalties float64
	// Months is the last payment's month, MonthsSaved how much sooner than
	// the plan's it is.
	Months, MonthsSaved int
	// Saved is what's paid less than by the plan.
	Saved float64
}

// costRate is the monthly rate the plan's payments (fees aside) pay the
// financed amount back at: its own for reducing plans, the true one hidden
// by a flat or known amount plan.
func (s *InstallmentSchedule) costRate() float64 {
	if s.TotalInterest <= 0.005 || s.Financed <= 0 {
		return 0
	}
	worth := func(r float64) float64 {
		v := 0.0
		for _, row := range s.Rows {
			v += (row.Principal + row.Interest) / math.Pow(1+r, float64(row.Month))
		}
		return v
	}
	lo, hi := 0.0, 1.0
	if worth(hi) > s.Financed {
		return hi
	}
	for range 100 {
		mid := (lo + hi) / 2
		if worth(mid) > s.Financed {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// WithPrepay works the plan out paid off early. What's owed on a month is
// the payments left worth at the plan's true rate (the actuarial way: the
// interest not yet run is waived, flat plans included); the monthly
// payment stays, the loan ends sooner.
func (s *InstallmentSchedule) WithPrepay(p Prepay) *PrepayResult {
	res := &PrepayResult{}
	if len(s.Rows) == 0 {
		return res
	}
	r := s.costRate()
	rows := make(map[int]InstallmentRow, len(s.Rows))
	last := 0
	for _, row := range s.Rows {
		rows[row.Month] = row
		last = max(last, row.Month)
	}

	left := s.Financed
	paid := 0.0
	for m := 1; m <= last && left > 0.005; m++ {
		interest := left * r
		left += interest
		res.TotalInterest += interest

		row, due := rows[m]
		early := 0.0
		if due {
			early = p.ExtraMonthly
		}
		if p.LumpMonth == m {
			early += p.LumpSum
		}
		if !due && early == 0 {
			continue
		}

		core := 0.0
		if due {
			core = min(row.Principal+row.Interest, left)
		}
		left -= core
		early = min(early, left)
		left -= early
		penalty := early * p.PenaltyPct / 100

		out := InstallmentRow{Month: m, Interest: interest, Principal: core + early - interest, Left: math.Max(0, left)}
		if due {
			out.Fees = row.Fees
		}
		out.Payment = core + early + out.Fees + penalty
		res.TotalFees += out.Fees
		res.Penalties += penalty
		paid += out.Payment
		res.Rows = append(res.Rows, out)
		res.Months = m
	}

	res.TotalFees += s.UpfrontFees
	res.TotalPaid = paid + s.DownPayment + s.UpfrontFees
	res.MonthsSaved = max(last-res.Months, 0)
	res.Saved = s.TotalPaid - res.TotalPaid
	return res
}

// OwedAfter is what settles the plan right after its payment of month m:
// the payments left (fees aside) worth then at its true rate, the interest
// not run yet waived.
func (s *InstallmentSchedule) OwedAfter(m int) float64 {
	r := s.costRate()
	owed := 0.0
	for _, row := range s.Rows {
		if row.Month > m {
			owed += (row.Principal + row.Interest) / math.Pow(1+r, float64(row.Month-m))
		}
	}
	return owed
}

// LoanYear is a year of a plan's payments, counted from the purchase.
type LoanYear struct {
	Year                       int
	Principal, Interest, Fees  float64
	// Left is what's owed at the year's end.
	Left float64
}

// Total is the year's payments.
func (y LoanYear) Total() float64 {
	return y.Principal + y.Interest + y.Fees
}

// ByYear sums the payments by year from the purchase (months 1-12 the
// first), the grace years included.
func (s *InstallmentSchedule) ByYear() []LoanYear {
	if len(s.Rows) == 0 {
		return nil
	}
	n := (s.Rows[len(s.Rows)-1].Month + 11) / 12
	years := make([]LoanYear, n)
	left := s.Financed
	for i := range years {
		years[i].Year = i + 1
	}
	for _, row := range s.Rows {
		y := &years[(row.Month-1)/12]
		y.Principal += row.Principal
		y.Interest += row.Interest
		y.Fees += row.Fees
		left = row.Left
		y.Left = left
	}
	// A grace year has no payment: what's owed carries.
	for i := range years {
		if years[i].Total() == 0 {
			if i == 0 {
				years[i].Left = s.Financed
			} else {
				years[i].Left = years[i-1].Left
			}
		}
	}
	return years
}

// PresentValue is everything the plan pays worth on the purchase day, at a
// yearly rate (%): what paying it costs in money of the day when that money
// could earn the rate (a deposit's), or keeps its buying power (inflation).
func (s *InstallmentSchedule) PresentValue(yearlyPct float64) float64 {
	r := math.Pow(1+yearlyPct/100, 1.0/12) - 1
	v := s.DownPayment + s.UpfrontFees
	for _, row := range s.Rows {
		v += row.Payment / math.Pow(1+r, float64(row.Month))
	}
	return v
}

// EquivalentFlat is the flat yearly rate (%) whose plan of months payments,
// no fees, costs an effective yearly rate (%) apr: what a reducing rate
// would be quoted as flat.
func EquivalentFlat(apr float64, months int) float64 {
	if months <= 0 || apr <= 0 || math.IsInf(apr, 1) {
		return 0
	}
	r := math.Pow(1+apr/100, 1.0/12) - 1
	n := float64(months)
	factor := r / (1 - math.Pow(1+r, -n))
	return (factor - 1/n) * 12 * 100
}
