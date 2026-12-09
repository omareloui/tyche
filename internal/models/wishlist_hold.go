package models

import (
	"time"

	"github.com/omareloui/tyche/internal/errs"
)

// WishHoldEvent is the milestone of a goal a wish is held until.
type WishHoldEvent uint8

const (
	WishHoldNoGoal WishHoldEvent = iota
	// WishHoldGoalSaved ends once the goal's target is saved (the price, or
	// its loan's down payment), or it's bought: before its loan starts.
	WishHoldGoalSaved
	// WishHoldGoalDone ends once the goal is bought and its loan, if any,
	// paid off.
	WishHoldGoalDone
)

func (e WishHoldEvent) String() string {
	switch e {
	case WishHoldGoalSaved:
		return "saved"
	case WishHoldGoalDone:
		return "done"
	}
	return ""
}

func WishHoldEventFromString(s string) WishHoldEvent {
	switch s {
	case WishHoldGoalSaved.String():
		return WishHoldGoalSaved
	case WishHoldGoalDone.String():
		return WishHoldGoalDone
	}
	return WishHoldNoGoal
}

// WishHold puts a waiting wish aside until a day (Until) or a goal's
// milestone (GoalID, Event). Remind asks for a notification once it's over.
type WishHold struct {
	Until  time.Time
	GoalID string
	Event  WishHoldEvent
	Remind bool

	// Resolved by ResolveWishHolds: Goal is the goal held on (nil once
	// deleted), Over tells the hold is over and EndsOn is when it ends, the
	// goal's plan projected (zero when unknown).
	Goal     *Goal
	Over     bool
	EndsOn   time.Time
	resolved bool
}

// IsGoal tells if it's held until a goal's milestone.
func (h *WishHold) IsGoal() bool {
	return h != nil && h.Event != WishHoldNoGoal
}

// IsHeld tells if the wish is still on hold (resolved).
func (h *WishHold) IsHeld() bool {
	return h != nil && h.resolved && !h.Over
}

// IsOver tells if the wish was on hold and the hold is over (resolved).
func (h *WishHold) IsOver() bool {
	return h != nil && h.resolved && h.Over
}

// GoalName is the goal's name, "a goal" once it's deleted.
func (h *WishHold) GoalName() string {
	if h == nil || h.Goal == nil {
		return "a goal"
	}
	return h.Goal.Name
}

// Validate checks a hold being set at today: a day after today, or a goal
// (among goals) whose milestone isn't reached yet.
func (h *WishHold) Validate(goals []Goal, today time.Time) errs.ValidationErrors {
	ve := errs.ValidationErrors{}
	if !h.IsGoal() {
		if h.Until.IsZero() {
			ve["HoldUntil"] = errs.ValidationField{Tag: "required"}
		} else if !DayOf(h.Until).After(DayOf(today)) {
			ve["HoldUntil"] = errs.ValidationField{Tag: "hold_day_passed"}
		}
		return ve
	}
	var gl *Goal
	for i := range goals {
		if goals[i].ID == h.GoalID {
			gl = &goals[i]
		}
	}
	if gl == nil {
		ve["HoldGoal"] = errs.ValidationField{Tag: "required"}
		return ve
	}
	if goalHoldOver(gl, h.Event) {
		ve["HoldGoal"] = errs.ValidationField{Tag: "hold_goal_reached"}
	}
	return ve
}

// goalHoldOver tells if the goal reached the milestone.
func goalHoldOver(gl *Goal, e WishHoldEvent) bool {
	bought := !gl.FulfilledAt.IsZero()
	if e == WishHoldGoalDone {
		return bought && !gl.PayingOff()
	}
	return bought || gl.Progress() >= gl.SaveTarget()-0.005
}

// GoalHoldEndsOn is the day the goal's plan reaches the milestone, zero
// without a plan.
func GoalHoldEndsOn(gl *Goal, e WishHoldEvent, start MonthStart, now time.Time) time.Time {
	if gl.Plan == nil {
		return time.Time{}
	}
	if !gl.FulfilledAt.IsZero() {
		if e != WishHoldGoalDone {
			return time.Time{}
		}
		loan, err := gl.Plan.LoanSchedule(gl.Price)
		if err != nil || loan == nil || len(loan.Rows) == 0 {
			return time.Time{}
		}
		return gl.FulfilledAt.AddDate(0, loan.Rows[len(loan.Rows)-1].Month, 0)
	}
	pr, err := gl.ProjectPlan(start, now)
	if err != nil {
		return time.Time{}
	}
	if e == WishHoldGoalDone {
		return pr.DoneOn
	}
	return pr.SavedOn
}

// Resolve works the hold out at now (today being the user's day): whether
// it's over and when it ends, its goal among goals.
func (h *WishHold) Resolve(goals []Goal, start MonthStart, now, today time.Time) {
	if h == nil {
		return
	}
	h.resolved = true
	if !h.IsGoal() {
		h.EndsOn = h.Until
		h.Over = !DayOf(today).Before(DayOf(h.Until))
		return
	}
	h.Goal = nil
	for i := range goals {
		if goals[i].ID == h.GoalID {
			h.Goal = &goals[i]
		}
	}
	if h.Goal == nil {
		// Deleted.
		h.Over = true
		return
	}
	h.Over = goalHoldOver(h.Goal, h.Event)
	if !h.Over {
		h.EndsOn = GoalHoldEndsOn(h.Goal, h.Event, start, now)
	}
}

// HasGoalHold tells if any of the items is held until a goal's milestone,
// so goals are needed to resolve them.
func HasGoalHold(items []WishlistItem) bool {
	for _, w := range items {
		if w.Status == WishlistWaiting && w.Hold.IsGoal() {
			return true
		}
	}
	return false
}

// ResolveWishHolds resolves the holds of the waiting items.
func ResolveWishHolds(items []WishlistItem, goals []Goal, start MonthStart, now, today time.Time) {
	for i := range items {
		if items[i].Status == WishlistWaiting {
			items[i].Hold.Resolve(goals, start, now, today)
		}
	}
}
