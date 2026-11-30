package models

import (
	"testing"
	"time"
)

func tagSummaryForTest(t *testing.T) *TagSummary {
	t.Helper()
	egp := Currency{String: "EGP"}
	cats := map[string]Category{
		"food": {ID: "food", Name: "Food"},
		"taxi": {ID: "taxi", Name: "Taxi"},
	}
	tags := []Tag{{ID: "work", Name: "Work"}}
	spends := []TagSpend{
		{TagID: "work", Day: "2026-09-28", CategoryID: "food", Currency: egp, Amount: 40},
		{TagID: "work", Day: "2026-10-26", CategoryID: "food", Currency: egp, Amount: 100},
		{TagID: "work", Day: "2026-10-26", CategoryID: "taxi", Currency: egp, Amount: 50},
		{TagID: "work", Day: "2026-10-27", CategoryID: "", Currency: egp, Amount: 10},
		{TagID: "work", Day: "2026-11-03", CategoryID: "taxi", Currency: egp, Amount: 30},
	}
	return NewTagSummaries(tags, spends, cats, egp)["work"]
}

func TestTagSummaryDayCategories(t *testing.T) {
	s := tagSummaryForTest(t)
	for _, d := range s.ByDay {
		var sum float64
		for _, c := range d.ByCategory {
			sum += c.Amount
		}
		if sum != d.Amount {
			t.Errorf("%s: categories sum %v, day %v", d.Day.Format(time.DateOnly), sum, d.Amount)
		}
	}
	// Days keep the summary's category order: food (140) before taxi (80).
	d := s.ByDay[1]
	if len(d.ByCategory) != 2 || d.ByCategory[0].Category.ID != "food" || d.ByCategory[1].Category.ID != "taxi" {
		t.Errorf("day categories = %+v", d.ByCategory)
	}
}

func TestTagSummaryMonth(t *testing.T) {
	s := tagSummaryForTest(t)
	start := MonthStart(25)
	p := start.For(day("2026-11-01")) // Oct 25 – Nov 24
	m := s.Month(p, time.Time{}, time.Time{})
	if len(m.Days) != p.Days() || m.Days[0].Day != p.From {
		t.Fatalf("days = %d from %v, want %d from %v", len(m.Days), m.Days[0].Day, p.Days(), p.From)
	}
	if m.Month.Amount != 190 || m.Max != 150 || m.Selection != nil {
		t.Errorf("month = %v, max %v, sel %v", m.Month.Amount, m.Max, m.Selection)
	}
	if len(m.Month.ByCategory) != 3 || m.Month.ByCategory[0].Category.ID != "food" || m.Month.ByCategory[1].Category.ID != "taxi" || m.Month.ByCategory[2].Category != nil {
		t.Errorf("month categories = %+v", m.Month.ByCategory)
	}
	if m.Prev != "2026-10" || m.Next != "" {
		t.Errorf("prev/next = %q/%q", m.Prev, m.Next)
	}
	if len(m.Months) != 2 || m.Months[0].Period.Key() != "2026-11" || m.Months[1].Amount != 40 {
		t.Errorf("months = %+v", m.Months)
	}

	// Reversed and past the month's end: clamped and swapped.
	m = s.Month(p, day("2026-12-30"), day("2026-10-27"))
	if m.Selection == nil || m.Selection.From != day("2026-10-27") || m.Selection.To != p.Last() {
		t.Fatalf("selection = %+v", m.Selection)
	}
	if m.Selection.Amount != 40 || m.Selection.Days() != p.Days()-2 || len(m.Selection.ByCategory) != 2 || m.Selection.ByCategory[0].Category.ID != "taxi" {
		t.Errorf("selection = %+v", m.Selection)
	}
	if m.Shown() != m.Selection || !m.Selected(day("2026-11-03")) || m.Selected(day("2026-10-26")) {
		t.Error("selected days wrong")
	}

	// Outside the months it spent in.
	m = s.Month(start.For(day("2027-01-01")), time.Time{}, time.Time{})
	if m.Month.Amount != 0 || m.Prev != "2026-12" || m.Next != "" || m.Months[0].Period.Key() != "2027-01" {
		t.Errorf("empty month = %v prev %q next %q", m.Month.Amount, m.Prev, m.Next)
	}
}

