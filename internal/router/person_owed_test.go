package router_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/jwt"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/router"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

// TestPersonOwed shows what a person owes in their details (a split bill's
// share with its lines, something bought for them, their debt), then marks
// it all paid.
func TestPersonOwed(t *testing.T) {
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
	ali := &models.Counterparty{ID: idgen.New(), Name: "Ali"}
	shop := &models.Counterparty{ID: idgen.New(), Name: "Pizza Place", IsMerchant: true}
	for _, cp := range []*models.Counterparty{ali, shop} {
		if err := repo.CreateCounterparty(ctx, cp); err != nil {
			t.Fatal(err)
		}
	}
	bank := newTestAccount(t, repo, ctx, "Bank", "EGP", models.AccKindBankAcc, 1000)
	lent := newTestAccount(t, repo, ctx, "Ali debt", "EGP", models.AccKindDebt, 50)
	lent.Counterparty = ali
	if err := repo.UpdateAccount(ctx, lent); err != nil {
		t.Fatal(err)
	}

	on := tenantToday().AddDate(0, 0, -1)
	bill := &models.Transaction{
		ID: idgen.New(), Account: *bank, Kind: models.ExpenseTxKind, Amount: 330, ScheduledTo: on, FulfilledAt: on,
		Counterparty: shop, Description: "Dinner",
		Items: []models.TxItem{
			{Name: "Pizza", Quantity: 3, UnitPrice: 100, Total: 300},
			{Kind: models.TxItemService, Total: 30},
		},
	}
	if err := repo.CreateTransaction(ctx, bill, nil, nil); err != nil {
		t.Fatal(err)
	}
	lines, err := repo.GetTxItems(ctx, bill.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveTxSplit(ctx, bill.ID, []string{ali.ID}, map[string]models.SplitItemShare{
		lines[0].ID: {With: []models.ItemShare{{Person: ali.ID, Units: 2}, {Person: models.SplitMe, Units: 1}}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	s, err := repo.GetTxSplit(ctx, bill.ID)
	if err != nil {
		t.Fatal(err)
	}
	res := s.Compute()
	if _, err := repo.RequestSplitPayments(ctx, s.Tx, res.ToRequest(), tenantToday()); err != nil {
		t.Fatal(err)
	}

	gift := &models.Transaction{
		ID: idgen.New(), Account: *bank, Kind: models.ExpenseTxKind, Amount: 80, ScheduledTo: on, FulfilledAt: on,
		Description: "Book",
	}
	if err := repo.CreateTransaction(ctx, gift, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetForOthers(ctx, gift.ID, true, ali, true, tenantToday()); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(router.New(handler.New(repo, valid.New(), sanitizer.New(), nil, sharedTemplates(t), nil)))
	t.Cleanup(srv.Close)
	do := func(method, path string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, nil)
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

	owed, err := repo.GetPersonOwed(ctx, ali, models.PersonSettledBills)
	if err != nil {
		t.Fatal(err)
	}
	if len(owed.Pending) != 2 || len(owed.Settled) != 0 || len(owed.Debts) != 1 {
		t.Fatalf("owed = %d pending, %d settled, %d debts; want 2, 0, 1", len(owed.Pending), len(owed.Settled), len(owed.Debts))
	}
	// Ali had 2 of 3 pizzas (200) and half the service (15: no rate, so per head).
	var split *models.PersonOwedBill
	for i := range owed.Pending {
		if owed.Pending[i].Split {
			split = &owed.Pending[i]
		}
	}
	if split == nil || split.Owed != 215 || split.Share != 215 || split.ShareDiffers() || split.Left() != 215 || len(split.Items) != 1 || split.Items[0].Units != 2 || len(split.Charges) != 1 {
		t.Fatalf("split bill = %+v", split)
	}
	if got := owed.Totals(false); len(got) != 1 || got[0].Amount != 295 {
		t.Errorf("totals = %+v, want 295", got)
	}
	if got := owed.Totals(true); len(got) != 1 || got[0].Amount != 345 {
		t.Errorf("totals with debt = %+v, want 345", got)
	}
	text := owed.Text(true)
	for _, want := range []string{"Ali", "Pizza Place · Dinner", "Pizza · 2 of 3", "Book", "Lent", "Total: "} {
		if !strings.Contains(text, want) {
			t.Errorf("text misses %q:\n%s", want, text)
		}
	}

	t.Run("in the details", func(t *testing.T) {
		res, body := do(http.MethodGet, "/counterparties/"+ali.ID+"/details")
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d", res.StatusCode)
		}
		for _, want := range []string{"Owes you", "2 bills", "Pizza Place · Dinner", "Bought for them", "Mark all paid", "Include their debt account"} {
			if !strings.Contains(body, want) {
				t.Errorf("details miss %q", want)
			}
		}
		if _, body := do(http.MethodGet, "/counterparties/"+shop.ID+"/details"); strings.Contains(body, "Owes you") {
			t.Error("a merchant's details show what it owes")
		}
	})

	t.Run("changing the split changes the payment asked, not a new one", func(t *testing.T) {
		form := url.Values{"person": {ali.ID}, "share_" + lines[0].ID: {ali.ID + ":1", models.SplitMe + ":2"}}
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/transactions/"+bill.ID+"/split", strings.NewReader(form.Encode()))
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Target", "txd-panel")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d", res.StatusCode)
		}
		_ = b
		// Headers are read as Latin-1: anything past ASCII is escaped.
		got := res.Header.Get("HX-Trigger")
		var ev struct {
			Toast struct{ Lines []string } `json:"toast"`
		}
		if err := json.Unmarshal([]byte(got), &ev); err != nil || len(ev.Toast.Lines) != 1 || ev.Toast.Lines[0] != "Ali's payment: E£ 215 → E£ 115" {
			t.Errorf("HX-Trigger = %q, want a toast of Ali's payment updated", got)
		}
		for _, r := range got {
			if r > 127 {
				t.Errorf("HX-Trigger has %q past ASCII", r)
				break
			}
		}
		tx, err := repo.GetTransaction(ctx, bill.ID)
		if err != nil {
			t.Fatal(err)
		}
		// 1 pizza (100) + half the service (15), the one payback lowered.
		if len(tx.Reimbursements) != 1 || tx.Reimbursements[0].Amount != 115 {
			t.Fatalf("reimbursements = %d, first %v; want one of 115", len(tx.Reimbursements), tx.Reimbursements[0].Amount)
		}
	})

	t.Run("the details update the payment asked when the split changed", func(t *testing.T) {
		// Changed without syncing (e.g. its items edited): 2 pizzas again.
		if err := repo.SaveTxSplit(ctx, bill.ID, []string{ali.ID}, map[string]models.SplitItemShare{
			lines[0].ID: {With: []models.ItemShare{{Person: ali.ID, Units: 2}, {Person: models.SplitMe, Units: 1}}},
		}, nil); err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/transactions/"+bill.ID+"/details", nil)
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Target", "txd-panel")
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(b), "Update payments") {
			t.Fatal("the details offer no update of the payments")
		}

		req, _ = http.NewRequest(http.MethodPost, srv.URL+"/transactions/"+bill.ID+"/split/request", strings.NewReader("from=details"))
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Target", "txd-panel")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		if res, err = http.DefaultClient.Do(req); err != nil {
			t.Fatal(err)
		}
		b, _ = io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK || strings.Contains(string(b), "Update payments") {
			t.Fatalf("status %d, still offering the update", res.StatusCode)
		}
		tx, err := repo.GetTransaction(ctx, bill.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(tx.Reimbursements) != 1 || tx.Reimbursements[0].Amount != 215 {
			t.Fatalf("reimbursements = %d, first %v; want one of 215", len(tx.Reimbursements), tx.Reimbursements[0].Amount)
		}
	})

	t.Run("mark all paid", func(t *testing.T) {
		before, err := repo.GetAccount(ctx, bank.ID)
		if err != nil {
			t.Fatal(err)
		}
		res, body := do(http.MethodPost, "/counterparties/"+ali.ID+"/owed/settle")
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		if !strings.Contains(body, "Nothing left to pay back") || !strings.Contains(body, "Paid back (2 latest)") {
			t.Errorf("answer:\n%s", body)
		}
		after, err := repo.GetAccount(ctx, bank.ID)
		if err != nil {
			t.Fatal(err)
		}
		if after.Amount-before.Amount != 295 {
			t.Errorf("bank moved %v, want 295", after.Amount-before.Amount)
		}
		if res, _ := do(http.MethodPost, "/counterparties/"+shop.ID+"/owed/settle"); res.StatusCode != http.StatusNotFound {
			t.Errorf("merchant settle status %d, want 404", res.StatusCode)
		}
	})
}
