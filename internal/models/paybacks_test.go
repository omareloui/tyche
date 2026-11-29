package models

import (
	"testing"
	"time"
)

func TestAbsorbPaybacks(t *testing.T) {
	ali := PendingPayback{ID: "ali", Amount: 100, PersonID: "a"}
	sara := PendingPayback{ID: "sara", Amount: 60, PersonID: "s"}
	sara2 := PendingPayback{ID: "sara2", Amount: 40, PersonID: "s"}
	pending := []PendingPayback{ali, sara, sara2}

	type want struct {
		id      string
		taken   float64
		deleted bool
	}
	for _, tc := range []struct {
		name     string
		amount   float64
		person   string
		target   string
		settle   bool
		expected []want
	}{
		{"the person's first, whole", 60, "s", "", false, []want{{"sara", 60, true}}},
		{"spills to the person's next, lowered", 80, "s", "", false, []want{{"sara", 60, true}, {"sara2", 20, false}}},
		{"settle takes all of the person's", 50, "s", "", true, []want{{"sara", 60, true}, {"sara2", 40, true}}},
		{"target first", 30, "", "sara2", false, []want{{"sara2", 30, false}}},
		{"no person: oldest first", 120, "", "", false, []want{{"ali", 100, true}, {"sara", 20, false}}},
		{"settle no person: the first one's person", 10, "", "", true, []want{{"ali", 100, true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := AbsorbPaybacks(pending, tc.amount, tc.person, tc.target, tc.settle)
			if len(got) != len(tc.expected) {
				t.Fatalf("got %+v, want %+v", got, tc.expected)
			}
			for i, w := range tc.expected {
				if got[i].ID != w.id || got[i].Taken != w.taken || got[i].Deleted != w.deleted {
					t.Errorf("[%d] = %+v, want %+v", i, got[i], w)
				}
			}
		})
	}
}

func TestMatchesPayback(t *testing.T) {
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	p := &PendingPayback{Amount: 1000, PersonID: "m", ExpenseDay: day.Add(15 * time.Hour)}
	in := func(amount float64, cp string, at time.Time) *Transaction {
		tx := &Transaction{Kind: IncomeTxKind, Amount: amount, ScheduledTo: at, FulfilledAt: at}
		if cp != "" {
			tx.Counterparty = &Counterparty{ID: cp}
		}
		return tx
	}
	for _, tc := range []struct {
		name          string
		tx            *Transaction
		match, likely bool
	}{
		{"person and amount", in(950, "m", day.AddDate(0, 0, 3)), true, true},
		{"same day, earlier hour", in(1000, "m", day), true, true},
		{"someone else, amount close", in(1000, "x", day.AddDate(0, 0, 1)), false, true},
		{"person, far amount", in(300, "m", day.AddDate(0, 0, 1)), false, true},
		{"before the purchase", in(1000, "m", day.AddDate(0, 0, -1)), false, false},
		{"too late", in(1000, "m", day.Add(PaybackMatchWindow+48*time.Hour)), false, false},
		{"unrelated", in(10, "x", day.AddDate(0, 0, 1)), false, false},
	} {
		if got := MatchesPayback(tc.tx, p); got != tc.match {
			t.Errorf("%s: matches = %v, want %v", tc.name, got, tc.match)
		}
		if got := PaybackLikely(tc.tx, p); got != tc.likely {
			t.Errorf("%s: likely = %v, want %v", tc.name, got, tc.likely)
		}
	}
}
