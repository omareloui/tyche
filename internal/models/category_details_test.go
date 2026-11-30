package models

import (
	"testing"
	"time"
)

func TestNewCategoryDetails(t *testing.T) {
	egp := Currency{ID: "egp", String: "EGP"}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	cat := Category{ID: "c", Name: "Food", Kinds: []TxKind{ExpenseTxKind}, BudgetAmount: 1000, BudgetCurrency: &egp}
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	cafe := Counterparty{ID: "cafe", Name: "Cafe"}
	shop := Counterparty{ID: "shop", Name: "Shop"}
	rows := []CategoryFlowRow{
		{Day: day(9, 3), Counterparty: cafe, Currency: egp, Spent: 300, Count: 1},
		{Day: day(10, 5), Counterparty: shop, Currency: egp, Spent: 500, Count: 2},
		{Day: day(11, 2), Counterparty: cafe, Currency: egp, Spent: 900, Count: 1},
		{Day: day(11, 9), Currency: egp, Spent: -100, Count: 1}, // a refund, no counterparty
		{Day: day(1, 1).AddDate(-5, 0, 0), Currency: egp, Spent: 9999, Count: 1},
	}
	d := NewCategoryDetails(cat, rows, MonthStart(1), now, egp)

	if len(d.Months) != CategoryHistoryMonths || d.Current().Period.Key() != "2026-11" || d.Previous().Period.Key() != "2026-10" {
		t.Fatalf("months = %d, current %s, previous %s", len(d.Months), d.Current().Period.Key(), d.Previous().Period.Key())
	}
	if d.Earns {
		t.Error("an expense category reads as earning")
	}
	if got := d.Current().Spent; got != 800 {
		t.Errorf("this month = %v, want 800 (refund netted)", got)
	}
	// September and October, the months from the first with money.
	if d.AvgMonths != 2 || d.Avg != 400 {
		t.Errorf("avg = %v over %d months, want 400 over 2", d.Avg, d.AvgMonths)
	}
	if d.Total != 1600 || d.Count != 5 {
		t.Errorf("total = %v (%d txs), want 1600 (5): rows out of the months left out", d.Total, d.Count)
	}
	if d.Budget != 1000 || d.BudgetUsed() != 80 {
		t.Errorf("budget = %v, used %v%%, want 1000, 80%%", d.Budget, d.BudgetUsed())
	}
	cps := d.Counterparties
	if cps == nil || len(cps.Items) != 2 || cps.Items[0].Counterparty.ID != "cafe" || cps.Items[0].Amount != 1200 || cps.CategoryID != "c" {
		t.Errorf("counterparties = %+v, want cafe 1200 then shop", cps)
	}

	nov := d.Current().Segments
	if len(nov) != 1 || nov[0].Counterparty == nil || nov[0].Counterparty.ID != "cafe" || nov[0].Amount != 900 {
		t.Errorf("November's bar = %+v, want cafe 900 alone (the refund's Other isn't positive)", nov)
	}
	if top, other := d.ChartLegend(); len(top) != 2 || top[0].ID != "cafe" || other {
		t.Errorf("legend = %v, other %v; want cafe, shop, no other", top, other)
	}

	days := d.DaysOf(d.MonthOf("2026-11"), time.Time{}, time.Time{})
	if len(days.Days) != 30 || days.Month.Total != 800 || days.Selection != nil || days.Prev != "2026-10" || days.Next != "" {
		t.Fatalf("November's days = %d, total %v, prev %q next %q", len(days.Days), days.Month.Total, days.Prev, days.Next)
	}
	// Picked backwards and past the month: Nov 1 – 5, cafe's 900 alone.
	sel := d.DaysOf(d.MonthOf("2026-11"), day(11, 5), day(10, 20)).Selection
	if sel == nil || !sel.From.Equal(day(11, 1)) || !sel.To.Equal(day(11, 5)) || sel.Total != 900 ||
		sel.Counterparties == nil || len(sel.Counterparties.Items) != 1 || sel.Counterparties.CategoryID != "c" || !sel.Counterparties.Period.Last().Equal(day(11, 5)) {
		t.Errorf("selection = %+v", sel)
	}
	if d2 := days.Days[1]; d2.Total != 900 || len(d2.Segments) != 1 || d2.Segments[0].Counterparty.ID != "cafe" {
		t.Errorf("Nov 2 = %+v, want cafe 900", d2)
	}
	if d9 := days.Days[8]; d9.Total != -100 || len(d9.Segments) != 0 {
		t.Errorf("Nov 9 = %+v, want the -100 refund without a bar", d9)
	}
	if d.MonthOf("2020-01").Key() != "2026-11" {
		t.Error("a month not shown isn't the current one")
	}

	inc := Category{ID: "i", Name: "Salary", Kinds: []TxKind{IncomeTxKind}}
	if d := NewCategoryDetails(inc, nil, MonthStart(1), now, egp); !d.Earns || d.Counterparties != nil || d.AvgMonths != 0 {
		t.Errorf("empty income category: earns %v, counterparties %v, avg months %d", d.Earns, d.Counterparties, d.AvgMonths)
	}
}
