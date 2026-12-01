package router_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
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

// TestSplitItem undoes a merge: the merged item's names split out of the
// target take back the lines written with them and their merchants.
func TestSplitItem(t *testing.T) {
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
	shop := &models.Counterparty{ID: idgen.New(), Name: "Shop", IsMerchant: true}
	mart := &models.Counterparty{ID: idgen.New(), Name: "Mart", IsMerchant: true}
	for _, cp := range []*models.Counterparty{shop, mart} {
		if err := repo.CreateCounterparty(ctx, cp); err != nil {
			t.Fatal(err)
		}
	}
	on := tenantToday().AddDate(0, 0, -2)
	newTx := func(cp *models.Counterparty, items ...models.TxItem) *models.Transaction {
		t.Helper()
		tx := &models.Transaction{
			ID: idgen.New(), Account: *bank, Kind: models.ExpenseTxKind, Amount: models.TxItemsTotal(items),
			Counterparty: cp, ScheduledTo: on, FulfilledAt: on, Items: items,
		}
		if err := repo.CreateTransaction(ctx, tx, nil, nil); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	t1 := newTx(shop, models.TxItem{Name: "Milk", Quantity: 1, UnitPrice: 10, Total: 10})
	t2 := newTx(mart, models.TxItem{Name: "LABAN 1L.", Quantity: 1, UnitPrice: 15, Total: 15})
	t3 := newTx(mart, models.TxItem{Name: "Laban", Quantity: 1, UnitPrice: 14, Total: 14})

	itemOf := func(txID string) string {
		t.Helper()
		lines, err := repo.GetTxItems(ctx, txID)
		if err != nil {
			t.Fatal(err)
		}
		return lines[0].ItemID
	}
	milk, laban := itemOf(t1.ID), itemOf(t2.ID)
	if itemOf(t3.ID) == laban || milk == laban {
		t.Fatal("expected three items")
	}

	h := handler.New(repo, valid.New(), sanitizer.New(), nil, sharedTemplates(t), nil)
	srv := httptest.NewServer(router.New(h))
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

	// Merge both laban items into milk: milk has every line and merchant.
	for _, id := range []string{laban, itemOf(t3.ID)} {
		if res, _ := do("POST", "/items/"+id+"/merge", url.Values{"into_id": {milk}}); res.StatusCode != 200 {
			t.Fatalf("merge: %d", res.StatusCode)
		}
	}
	m, err := repo.GetItem(ctx, milk)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Item.Aliases) != 2 || m.Merchants != 2 {
		t.Fatalf("merged milk = %v, %d merchants", m.Item.Aliases, m.Merchants)
	}

	// The form; an item without aliases has none.
	if res, body := do("GET", "/items/"+milk+"/split?alias="+url.QueryEscape(m.Item.Aliases[0]), nil); res.StatusCode != 200 || !strings.Contains(body, "Aliases to split out") || !strings.Contains(body, "checked") {
		t.Errorf("split form: %d", res.StatusCode)
	}
	// Nothing picked, or a name taken, is answered with the form.
	if res, body := do("POST", "/items/"+milk+"/split", url.Values{"name": {"x"}}); res.StatusCode != 200 || !strings.Contains(body, "Pick the aliases") {
		t.Errorf("nothing picked: %d", res.StatusCode)
	}
	if _, body := do("POST", "/items/"+milk+"/split", url.Values{"alias": m.Item.Aliases, "name": {"milk"}}); !strings.Contains(body, "Another item has this name") {
		t.Error("a name the item keeps went through")
	}

	// Splitting both names out, named after the first.
	res, body := do("POST", "/items/"+milk+"/split", url.Values{"alias": m.Item.Aliases})
	if res.StatusCode != 200 || res.Header.Get("HX-Retarget") != "#drawer" {
		t.Fatalf("split: %d %q", res.StatusCode, res.Header.Get("HX-Retarget"))
	}
	split := itemOf(t2.ID)
	if split == milk || itemOf(t3.ID) != split || itemOf(t1.ID) != milk {
		t.Errorf("lines after the split: %s %s %s (milk %s)", itemOf(t1.ID), split, itemOf(t3.ID), milk)
	}
	n, err := repo.GetItem(ctx, split)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, n.Item.Name) || n.Merchants != 1 || len(n.Item.Aliases) != 1 {
		t.Errorf("split item = %q %v, %d merchants", n.Item.Name, n.Item.Aliases, n.Merchants)
	}
	m, _ = repo.GetItem(ctx, milk)
	if len(m.Item.Aliases) != 0 {
		t.Errorf("milk aliases after the split = %v", m.Item.Aliases)
	}
	if slices.Contains(m.Item.Aliases, n.Item.Name) {
		t.Error("the split name is still milk's")
	}
	if res, _ := do("GET", "/items/"+milk+"/split", nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("split form without aliases: %d, want 404", res.StatusCode)
	}
}
