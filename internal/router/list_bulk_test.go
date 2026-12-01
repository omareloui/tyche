package router_test

import (
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

// bulkTrigger runs a list page's bulk handler, failing on an error, and
// gives its HX-Trigger.
func bulkTrigger(t *testing.T, fn handlerFn, target string, form url.Values) (string, string) {
	t.Helper()
	w := httptest.NewRecorder()
	c, err := fn(w, "POST", target, "", form)
	if err != nil {
		t.Fatalf("%s: %v", target, err)
	}
	body := ""
	if c != nil {
		var b strings.Builder
		if err := c.Render(t.Context(), &b); err != nil {
			t.Fatal(err)
		}
		body = b.String()
	}
	return w.Header().Get("HX-Trigger"), body
}

func TestItemsBulk(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)
	cat := &models.ItemCategory{Name: "Dairy", Color: "blue"}
	if err := repo.SaveItemCategory(ctx, cat); err != nil {
		t.Fatal(err)
	}
	items := make([]*models.Item, 3)
	for i, n := range []string{"Milk", "Milk 1L", "Cheese"} {
		items[i] = &models.Item{Name: n}
		if err := repo.CreateItem(ctx, items[i]); err != nil {
			t.Fatal(err)
		}
	}

	bulk := callHandler(ctx, h.BulkEditItems)
	trig, body := bulkTrigger(t, bulk, "/items/bulk-edit", url.Values{"id": {items[0].ID, items[2].ID}, "category_id": {cat.ID}})
	if !strings.Contains(trig, `"bulk-done":{"skipped":0,"updated":2}`) || strings.Contains(trig, "items-changed") || body != "" {
		t.Errorf("HX-Trigger = %q, body = %q: want the rows changed in place, nothing off the items page", trig, body)
	}

	// On the items page, the changed rows and the category filters come
	// out of band (keeping its search and filters), not a re-render.
	w := httptest.NewRecorder()
	form := url.Values{"id": {items[2].ID}, "category_id": {models.TxFilterNone}}
	r := httptest.NewRequest("POST", "/items/bulk-edit", strings.NewReader(form.Encode())).WithContext(ctx)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("HX-Current-URL", "http://localhost/items?range="+models.ItemsRangeAll)
	c, err := h.BulkEditItems(w, r)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := c.Render(ctx, &sb); err != nil {
		t.Fatal(err)
	}
	oob := sb.String()
	if strings.Contains(w.Header().Get("HX-Trigger"), "items-changed") ||
		!strings.Contains(oob, `id="item-`+items[2].ID+`"`) || strings.Contains(oob, `id="item-`+items[0].ID+`"`) ||
		!strings.Contains(oob, `id="items-category-filters"`) || strings.Count(oob, "hx-swap-oob") != 4 {
		t.Errorf("HX-Trigger = %q, body = %q: want cheese's row and the sums out of band", w.Header().Get("HX-Trigger"), oob)
	}
	if it, _ := repo.GetItem(ctx, items[2].ID); it.Item.Category != nil {
		t.Errorf("cheese category = %+v, want none", it.Item.Category)
	}
	bulkTrigger(t, bulk, "/items/bulk-edit", url.Values{"id": {items[2].ID}, "category_id": {cat.ID}})
	if it, _ := repo.GetItem(ctx, items[2].ID); it.Item.Category == nil || it.Item.Category.ID != cat.ID {
		t.Errorf("cheese category = %+v, want dairy", it.Item.Category)
	}

	// Merged into the first: the second becomes its alias.
	bulkTrigger(t, bulk, "/items/bulk-edit", url.Values{"id": {items[0].ID, items[1].ID}, "into_id": {items[0].ID}})
	if _, err := repo.GetItem(ctx, items[1].ID); err == nil {
		t.Error("the merged item is still there")
	}
	if it, _ := repo.GetItem(ctx, items[0].ID); !slices.Contains(it.Item.Aliases, "Milk 1L") {
		t.Errorf("aliases = %v, want Milk 1L", it.Item.Aliases)
	}

	trig, _ = bulkTrigger(t, callHandler(ctx, h.DeleteItems), "/items/delete", url.Values{"id": {items[0].ID, items[2].ID}})
	if strings.Contains(trig, "delete-kept") {
		t.Errorf("HX-Trigger = %q, want nothing kept", trig)
	}
	if _, err := repo.GetItem(ctx, items[2].ID); err == nil {
		t.Error("cheese is still there")
	}
}

