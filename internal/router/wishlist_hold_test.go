package router_test

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/badge"
	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

// TestWishHold puts wishes on hold until a day and until a goal is saved,
// reminded of once over, and checks deciding a held wish ends its hold.
func TestWishHold(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)

	egp, err := repo.GetCurrencyByString(ctx, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	today, err := time.Parse(time.DateOnly, userToday(t))
	if err != nil {
		t.Fatal(err)
	}

	newWish := func(name string) *models.WishlistItem {
		t.Helper()
		item := &models.WishlistItem{ID: idgen.New(), Name: name, Price: 600, Currency: *egp, CoolingDays: 7, CreatedAt: time.Now()}
		if err := repo.CreateWishlistItem(ctx, item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	wish := func(id string) *models.WishlistItem {
		t.Helper()
		item, err := repo.GetWishlistItem(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	hold := func(id string, form url.Values) string {
		t.Helper()
		c, err := callHandler(ctx, h.SetWishHold)(httptest.NewRecorder(), "PUT", "/wishlist/x/hold", id, form)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		if err := c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	offHold := func() []string {
		t.Helper()
		counts, err := repo.GetBadgeCounts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var tags []string
		for _, it := range counts.Items {
			if it.Source == badge.SourceWishlist {
				tags = append(tags, it.Tag)
			}
		}
		if len(tags) != counts.Wishlist {
			t.Errorf("%d wishlist items, count %d", len(tags), counts.Wishlist)
		}
		return tags
	}

	// A day in the past is refused, the form answered with the problem.
	phone := newWish("Phone")
	if html := hold(phone.ID, url.Values{"hold_by": {"date"}, "hold_until": {today.Format(time.DateOnly)}}); !strings.Contains(html, "Pick a day after today") {
		t.Errorf("a past day isn't refused")
	}
	if wish(phone.ID).Hold != nil {
		t.Fatal("refused hold saved")
	}
	hold(phone.ID, url.Values{"hold_by": {"date"}, "hold_until": {today.AddDate(0, 1, 0).Format(time.DateOnly)}, "hold_remind": {"on"}})
	if hd := wish(phone.ID).Hold; hd == nil || hd.IsGoal() || !hd.Remind || hd.Until.Format(time.DateOnly) != today.AddDate(0, 1, 0).Format(time.DateOnly) {
		t.Fatalf("hold = %+v", hd)
	}
	if tags := offHold(); len(tags) != 0 {
		t.Errorf("held wish reminded of: %v", tags)
	}

	// Until a goal is saved: over once it's saved, reminded of.
	gl := &models.Goal{ID: idgen.New(), Name: "Car", Price: 1000, Currency: *egp, CreatedAt: time.Now()}
	if err := repo.CreateGoal(ctx, gl); err != nil {
		t.Fatal(err)
	}
	tv := newWish("TV")
	hold(tv.ID, url.Values{"hold_by": {"goal"}, "hold_goal": {gl.ID}, "hold_event": {"saved"}, "hold_remind": {"on"}})
	if hd := wish(tv.ID).Hold; !hd.IsGoal() || hd.GoalID != gl.ID || hd.Event != models.WishHoldGoalSaved {
		t.Fatalf("hold = %+v", hd)
	}
	if tags := offHold(); len(tags) != 0 {
		t.Errorf("held wish reminded of: %v", tags)
	}
	// Deleting the goal ends the hold.
	if _, err := callHandler(ctx, h.DeleteGoal)(httptest.NewRecorder(), "DELETE", "/goals/x", gl.ID, nil); err != nil {
		t.Fatal(err)
	}
	if tags := offHold(); len(tags) != 1 || tags[0] != "wish:"+tv.ID {
		t.Errorf("off hold = %v, want the TV", tags)
	}

	// Taking it off hold dismisses the reminder.
	if _, err := callHandler(ctx, h.ClearWishHold)(httptest.NewRecorder(), "DELETE", "/wishlist/x/hold", tv.ID, nil); err != nil {
		t.Fatal(err)
	}
	if wish(tv.ID).Hold != nil || len(offHold()) != 0 {
		t.Error("cleared hold still there")
	}

	// Letting a held wish go ends its hold.
	if _, err := callHandler(ctx, h.AbandonWishlistItem)(httptest.NewRecorder(), "PUT", "/wishlist/x/abandon", phone.ID, nil); err != nil {
		t.Fatal(err)
	}
	if wish(phone.ID).Hold != nil {
		t.Error("decided wish still on hold")
	}
}
