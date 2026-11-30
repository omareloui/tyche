package models

import (
	"cmp"
	"slices"
	"time"
)

// CategoryHistoryMonths is how many user months a category's details chart,
// the current one included.
const CategoryHistoryMonths = 12

// CategoryFlowRow is a category's money of a day with a counterparty (none
// when its ID is empty), in an account's currency, following the analysis
// rule: Spent nets expenses of their reimbursements and refunds, Earned sums
// incomes.
type CategoryFlowRow struct {
	Day           time.Time
	Counterparty  Counterparty
	Currency      Currency
	Spent, Earned float64
	Count         int
}

// CategoryChartTop is how many counterparties a category's chart stacks on
// their own, the others as one "Other" segment.
const CategoryChartTop = 5

// CategoryMonth is what a category moved in one of the user's months.
type CategoryMonth struct {
	Period        Period
	Spent, Earned float64
	// Segments are its bar, bottom first: the top counterparties
	// (CategoryChartTop of the months shown) then the rest as one with a nil
	// Counterparty; spent, or earned when the details show it, only the
	// positive ones.
	Segments []CategorySegment
}

// CategorySegment is a counterparty's part of a month, nil for the others.
type CategorySegment struct {
	Counterparty *Counterparty
	Amount       float64
}

// CategoryDetails is a category's money over its last CategoryHistoryMonths
// user months, in Currency at today's rates.
type CategoryDetails struct {
	Category Category
	Currency Currency
	// Months are oldest first, the last one the current month.
	Months []CategoryMonth
	// Budget is the monthly budget in Currency, 0 without one.
	Budget float64
	// Earns tells the details show what it earned rather than spent: an
	// income category, or one that earned more than it spent.
	Earns bool
	// Avg is the average a month (spent, or earned when Earns) over AvgMonths
	// full months before the current one, since the first with money.
	Avg       float64
	AvgMonths int
	// Total and Count are over every month shown.
	Total float64
	Count int
	// Counterparties is what each counterparty spent (or earned) over the
	// months shown, nil when none.
	Counterparties *MerchantSpending

	// top are the counterparties the charts stack on their own.
	top []MerchantSpend
	// cps are every counterparty of the rows, by id.
	cps map[string]Counterparty
	// days are each day's spent and earned per counterparty id.
	days map[time.Time]map[string][2]float64
}

// NewCategoryDetails sums the rows (since History(start, now).From) into
// cat's details.
func NewCategoryDetails(cat Category, rows []CategoryFlowRow, start MonthStart, now time.Time, def Currency) *CategoryDetails {
	d := &CategoryDetails{Category: cat, Currency: def, days: map[time.Time]map[string][2]float64{}, cps: map[string]Counterparty{}}
	cur := start.Of(now)
	d.Months = make([]CategoryMonth, CategoryHistoryMonths)
	for i := range d.Months {
		d.Months[i].Period = start.For(cur.Month.AddDate(0, i-CategoryHistoryMonths+1, 0))
	}
	if cat.HasBudget() {
		d.Budget = cat.BudgetAmount * rateTo(cat.BudgetCurrency, def)
	}

	var spent, earned float64
	type cpSum struct {
		cp            Counterparty
		spent, earned float64
	}
	var cps []*cpSum
	byCP := map[string]*cpSum{}
	// parts are each month's spent and earned per counterparty id.
	parts := make([]map[string][2]float64, len(d.Months))
	first := -1
	for _, r := range rows {
		i := slices.IndexFunc(d.Months, func(m CategoryMonth) bool { return m.Period.Contains(r.Day) })
		if i < 0 {
			continue
		}
		rate := rateTo(&r.Currency, def)
		s, e := r.Spent*rate, r.Earned*rate
		d.Months[i].Spent += s
		d.Months[i].Earned += e
		spent += s
		earned += e
		d.Count += r.Count
		if first < 0 || i < first {
			first = i
		}
		if parts[i] == nil {
			parts[i] = map[string][2]float64{}
		}
		p := parts[i][r.Counterparty.ID]
		parts[i][r.Counterparty.ID] = [2]float64{p[0] + s, p[1] + e}
		day := dateOnly(r.Day)
		if d.days[day] == nil {
			d.days[day] = map[string][2]float64{}
		}
		p = d.days[day][r.Counterparty.ID]
		d.days[day][r.Counterparty.ID] = [2]float64{p[0] + s, p[1] + e}
		if r.Counterparty.ID == "" {
			continue
		}
		d.cps[r.Counterparty.ID] = r.Counterparty
		c := byCP[r.Counterparty.ID]
		if c == nil {
			c = &cpSum{cp: r.Counterparty}
			byCP[r.Counterparty.ID] = c
			cps = append(cps, c)
		}
		c.spent += s
		c.earned += e
	}

	d.Earns = earned > spent || (spent == 0 && earned == 0 && !cat.HasKind(ExpenseTxKind) && cat.HasKind(IncomeTxKind))
	d.Total = spent
	if d.Earns {
		d.Total = earned
	}

	if first >= 0 {
		for _, m := range d.Months[first : len(d.Months)-1] {
			d.Avg += d.Value(m)
			d.AvgMonths++
		}
		if d.AvgMonths > 0 {
			d.Avg /= float64(d.AvgMonths)
		}
	}

	ms := &MerchantSpending{
		Currency: def, CategoryID: cat.ID,
		Period: Period{Month: cur.Month, From: d.Months[0].Period.From, To: cur.To, Start: start},
	}
	for _, c := range cps {
		amount := c.spent
		if d.Earns {
			amount = c.earned
		}
		if amount > 0 {
			ms.Items = append(ms.Items, MerchantSpend{Counterparty: c.cp, Amount: amount})
		}
	}
	slices.SortStableFunc(ms.Items, func(a, b MerchantSpend) int { return cmp.Compare(b.Amount, a.Amount) })
	if len(ms.Items) > 0 {
		d.Counterparties = ms
	}

	d.top = ms.Items[:min(len(ms.Items), CategoryChartTop)]
	for i := range d.Months {
		d.Months[i].Segments = d.segments(parts[i])
	}
	return d
}