func TestTagsBulk(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)
	var ids []string
	for _, n := range []string{"Trip", "Gifts"} {
		tg := &models.Tag{Name: n}
		if err := repo.SaveTag(ctx, tg); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tg.ID)
	}
	bulkTrigger(t, callHandler(ctx, h.BulkEditTags), "/tags/bulk-edit", url.Values{"id": ids, "archived": {"1"}})
	tags, err := repo.GetTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range tags {
		if !tg.IsArchived() {
			t.Errorf("%s not archived", tg.Name)
		}
	}
	bulkTrigger(t, callHandler(ctx, h.DeleteTags), "/tags/delete", url.Values{"id": ids})
	if tags, _ := repo.GetTags(ctx); len(tags) != 0 {
		t.Errorf("tags = %d, want none", len(tags))
	}
}

func TestCounterpartiesBulk(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)
	food := &models.Category{ID: idgen.New(), Name: "Food", Color: "red", Kinds: []models.TxKind{models.ExpenseTxKind}}
	if err := repo.CreateCategory(ctx, food); err != nil {
		t.Fatal(err)
	}
	shop := &models.Counterparty{ID: idgen.New(), Name: "Shop", IsMerchant: true}
	cafe := &models.Counterparty{ID: idgen.New(), Name: "Cafe", IsMerchant: true}
	sam := &models.Counterparty{ID: idgen.New(), Name: "Sam"}
	for _, cp := range []*models.Counterparty{shop, cafe, sam} {
		if err := repo.CreateCounterparty(ctx, cp); err != nil {
			t.Fatal(err)
		}
	}
	all := url.Values{"id": {shop.ID, cafe.ID, sam.ID}}
	with := func(k, v string) url.Values {
		f := url.Values{"id": all["id"]}
		f.Set(k, v)
		return f
	}
	bulk := callHandler(ctx, h.BulkEditCounterparties)

	// Only merchants take a default category.
	trig, body := bulkTrigger(t, bulk, "/counterparties/bulk-edit", with("default_category_id", food.ID))
	if !strings.Contains(trig, `"skipped":1,"updated":2`) {
		t.Errorf("HX-Trigger = %q, want 2 updated, 1 skipped", trig)
	}
	if !strings.Contains(body, `hx-swap-oob="afterbegin"`) {
		t.Error("answer misses the cards out of band")
	}
	if cp, _ := repo.GetCounterparty(ctx, cafe.ID); cp.DefaultCategory == nil || cp.DefaultCategory.ID != food.ID {
		t.Errorf("cafe default category = %+v", cp.DefaultCategory)
	}

	bulkTrigger(t, bulk, "/counterparties/bulk-edit", with("add_label", "Local"))
	if cp, _ := repo.GetCounterparty(ctx, sam.ID); !slices.Equal(cp.Labels, []string{"Local"}) {
		t.Errorf("sam labels = %v", cp.Labels)
	}

	bulkTrigger(t, bulk, "/counterparties/bulk-edit", with("archived", "1"))
	if cp, _ := repo.GetCounterparty(ctx, shop.ID); !cp.IsArchived {
		t.Error("shop not archived")
	}

	bulkTrigger(t, bulk, "/counterparties/bulk-edit", url.Values{"id": {shop.ID, cafe.ID}, "into_id": {shop.ID}})
	if _, err := repo.GetCounterparty(ctx, cafe.ID); err == nil {
		t.Error("cafe is still there after merging")
	}

	bulkTrigger(t, callHandler(ctx, h.DeleteCounterparties), "/counterparties/delete", url.Values{"id": {shop.ID, sam.ID}})
	if cps, _ := repo.GetCounterparties(ctx); len(cps) != 0 {
		t.Errorf("counterparties = %d, want none", len(cps))
	}
}

func TestCategoriesBulkDelete(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)
	before, err := repo.GetCategories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, n := range []string{"A", "B"} {
		c := &models.Category{ID: idgen.New(), Name: n, Color: "red", Kinds: []models.TxKind{models.ExpenseTxKind}}
		if err := repo.CreateCategory(ctx, c); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	_, body := bulkTrigger(t, callHandler(ctx, h.DeleteCategories), "/categories/delete", url.Values{"id": ids})
	if !strings.Contains(body, `hx-swap-oob="delete"`) {
		t.Error("answer misses the cards' removal")
	}
	if after, _ := repo.GetCategories(ctx); len(after) != len(before) {
		t.Errorf("categories = %d, want %d", len(after), len(before))
	}
}

