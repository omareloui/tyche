package hijri

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestRoundTrip(t *testing.T) {
	start := day("1900-01-01")
	prev := FromGregorian(start.AddDate(0, 0, -1))
	for i := 0; i < 365*250; i++ {
		g := start.AddDate(0, 0, i)
		h := FromGregorian(g)
		if back := h.Gregorian(); !back.Equal(g) {
			t.Fatalf("%s → %v → %s", g.Format(time.DateOnly), h, back.Format(time.DateOnly))
		}
		if h.Day < 1 || h.Day > MonthDays(h.Year, h.Month) {
			t.Fatalf("%s → %v: day out of its month", g.Format(time.DateOnly), h)
		}
		// Consecutive days follow each other.
		switch {
		case h.Year == prev.Year && h.Month == prev.Month:
			if h.Day != prev.Day+1 {
				t.Fatalf("%v after %v", h, prev)
			}
		case h.Day != 1 || prev.Day != MonthDays(prev.Year, prev.Month):
			t.Fatalf("%v after %v", h, prev)
		}
		prev = h
	}
}

func TestKnownDates(t *testing.T) {
	// Umm al-Qura / sighted starts; the tabular calendar is within 2 days.
	for _, c := range []struct {
		h Date
		g string
	}{
		{Date{1447, 9, 1}, "2026-02-18"},
		{Date{1446, 9, 1}, "2025-03-01"},
		{Date{1447, 1, 1}, "2025-06-26"},
		{Date{1445, 12, 10}, "2024-06-16"},
		{Date{1400, 1, 1}, "1979-11-20"},
	} {
		got := c.h.Gregorian()
		if diff := got.Sub(day(c.g)).Hours() / 24; diff < -2 || diff > 2 {
			t.Errorf("%v = %s, want about %s", c.h, got.Format(time.DateOnly), c.g)
		}
	}
}

func TestYearLengths(t *testing.T) {
	leaps := 0
	for y := 1; y <= 30; y++ {
		days := 0
		for m := 1; m <= 12; m++ {
			days += MonthDays(y, m)
		}
		if got := (Date{y + 1, 1, 1}).Gregorian().Sub((Date{y, 1, 1}).Gregorian()).Hours() / 24; int(got) != days {
			t.Errorf("year %d: %v days apart, months sum to %d", y, got, days)
		}
		if IsLeap(y) {
			leaps++
		}
	}
	if leaps != 11 {
		t.Errorf("%d leap years in a cycle, want 11", leaps)
	}
}

func TestNext(t *testing.T) {
	// The hawl on 1 Ramadan: from a day before it, the same year's.
	got, y := Next(day("2026-02-10"), 9, 1)
	if y != 1447 || !got.Equal((Date{1447, 9, 1}).Gregorian()) {
		t.Errorf("Next = %s (%d)", got.Format(time.DateOnly), y)
	}
	// On it: itself.
	if again, _ := Next(got, 9, 1); !again.Equal(got) {
		t.Errorf("Next on the day = %s", again.Format(time.DateOnly))
	}
	// After it: the next year's.
	if _, y := Next(got.AddDate(0, 0, 1), 9, 1); y != 1448 {
		t.Errorf("Next after = year %d", y)
	}
	// A 30th clamps in a 29-day month.
	if a := Anniversary(1447, 2, 30); !a.Equal((Date{1447, 2, 29}).Gregorian()) {
		t.Errorf("Anniversary clamps: %s", a.Format(time.DateOnly))
	}
	if s := (Date{1447, 9, 9}).String(); s != "9 Ramadan 1447 AH" {
		t.Errorf("String = %q", s)
	}
}