// segments are a bar's of parts (spent and earned per counterparty id): the
// top counterparties then the rest as one, only the positive ones.
func (d *CategoryDetails) segments(parts map[string][2]float64) []CategorySegment {
	var segs []CategorySegment
	var other float64
	amounts := map[string]float64{}
	for id, p := range parts {
		v := p[0]
		if d.Earns {
			v = p[1]
		}
		if slices.ContainsFunc(d.top, func(it MerchantSpend) bool { return it.Counterparty.ID == id }) {
			amounts[id] = v
		} else {
			other += v
		}
	}
	for j := range d.top {
		if v := amounts[d.top[j].Counterparty.ID]; v > 0 {
			segs = append(segs, CategorySegment{Counterparty: &d.top[j].Counterparty, Amount: v})
		}
	}
	if other > 0 {
		segs = append(segs, CategorySegment{Amount: other})
	}
	return segs
}

// CategoryDay is what a category moved in a day: Total (spent, or earned when
// the details show it) and its bar.
type CategoryDay struct {
	Day      time.Time
	Total    float64
	Segments []CategorySegment
}

// CategoryDays is a category's days of one of the months shown.
type CategoryDays struct {
	Period Period
	Days   []CategoryDay
	// Max is its biggest day's bar, the chart's scale.
	Max float64
	// Month is the whole month's breakdown, Selection the days picked's (nil
	// when none).
	Month     CategoryRange
	Selection *CategoryRange
	// Prev and Next are the neighbor months' keys, "" past the months shown.
	Prev, Next string
}

// CategoryRange is what a category moved over some days.
type CategoryRange struct {
	From, To time.Time // inclusive
	Total    float64
	// Counterparties ranks them over the days (CategoryID and Period set for
	// their links), nil when none.
	Counterparties *MerchantSpending
}

// Days counts its days.
func (r *CategoryRange) Days() int { return int(r.To.Sub(r.From).Hours()/24) + 1 }

// Shown is the range the breakdown is of: the selection, else the month.
func (cd *CategoryDays) Shown() *CategoryRange {
	if cd.Selection != nil {
		return cd.Selection
	}
	return &cd.Month
}

// Selected tells whether a day is in the selection.
func (cd *CategoryDays) Selected(day time.Time) bool {
	return cd.Selection != nil && !day.Before(cd.Selection.From) && !day.After(cd.Selection.To)
}

// MonthOf is the month shown named after month's (YYYY-MM), the current one
// when it isn't one of them.
func (d *CategoryDetails) MonthOf(month string) Period {
	for _, m := range d.Months {
		if m.Period.Key() == month {
			return m.Period
		}
	}
	return d.Current().Period
}

