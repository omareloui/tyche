package models

import (
	"math"
	"testing"
	"time"
)

func zakatNear(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestComputeZakat(t *testing.T) {
	// A troy ounce of gold 3110.34768, of silver 31.1034768: 100 and 1 a gram.
	goldOz, silverOz := 100*GramsPerTroyOunce, GramsPerTroyOunce
	lines := func() []ZakatLine {
		return []ZakatLine{
			{Key: "acc:bank", Group: ZakatCash, AppValue: 10000},
			{Key: "acc:gold", Group: ZakatMetals, AppValue: 5000, Jewelry: true},
			{Key: "acc:btc", Group: ZakatHoldings, AppValue: 2000},
			{Key: "owed", Group: ZakatReceivables, AppValue: 1000},
			{Key: "acc:card", Group: ZakatDebts, AppValue: 3000},
		}
	}

	s := DefaultZakatSettings()
	ls := lines()
	ApplyZakatSettings(ls, s)
	r := ComputeZakat(ls, s, goldOz, silverOz)
	if !zakatNear(r.NisabSilver, 595) || !zakatNear(r.NisabGold, 8500) || !zakatNear(r.Nisab, 595) {
		t.Fatalf("nisab = %v / %v / %v", r.Nisab, r.NisabGold, r.NisabSilver)
	}
	if !zakatNear(r.Assets, 18000) || !zakatNear(r.Debts, 3000) || !zakatNear(r.Wealth, 15000) || !zakatNear(r.Due, 375) {
		t.Fatalf("all on: %+v", r)
	}

	// Rules off: no debts taken off, no receivables or holdings counted;
	// the jewelry left out; the bank typed over.
	s.Prefs.Rules = ZakatRules{}
	s.Prefs.Excluded = []string{"acc:gold"}
	s.Prefs.Adjust = map[string]float64{"acc:bank": 9000}
	s.Prefs.ExtraAssets, s.Prefs.ExtraDebts = 500, 400
	ls = lines()
	ApplyZakatSettings(ls, s)
	if !ls[0].Adjusted || ls[0].Value != 9000 || !ls[1].Excluded || !ls[2].GroupOff || !ls[4].GroupOff {
		t.Fatalf("lines: %+v", ls)
	}
	r = ComputeZakat(ls, s, goldOz, silverOz)
	if !zakatNear(r.Wealth, 9500) || r.Debts != 0 || !zakatNear(r.Due, 237.5) {
		t.Fatalf("rules off: %+v", r)
	}

	// 5500 is above silver's nisab but below gold's: due by one, not the other.
	s.Prefs.Adjust["acc:bank"] = 5000
	ls = lines()
	ApplyZakatSettings(ls, s)
	if r = ComputeZakat(ls, s, goldOz, silverOz); !r.AboveNisab() || !zakatNear(r.Due, 137.5) {
		t.Fatalf("silver basis: %+v", r)
	}
	s.Nisab = NisabGold
	if r = ComputeZakat(ls, s, goldOz, silverOz); r.AboveNisab() || r.Due != 0 || !zakatNear(r.Nisab, 8500) {
		t.Fatalf("gold basis: %+v", r)
	}

	// No rate: no nisab, nothing due.
	r = ComputeZakat(ls, s, 0, 0)
	if !r.NoNisabRate || r.Due != 0 || r.AboveNisab() {
		t.Fatalf("no rate: %+v", r)
	}

	// Debts over the assets: nothing due, the progress at 0.
	s = DefaultZakatSettings()
	ls = []ZakatLine{{Key: "a", Group: ZakatCash, AppValue: 100}, {Key: "d", Group: ZakatDebts, AppValue: 1000}}
	ApplyZakatSettings(ls, s)
	r = ComputeZakat(ls, s, goldOz, silverOz)
	if r.Due != 0 || r.Progress() != 0 {
		t.Fatalf("in debt: %+v", r)
	}
}

func TestParseNisabBasis(t *testing.T) {
	if ParseNisabBasis("gold") != NisabGold || ParseNisabBasis("") != NisabSilver || ParseNisabBasis("x") != NisabSilver {
		t.Fatal("ParseNisabBasis")
	}
}

func TestApplyZakatPayments(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	years := []ZakatYear{
		{ID: "b", DueOn: day("2026-02-18"), Due: 300},
		{ID: "a", DueOn: day("2025-03-01"), Due: 200},
	}
	adv := ApplyZakatPayments(years, 350)
	if years[0].ID != "a" || years[0].Paid != 200 || years[0].Left != 0 ||
		years[1].Paid != 150 || years[1].Left != 150 || adv != 0 {
		t.Fatalf("partial: %+v, advance %v", years, adv)
	}
	if adv := ApplyZakatPayments(years, 600); adv != 100 || years[1].Left != 0 {
		t.Fatalf("over: %+v, advance %v", years, adv)
	}
	if adv := ApplyZakatPayments(nil, 50); adv != 50 {
		t.Fatalf("no years: advance %v", adv)
	}
}
