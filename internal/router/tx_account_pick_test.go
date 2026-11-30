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
	"github.com/omareloui/tyche/web/views"
)

// TestTxAccountPick moves a transaction to another account of its currency
// from its details, its balance effect moving with it.
func TestTxAccountPick(t *testing.T) {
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
	cash := newTestAccount(t, repo, ctx, "Wallet", "EGP", models.AccKindCash, 500)
	usd := newTestAccount(t, repo, ctx, "Dollars", "USD", models.AccKindBankAcc, 50)

	srv := httptest.NewServer(router.New(handler.New(repo, valid.New(), sanitizer.New(), nil, sharedTemplates(t), nil)))
	t.Cleanup(srv.Close)
	do := func(method, path string, form url.Values) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Target", "txd-panel")
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	balance := func(id string) float64 {
		t.Helper()
		a, err := repo.GetAccount(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return a.Amount
	}

	res, body := do("POST", "/transactions", url.Values{
		"kind": {models.ExpenseTxKind.String()}, "account_id": {bank.ID}, "amount": {"100"},
		"scheduled_to": {time.Now().Format(time.DateOnly)}, "description": {"Coffee"}, "is_recurrent": {""},
	})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	page, err := repo.GetTransactionsPage(ctx, models.TxFilter{}, time.Time{}, &time.Time{})
	if err != nil || len(page.History) != 1 {
		t.Fatalf("history = %v, %v", len(page.History), err)
	}
	tx := page.History[0]
	path := "/transactions/" + tx.ID + "/pick/account"

	_, body = do("GET", path, nil)
	if !strings.Contains(body, cash.ID) || strings.Contains(body, usd.ID) {
		t.Error("picker should offer the EGP accounts only")
	}

	if res, body = do("PUT", path, url.Values{"account_id": {usd.ID}}); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("another currency: status %d", res.StatusCode)
	}

	if res, body = do("PUT", path, url.Values{"account_id": {cash.ID}}); res.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	if b, c := balance(bank.ID), balance(cash.ID); b != 1000 || c != 400 {
		t.Errorf("bank = %v, cash = %v, want 1000 / 400", b, c)
	}
	got, err := repo.GetTransaction(ctx, tx.ID)
	if err != nil || got.Account.ID != cash.ID {
		t.Fatalf("account = %v, %v", got.Account.ID, err)
	}
	if !strings.Contains(body, "Wallet") {
		t.Error("details not answered")
	}

	// The date: moved back a day, its time of day kept; never ahead of today
	// while fulfilled.
	datePath := "/transactions/" + tx.ID + "/pick/date"
	if _, body = do("GET", datePath, nil); !strings.Contains(body, "data-datepicker") {
		t.Error("no date picker")
	}
	ahead := time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	if res, _ = do("PUT", datePath, url.Values{"scheduled_to": {ahead}}); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("ahead: status %d", res.StatusCode)
	}
	before := got.ScheduledTo
	day := before.AddDate(0, 0, -2)
	if res, body = do("PUT", datePath, url.Values{"scheduled_to": {day.Format(time.DateOnly)}}); res.StatusCode != http.StatusOK {
		t.Fatalf("date: status %d: %s", res.StatusCode, body)
	}
	if got, err = repo.GetTransaction(ctx, tx.ID); err != nil {
		t.Fatal(err)
	}
	if got.ScheduledTo.Format(time.DateOnly) != day.Format(time.DateOnly) ||
		got.ScheduledTo.Format("15:04:05") != before.Format("15:04:05") {
		t.Errorf("scheduled to = %v, want %v at %v", got.ScheduledTo, day.Format(time.DateOnly), before.Format("15:04:05"))
	}
	if b, c := balance(bank.ID), balance(cash.ID); b != 1000 || c != 400 {
		t.Errorf("balances moved: %v / %v", b, c)
	}

	// A balance correction moves too (a decrease, signed), its balance kept.
	if _, err := repo.FixBalances(ctx, []models.BalanceFix{{AccountID: bank.ID, Amount: 900}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	page, err = repo.GetTransactionsPage(ctx, models.TxFilter{AccountID: bank.ID}, time.Time{}, &time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var adj *models.Transaction
	for i := range page.History {
		if page.History[i].Kind == models.AdjustmentTxKind {
			adj = &page.History[i]
		}
	}
	if adj == nil {
		t.Fatal("no adjustment")
	}
	adjPath := "/transactions/" + adj.ID + "/pick/date"
	if _, body = do("GET", adjPath, nil); !strings.Contains(body, "data-datepicker") {
		t.Error("adjustment: no date picker")
	}
	if res, body = do("PUT", adjPath, url.Values{"scheduled_to": {day.Format(time.DateOnly)}}); res.StatusCode != http.StatusOK {
		t.Fatalf("adjustment date: status %d: %s", res.StatusCode, body)
	}
	if got, err = repo.GetTransaction(ctx, adj.ID); err != nil {
		t.Fatal(err)
	}
	if got.ScheduledTo.Format(time.DateOnly) != day.Format(time.DateOnly) || got.Amount != -100 {
		t.Errorf("adjustment = %v %v, want %v -100", got.ScheduledTo, got.Amount, day.Format(time.DateOnly))
	}
	if b := balance(bank.ID); b != 900 {
		t.Errorf("bank = %v after moving the adjustment, want 900", b)
	}
}

// TestTxTimePick moves a transaction to a time of day on its day, in the
// user's zone, from its details: when it's scheduled and fulfilled.
func TestTxTimePick(t *testing.T) {
	repo, ctx, usr := setupTenant(t)
	egp, err := repo.GetCurrencyByString(ctx, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	usr.Email, usr.DefaultCurrency = "e2e@example.com", *egp
	if err := repo.CreateUser(ctx, usr); err != nil {
		t.Fatal(err)
	}
	cairo, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SetTimezone(ctx, cairo); err != nil {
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
		req.Header.Set("HX-Target", "txd-panel")
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}

	day := time.Now().In(cairo).AddDate(0, 0, -2).Format(time.DateOnly)
	res, body := do("POST", "/transactions", url.Values{
		"kind": {models.ExpenseTxKind.String()}, "account_id": {bank.ID}, "amount": {"100"},
		"scheduled_to": {day}, "description": {"Lunch"}, "is_recurrent": {""},
	})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	page, err := repo.GetTransactionsPage(ctx, models.TxFilter{}, time.Time{}, &time.Time{})
	if err != nil || len(page.History) != 1 {
		t.Fatalf("history = %v, %v", len(page.History), err)
	}
	tx := page.History[0]
	path := "/transactions/" + tx.ID + "/pick/time"

	if _, body = do("GET", path, nil); !strings.Contains(body, "data-time-select") || !strings.Contains(body, "timeSelect(-1, true,") {
		t.Error("no time select opened, without a max for a past day")
	}
	if res, _ = do("PUT", path, url.Values{"time": {"later"}}); res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("HX-Trigger"), "toast") {
		t.Errorf("no time: status %d, trigger %q", res.StatusCode, res.Header.Get("HX-Trigger"))
	}
	if res, body = do("PUT", path, url.Values{"time": {"13:45"}}); res.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	got, err := repo.GetTransaction(ctx, tx.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(got.ScheduledTo.Year(), got.ScheduledTo.Month(), got.ScheduledTo.Day(), 13, 45, 0, 0, cairo)
	if got.ScheduledTo.Format(time.DateOnly) != day || !got.ScheduledTo.Equal(want) {
		t.Errorf("scheduled to = %v, want %v at 13:45 Cairo", got.ScheduledTo, day)
	}
	if !got.FulfilledAt.Equal(want) {
		t.Errorf("fulfilled at = %v, want %v", got.FulfilledAt, want)
	}
	if got.NeedsReview {
		t.Error("still needs review")
	}
	if a, err := repo.GetAccount(ctx, bank.ID); err != nil || a.Amount != 900 {
		t.Errorf("balance = %v, %v, want 900", a.Amount, err)
	}

	// A fulfilled one dated today can't move ahead of now.
	now := time.Now().In(cairo)
	if now.Hour() < 23 {
		res, body = do("POST", "/transactions", url.Values{
			"kind": {models.ExpenseTxKind.String()}, "account_id": {bank.ID}, "amount": {"5"},
			"scheduled_to": {now.Format(time.DateOnly)}, "description": {"Tea"}, "is_recurrent": {""},
		})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		page, err = repo.GetTransactionsPage(ctx, models.TxFilter{Q: "Tea"}, time.Time{}, &time.Time{})
		if err != nil || len(page.History) != 1 {
			t.Fatalf("tea = %v, %v", len(page.History), err)
		}
		teaPath := "/transactions/" + page.History[0].ID + "/pick/time"
		// Dated today and fulfilled: the times after now are locked, and
		// the days after today.
		if _, body = do("GET", teaPath, nil); strings.Contains(body, "timeSelect(-1") {
			t.Error("today's: no max time")
		}
		datePick := "/transactions/" + page.History[0].ID + "/pick/date"
		if _, body = do("GET", datePick, nil); !strings.Contains(body, `data-datepicker-max="`+now.Format(time.DateOnly)+`"`) {
			t.Error("fulfilled: no max day")
		}
		res, body = do("PUT", teaPath, url.Values{"time": {"23:59"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("HX-Trigger"), "ahead of now") ||
			res.Header.Get("HX-Retarget") != "#"+views.QuickPickID("tx", page.History[0].ID, views.QuickPickTime) {
			t.Errorf("ahead: status %d, trigger %q, retarget %q", res.StatusCode, res.Header.Get("HX-Trigger"), res.Header.Get("HX-Retarget"))
		}
		if strings.Contains(body, "Tea") || !strings.Contains(body, "data-time-select") {
			t.Error("ahead: the pick should come back alone")
		}
	}
}

// TestTxFormTime sets a transaction's time of day from its create and edit
// forms: on its day in the user's zone, fulfilled then, never past now.
func TestTxFormTime(t *testing.T) {
	repo, ctx, usr := setupTenant(t)
	egp, err := repo.GetCurrencyByString(ctx, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	usr.Email, usr.DefaultCurrency = "e2e@example.com", *egp
	if err := repo.CreateUser(ctx, usr); err != nil {
		t.Fatal(err)
	}
	cairo, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SetTimezone(ctx, cairo); err != nil {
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
	find := func(desc string) *models.Transaction {
		t.Helper()
		page, err := repo.GetTransactionsPage(ctx, models.TxFilter{Q: desc}, time.Time{}, &time.Time{})
		if err != nil || len(page.History) != 1 {
			t.Fatalf("%s: %v, %v", desc, len(page.History), err)
		}
		tx, err := repo.GetTransaction(ctx, page.History[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		return tx
	}

	now := time.Now().In(cairo)
	day := now.AddDate(0, 0, -3).Format(time.DateOnly)
	form := url.Values{
		"kind": {models.ExpenseTxKind.String()}, "account_id": {bank.ID}, "amount": {"40"},
		"scheduled_to": {day}, "description": {"Lunch"}, "time": {"13:20"}, "is_recurrent": {""},
	}
	if res, body := do("POST", "/transactions", form); res.StatusCode != http.StatusOK {
		t.Fatalf("create: status %d: %s", res.StatusCode, body)
	}
	tx := find("Lunch")
	at := tx.ScheduledTo
	if at.Format(time.DateOnly) != day || !at.Equal(time.Date(at.Year(), at.Month(), at.Day(), 13, 20, 0, 0, cairo)) {
		t.Errorf("scheduled to = %v, want %v 13:20 Cairo", at, day)
	}
	if !tx.FulfilledAt.Equal(at) {
		t.Errorf("fulfilled at = %v, want %v", tx.FulfilledAt, at)
	}

	// Edited to another time: both move; edited with it as it was: kept.
	edit := url.Values{
		"kind": {models.ExpenseTxKind.String()}, "account_id": {bank.ID}, "amount": {"40"},
		"scheduled_to": {day}, "description": {"Lunch"}, "time": {"14:05"},
	}
	if res, body := do("PUT", "/transactions/"+tx.ID, edit); res.StatusCode != http.StatusOK {
		t.Fatalf("edit: status %d: %s", res.StatusCode, body)
	}
	tx = find("Lunch")
	if want := time.Date(at.Year(), at.Month(), at.Day(), 14, 5, 0, 0, cairo); !tx.ScheduledTo.Equal(want) || !tx.FulfilledAt.Equal(want) {
		t.Errorf("edited = %v / %v, want %v", tx.ScheduledTo, tx.FulfilledAt, want)
	}
	edit.Set("description", "Late lunch")
	if res, body := do("PUT", "/transactions/"+tx.ID, edit); res.StatusCode != http.StatusOK {
		t.Fatalf("edit again: status %d: %s", res.StatusCode, body)
	}
	if again := find("Late lunch"); !again.ScheduledTo.Equal(tx.ScheduledTo) || !again.FulfilledAt.Equal(tx.FulfilledAt) {
		t.Errorf("unchanged time moved: %v / %v", again.ScheduledTo, again.FulfilledAt)
	}

	// Today, later than now: refused on the field.
	if now.Hour() < 23 {
		form.Set("scheduled_to", now.Format(time.DateOnly))
		form.Set("time", "23:59")
		form.Set("description", "Dinner")
		res, body := do("POST", "/transactions", form)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "Can&#39;t be later than now") {
			t.Errorf("ahead: status %d, error not shown", res.StatusCode)
		}
	}
}
