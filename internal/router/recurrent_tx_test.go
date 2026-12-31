package router_test

import (
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

func TestCreateRecurrentTx(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	bank := newTestAccount(t, repo, ctx, "Bank", "EGP", models.AccKindBankAcc, 1000)
	hd := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)

	// Started in the past: the first one is fulfilled, the next ones counted
	// from its day, not today.
	start := tenantToday().AddDate(0, 0, -10)
	form := url.Values{
		"kind":         {models.ExpenseTxKind.String()},
		"account_id":   {bank.ID},
		"amount":       {"100"},
		"description":  {"Rent"},
		"scheduled_to": {start.Format(time.DateOnly)},
		"is_recurrent": {"on"},
		"every":        {"1"},
		"unit":         {strconv.Itoa(int(models.RecurrentUnitMonth))},
	}

	create := func(form url.Values, cur string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/recurrent-tx", strings.NewReader(form.Encode())).WithContext(ctx)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("HX-Current-URL", cur)
		if _, err := hd.CreateRecurrentTx(w, r); err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := create(form, "http://localhost/recurrent-tx")
	if !strings.Contains(w.Header().Get("HX-Trigger"), "drawer-saved") {
		t.Fatalf("HX-Trigger = %q, want drawer-saved", w.Header().Get("HX-Trigger"))
	}
	// The first one: the whole list, out of its empty state.
	if !strings.Contains(w.Body.String(), `id="rtx-list"`) {
		t.Error("answer misses the list out of band")
	}

	rts, err := repo.GetRecurrentTxs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rts) != 1 {
		t.Fatalf("recurrent txs = %d, want 1", len(rts))
	}
	rt, err := repo.GetRecurrentTx(ctx, rts[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	// Written through next month.
	horizon := models.ScheduleHorizon(1, tenantToday())
	want := 0
	for k := 1; !rt.OccurrenceOn(k).After(horizon); k++ {
		want++
	}
	if rt.FulfilledCount != 1 || len(rt.Upcoming) != want {
		t.Errorf("fulfilled %d, upcoming %d, want 1 and %d", rt.FulfilledCount, len(rt.Upcoming), want)
	}
	if start.Day() <= 28 {
		for i, d := range rt.Upcoming {
			if d.Day() != start.Day() {
				t.Errorf("upcoming[%d] = %v, want on day %d", i, d, start.Day())
			}
		}
	}

	if bank, err = repo.GetAccount(ctx, bank.ID); err != nil {
		t.Fatal(err)
	}
	if bank.Amount != 900 {
		t.Errorf("bank balance = %v, want 900", bank.Amount)
	}

	// The next ones: the card alone, in its place (due sooner: before the
	// first one's card), and the summary.
	soon := url.Values{}
	for k, v := range form {
		soon[k] = v
	}
	soon.Set("description", "Gym")
	soon.Set("scheduled_to", tenantToday().AddDate(0, 0, 1).Format(time.DateOnly))
	w = create(soon, "http://localhost/recurrent-tx")
	body := w.Body.String()
	if strings.Contains(body, `id="rtx-list"`) || !strings.Contains(body, `hx-swap-oob="beforebegin:#rtx-`+rt.ID+`"`) ||
		!strings.Contains(body, `id="rtx-summary" hx-swap-oob="true"`) || !strings.Contains(w.Header().Get("HX-Trigger"), "recurrent-changed") {
		t.Errorf("HX-Trigger = %q, body = %q: want the card before rent's and the summary out of band", w.Header().Get("HX-Trigger"), body)
	}
	// Off the page: no list parts.
	soon.Set("description", "Pool")
	if w = create(soon, "http://localhost/transactions"); strings.Contains(w.Body.String(), "rtx-") {
		t.Error("list parts answered off the recurring page")
	}

	// Its details list them.
	c, err := callHandler(ctx, hd.RecurrentTxDetails)(httptest.NewRecorder(), "GET", "/recurrent-tx/"+rt.ID+"/details", rt.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := c.Render(ctx, &b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Rent details", `data-url-param="rtx"`, "Upcoming", "History"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("details miss %q", want)
		}
	}

	// No amount: the form answers with its errors, nothing created.
	form.Del("amount")
	w = httptest.NewRecorder()
	if _, err := callHandler(ctx, hd.CreateRecurrentTx)(w, "POST", "/recurrent-tx", "", form); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(w.Header().Get("HX-Trigger"), "drawer-saved") {
		t.Error("invalid form closed the drawer")
	}
	if rts, _ = repo.GetRecurrentTxs(ctx); len(rts) != 3 {
		t.Errorf("recurrent txs = %d, want still 3", len(rts))
	}
}
