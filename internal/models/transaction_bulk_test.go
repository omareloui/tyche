package models

import (
	"slices"
	"testing"
	"time"
)

func TestTxBulkEditApply(t *testing.T) {
	today := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	food := &Category{ID: "food", Kinds: []TxKind{ExpenseTxKind}}
	shop := &Counterparty{ID: "shop"}
	at := time.Date(2026, 11, 1, 14, 30, 0, 0, time.UTC)
	tx := func(k TxKind, fulfilled bool) *Transaction {
		t := &Transaction{ID: "t", Kind: k, ScheduledTo: at, Category: &Category{ID: "old"}}
		if fulfilled {
			t.FulfilledAt = at
		}
		return t
	}
	day := func(d int) *time.Time {
		t := time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC)
		return &t
	}

	tests := []struct {
		name      string
		edit      TxBulkEdit
		tx        *Transaction
		wantCat   string
		wantCp    string
		wantDay   int
		wantSkips []TxBulkSkip
	}{
		{"category fits", TxBulkEdit{Category: food}, tx(ExpenseTxKind, true), "food", "", 1, nil},
		{"category of a refund", TxBulkEdit{Category: food}, tx(RefundTxKind, true), "food", "", 1, nil},
		{"category doesn't fit", TxBulkEdit{Category: food}, tx(IncomeTxKind, true), "old", "", 1, []TxBulkSkip{TxBulkSkipCategory}},
		{"clear category", TxBulkEdit{ClearCategory: true}, tx(IncomeTxKind, true), "", "", 1, nil},
		{"counterparty", TxBulkEdit{Counterparty: shop}, tx(ExpenseTxKind, true), "old", "shop", 1, nil},
		{"transfer takes none", TxBulkEdit{Counterparty: shop, Category: food}, tx(TransferTxKind, true), "old", "", 1, []TxBulkSkip{TxBulkSkipCategory, TxBulkSkipCounterparty}},
		{"move back", TxBulkEdit{Date: day(3)}, tx(ExpenseTxKind, true), "old", "", 3, nil},
		{"fulfilled today", TxBulkEdit{Date: day(5)}, tx(ExpenseTxKind, true), "old", "", 5, nil},
		{"fulfilled ahead", TxBulkEdit{Date: day(6)}, tx(ExpenseTxKind, true), "old", "", 1, []TxBulkSkip{TxBulkSkipAhead}},
		{"scheduled ahead", TxBulkEdit{Date: day(20)}, tx(ExpenseTxKind, false), "old", "", 20, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, skips := tt.edit.Apply(tt.tx, today)
			if !slices.Equal(skips, tt.wantSkips) {
				t.Fatalf("skips = %v, want %v", skips, tt.wantSkips)
			}
			cat, cp := "", ""
			if got.Category != nil {
				cat = got.Category.ID
			}
			if got.Counterparty != nil {
				cp = got.Counterparty.ID
			}
			if cat != tt.wantCat || cp != tt.wantCp {
				t.Errorf("category, counterparty = %q, %q, want %q, %q", cat, cp, tt.wantCat, tt.wantCp)
			}
			if got.ScheduledTo.Day() != tt.wantDay || got.ScheduledTo.Hour() != 14 || got.ScheduledTo.Minute() != 30 {
				t.Errorf("scheduled to %v, want day %d at 14:30", got.ScheduledTo, tt.wantDay)
			}
			if tt.tx.Category.ID != "old" {
				t.Errorf("changed the original")
			}
		})
	}

	locked := tx(ExpenseTxKind, true)
	locked.Account.DeletedAt = at
	if got, skips := (&TxBulkEdit{Category: food}).Apply(locked, today); got != nil || !slices.Equal(skips, []TxBulkSkip{TxBulkSkipLocked}) {
		t.Errorf("locked: got %v, %v", got, skips)
	}
	desc := "Groceries"
	for _, k := range []TxKind{ExpenseTxKind, TransferTxKind} {
		old := tx(k, true)
		old.Description = "old"
		if got, skips := (&TxBulkEdit{Description: &desc}).Apply(old, today); got.Description != desc || len(skips) > 0 || old.Description != "old" {
			t.Errorf("description of %v = %q, skips %v", k, got.Description, skips)
		}
		empty := ""
		if got, _ := (&TxBulkEdit{Description: &empty}).Apply(old, today); got.Description != "" {
			t.Errorf("cleared description of %v = %q", k, got.Description)
		}
		if got, _ := (&TxBulkEdit{Category: food}).Apply(old, today); got.Description != "old" {
			t.Errorf("kept description of %v = %q", k, got.Description)
		}
	}
	if (&TxBulkEdit{Description: &desc}).IsZero() {
		t.Errorf("description edit is zero")
	}
	if got, _ := (&TxBulkEdit{Category: food}).Apply(tx(AdjustmentTxKind, true), today); got != nil {
		t.Errorf("adjustment edited")
	}
}

