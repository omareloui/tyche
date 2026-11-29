package router_test

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/jwt"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/router"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

// TestPaybackMatch matches the incomes received to the paybacks scheduled for
// what the user bought for someone: by hand from either side (keeping the
// rest pending or settling it), by itself on coming in, and unlinked back.
func TestPaybackMatch(t *testing.T) {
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
	card := newTestAccount(t, repo, ctx, "Card", "EGP", models.AccKindBankAcc, 50_000)
	bank := newTestAccount(t, repo, ctx, "Current", "EGP", models.AccKindBankAcc, 0)
	marwan := &models.Counterparty{ID: idgen.New(), Name: "Marwan"}
	zaky := &models.Counterparty{ID: idgen.New(), Name: "Mohamed Zaky"}
	for _, cp := range []*models.Counterparty{marwan, zaky} {
		if err := repo.CreateCounterparty(ctx, cp); err != nil {
			t.Fatal(err)
		}
	}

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

	today := time.Now().UTC().Truncate(24 * time.Hour)
	// buy saves an expense bought for Marwan, its payback scheduled.
	buy := func(desc string, amount float64) (*models.Transaction, *models.Transaction) {
		t.Helper()
		exp := &models.Transaction{
			ID: idgen.New(), Account: *card, Kind: models.ExpenseTxKind, Amount: amount,
			Description: desc, ScheduledTo: today, FulfilledAt: today, ForPerson: marwan,
		}
		if err := repo.CreateForOthers(ctx, exp, true, today); err != nil {
			t.Fatal(err)
		}
		return exp, pendingOf(t, repo, ctx, exp.ID)
	}
	income := func(amount float64, cp *models.Counterparty) *models.Transaction {
		t.Helper()
		tx := &models.Transaction{
			ID: idgen.New(), Account: *bank, Kind: models.IncomeTxKind, Amount: amount,
			Counterparty: cp, ScheduledTo: today, FulfilledAt: today,
		}
		if err := repo.CreateTransaction(ctx, tx, nil, nil); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	get := func(id string) *models.Transaction {
		t.Helper()
		tx, err := repo.GetTransaction(ctx, id)
		if err != nil {
			t.Fatalf("getting %s: %v", id, err)
		}
		return tx
	}

	t.Run("less than pending keeps the rest pending, wrong match restores it", func(t *testing.T) {
		exp, pending := buy("Apple watch", 18_166.82)
		in := income(17_685, zaky)

		res, body := do("GET", "/transactions/"+in.ID+"/reimburses", nil)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "Apple watch") || !strings.Contains(body, `name="settle"`) {
			t.Fatalf("picker %d: should offer the expense and ask about the rest:\n%s", res.StatusCode, body)
		}
		if res, body := do("PUT", "/transactions/"+in.ID+"/reimburses", url.Values{"expense_id": {exp.ID}}); res.StatusCode != http.StatusOK {
			t.Fatalf("link %d: %s", res.StatusCode, body)
		}
		got := get(in.ID)
		if got.ReimbursesID != exp.ID || got.MatchedPayback == nil {
			t.Fatalf("income reimburses %q, matched %v", got.ReimbursesID, got.MatchedPayback)
		}
		if got.Counterparty == nil || got.Counterparty.ID != zaky.ID {
			t.Errorf("income's counterparty changed: %v", got.Counterparty)
		}
		if p := get(pending.ID); !near(p.Amount, 481.82) || !p.FulfilledAt.IsZero() {
			t.Errorf("pending = %v, want 481.82 still scheduled", p.Amount)
		}
		if e := get(exp.ID); !near(e.Reimbursed, 18_166.82) {
			t.Errorf("reimbursed = %v, want the whole price (paid + pending)", e.Reimbursed)
		}

		if res, body := do("DELETE", "/transactions/"+in.ID+"/reimburses", nil); res.StatusCode != http.StatusOK {
			t.Fatalf("unlink %d: %s", res.StatusCode, body)
		}
		if got := get(in.ID); got.ReimbursesID != "" || got.MatchedPayback != nil {
			t.Errorf("still linked: %q %v", got.ReimbursesID, got.MatchedPayback)
		}
		if p := get(pending.ID); !near(p.Amount, 18_166.82) {
			t.Errorf("pending = %v, want 18,166.82 back", p.Amount)
		}
	})

	t.Run("settle drops the rest, unlinking writes it again", func(t *testing.T) {
		exp, pending := buy("Headphones", 1000)
		in := income(900, nil)
		if res, body := do("PUT", "/transactions/"+pending.ID+"/payback-match", url.Values{"income_id": {in.ID}, "settle": {"1"}}); res.StatusCode != http.StatusOK {
			t.Fatalf("match %d: %s", res.StatusCode, body)
		}
		if _, err := repo.GetTransaction(ctx, pending.ID); err == nil {
			t.Error("payback still there after settling")
		}
		got := get(in.ID)
		if got.Counterparty == nil || got.Counterparty.ID != marwan.ID {
			t.Errorf("income without a person should take Marwan, got %v", got.Counterparty)
		}
		if e := get(exp.ID); !near(e.Reimbursed, 900) {
			t.Errorf("reimbursed = %v, want 900", e.Reimbursed)
		}

		if err := repo.UnlinkReimbursement(ctx, in.ID); err != nil {
			t.Fatal(err)
		}
		if got := get(in.ID); got.Counterparty != nil {
			t.Errorf("person taken should be cleared, got %v", got.Counterparty)
		}
		p := get(pending.ID)
		if !near(p.Amount, 1000) || p.ReimbursesID != exp.ID || !p.FulfilledAt.IsZero() || p.Counterparty == nil || p.Counterparty.ID != marwan.ID {
			t.Errorf("payback written again = %+v", p)
		}
	})

	t.Run("picker from the payback flags the likely payment", func(t *testing.T) {
		_, pending := buy("Shoes", 2000)
		likely := income(1950, marwan)
		res, body := do("GET", "/transactions/"+pending.ID+"/payback-match", nil)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, likely.ID) || !strings.Contains(body, "Likely") {
			t.Fatalf("picker %d:\n%s", res.StatusCode, body)
		}
		if res, _ := do("GET", "/transactions/"+likely.ID+"/payback-match", nil); res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("an income received isn't a payback pending: %d", res.StatusCode)
		}
	})

	t.Run("comes in from the person: matched by itself", func(t *testing.T) {
		exp, pending := buy("Jacket", 3000)
		in := &models.Transaction{
			ID: idgen.New(), Account: *bank, Kind: models.IncomeTxKind, Amount: 2900,
			Counterparty: &models.Counterparty{ID: marwan.ID}, ScheduledTo: today.Add(time.Hour), FulfilledAt: today.Add(time.Hour),
			NeedsReview: true,
		}
		// The Shoes' payback (2000) is far off: only the Jacket's matches.
		if _, err := repo.QuickAdd(ctx, "marwan paid 2900", "", []*models.Transaction{in}); err != nil {
			t.Fatal(err)
		}
		got := get(in.ID)
		if got.ReimbursesID != exp.ID || got.MatchedPayback == nil || !got.MatchedPayback.Auto {
			t.Fatalf("not matched by itself: reimburses %q, %+v", got.ReimbursesID, got.MatchedPayback)
		}
		if p := get(pending.ID); !near(p.Amount, 100) {
			t.Errorf("pending = %v, want 100 left", p.Amount)
		}

		// Deleting the payment: the payback is pending again.
		if err := repo.DeleteTransaction(ctx, got); err != nil {
			t.Fatal(err)
		}
		if p := get(pending.ID); !near(p.Amount, 3000) {
			t.Errorf("pending = %v after deleting the payment, want 3000", p.Amount)
		}
	})

	t.Run("someone else, or two alike: left to the user", func(t *testing.T) {
		buy("Bag", 500)
		buy("Belt", 500)
		in := &models.Transaction{
			ID: idgen.New(), Account: *bank, Kind: models.IncomeTxKind, Amount: 500,
			Counterparty: &models.Counterparty{ID: marwan.ID}, ScheduledTo: today, FulfilledAt: today,
		}
		other := &models.Transaction{
			ID: idgen.New(), Account: *bank, Kind: models.IncomeTxKind, Amount: 500,
			Counterparty: &models.Counterparty{ID: zaky.ID}, ScheduledTo: today, FulfilledAt: today,
		}
		if _, err := repo.QuickAdd(ctx, "paid", "", []*models.Transaction{in, other}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{in.ID, other.ID} {
			if got := get(id); got.ReimbursesID != "" {
				t.Errorf("%s matched by itself, should be left to the user", id)
			}
		}
	})
}

// pendingOf is the payback still pending of the expense id.
func pendingOf(t *testing.T, repo *repository.Repository, ctx context.Context, id string) *models.Transaction {
	t.Helper()
	page, err := repo.GetTransactionsPage(ctx, models.TxFilter{}, time.Time{}, &time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]models.Transaction{page.Upcoming, page.History} {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			for j := range list[i].Reimbursements {
				if r := &list[i].Reimbursements[j]; r.FulfilledAt.IsZero() {
					return r
				}
			}
		}
	}
	t.Fatalf("no payback pending for %s", id)
	return nil
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.005 }
