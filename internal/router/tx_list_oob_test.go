package router_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/jwt"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/router"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

// TestTxListOOBOnTxPage answers the transactions list out of band only to
// the transactions page: a pick from a details drawer on another page has no
// #tx-list to swap it into.
func TestTxListOOBOnTxPage(t *testing.T) {
	repo, ctx, usr := setupTenant(t)
	egp, err := repo.GetCurrencyByString(ctx, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	usr.Email, usr.DefaultCurrency = "e2e@example.com", *egp
	if err := repo.CreateUser(ctx, usr); err != nil {
		t.Fatal(err)
	}
	pair, err := jwt.NewPair(usr)
	if err != nil {
		t.Fatal(err)
	}
	bank := newTestAccount(t, repo, ctx, "Bank", "EGP", models.AccKindBankAcc, 1000)

	srv := httptest.NewServer(router.New(handler.New(repo, valid.New(), sanitizer.New(), nil, sharedTemplates(t), nil)))
	t.Cleanup(srv.Close)
	do := func(method, path, from string, form url.Values) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Target", "txd-panel")
		if from != "" {
			req.Header.Set("HX-Current-URL", from)
		}
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}

	today := time.Now()
	if res, body := do("POST", "/transactions", "", url.Values{
		"kind": {models.ExpenseTxKind.String()}, "account_id": {bank.ID}, "amount": {"100"},
		"scheduled_to": {today.Format(time.DateOnly)}, "description": {"Coffee"}, "is_recurrent": {""},
	}); res.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	page, err := repo.GetTransactionsPage(ctx, models.TxFilter{}, time.Time{}, &time.Time{})
	if err != nil || len(page.History) != 1 {
		t.Fatalf("history = %v, %v", len(page.History), err)
	}
	path := "/transactions/" + page.History[0].ID + "/pick/date"

	for i, c := range []struct {
		from string
		list bool
	}{
		{"https://x/transactions", true},
		{"https://x/transactions?acc=" + bank.ID, true},
		{"https://x/accounts?acc=" + bank.ID, false},
		{"https://x/", false},
		{"", false},
	} {
		day := today.AddDate(0, 0, -i-1).Format(time.DateOnly)
		res, body := do("PUT", path, c.from, url.Values{"scheduled_to": {day}})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%q: status %d: %s", c.from, res.StatusCode, body)
		}
		if got := strings.Contains(body, `id="tx-list"`); got != c.list {
			t.Errorf("%q: list answered = %v, want %v", c.from, got, c.list)
		}
		if !strings.Contains(body, "Coffee") {
			t.Errorf("%q: details not answered", c.from)
		}
	}
}
