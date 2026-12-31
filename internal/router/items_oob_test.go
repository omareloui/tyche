package router_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

// TestItemsOOB checks single item and item category changes answer the
// items page's rows and sums out of band, not an items-changed re-render.
func TestItemsOOB(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)
	cat := &models.ItemCategory{Name: "Dairy", Color: "blue"}
	if err := repo.SaveItemCategory(ctx, cat); err != nil {
		t.Fatal(err)
	}
	items := make([]*models.Item, 3)
	for i, n := range []string{"Milk", "Cheese", "Bread"} {
		items[i] = &models.Item{Name: n}
		if i < 2 {
			items[i].Category = cat
		}
		if err := repo.CreateItem(ctx, items[i]); err != nil {
			t.Fatal(err)
		}
	}
	page := "http://localhost/items?range=" + models.ItemsRangeAll
	call := func(fn func(http.ResponseWriter, *http.Request) (templ.Component, error), method, target, cur string, form url.Values, path map[string]string) (*httptest.ResponseRecorder, string) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, target, strings.NewReader(form.Encode())).WithContext(ctx)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cur != "" {
			r.Header.Set("HX-Current-URL", cur)
		}
		for k, v := range path {
			r.SetPathValue(k, v)
		}
		c, err := fn(w, r)
		if err != nil {
			t.Fatalf("%s %s: %v", method, target, err)
		}
		var sb strings.Builder
		if err := c.Render(ctx, &sb); err != nil {
			t.Fatal(err)
		}
		return w, sb.String()
	}
	rowID := func(it *models.Item) string { return `id="item-` + it.ID + `"` }

	// A rename: the category's rows and the sums, not bread's row.
	w, body := call(h.EditItemCategory, "PUT", "/items/categories/"+cat.ID, page,
		url.Values{"name": {"Milk & co"}, "color": {"blue"}}, map[string]string{"id": cat.ID})
	if strings.Contains(w.Header().Get("HX-Trigger"), "items-changed") ||
		!strings.Contains(body, rowID(items[0])) || !strings.Contains(body, rowID(items[1])) || strings.Contains(body, rowID(items[2])) ||
		!strings.Contains(body, `id="items-category-filters"`) || !strings.Contains(body, "Milk &amp; co") {
		t.Errorf("rename: HX-Trigger = %q, body = %q: want the category's rows and sums out of band", w.Header().Get("HX-Trigger"), body)
	}
	// Off the items page: the drawer alone.
	if w, body := call(h.EditItemCategory, "PUT", "/items/categories/"+cat.ID, "http://localhost/transactions",
		url.Values{"name": {"Dairy"}, "color": {"blue"}}, map[string]string{"id": cat.ID}); strings.Contains(body, "hx-swap-oob") || w.Header().Get("HX-Trigger") != "" {
		t.Errorf("off the page: HX-Trigger = %q, body has OOB swaps", w.Header().Get("HX-Trigger"))
	}
	// A new category is on no item: nothing out of band.
	if w, body := call(h.CreateItemCategory, "POST", "/items/categories", page,
		url.Values{"name": {"Bakery"}, "color": {"red"}}, nil); strings.Contains(body, "hx-swap-oob") || w.Header().Get("HX-Trigger") != "" {
		t.Errorf("create: HX-Trigger = %q, want no OOB", w.Header().Get("HX-Trigger"))
	}
	// A delete: the rows that lose it, shown without it.
	w, body = call(h.DeleteItemCategory, "DELETE", "/items/categories/"+cat.ID, page, nil, map[string]string{"id": cat.ID})
	if strings.Contains(w.Header().Get("HX-Trigger"), "items-changed") ||
		!strings.Contains(body, rowID(items[0])) || !strings.Contains(body, rowID(items[1])) || strings.Contains(body, rowID(items[2])) ||
		strings.Contains(body, `title="Show only Dairy"`) {
		t.Errorf("delete category: HX-Trigger = %q, body = %q: want the rows without it out of band", w.Header().Get("HX-Trigger"), body)
	}

	// Deleting an item: its row goes (the answer), the sums out of band.
	w, body = call(h.DeleteItem, "DELETE", "/items/"+items[2].ID, page, nil, map[string]string{"id": items[2].ID})
	if trig := w.Header().Get("HX-Trigger"); strings.Contains(trig, "items-changed") ||
		w.Header().Get("HX-Retarget") != "#item-"+items[2].ID || strings.Contains(body, rowID(items[2])) ||
		!strings.Contains(body, `id="items-total"`) || !strings.Contains(body, "on 2 items") {
		t.Errorf("delete item: HX-Trigger = %q, body = %q: want the sums out of band", trig, body)
	}
	// The last ones: the list flips to its empty state.
	call(h.DeleteItem, "DELETE", "/items/"+items[1].ID, page, nil, map[string]string{"id": items[1].ID})
	w, body = call(h.DeleteItem, "DELETE", "/items/"+items[0].ID, page, nil, map[string]string{"id": items[0].ID})
	if !strings.Contains(w.Header().Get("HX-Trigger"), "items-changed") || body != "" {
		t.Errorf("delete the last item: HX-Trigger = %q, body = %q: want the list re-rendered", w.Header().Get("HX-Trigger"), body)
	}
}