// DaysOf is every day of p (one of the months shown), the ones without money
// too, with the days from..to (inclusive, clamped to p, swapped when
// reversed) picked when both are set.
func (d *CategoryDetails) DaysOf(p Period, from, to time.Time) *CategoryDays {
	cd := &CategoryDays{Period: p}
	for i, m := range d.Months {
		if m.Period.Key() != p.Key() {
			continue
		}
		if i > 0 {
			cd.Prev = d.Months[i-1].Period.Key()
		}
		if i < len(d.Months)-1 {
			cd.Next = d.Months[i+1].Period.Key()
		}
	}
	cd.Month = d.rangeOf(p.From, p.Last())
	if !from.IsZero() && !to.IsZero() {
		from, to = dateOnly(from), dateOnly(to)
		if to.Before(from) {
			from, to = to, from
		}
		if from.Before(p.From) {
			from = p.From
		}
		if to.After(p.Last()) {
			to = p.Last()
		}
		if !to.Before(from) {
			r := d.rangeOf(from, to)
			cd.Selection = &r
		}
	}
	for day := p.From; day.Before(p.To); day = day.AddDate(0, 0, 1) {
		cday := CategoryDay{Day: day, Segments: d.segments(d.days[day]), Total: d.dayValue(day)}
		var bar float64
		for _, sg := range cday.Segments {
			bar += sg.Amount
		}
		cd.Max = max(cd.Max, bar)
		cd.Days = append(cd.Days, cday)
	}
	return cd
}

// dayValue is a day's spent, or earned when the details show it.
func (d *CategoryDetails) dayValue(day time.Time) float64 {
	var v float64
	for _, p := range d.days[day] {
		if d.Earns {
			v += p[1]
		} else {
			v += p[0]
		}
	}
	return v
}

// rangeOf sums the days from..to (inclusive), per counterparty too.
func (d *CategoryDetails) rangeOf(from, to time.Time) CategoryRange {
	r := CategoryRange{From: from, To: to}
	ms := &MerchantSpending{
		Currency: d.Currency, CategoryID: d.Category.ID,
		Period: Period{Month: from, From: from, To: to.AddDate(0, 0, 1)},
	}
	idx := map[string]int{}
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		r.Total += d.dayValue(day)
		for id, p := range d.days[day] {
			if id == "" {
				continue
			}
			v := p[0]
			if d.Earns {
				v = p[1]
			}
			i, ok := idx[id]
			if !ok {
				i = len(ms.Items)
				idx[id] = i
				ms.Items = append(ms.Items, MerchantSpend{Counterparty: d.cps[id]})
			}
			ms.Items[i].Amount += v
		}
	}
	ms.Items = slices.DeleteFunc(ms.Items, func(it MerchantSpend) bool { return it.Amount <= 0 })
	slices.SortStableFunc(ms.Items, func(a, b MerchantSpend) int { return cmp.Compare(b.Amount, a.Amount) })
	if len(ms.Items) > 0 {
		r.Counterparties = ms
	}
	return r
}

// ChartLegend are the counterparties the chart stacks on their own, and
// whether some month has an "Other" segment.
func (d *CategoryDetails) ChartLegend() (top []Counterparty, other bool) {
	seen := map[string]bool{}
	for _, m := range d.Months {
		for _, sg := range m.Segments {
			if sg.Counterparty == nil {
				other = true
			} else {
				seen[sg.Counterparty.ID] = true
			}
		}
	}
	for _, it := range d.top {
		if seen[it.Counterparty.ID] {
			top = append(top, it.Counterparty)
		}
	}
	return top, other
}

// CategoryHistoryFrom is the first day of the months the details show.
func CategoryHistoryFrom(start MonthStart, now time.Time) time.Time {
	return start.Plus(now, 1-CategoryHistoryMonths).From
}

// Value is the month's spent, or earned when the details show it.
func (d *CategoryDetails) Value(m CategoryMonth) float64 {
	if d.Earns {
		return m.Earned
	}
	return m.Spent
}

// Current is the current month.
func (d *CategoryDetails) Current() CategoryMonth {
	return d.Months[len(d.Months)-1]
}

// Previous is the month before the current one.
func (d *CategoryDetails) Previous() CategoryMonth {
	return d.Months[len(d.Months)-2]
}

// BudgetUsed is the current month's share of the budget spent, in percent.
func (d *CategoryDetails) BudgetUsed() float64 {
	if d.Budget <= 0 {
		return 0
	}
	return max(d.Current().Spent, 0) / d.Budget * 100
}

// MonthPassed is the share of the current month gone by now, in percent.
func (d *CategoryDetails) MonthPassed(now time.Time) float64 {
	p := d.Current().Period
	return float64(p.Day(now)+1) / float64(p.Days()) * 100
}

// rateTo is c's rate to def, 1 for the same currency.
func rateTo(c *Currency, def Currency) float64 {
	if c == nil || c.String == "" || def.String == "" || c.String == def.String {
		return 1
	}
	return c.FxRate(def.String)
}