func TestTagSummaryDefaultMonth(t *testing.T) {
	s := tagSummaryForTest(t)
	start := MonthStart(25)
	if got := s.DefaultMonth(start, day("2026-11-10")).Key(); got != "2026-11" {
		t.Errorf("spent this month: %s", got)
	}
	if got := s.DefaultMonth(start, day("2027-03-01")).Key(); got != "2026-11" {
		t.Errorf("last spending's month: %s", got)
	}
	empty := &TagSummary{}
	if got := empty.DefaultMonth(start, day("2027-03-01")).Key(); got != "2027-03" {
		t.Errorf("none: %s", got)
	}
}

func TestNewTagsHero(t *testing.T) {
	egp := Currency{String: "EGP"}
	budget := 500.0
	now, next, later := day("2026-11-20"), day("2026-12-05"), day("2027-01-10")
	tags := []Tag{
		{ID: "work", Name: "Work", Budget: &budget, BudgetCurrency: &egp},
		{ID: "trip", Name: "Trip", StartsOn: &now, EndsOn: &now},
		{ID: "soon", Name: "Soon", StartsOn: &next, EndsOn: &next},
		{ID: "later", Name: "Later", StartsOn: &later, EndsOn: &later},
		{ID: "old", Name: "Old", ArchivedAt: &now},
	}
	spends := []TagSpend{
		{TagID: "work", Day: "2026-11-03", Currency: egp, Amount: 100},
		{TagID: "work", Day: "2026-10-03", Currency: egp, Amount: 900}, // last month
		{TagID: "trip", Day: "2026-11-20", Currency: egp, Amount: 300},
		{TagID: "old", Day: "2026-11-02", Currency: egp, Amount: 5},
	}
	m := NewTagSummaries(tags, spends, nil, egp)
	var sums []*TagSummary
	for _, tg := range tags {
		sums = append(sums, m[tg.ID])
	}
	h := NewTagsHero(sums, MonthStart(1), now, egp)
	if h.Spent != 405 || len(h.ByTag) != 3 || h.ByTag[0].Summary.Tag.ID != "trip" || h.ByTag[1].Amount != 100 {
		t.Errorf("spent %v by tag %+v", h.Spent, h.ByTag)
	}
	if len(h.OnNow) != 1 || h.OnNow[0].Tag.ID != "trip" || h.Next == nil || h.Next.Tag.ID != "soon" || h.DaysUntil(now) != 15 {
		t.Errorf("on now %v next %v", h.OnNow, h.Next)
	}
	if h.Live != 4 || len(h.Budgets) != 1 {
		t.Errorf("live %d budgets %d", h.Live, len(h.Budgets))
	}
}

func TestTagSummaryMonthHiding(t *testing.T) {
	s := tagSummaryForTest(t)
	p := MonthStart(25).For(day("2026-11-01")) // Oct 25 – Nov 24
	m := s.MonthHiding(p, time.Time{}, time.Time{}, []string{"taxi", "bogus", "taxi"})
	if len(m.Hide) != 1 || m.Hide[0] != "taxi" {
		t.Fatalf("hide = %v", m.Hide)
	}
	if m.Month.Amount != 110 || m.Max != 100 {
		t.Errorf("month = %v, max %v", m.Month.Amount, m.Max)
	}
	if len(m.Month.ByCategory) != 2 || m.Month.ByCategory[0].Category.ID != "food" {
		t.Errorf("month categories = %+v", m.Month.ByCategory)
	}
	if len(m.Hidden) != 1 || m.Hidden[0].Category.ID != "taxi" || m.Hidden[0].Amount != 80 {
		t.Errorf("hidden = %+v", m.Hidden)
	}
	for _, d := range m.Days {
		for _, c := range d.ByCategory {
			if c.Category != nil && c.Category.ID == "taxi" {
				t.Errorf("%s still has taxi", d.Day.Format(time.DateOnly))
			}
		}
	}

	// Uncategorized too, with the picked days: the hidden ones' amounts are
	// the selection's.
	m = s.MonthHiding(p, day("2026-11-01"), day("2026-11-10"), []string{TxFilterNone, "taxi"})
	if m.Selection.Amount != 0 || len(m.Hidden) != 2 || m.Hidden[0].Amount != 30 || m.Hidden[1].Amount != 0 {
		t.Errorf("selection = %v, hidden = %+v", m.Selection.Amount, m.Hidden)
	}
	if got := m.HideToggled(nil); len(got) != 1 || got[0] != "taxi" {
		t.Errorf("toggled none = %v", got)
	}
	if got := m.HideToggled(&Category{ID: "food"}); len(got) != 3 || len(m.Hide) != 2 {
		t.Errorf("toggled food = %v (hide %v)", got, m.Hide)
	}
}
