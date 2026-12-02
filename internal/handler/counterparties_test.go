package handler

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/models"
)

func TestParseCounterpartyLocations(t *testing.T) {
	form := url.Values{
		"location_id":       {"01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZD", "", ""},
		"location_label":    {" Zamalek ", "", "Maadi"},
		"location_address":  {"26 July St", " ", ""},
		"location_maps_url": {"", "", "https://maps.app.goo.gl/x"},
	}
	r := httptest.NewRequest("PUT", "/counterparties/x", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	got := parseCounterpartyLocations(r)
	want := []models.CounterpartyLocation{
		{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZD", Label: "Zamalek", Address: "26 July St"},
		{Label: "Maadi", MapsURL: "https://maps.app.goo.gl/x"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("locations = %+v, want %+v", got, want)
	}
}

func TestParseRating(t *testing.T) {
	for in, want := range map[string]int{"": 0, "3": 3, " 5 ": 5, "6": 0, "-1": 0, "x": 0} {
		if got := parseRating(in); got != want {
			t.Errorf("parseRating(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParsePriceLevel(t *testing.T) {
	for in, want := range map[string]int{"": 0, "1": 1, " 4 ": 4, "5": 0, "-1": 0, "x": 0} {
		if got := parsePriceLevel(in); got != want {
			t.Errorf("parsePriceLevel(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestClearNonMerchantFieldsKeepsNote(t *testing.T) {
	cp := &models.Counterparty{
		Name: "Ahmed", Note: "Cousin", Rating: 4, PriceLevel: 2, Icon: "uber",
		Locations: []models.CounterpartyLocation{{Label: "Home"}},
	}
	clearNonMerchantFields(cp)
	if cp.Rating != 0 || cp.PriceLevel != 0 || cp.Locations != nil || cp.Icon != "" {
		t.Errorf("merchant fields kept: %+v", cp)
	}
	if cp.Note != "Cousin" {
		t.Errorf("note = %q, want Cousin", cp.Note)
	}
}

func TestRedetectCounterpartyIcon(t *testing.T) {
	e := newPickEnv(t)

	// No brand matches these names: the current icons are kept.
	shop := &models.Counterparty{ID: idgen.New(), Name: "Corner Shop Xyz", IsMerchant: true, Icon: "acme", Color: "123456"}
	friend := &models.Counterparty{ID: idgen.New(), Name: "Friend"}
	for _, cp := range []*models.Counterparty{shop, friend} {
		if err := e.repo.CreateCounterparty(e.ctx, cp); err != nil {
			t.Fatal(err)
		}
	}

	w, r := e.put("/", url.Values{}, map[string]string{"id": shop.ID})
	if _, err := e.h.RedetectCounterpartyIcon(w, r); err != nil {
		t.Fatalf("redetect: %v", err)
	}
	if got := w.Header().Get("HX-Trigger"); !strings.Contains(got, "No logo found") {
		t.Errorf("HX-Trigger = %q, want the no logo toast", got)
	}
	got, err := e.repo.GetCounterparty(e.ctx, shop.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Icon != "acme" || got.Color != "123456" {
		t.Errorf("icon, color = %q, %q, want kept", got.Icon, got.Color)
	}

	w, r = e.put("/", url.Values{}, map[string]string{"id": friend.ID})
	if _, err := e.h.RedetectCounterpartyIcon(w, r); statusOf(err) != http.StatusUnprocessableEntity {
		t.Errorf("non-merchant: err = %v, want 422", err)
	}

	w, r = e.put("/", url.Values{"id": {shop.ID, friend.ID}, "redetect_icon": {"1"}}, nil)
	if _, err := e.h.BulkEditCounterparties(w, r); err != nil {
		t.Fatalf("bulk redetect: %v", err)
	}
	if got := w.Header().Get("HX-Trigger"); !strings.Contains(got, "No logo found") {
		t.Errorf("bulk HX-Trigger = %q, want no logo found", got)
	}
}

func TestBulkRedetectedMsg(t *testing.T) {
	cases := []struct {
		found, none int
		want        string
	}{
		{0, 3, "No logo found"},
		{1, 0, "Found 1 logo"},
		{4, 2, "Found 4 logos, 2 without one"},
	}
	for _, c := range cases {
		if got := bulkRedetectedMsg(c.found, c.none); got != c.want {
			t.Errorf("bulkRedetectedMsg(%d, %d) = %q, want %q", c.found, c.none, got, c.want)
		}
	}
}
