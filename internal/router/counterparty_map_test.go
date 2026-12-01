package router_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/jwt"
	"github.com/omareloui/tyche/internal/mapsgeo"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/router"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

func TestCounterpartyMapHTTP(t *testing.T) {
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

	cafe := &models.Counterparty{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZC", Name: "Cafe", IsMerchant: true, Locations: []models.CounterpartyLocation{
		{Label: "Zamalek", Address: "26 July St", MapsURL: "https://maps.app.goo.gl/placed"},
		{Label: "Maadi", MapsURL: "https://maps.app.goo.gl/unplaced"},
		{Label: "Dokki"},
		{Label: "Heliopolis", Address: "Korba"},
	}}
	if err := repo.CreateCounterparty(ctx, cafe); err != nil {
		t.Fatal(err)
	}

	var looked []string
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, sharedTemplates(t), nil)
	h.SetMapsGeo(func(_ context.Context, link, address string) (mapsgeo.Place, bool) {
		looked = append(looked, link+"|"+address)
		switch {
		case strings.HasSuffix(link, "/placed") || strings.HasSuffix(link, "/moved"):
			return mapsgeo.Place{Lat: 30.0561, Lng: 31.2243}, true
		case address == "Korba":
			return mapsgeo.Place{Lat: 30.0911, Lng: 31.3224, Approx: true}, true
		}
		return mapsgeo.Place{}, false
	})
	srv := httptest.NewServer(router.New(h))
	t.Cleanup(srv.Close)

	do := func(method, path string, form url.Values) (int, string) {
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
		return res.StatusCode, string(b)
	}
	get := func(path string) string {
		t.Helper()
		code, body := do(http.MethodGet, path, nil)
		if code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, code, body)
		}
		return body
	}
	mapPath := "/counterparties/" + cafe.ID + "/map"

	t.Run("details lazy load the map", func(t *testing.T) {
		body := get("/counterparties/" + cafe.ID + "/details")
		if !strings.Contains(body, `hx-get="`+mapPath+`"`) {
			t.Errorf("details don't load the map:\n%s", body)
		}
	})

	t.Run("looks up the links once", func(t *testing.T) {
		body := get(mapPath)
		if len(looked) != 3 {
			t.Fatalf("looked up %v, want the 2 links and the address", looked)
		}
		for _, want := range []string{
			`x-data="branchMap"`, "30.0561", "30.0911", "&#34;approx&#34;:true", "Dashed pins are approximate",
			"Couldn't place <span class=\"text-zinc-300\">Maadi</span>", "Couldn't place <span class=\"text-zinc-300\">Dokki</span>",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("map misses %q:\n%s", want, body)
			}
		}

		get(mapPath)
		if len(looked) != 3 {
			t.Errorf("looked up again: %v", looked)
		}
	})

	t.Run("editing keeps the coords, a changed link is looked up", func(t *testing.T) {
		cp, err := repo.GetCounterparty(ctx, cafe.ID)
		if err != nil {
			t.Fatal(err)
		}
		// As the edit form sends them: no coords.
		for i := range cp.Locations {
			cp.Locations[i].Lat, cp.Locations[i].Lng, cp.Locations[i].GeoURL = nil, nil, ""
		}
		cp.Locations[1].MapsURL = "https://maps.app.goo.gl/moved"
		if err := repo.UpdateCounterparty(ctx, cp); err != nil {
			t.Fatal(err)
		}
		cp, err = repo.GetCounterparty(ctx, cafe.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !cp.Locations[0].HasCoords() || cp.Locations[0].NeedsGeo() {
			t.Errorf("kept location lost its coords: %+v", cp.Locations[0])
		}

		looked = nil
		body := get(mapPath)
		if len(looked) != 1 || looked[0] != "https://maps.app.goo.gl/moved|" {
			t.Errorf("looked up %v, want only the changed link", looked)
		}
		if strings.Contains(body, ">Maadi<") {
			t.Errorf("moved location not placed:\n%s", body)
		}
	})

	t.Run("placing a pin", func(t *testing.T) {
		cp, err := repo.GetCounterparty(ctx, cafe.ID)
		if err != nil {
			t.Fatal(err)
		}
		dokki, helio := cp.Locations[2], cp.Locations[3]
		place := func(locID string, lat, lng string) (int, string) {
			return do(http.MethodPut, "/counterparties/"+cafe.ID+"/locations/"+locID+"/coords", url.Values{"lat": {lat}, "lng": {lng}})
		}

		if code, _ := place(dokki.ID, "95", "31"); code != http.StatusUnprocessableEntity {
			t.Errorf("out of range: %d, want 422", code)
		}
		if code, _ := place("01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZZ", "30", "31"); code != http.StatusNotFound {
			t.Errorf("unknown location: %d, want 404", code)
		}
		code, body := place(dokki.ID, "30.0381", "31.2118")
		if code != http.StatusOK || !strings.Contains(body, "30.0381") || strings.Contains(body, ">Dokki<") {
			t.Errorf("placing: %d\n%s", code, body)
		}
		if code, body := place(helio.ID, "30.0905", "31.3201"); code != http.StatusOK || strings.Contains(body, "approx") {
			t.Errorf("moving an approximate pin: %d\n%s", code, body)
		}

		looked = nil
		get(mapPath)
		if len(looked) != 0 {
			t.Errorf("placed locations looked up again: %v", looked)
		}
		cp, _ = repo.GetCounterparty(ctx, cafe.ID)
		if l := cp.Locations[3]; l.GeoSource != models.GeoManual || *l.Lat != 30.0905 {
			t.Errorf("heliopolis = %+v, want placed by hand", l)
		}
	})
}

