package router_test

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	"github.com/omareloui/tyche/internal/router"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

func TestSMSBalanceSync(t *testing.T) {
	repo, ctx, usr := setupTenant(t)
	egp, err := repo.GetCurrencyByString(ctx, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	usr.Email, usr.DefaultCurrency = "e2e@example.com", *egp
	if err := repo.CreateUser(ctx, usr); err != nil {
		t.Fatal(err)
	}
	kinds, err := repo.GetAccountKinds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	acc := &models.Account{ID: idgen.New(), Name: "HSBC", Amount: 10000, Currency: *egp, SmsRefs: []string{"123-456***-789"}}
	for _, k := range kinds {
		if k.Enum == models.AccKindBankAcc {
			acc.Kind = k
		}
	}
	if err := repo.CreateAccount(ctx, acc); err != nil {
		t.Fatal(err)
	}

	device := &models.Device{ID: idgen.New(), Name: "test", InstallID: "install-1", TokenID: idgen.New()}
	if err := repo.RegisterDevice(ctx, device); err != nil {
		t.Fatal(err)
	}
	token, err := jwt.NewDeviceToken(usr, device.ID, device.TokenID, "")
	if err != nil {
		t.Fatal(err)
	}
	pair, err := jwt.NewPair(usr)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(router.New(handler.New(repo, valid.New(), sanitizer.New(), nil, sharedTemplates(t), nil)))
	t.Cleanup(srv.Close)

	// ingest posts a 220 EGP purchase on day of November 2026 stating the
	// balance after it.
	ingest := func(day int, balance string) {
		t.Helper()
		body := fmt.Sprintf("From HSBC: %02dNOV26 SHOP Purchase from 123-456***-789 EGP 220.00- Your available balance is EGP %s", day, balance)
		at := time.Date(2026, 11, day, 12, 0, 0, 0, time.UTC)
		b, _ := json.Marshal(map[string]any{"messages": []map[string]any{{"sender": "HSBC", "body": body, "received_at": at}}})
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sms", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out ingestResp
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("ingest: status %d, %v", res.StatusCode, err)
		}
		if out.Results[0].Status != "parsed" {
			t.Fatalf("sms %s: %s", out.Results[0].Status, out.Results[0].Error)
		}
	}
	balance := func() float64 {
		t.Helper()
		a, err := repo.GetAccount(ctx, acc.ID)
		if err != nil {
			t.Fatal(err)
		}
		return a.Amount
	}
	corrections := func() []models.Transaction {
		t.Helper()
		txs, err := repo.GetTransactions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []models.Transaction
		for _, tx := range txs {
			if tx.Kind == models.AdjustmentTxKind && tx.Description == models.BalanceFixDescription {
				out = append(out, tx)
			}
		}
		return out
	}

	t.Run("off by default", func(t *testing.T) {
		ingest(20, "4,554.36")
		if got := balance(); !near(got, 9780) {
			t.Errorf("balance = %v, want 9780", got)
		}
		if n := len(corrections()); n != 0 {
			t.Errorf("got %d corrections, want none", n)
		}
	})

	t.Run("turned on in the settings", func(t *testing.T) {
		form := url.Values{"sms_balance_sync": {"on"}}
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/settings/sms", strings.NewReader(form.Encode()))
		req.Header.Set("HX-Request", "true")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("got %d", res.StatusCode)
		}
		if on, _ := repo.GetSMSBalanceSync(ctx); !on {
			t.Fatal("balance sync is still off")
		}
	})

	t.Run("sets the balance to the sms'", func(t *testing.T) {
		ingest(21, "4,334.36")
		if got := balance(); !near(got, 4334.36) {
			t.Errorf("balance = %v, want 4334.36", got)
		}
		c := corrections()
		if len(c) != 1 {
			t.Fatalf("got %d corrections, want 1", len(c))
		}
		if c[0].Account.ID != acc.ID || !near(c[0].Amount, -5225.64) {
			t.Errorf("unexpected correction %+v", c[0])
		}
	})

	t.Run("folds an sms older than the last correction into it", func(t *testing.T) {
		ingest(19, "99,999.00")
		if got := balance(); !near(got, 4334.36) {
			t.Errorf("balance = %v, want 4334.36", got)
		}
		c := corrections()
		if len(c) != 1 || !near(c[0].Amount, -5005.64) {
			t.Errorf("got corrections %+v, want one of -5005.64", c)
		}
	})
}