func TestGoalsBulkDelete(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)
	bank := newTestAccount(t, repo, ctx, "Bank", "EGP", models.AccKindBankAcc, 1000)
	egp, err := repo.GetCurrencyByString(ctx, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Laptop", "Phone"} {
		if _, err := callHandler(ctx, h.CreateGoal)(httptest.NewRecorder(), "POST", "/goals", "", url.Values{
			"name": {n}, "amount": {"800"}, "currency_id": {egp.ID},
		}); err != nil {
			t.Fatal(err)
		}
	}
	gls, err := repo.GetGoals(ctx)
	if err != nil || len(gls) != 2 {
		t.Fatalf("goals = %d, %v", len(gls), err)
	}
	funded := gls[0].ID
	if _, err := callHandler(ctx, h.MoveGoalMoney)(httptest.NewRecorder(), "POST", "/goals/x/money?dir=deposit", funded, url.Values{
		"amount": {"100"}, "account_id": {bank.ID}, "scheduled_to": {userToday(t)},
	}); err != nil {
		t.Fatal(err)
	}
	trig, _ := bulkTrigger(t, callHandler(ctx, h.DeleteGoals), "/goals/delete", url.Values{"id": {gls[0].ID, gls[1].ID}})
	if !strings.Contains(trig, "delete-kept") || !strings.Contains(trig, funded) {
		t.Errorf("HX-Trigger = %q, want the funded one kept", trig)
	}
	if gls, _ := repo.GetGoals(ctx); len(gls) != 1 || gls[0].ID != funded {
		t.Errorf("goals left = %+v, want the funded one", gls)
	}
}

func TestRecurrentTxsBulk(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)
	bank := newTestAccount(t, repo, ctx, "Bank", "EGP", models.AccKindBankAcc, 1000)
	for _, d := range []string{"Rent", "Gym"} {
		if _, err := callHandler(ctx, h.CreateRecurrentTx)(httptest.NewRecorder(), "POST", "/recurrent-tx", "", url.Values{
			"kind": {models.ExpenseTxKind.String()}, "account_id": {bank.ID}, "amount": {"100"}, "description": {d},
			"scheduled_to": {tenantToday().AddDate(0, 0, 3).Format(time.DateOnly)}, "is_recurrent": {"on"},
			"every": {"1"}, "unit": {strconv.Itoa(int(models.RecurrentUnitMonth))},
		}); err != nil {
			t.Fatal(err)
		}
	}
	rts, err := repo.GetRecurrentTxs(ctx)
	if err != nil || len(rts) != 2 {
		t.Fatalf("recurrent txs = %d, %v", len(rts), err)
	}
	ids := []string{rts[0].ID, rts[1].ID}
	trig, body := bulkTrigger(t, callHandler(ctx, h.BulkEditRecurrentTxs), "/recurrent-tx/bulk-edit", url.Values{"id": ids, "paused": {"1"}})
	if !strings.Contains(trig, `"updated":2`) || !strings.Contains(body, `id="rtx-list"`) {
		t.Errorf("HX-Trigger = %q, list out of band %v", trig, strings.Contains(body, "rtx-list"))
	}
	if rt, _ := repo.GetRecurrentTx(ctx, ids[0]); !rt.IsPaused() {
		t.Error("not paused")
	}
	bulkTrigger(t, callHandler(ctx, h.DeleteRecurrentTxs), "/recurrent-tx/delete", url.Values{"id": ids})
	if rts, _ := repo.GetRecurrentTxs(ctx); len(rts) != 0 {
		t.Errorf("recurrent txs = %d, want none", len(rts))
	}
}

func TestAccountsBulk(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)
	empty := newTestAccount(t, repo, ctx, "Old card", "EGP", models.AccKindBankAcc, 0)
	full := newTestAccount(t, repo, ctx, "Savings", "EGP", models.AccKindBankAcc, 500)
	ids := url.Values{"id": {empty.ID, full.ID}}

	trig, body := bulkTrigger(t, callHandler(ctx, h.BulkEditAccounts), "/accounts/bulk-edit", url.Values{"id": ids["id"], "archived": {"1"}})
	if !strings.Contains(trig, "bulk-done") || !strings.Contains(body, `hx-swap-oob="afterbegin"`) {
		t.Errorf("HX-Trigger = %q, cards out of band %v", trig, strings.Contains(body, "afterbegin"))
	}
	if a, _ := repo.GetAccount(ctx, full.ID); !a.IsArchive {
		t.Error("savings not archived")
	}

	trig, _ = bulkTrigger(t, callHandler(ctx, h.DeleteAccounts), "/accounts/delete", ids)
	if !strings.Contains(trig, "delete-kept") || !strings.Contains(trig, full.ID) {
		t.Errorf("HX-Trigger = %q, want the one with money kept", trig)
	}
	if a, _ := repo.GetAccount(ctx, empty.ID); !a.IsDeleted() {
		t.Error("the empty account isn't deleted")
	}
	if a, _ := repo.GetAccount(ctx, full.ID); a.IsDeleted() {
		t.Error("the account with money got deleted")
	}
}