func TestMerchantsMapHTTP(t *testing.T) {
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

	var branches []models.CounterpartyLocation
	for i := range 7 {
		branches = append(branches, models.CounterpartyLocation{Label: fmt.Sprintf("Branch%d", i), MapsURL: fmt.Sprintf("https://maps.app.goo.gl/b%d", i)})
	}
	branches = append(branches, models.CounterpartyLocation{Label: "Nowhere", MapsURL: "https://maps.app.goo.gl/none"})
	for _, cp := range []*models.Counterparty{
		{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8Z1", Name: "Cafe", IsMerchant: true, Rating: 4, PriceLevel: 2, Labels: []string{"Coffee"}, Locations: branches},
		{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8Z2", Name: "Gone", IsMerchant: true, IsArchived: true, Locations: []models.CounterpartyLocation{
			{Label: "Old", MapsURL: "https://maps.app.goo.gl/archived"},
		}},
		{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8Z3", Name: "Friend", Locations: []models.CounterpartyLocation{
			{Label: "Home", MapsURL: "https://maps.app.goo.gl/friend"},
		}},
	} {
		if err := repo.CreateCounterparty(ctx, cp); err != nil {
			t.Fatal(err)
		}
		if cp.IsArchived {
			if err := repo.SetCounterpartyArchived(ctx, cp.ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}

	var looked []string
	h := handler.New(repo, valid.New(), sanitizer.New(), nil, sharedTemplates(t), nil)
	h.SetMapsGeo(func(_ context.Context, link, _ string) (mapsgeo.Place, bool) {
		looked = append(looked, link)
		if strings.HasSuffix(link, "/none") {
			return mapsgeo.Place{}, false
		}
		return mapsgeo.Place{Lat: 30.0444, Lng: 31.2357}, true
	})
	srv := httptest.NewServer(router.New(h))
	t.Cleanup(srv.Close)

	get := func(path string) string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.AddCookie(&http.Cookie{Name: "access_token", Value: pair.Access.Encoded})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, res.StatusCode, b)
		}
		return string(b)
	}

	t.Run("list links the map", func(t *testing.T) {
		if body := get("/counterparties"); !strings.Contains(body, `href="/counterparties/map"`) {
			t.Error("counterparties page doesn't link the map")
		}
	})

	t.Run("looks up some, then the rest", func(t *testing.T) {
		body := get("/counterparties/map")
		if len(looked) != 5 {
			t.Fatalf("looked up %v, want 5", looked)
		}
		for _, want := range []string{`x-data="merchantsMap"`, "Branch0", "3 more branches to look up", `data-label-filter="coffee"`,
			// The nearby list's rows and the popups' rating.
			`x-ref="nearby"`, `data-i="0"`, `aria-label="4 of 5 stars"`, "&#34;rating&#34;:4", "&#34;price&#34;:2",
			// Its sorts: nearest, or best rated within a distance.
			`name="nearby_sort" value="rated"`, `name="nearby_radius" value="5000"`} {
			if !strings.Contains(body, want) {
				t.Errorf("map misses %q", want)
			}
		}

		looked = nil
		body = get("/counterparties/map")
		if len(looked) != 3 {
			t.Fatalf("looked up %v, want the 3 left", looked)
		}
		if strings.Contains(body, "to look up") || !strings.Contains(body, "1 branch not on the map") {
			t.Errorf("after the rest: pending shown or the unplaced one missing")
		}
		for _, absent := range []string{"Gone", "archived", "Friend", "friend"} {
			if strings.Contains(body, absent) {
				t.Errorf("map shows %q (archived or not a merchant)", absent)
			}
		}
	})
}
