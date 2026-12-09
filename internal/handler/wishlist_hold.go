package handler

import (
	"net/http"
	"slices"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// GetWishHold is the form putting a waiting wish on hold, or changing its
// hold.
func (h Handler) GetWishHold(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	item, err := h.waitingWish(r)
	if err != nil {
		return nil, err
	}
	goals, err := h.holdGoals(r)
	if err != nil {
		return nil, err
	}
	fd := views.MapWishHoldToFD(item.Hold, nil)
	fd.From = wishFrom(r)
	fd.Ends = holdEnds(r, goals)
	return views.WishHoldDrawer(item, fd, goals), nil
}

// SetWishHold puts a waiting wish on hold until a day or a goal's
// milestone.
func (h Handler) SetWishHold(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	l := logger.FromCtx(r.Context())

	item, err := h.waitingWish(r)
	if err != nil {
		return nil, err
	}
	all, err := h.repo.GetGoals(r.Context())
	if err != nil {
		return nil, err
	}

	hold := &models.WishHold{Remind: r.FormValue("hold_remind") == "on"}
	if r.FormValue("hold_by") == views.WishHoldByGoal {
		hold.GoalID = r.FormValue("hold_goal")
		hold.Event = models.WishHoldEventFromString(r.FormValue("hold_event"))
		if hold.Event == models.WishHoldNoGoal {
			hold.Event = models.WishHoldGoalSaved
		}
	} else if v := r.FormValue("hold_until"); v != "" {
		day, ok := parseDay(v)
		if !ok {
			return nil, errs.ErrInvalidDate
		}
		hold.Until = day
	}

	if ve := hold.Validate(all, h.userToday(r.Context())); len(ve) > 0 {
		goals := holdGoalsOf(all)
		fd := views.MapWishHoldToFD(hold, ve)
		fd.From = wishFrom(r)
		fd.Ends = holdEnds(r, goals)
		return views.WishHoldForm(item, fd, goals), nil
	}

	if err := h.repo.SetWishlistItemHold(r.Context(), item.ID, hold); err != nil {
		return nil, err
	}
	l.Info("put wish on hold", zap.String("id", item.ID), zap.Bool("goal", hold.IsGoal()), zap.Bool("remind", hold.Remind))
	if wishFrom(r) != "" {
		return h.wishAnswer(w, r, item.ID)
	}
	drawerSaved(w, "#wishlist", "outerHTML")
	return h.wishlist(r, false)
}

// ClearWishHold takes a wish off hold, its reminder dismissed.
func (h Handler) ClearWishHold(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}
	if err := h.repo.SetWishlistItemHold(r.Context(), id, nil); err != nil {
		return nil, err
	}
	logger.FromCtx(r.Context()).Info("took wish off hold", zap.String("id", id))
	if wishFrom(r) != "" {
		return h.wishAnswer(w, r, id)
	}
	return h.wishlist(r, false)
}

// holdGoals are the goals a wish can be held on.
func (h Handler) holdGoals(r *http.Request) ([]models.Goal, error) {
	all, err := h.repo.GetGoals(r.Context())
	if err != nil {
		return nil, err
	}
	return holdGoalsOf(all), nil
}

// holdGoalsOf are the goals not done yet: unbought, or paying their loan
// off.
func holdGoalsOf(all []models.Goal) []models.Goal {
	return slices.DeleteFunc(all, func(gl models.Goal) bool {
		return !gl.FulfilledAt.IsZero() && !gl.PayingOff()
	})
}

// holdEnds are the months the goals' plans reach their milestones, for the
// hold form's hints.
func holdEnds(r *http.Request, goals []models.Goal) map[string]map[string]string {
	claims := getClaims(r.Context())
	now := time.Now()
	ends := map[string]map[string]string{}
	for i := range goals {
		m := map[string]string{}
		for _, e := range []models.WishHoldEvent{models.WishHoldGoalSaved, models.WishHoldGoalDone} {
			if on := models.GoalHoldEndsOn(&goals[i], e, claims.MonthStart, now); !on.IsZero() {
				m[e.String()] = on.Format("Jan 2006")
			}
		}
		if len(m) > 0 {
			ends[goals[i].ID] = m
		}
	}
	return ends
}
