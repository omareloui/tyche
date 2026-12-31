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

// TestTxListUnitsAnswers answers a change to one transaction with the parts
// of the list it made stale (its day, month header, the review banner), not
// the whole list.
func TestTxListUnitsAnswers(t *testing.T) {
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
		req.Header.Set("X-Tx-Until", "all")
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
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: status %d: %s", method, path, res.StatusCode, b)
		}
		return res, string(b)
	}

	const onPage, offPage = "https://x/transactions", "https://x/accounts"
	today := time.Now()
	for i, name := range []string{"Coffee", "Lunch", "Books"} {
		do("POST", "/transactions", offPage, url.Values{
			"kind": {models.ExpenseTxKind.String()}, "account_id": {bank.ID}, "amount": {"100"},
			"scheduled_to": {today.AddDate(0, 0, -10*i-1).Format(time.DateOnly)}, "description": {name}, "is_recurrent": {""},
		})
	}
	page, err := repo.GetTransactionsPage(ctx, models.TxFilter{}, time.Time{}, &time.Time{})
	if err != nil || len(page.History) != 3 {
		t.Fatalf("history = %v, %v", len(page.History), err)
	}
	id := page.History[0].ID

	units := func(what string, res *http.Response, body string) {
		t.Helper()
		if strings.Contains(body, `id="tx-list"`) {
			t.Errorf("%s: the whole list answered", what)
		}
		for _, want := range []string{`id="tx-day-`, `id="tx-month-head-`, `id="tx-review-slot"`, "data-tx-unit"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %s", what, want)
			}
		}
	}
	for _, method := range []string{"PUT", "DELETE"} {
		res, body := do(method, "/transactions/"+id+"/reviewed", onPage, nil)
		if got := res.Header.Get("HX-Reswap"); got != "none" {
			t.Errorf("%s reviewed: HX-Reswap = %q", method, got)
		}
		units(method+" reviewed", res, body)
	}

	res, body := do("PUT", "/transactions/"+id+"/pick/date", onPage, url.Values{"scheduled_to": {today.AddDate(0, 0, -3).Format(time.DateOnly)}})
	units("date pick", res, body)
	if !strings.Contains(body, "Coffee") {
		t.Error("date pick: details not answered")
	}

	if _, body := do("PUT", "/transactions/"+id+"/reviewed", offPage, nil); strings.Contains(body, "data-tx-unit") || strings.Contains(body, `id="tx-list"`) {
		t.Error("off the page: list parts answered")
	}

	// A bulk edit of one of the three, moved to another day: units.
	res, body = do("POST", "/transactions/bulk-edit", onPage, url.Values{"id": {id}, "scheduled_to": {today.AddDate(0, 0, -5).Format(time.DateOnly)}})
	if got := res.Header.Get("HX-Reswap"); got != "none" {
		t.Errorf("bulk edit: HX-Reswap = %q", got)
	}
	units("bulk edit", res, body)

	// Mark all reviewed, one needing review: units.
	do("DELETE", "/transactions/"+id+"/reviewed", onPage, nil)
	res, body = do("PUT", "/transactions/reviewed", onPage, nil)
	if got := res.Header.Get("HX-Reswap"); got != "none" {
		t.Errorf("mark all reviewed: HX-Reswap = %q", got)
	}
	units("mark all reviewed", res, body)
	if tx, err := repo.GetTransaction(ctx, id); err != nil || tx.NeedsReview {
		t.Errorf("not reviewed: %v", err)
	}

	if _, body := do("GET", "/transactions/list", onPage, nil); !strings.Contains(body, `id="tx-list"`) || strings.Contains(body, "hx-swap-oob=\"outerHTML\"") {
		t.Error("GET /transactions/list: not the list in place")
	}
}

// TestTxListRelationUnits answers a change to the links between
// transactions (transfer pair, reimbursement, a picker cancelled) with the
// days of every side, not the whole list.
func TestTxListRelationUnits(t *testing.T) {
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
	wallet := newTestAccount(t, repo, ctx, "Wallet", "EGP", models.AccKindCash, 1000)

	srv := httptest.NewServer(router.New(handler.New(repo, valid.New(), sanitizer.New(), nil, sharedTemplates(t), nil)))
	t.Cleanup(srv.Close)
	const onPage = "https://x/transactions"
	do := func(method, path string, form url.Values) string {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.Header.Set("X-Tx-Until", "all")
		req.Header.Set("HX-Current-URL", onPage)
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: status %d: %s", method, path, res.StatusCode, b)
		}
		return string(b)
	}

	today := time.Now()
	dayOf := func(daysAgo int) string { return today.AddDate(0, 0, -daysAgo).Format(time.DateOnly) }
	create := func(kind models.TxKind, acc *models.Account, daysAgo int, name string) string {
		t.Helper()
		do("POST", "/transactions", url.Values{
			"kind": {kind.String()}, "account_id": {acc.ID}, "amount": {"100"},
			"scheduled_to": {dayOf(daysAgo)}, "description": {name}, "is_recurrent": {""},
		})
		page, err := repo.GetTransactionsPage(ctx, models.TxFilter{}, time.Time{}, &time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		for _, tx := range page.History {
			if tx.Description == name {
				return tx.ID
			}
		}
		t.Fatalf("%s not created", name)
		return ""
	}
	out := create(models.ExpenseTxKind, bank, 1, "Out")
	in := create(models.IncomeTxKind, wallet, 3, "In")
	exp := create(models.ExpenseTxKind, bank, 5, "Dinner")
	back := create(models.IncomeTxKind, bank, 7, "Back")
	for i, name := range []string{"Pad A", "Pad B", "Pad C", "Pad D", "Pad E", "Pad F"} {
		create(models.ExpenseTxKind, bank, 40+i*3, name)
	}

	units := func(what, body string, days ...int) {
		t.Helper()
		if strings.Contains(body, `id="tx-list"`) {
			t.Errorf("%s: the whole list answered", what)
		}
		if !strings.Contains(body, "data-tx-unit") {
			t.Errorf("%s: no units", what)
		}
		for _, d := range days {
			if !strings.Contains(body, `id="tx-day-`+dayOf(d)+`"`) {
				t.Errorf("%s: no day %s", what, dayOf(d))
			}
		}
	}

	units("pair link", do("PUT", "/transactions/"+out+"/transfer-pair", url.Values{"other_id": {in}}), 1, 3)
	if tx, _ := repo.GetTransaction(ctx, out); tx.TransferPairID != in {
		t.Fatal("not paired")
	}
	units("pair unlink", do("DELETE", "/transactions/"+out+"/transfer-pair", nil), 1, 3)

	units("reimbursement link", do("PUT", "/transactions/"+back+"/reimburses", url.Values{"expense_id": {exp}}), 5, 7)
	if tx, _ := repo.GetTransaction(ctx, back); tx.ReimbursesID != exp {
		t.Fatal("not linked")
	}
	units("reimbursement unlink", do("DELETE", "/transactions/"+back+"/reimburses", nil), 5, 7)

	units("picker cancel", do("GET", "/transactions/"+exp, nil), 5)
}
