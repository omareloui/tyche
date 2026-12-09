package models_test

import (
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/models"
)

func TestWishHoldResolve(t *testing.T) {
	egp := models.Currency{ID: "egp", String: "EGP"}
	now := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	today := now
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	loan := &models.InstallmentPlan{Months: 3, DownPayment: 5_000}
	car := func(saved float64, bought time.Time) models.Goal {
		return models.Goal{
			ID: "car", Name: "Car", Price: 17_000, Currency: egp, FulfilledAt: bought,
			Account: &models.Account{ID: "gl", Currency: egp, Amount: saved},
			Plan:    &models.GoalPlan{Mode: models.GoalPlanInstallments, Monthly: 2_500, StartsOn: now, Loan: loan},
		}
	}

	for _, tt := range []struct {
		name  string
		hold  models.WishHold
		goals []models.Goal
		held  bool
		ends  time.Time
	}{
		{name: "day ahead", hold: models.WishHold{Until: day(2026, 12, 1)}, held: true, ends: day(2026, 12, 1)},
		{name: "day came", hold: models.WishHold{Until: today}, held: false},
		// 5,000 down at 2,500 a month: saved in December.
		{name: "goal saving", hold: models.WishHold{GoalID: "car", Event: models.WishHoldGoalSaved}, goals: []models.Goal{car(0, time.Time{})}, held: true, ends: day(2026, 12, 1)},
		{name: "goal saved, not bought", hold: models.WishHold{GoalID: "car", Event: models.WishHoldGoalSaved}, goals: []models.Goal{car(5_000, time.Time{})}, held: false},
		{name: "goal saved, waiting for done", hold: models.WishHold{GoalID: "car", Event: models.WishHoldGoalDone}, goals: []models.Goal{car(5_000, time.Time{})}, held: true, ends: day(2027, 2, 1)},
		{name: "goal bought, paying off", hold: models.WishHold{GoalID: "car", Event: models.WishHoldGoalDone}, goals: []models.Goal{func() models.Goal {
			g := car(5_000, day(2026, 11, 1))
			g.Loan = models.GoalLoan{Payments: 3, PaidPayments: 1}
			return g
		}()}, held: true, ends: day(2027, 2, 1)},
		{name: "goal paid off", hold: models.WishHold{GoalID: "car", Event: models.WishHoldGoalDone}, goals: []models.Goal{func() models.Goal {
			g := car(5_000, day(2026, 7, 1))
			g.Loan = models.GoalLoan{Payments: 3, PaidPayments: 3}
			return g
		}()}, held: false},
		{name: "goal deleted", hold: models.WishHold{GoalID: "gone", Event: models.WishHoldGoalSaved}, held: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := tt.hold
			h.Resolve(tt.goals, models.MonthStart(1), now, today)
			if h.IsHeld() != tt.held || h.IsOver() == tt.held {
				t.Fatalf("held = %v, over = %v, want held %v", h.IsHeld(), h.IsOver(), tt.held)
			}
			if tt.held && !h.EndsOn.Equal(tt.ends) {
				t.Errorf("ends on %v, want %v", h.EndsOn, tt.ends)
			}
		})
	}

	t.Run("unresolved is neither", func(t *testing.T) {
		h := &models.WishHold{Until: day(2027, 1, 1)}
		if h.IsHeld() || h.IsOver() {
			t.Error("an unresolved hold reads as held or over")
		}
	})
}

func TestWishHoldValidate(t *testing.T) {
	egp := models.Currency{ID: "egp", String: "EGP"}
	today := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	goals := []models.Goal{
		{ID: "tv", Price: 1_000, Currency: egp, Account: &models.Account{ID: "a", Currency: egp}},
		{ID: "saved", Price: 1_000, Currency: egp, Account: &models.Account{ID: "b", Currency: egp, Amount: 1_000}},
	}
	for _, tt := range []struct {
		name  string
		hold  models.WishHold
		field string
	}{
		{"tomorrow", models.WishHold{Until: today.AddDate(0, 0, 1)}, ""},
		{"today", models.WishHold{Until: today}, "HoldUntil"},
		{"no day", models.WishHold{}, "HoldUntil"},
		{"goal", models.WishHold{GoalID: "tv", Event: models.WishHoldGoalSaved}, ""},
		{"unknown goal", models.WishHold{GoalID: "x", Event: models.WishHoldGoalSaved}, "HoldGoal"},
		{"reached", models.WishHold{GoalID: "saved", Event: models.WishHoldGoalSaved}, "HoldGoal"},
		{"reached, not bought", models.WishHold{GoalID: "saved", Event: models.WishHoldGoalDone}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ve := tt.hold.Validate(goals, today)
			if tt.field == "" && len(ve) > 0 || tt.field != "" && ve[tt.field].Tag == "" {
				t.Errorf("errors = %v, want on %q", ve, tt.field)
			}
		})
	}
}