func TestTxBulkEditAccount(t *testing.T) {
	today := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	egp, usd := Currency{ID: "egp"}, Currency{ID: "usd"}
	to := &Account{ID: "to", Currency: egp}
	tx := func(k TxKind, cur Currency) *Transaction {
		return &Transaction{ID: "t", Kind: k, Account: Account{ID: "from", Currency: cur}, ScheduledTo: today}
	}
	leg := tx(ExpenseTxKind, egp)
	leg.TransferPairID = "pair"
	transfer := tx(TransferTxKind, egp)
	transfer.ToAccount = &Account{ID: "other", Currency: egp}

	tests := []struct {
		name    string
		tx      *Transaction
		want    string
		skipped bool
	}{
		{"expense", tx(ExpenseTxKind, egp), "to", false},
		{"refund", tx(RefundTxKind, egp), "to", false},
		{"other currency", tx(ExpenseTxKind, usd), "from", true},
		{"transfer", transfer, "from", true},
		{"pair leg", leg, "from", true},
	}
	for _, tt := range tests {
		got, skips := (&TxBulkEdit{Account: to}).Apply(tt.tx, today)
		if got.Account.ID != tt.want || (len(skips) > 0) != tt.skipped {
			t.Errorf("%s: account %q, skips %v", tt.name, got.Account.ID, skips)
		}
		if tt.tx.Account.ID != "from" {
			t.Errorf("%s: changed the original", tt.name)
		}
	}
	if (&TxBulkEdit{Account: to}).IsZero() {
		t.Errorf("account edit is zero")
	}
}

func TestTxFilterNone(t *testing.T) {
	f := ParseTxFilter(map[string][]string{TxFilterCategory: {TxFilterNone}})
	if f.CategoryID != TxFilterNone || f.Values().Get(TxFilterCategory) != TxFilterNone {
		t.Errorf("category = %q", f.CategoryID)
	}
}

func TestDescribeBulkLocks(t *testing.T) {
	got := DescribeBulkLocks(map[TxBulkLock]int{TxBulkLockGoal: 1, TxBulkLockAdjustment: 2, TxBulkLockDeleted: 3})
	if want := "2 balance corrections, 1 goal transaction, 3 transactions of deleted accounts"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := DescribeBulkLocks(nil); got != "" {
		t.Errorf("none: got %q", got)
	}
}

func TestAtTimeOfDay(t *testing.T) {
	cairo, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ParseTimeOfDay("25:00"); ok {
		t.Error("25:00 read")
	}
	m, ok := ParseTimeOfDay(" 01:30 ")
	if !ok || m != 90 {
		t.Fatalf("minute = %v, %v", m, ok)
	}
	// A date-only day (midnight UTC) keeps its date in the user's zone.
	day := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	got := AtTimeOfDay(day, m, cairo)
	if want := time.Date(2026, 11, 3, 1, 30, 0, 0, cairo); !got.Equal(want) || got.Format(time.DateOnly) != "2026-11-03" {
		t.Errorf("at = %v, want %v", got, want)
	}
	if HasTimeOfDay(day) || !HasTimeOfDay(got) {
		t.Error("HasTimeOfDay")
	}
}
