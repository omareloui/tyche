package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

// oobCall runs fn as an htmx request from the page cur (HX-Current-URL) with
// the path's id, giving the recorder and the rendered answer.
func oobCall(t *testing.T, ctx context.Context, fn func(http.ResponseWriter, *http.Request) (templ.Component, error), method, target, id, cur string, form url.Values) (*httptest.ResponseRecorder, string) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, target, strings.NewReader(form.Encode())).WithContext(ctx)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cur != "" {
		r.Header.Set("HX-Current-URL", cur)
	}
	r.SetPathValue("id", id)
	c, err := fn(w, r)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	var sb strings.Builder
	if c != nil {
		if err := c.Render(ctx, &sb); err != nil {
			t.Fatal(err)
		}
	}
	return w, sb.String()
}

// TestTagsOOB checks one tag's changes move its card out of band, with the
// hero, instead of re-rendering the list (tags-changed).
func TestTagsOOB(t *testing.T) {
	repo, ctx, _ := setupTenant(t)
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, nil, nil)
	page := "http://localhost/tags"
	tagID := func(name string) string {
		t.Helper()
		tags, err := repo.GetTags(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, tg := range tags {
			if tg.Name == name {
				return tg.ID
			}
		}
		t.Fatalf("no tag %q", name)
		return ""
	}
	noEvent := func(w *httptest.ResponseRecorder) {
		t.Helper()
		if trig := w.Header().Get("HX-Trigger"); strings.Contains(trig, "tags-changed") {
			t.Errorf("HX-Trigger = %q, want no list re-render", trig)
		}
	}

	// The first one lands in the empty live section, the hero with it.
	w, body := oobCall(t, ctx, h.CreateTag, "POST", "/tags", "", page, url.Values{"name": {"Alpha"}, "color": {"blue"}})
	noEvent(w)
	alpha := tagID("Alpha")
	if !strings.Contains(body, `hx-swap-oob="beforeend:#tags-live"`) || !strings.Contains(body, `id="tag-`+alpha+`"`) ||
		!strings.Contains(body, `id="tags-hero"`) || strings.Contains(body, `hx-swap-oob="delete"`) {
		t.Errorf("create first: body = %q", body)
	}
	oobCall(t, ctx, h.CreateTag, "POST", "/tags", "", page, url.Values{"name": {"Zulu"}, "color": {"blue"}})
	zulu := tagID("Zulu")
	// By name: before Zulu.
	_, body = oobCall(t, ctx, h.CreateTag, "POST", "/tags", "", page, url.Values{"name": {"Mid"}, "color": {"blue"}})
	if !strings.Contains(body, `hx-swap-oob="beforebegin:#tag-`+zulu+`"`) {
		t.Errorf("create between: body = %q, want it before Zulu", body)
	}
	mid := tagID("Mid")

	// Archived from its card: out of the live ones, into the archived.
	w, body = oobCall(t, ctx, h.ArchiveTag, "PUT", "/tags/"+alpha+"/archive?archived=true&from=card", alpha, page, nil)
	noEvent(w)
	if !strings.Contains(body, `id="tag-`+alpha+`" hx-swap-oob="delete"`) || !strings.Contains(body, `hx-swap-oob="beforeend:#tags-archived"`) ||
		!strings.Contains(body, `<span id="tags-archived-count" hx-swap-oob="true">1</span>`) {
		t.Errorf("archive: body = %q", body)
	}

	// Renamed: its details, the card moved to its new place.
	w, body = oobCall(t, ctx, h.EditTag, "PUT", "/tags/"+mid, mid, page, url.Values{"name": {"Zzz"}, "color": {"blue"}})
	noEvent(w)
	if w.Header().Get("HX-Retarget") != "#drawer" || !strings.Contains(body, `id="tag-`+mid+`" hx-swap-oob="delete"`) ||
		!strings.Contains(body, `hx-swap-oob="afterend:#tag-`+zulu+`"`) {
		t.Errorf("edit: HX-Retarget = %q, body = %q", w.Header().Get("HX-Retarget"), body)
	}

	// Deleted: only removed.
	w, body = oobCall(t, ctx, h.DeleteTag, "DELETE", "/tags/"+zulu, zulu, page, nil)
	noEvent(w)
	if !strings.Contains(body, `id="tag-`+zulu+`" hx-swap-oob="delete"`) || strings.Contains(body, `id="tag-`+zulu+`" data-`) ||
		strings.Contains(body, "beforebegin:") || strings.Contains(body, "afterend:") || strings.Contains(body, "beforeend:") {
		t.Errorf("delete: body = %q", body)
	}

	// Off the tags page: no list parts.
	if _, body = oobCall(t, ctx, h.DeleteTag, "DELETE", "/tags/"+mid, mid, "http://localhost/transactions", nil); body != "" {
		t.Errorf("delete off the page: body = %q, want nothing", body)
	}
}