func TestSummarizeWishlistOnHold(t *testing.T) {
	today := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	items := []models.WishlistItem{
		{Status: models.WishlistWaiting},
		{Status: models.WishlistWaiting, Hold: &models.WishHold{Until: today.AddDate(0, 1, 0)}},
		{Status: models.WishlistWaiting, Hold: &models.WishHold{Until: today}},
	}
	models.ResolveWishHolds(items, nil, models.MonthStart(1), today, today)
	cur := &models.Currency{String: "EGP"}
	if s := models.SummarizeWishlist(items, cur); s.Waiting != 2 || s.OnHold != 1 {
		t.Errorf("stats = %+v, want 2 waiting, 1 on hold", s)
	}
}

// TestGoalPlanBreather checks a breather pushes buying and the loan, not
// saving, and frees its months' money.
func TestGoalPlanBreather(t *testing.T) {
	egp := models.Currency{ID: "egp", String: "EGP"}
	now := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	day := func(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }
	plan := func(brk int) *models.GoalPlan {
		return &models.GoalPlan{
			Mode: models.GoalPlanInstallments, Monthly: 5_000, StartsOn: now, BreakMonths: brk,
			Loan: &models.InstallmentPlan{Months: 3, DownPayment: 5_000},
		}
	}
	pr, err := plan(2).Project(17_000, 0, models.MonthStart(1), now)
	if err != nil {
		t.Fatal(err)
	}
	if !pr.SavedOn.Equal(day(2026, 11)) || !pr.BuyOn.Equal(day(2027, 1)) || !pr.DoneOn.Equal(day(2027, 4)) {
		t.Errorf("saved %v, buy %v, done %v", pr.SavedOn, pr.BuyOn, pr.DoneOn)
	}

	ws := &models.WorkSettings{MonthlySalary: 10_000, Currency: egp, HoursPerWeek: 40}
	goals := []models.Goal{{ID: "car", Name: "Car", Price: 17_000, Currency: egp, Plan: plan(2)}}
	ms := models.PlanMilestones(&models.Goal{Currency: egp}, ws, nil, goals, models.MonthStart(1), now)
	// December: saved, the loan starting in February.
	if len(ms) == 0 || !ms[0].On.Equal(day(2026, 12)) || len(ms[0].Saved) != 1 || ms[0].Free != 10_000 {
		t.Fatalf("milestones = %+v", ms)
	}

	t.Run("in the breather", func(t *testing.T) {
		gl := &models.Goal{
			ID: "car", Price: 17_000, Currency: egp, Plan: plan(2),
			Account: &models.Account{ID: "gl", Currency: egp, Amount: 5_000},
			Transactions: []models.Transaction{{
				Account: models.Account{ID: "bank", Currency: egp}, Amount: 5_000,
				ToAccount: &models.Account{ID: "gl", Currency: egp}, ToAmount: 5_000,
				ScheduledTo: time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC), FulfilledAt: time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC),
			}},
		}
		pr, err := gl.ProjectPlan(models.MonthStart(1), now)
		if err != nil {
			t.Fatal(err)
		}
		// Saved in October: two months off, bought in December.
		if !pr.SavedOn.Equal(day(2026, 10)) || !pr.BuyOn.Equal(day(2026, 12)) || !pr.InBreak() {
			t.Errorf("saved %v, buy %v, in break %v", pr.SavedOn, pr.BuyOn, pr.InBreak())
		}
	})
}
