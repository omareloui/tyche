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

// TestHistoricalByHand adds past data from the create form (not moving the
// balance), refuses it ahead or repeating, and flips a transaction between
// past data and counted from its details.
func TestHistoricalByHand(t *testing.T) {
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
	do := func(method, path string, form url.Values) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	day := func(daysAgo int) string { return tenantToday().AddDate(0, 0, -daysAgo).Format(time.DateOnly) }
	create := func(desc, date string, extra url.Values) (*http.Response, string) {
		t.Helper()
		form := url.Values{
			"kind": {models.ExpenseTxKind.String()}, "account_id": {bank.ID}, "amount": {"100"},
			"scheduled_to": {date}, "description": {desc},
		}
		for k, v := range extra {
			form[k] = v
		}
		return do("POST", "/transactions", form)
	}
	find := func(desc string) *models.Transaction {
		t.Helper()
		txs, err := repo.GetTransactions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for i := range txs {
			if txs[i].Description == desc {
				tx, err := repo.GetTransaction(ctx, txs[i].ID)
				if err != nil {
					t.Fatal(err)
				}
				return tx
			}
		}
		return nil
	}
	past := url.Values{"historical": {"on"}}

	if res, body := create("Old rent", day(40), past); res.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	tx := find("Old rent")
	if tx == nil || !tx.Historical || tx.FulfilledAt.IsZero() {
		t.Fatalf("tx = %+v", tx)
	}
	assertBalance(t, ctx, repo, bank.ID, 1000)
	// its row has the Past chip, even with nothing else to chip
	if _, page := do("GET", "/transactions", nil); !strings.Contains(page, "Past data: not counted in the account") {
		t.Error("the row has no Past chip")
	}

	// refused ahead of today and repeating, nothing saved
	if res, body := create("Ahead", day(-3), past); res.StatusCode != http.StatusOK || !strings.Contains(body, "be ahead of today") || find("Ahead") != nil {
		t.Errorf("ahead: status %d, saved %v", res.StatusCode, find("Ahead") != nil)
	}
	rep := url.Values{"historical": {"on"}, "is_recurrent": {"on"}, "every": {"1"}, "unit": {"3"}}
	if res, body := create("Repeating", day(1), rep); res.StatusCode != http.StatusOK || !strings.Contains(body, "t repeat") || find("Repeating") != nil {
		t.Errorf("repeating: status %d, saved %v", res.StatusCode, find("Repeating") != nil)
	}

	// counted in the balance from its details, then past data again
	if res, body := do("PUT", "/transactions/"+tx.ID+"/historical", url.Values{"on": {"0"}}); res.StatusCode != http.StatusOK || !strings.Contains(body, "Mark as past data") {
		t.Fatalf("counting it: status %d", res.StatusCode)
	}
	assertBalance(t, ctx, repo, bank.ID, 900)
	if res, body := do("PUT", "/transactions/"+tx.ID+"/historical", url.Values{"on": {"1"}}); res.StatusCode != http.StatusOK || !strings.Contains(body, "Count it in the balance") {
		t.Fatalf("past again: status %d", res.StatusCode)
	}
	assertBalance(t, ctx, repo, bank.ID, 1000)
	if got := find("Old rent"); !got.Historical {
		t.Error("not past data again")
	}

	// a scheduled one can't be
	if res, _ := create("Upcoming", day(-5), nil); res.StatusCode != http.StatusOK {
		t.Fatal("creating the upcoming one")
	}
	up := find("Upcoming")
	if res, _ := do("PUT", "/transactions/"+up.ID+"/historical", url.Values{"on": {"1"}}); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("scheduled: status %d, want 422", res.StatusCode)
	}
	assertBalance(t, ctx, repo, bank.ID, 1000)
}
