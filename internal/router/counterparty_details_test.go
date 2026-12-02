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

func TestCounterpartyRatingLocationsHTTP(t *testing.T) {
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

	kinds, err := repo.GetAccountKinds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var bankKind models.AccountKind
	for _, k := range kinds {
		if k.Enum == models.AccKindBankAcc {
			bankKind = k
		}
	}
	bank := &models.Account{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZA", Name: "Bank", Amount: 1000, Currency: *egp, Kind: bankKind}
	if err := repo.CreateAccount(ctx, bank); err != nil {
		t.Fatal(err)
	}
	cafe := &models.Counterparty{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZC", Name: "Cafe", IsMerchant: true}
	if err := repo.CreateCounterparty(ctx, cafe); err != nil {
		t.Fatal(err)
	}
	tx := &models.Transaction{
		ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZD", Account: *bank, Amount: 120, Kind: models.ExpenseTxKind,
		Description: "Flat white", Counterparty: cafe, ScheduledTo: time.Now(), FulfilledAt: time.Now(),
	}
	if err := repo.CreateTransaction(ctx, tx, nil, nil); err != nil {
		t.Fatal(err)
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

	t.Run("the card shows rating, note and locations", func(t *testing.T) {
		cafe.Rating, cafe.Note = 4, "Good wifi"
		cafe.Locations = []models.CounterpartyLocation{
			{Label: "Zamalek", Address: "26 July St"},
			{Label: "Maadi", MapsURL: "https://maps.app.goo.gl/x"},
		}
		if err := repo.UpdateCounterparty(ctx, cafe); err != nil {
			t.Fatal(err)
		}
		res, body := do("GET", "/counterparties", nil)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		for _, want := range []string{"Good wifi", "2 locations", `data-rating="4"`} {
			if !strings.Contains(body, want) {
				t.Errorf("card misses %q", want)
			}
		}
	})

	t.Run("rating from the card", func(t *testing.T) {
		res, body := do("PUT", "/counterparties/"+cafe.ID+"/rating", url.Values{"rating": {"2"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `data-rating="2"`) {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		got, err := repo.GetCounterparty(ctx, cafe.ID)
		if err != nil || got.Rating != 2 || len(got.Locations) != 2 {
			t.Errorf("stored = %+v (%v), want rating 2 and its 2 locations", got, err)
		}
	})

	t.Run("price level from the card", func(t *testing.T) {
		res, body := do("PUT", "/counterparties/"+cafe.ID+"/price-level", url.Values{"price_level": {"3"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `data-price="3"`) {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		got, err := repo.GetCounterparty(ctx, cafe.ID)
		if err != nil || got.PriceLevel != 3 || got.Rating != 2 {
			t.Errorf("stored = %+v (%v), want price level 3, rating kept", got, err)
		}
		res, _ = do("PUT", "/counterparties/"+cafe.ID+"/price-level", url.Values{"price_level": {"3"}, "from": {"details"}})
		if res.StatusCode != http.StatusOK || res.Header.Get("HX-Reswap") != "none" {
			t.Errorf("from details: status %d, reswap %q", res.StatusCode, res.Header.Get("HX-Reswap"))
		}
	})

	t.Run("people have no price level", func(t *testing.T) {
		friend := &models.Counterparty{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZP", Name: "Friend"}
		if err := repo.CreateCounterparty(ctx, friend); err != nil {
			t.Fatal(err)
		}
		res, _ := do("PUT", "/counterparties/"+friend.ID+"/price-level", url.Values{"price_level": {"2"}})
		if res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("status %d, want 422", res.StatusCode)
		}
	})

	t.Run("?cp= opens the details, which keep it in the url", func(t *testing.T) {
		_, body := do("GET", "/counterparties?cp="+cafe.ID, nil)
		if !strings.Contains(body, `hx-get="/counterparties/`+cafe.ID+`/details" hx-trigger="load"`) {
			t.Error("page doesn't open the details on load")
		}
		_, body = do("GET", "/counterparties", nil)
		if strings.Contains(body, `hx-trigger="load" hx-target="#drawer"`) {
			t.Error("page opens a drawer without ?cp=")
		}
		_, body = do("GET", "/counterparties/"+cafe.ID+"/details", nil)
		if !strings.Contains(body, `data-url-param="cp" data-url-value="`+cafe.ID+`"`) {
			t.Error("details don't keep ?cp= in the url")
		}
	})

	t.Run("details", func(t *testing.T) {
		res, body := do("GET", "/counterparties/"+cafe.ID+"/details", nil)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		for _, want := range []string{"Good wifi", "Zamalek", "https://maps.app.goo.gl/x", "maps/search/?api=1&amp;query=26+July+St", "Flat white", `hx-vals="{&#34;rating&#34;: &#34;0&#34;, &#34;from&#34;: &#34;details&#34;}"`, "Add location"} {
			if !strings.Contains(body, want) {
				t.Errorf("details miss %q", want)
			}
		}
	})

	t.Run("rating from the details only updates the card", func(t *testing.T) {
		res, body := do("PUT", "/counterparties/"+cafe.ID+"/rating", url.Values{"rating": {"5"}, "from": {"details"}})
		if res.StatusCode != http.StatusOK || res.Header.Get("HX-Reswap") != "none" || !strings.Contains(body, `hx-swap-oob="innerHTML"`) {
			t.Fatalf("status %d, reswap %q: %s", res.StatusCode, res.Header.Get("HX-Reswap"), body)
		}
		if got, err := repo.GetCounterparty(ctx, cafe.ID); err != nil || got.Rating != 5 {
			t.Errorf("stored = %+v (%v), want rating 5", got, err)
		}
	})

	t.Run("adding a location from the details", func(t *testing.T) {
		res, body := do("POST", "/counterparties/"+cafe.ID+"/locations", url.Values{"label": {" "}, "maps_url": {"nope"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "This field is required") || !strings.Contains(body, "valid URL") {
			t.Fatalf("status %d, missing errors: %s", res.StatusCode, body)
		}

		res, body = do("POST", "/counterparties/"+cafe.ID+"/locations", url.Values{"label": {"Heliopolis"}, "address": {"Korba"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "Heliopolis") || !strings.Contains(body, "3 locations") {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		got, err := repo.GetCounterparty(ctx, cafe.ID)
		if err != nil {
			t.Fatal(err)
		}
		if labels := locationLabels(got.Locations); strings.Join(labels, ",") != "Zamalek,Maadi,Heliopolis" {
			t.Errorf("locations = %q, want Heliopolis last", labels)
		}
	})

	t.Run("editing and deleting a location from the details", func(t *testing.T) {
		got, err := repo.GetCounterparty(ctx, cafe.ID)
		if err != nil || len(got.Locations) != 3 {
			t.Fatalf("got %+v (%v)", got, err)
		}
		heli := got.Locations[2]
		if err := repo.SetCounterpartyLocationCoords(ctx, heli.ID, new(30.1), new(31.3), heli.GeoKey(), models.GeoGeocode); err != nil {
			t.Fatal(err)
		}
		path := "/counterparties/" + cafe.ID + "/locations/" + heli.ID

		res, body := do("PUT", path, url.Values{"label": {" "}, "maps_url": {"nope"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "This field is required") || !strings.Contains(body, "valid URL") {
			t.Fatalf("status %d, missing errors: %s", res.StatusCode, body)
		}

		res, body = do("PUT", path, url.Values{"label": {"Heliopolis Korba"}, "address": {"Baghdad St"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "Heliopolis Korba") || !strings.Contains(body, "3 locations") {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		got, err = repo.GetCounterparty(ctx, cafe.ID)
		if err != nil {
			t.Fatal(err)
		}
		loc := got.Locations[2]
		if loc.ID != heli.ID || loc.Label != "Heliopolis Korba" || loc.Address != "Baghdad St" {
			t.Errorf("stored = %+v, want it edited in place", loc)
		}
		if !loc.NeedsGeo() {
			t.Error("a changed address isn't looked up again")
		}

		// Saved unchanged: looked up again, unless placed by the user.
		if err := repo.SetCounterpartyLocationCoords(ctx, heli.ID, new(30.1), new(31.3), loc.GeoKey(), models.GeoNone); err != nil {
			t.Fatal(err)
		}
		edited := url.Values{"label": {"Heliopolis Korba"}, "address": {"Baghdad St"}}
		if res, body := do("PUT", path, edited); res.StatusCode != http.StatusOK {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		if got, _ := repo.GetCounterparty(ctx, cafe.ID); !got.Locations[2].NeedsGeo() {
			t.Error("an unchanged save isn't looked up again")
		}
		if err := repo.PlaceCounterpartyLocation(ctx, cafe.ID, heli.ID, 30.2, 31.4, loc.GeoKey()); err != nil {
			t.Fatal(err)
		}
		if res, body := do("PUT", path, edited); res.StatusCode != http.StatusOK {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		if got, _ := repo.GetCounterparty(ctx, cafe.ID); got.Locations[2].NeedsGeo() || *got.Locations[2].Lat != 30.2 {
			t.Error("an unchanged save drops the user's pin")
		}

		res, _ = do("PUT", "/counterparties/"+cafe.ID+"/locations/01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZZ", url.Values{"label": {"X"}})
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("unknown location: status %d, want 404", res.StatusCode)
		}

		res, body = do("DELETE", path, nil)
		if res.StatusCode != http.StatusOK || strings.Contains(body, "Heliopolis Korba") || !strings.Contains(body, "2 locations") {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		got, err = repo.GetCounterparty(ctx, cafe.ID)
		if err != nil {
			t.Fatal(err)
		}
		if labels := locationLabels(got.Locations); strings.Join(labels, ",") != "Zamalek,Maadi" {
			t.Errorf("locations = %q, want Heliopolis deleted", labels)
		}
		res, _ = do("DELETE", path, nil)
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("deleting again: status %d, want 404", res.StatusCode)
		}
	})

	t.Run("a person can't be rated", func(t *testing.T) {
		person := &models.Counterparty{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZE", Name: "Ahmed"}
		if err := repo.CreateCounterparty(ctx, person); err != nil {
			t.Fatal(err)
		}
		res, _ := do("PUT", "/counterparties/"+person.ID+"/rating", url.Values{"rating": {"3"}})
		if res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("status %d, want 422", res.StatusCode)
		}
	})

	t.Run("labels take the casing in use and filter the page", func(t *testing.T) {
		person, err := repo.GetCounterparty(ctx, "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZE")
		if err != nil {
			t.Fatal(err)
		}
		person.Labels = []string{"Family"}
		if err := repo.UpdateCounterparty(ctx, person); err != nil {
			t.Fatal(err)
		}

		res, body := do("PUT", "/counterparties/"+cafe.ID+"/labels", url.Values{"labels": {"family, Cafe ,cafe"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `data-labels="family|cafe"`) {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		got, err := repo.GetCounterparty(ctx, cafe.ID)
		if err != nil || strings.Join(got.Labels, ",") != "Family,Cafe" {
			t.Errorf("stored labels = %q (%v), want Family,Cafe", got.Labels, err)
		}

		res, body = do("GET", "/counterparties", nil)
		for _, want := range []string{`aria-label="Filter by label"`, `data-label-filter="cafe"`, `data-label-filter="family"`} {
			if res.StatusCode != http.StatusOK || !strings.Contains(body, want) {
				t.Errorf("page misses %q", want)
			}
		}

		if !strings.Contains(body, `data-tag="Online store"`) || !strings.Contains(body, `data-tag="Family"`) {
			t.Error("create form doesn't suggest the labels in use and the default ones")
		}
	})

	t.Run("editing labels from the details", func(t *testing.T) {
		_, body := do("GET", "/counterparties/"+cafe.ID+"/details", nil)
		if !strings.Contains(body, `id="cp-labels-`+cafe.ID+`"`) || !strings.Contains(body, "Add the Online store label") {
			t.Fatal("details miss the labels editor")
		}

		res, body := do("PUT", "/counterparties/"+cafe.ID+"/labels", url.Values{"labels": {"cafe, Brunch"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `hx-swap-oob="innerHTML"`) || !strings.Contains(body, `data-labels="cafe|brunch"`) {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		got, err := repo.GetCounterparty(ctx, cafe.ID)
		if err != nil || strings.Join(got.Labels, ",") != "Cafe,Brunch" || len(got.Locations) != 2 {
			t.Errorf("stored = %q, %d locations (%v), want Cafe,Brunch and the locations kept", got.Labels, len(got.Locations), err)
		}

		res, body = do("PUT", "/counterparties/"+cafe.ID+"/labels", url.Values{"labels": {"Cafe, Brunch"}, "add": {"Late night"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "Remove the Late night label") {
			t.Fatalf("status %d, typed label not added: %s", res.StatusCode, body)
		}

		// Removing one, as its chip sends the others.
		res, body = do("PUT", "/counterparties/"+cafe.ID+"/labels", url.Values{"labels": {"Cafe, Late night"}})
		if res.StatusCode != http.StatusOK || strings.Contains(body, "Remove the Brunch label") {
			t.Fatalf("status %d, Brunch not removed: %s", res.StatusCode, body)
		}
		if got, err := repo.GetCounterparty(ctx, cafe.ID); err != nil || strings.Join(got.Labels, ",") != "Cafe,Late night" {
			t.Fatalf("stored = %q (%v), want Cafe,Late night", got.Labels, err)
		}
		do("PUT", "/counterparties/"+cafe.ID+"/labels", url.Values{"labels": {"Cafe, Brunch, Late night"}})

		// Its chip removes one from the labels saved by then (sent after the
		// undo delay), any case.
		res, body = do("PUT", "/counterparties/"+cafe.ID+"/labels", url.Values{"remove": {"brunch"}})
		if res.StatusCode != http.StatusOK || strings.Contains(body, "Remove the Brunch label") {
			t.Fatalf("status %d, Brunch not removed: %s", res.StatusCode, body)
		}
		if got, err := repo.GetCounterparty(ctx, cafe.ID); err != nil || strings.Join(got.Labels, ",") != "Cafe,Late night" {
			t.Fatalf("stored = %q (%v), want Cafe,Late night", got.Labels, err)
		}
		do("PUT", "/counterparties/"+cafe.ID+"/labels", url.Values{"labels": {"Cafe, Brunch, Late night"}})

		res, body = do("PUT", "/counterparties/"+cafe.ID+"/labels", url.Values{"labels": {"Cafe"}, "add": {strings.Repeat("x", 41)}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "form-error-message") {
			t.Errorf("status %d, too long label not rejected: %s", res.StatusCode, body)
		}
		if got, err := repo.GetCounterparty(ctx, cafe.ID); err != nil || strings.Join(got.Labels, ",") != "Cafe,Brunch,Late night" {
			t.Errorf("rejected change saved: %q (%v)", got.Labels, err)
		}
	})

	t.Run("page groups merchants and others", func(t *testing.T) {
		res, body := do("GET", "/counterparties", nil)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "Filter by rating") {
			t.Fatalf("status %d, no rating bar", res.StatusCode)
		}
		merchants, others := strings.Index(body, `id="counterparties-merchants"`), strings.Index(body, `id="counterparties-others"`)
		cafeAt, ahmedAt := strings.Index(body, `id="counterparty-`+cafe.ID+`"`), strings.Index(body, `id="counterparty-01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZE"`)
		if merchants < 0 || others < 0 || !(merchants < cafeAt && cafeAt < others && others < ahmedAt) {
			t.Errorf("cards not in their sections: merchants %d, cafe %d, others %d, ahmed %d", merchants, cafeAt, others, ahmedAt)
		}
	})

	t.Run("no longer a merchant moves the card to the others", func(t *testing.T) {
		res, body := do("PUT", "/counterparties/"+cafe.ID+"/merchant", url.Values{"is_merchant": {"0"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `id="counterparties-others" hx-swap-oob="afterbegin"`) || !strings.Contains(body, "Mark as merchant") {
			t.Fatalf("status %d, card not moved or details not answered: %s", res.StatusCode, body)
		}
		got, err := repo.GetCounterparty(ctx, cafe.ID)
		if err != nil || got.IsMerchant || got.Rating != 0 || len(got.Locations) != 0 || got.Note != "Good wifi" {
			t.Errorf("stored = %+v (%v), want the merchant fields dropped, the note kept", got, err)
		}
		res, _ = do("PUT", "/counterparties/"+cafe.ID+"/return-days", url.Values{"return_days": {"14"}})
		if res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("return days of a person: status %d, want 422", res.StatusCode)
		}

		res, body = do("PUT", "/counterparties/"+cafe.ID+"/merchant", url.Values{"is_merchant": {"1"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `id="counterparties-merchants" hx-swap-oob="afterbegin"`) {
			t.Fatalf("status %d, card not moved back: %s", res.StatusCode, body)
		}
	})

	t.Run("return window, logo and archive from the details", func(t *testing.T) {
		res, body := do("PUT", "/counterparties/"+cafe.ID+"/return-days", url.Values{"return_days": {"400"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "up to 365") {
			t.Fatalf("status %d, too long window not refused: %s", res.StatusCode, body)
		}
		res, body = do("PUT", "/counterparties/"+cafe.ID+"/return-days", url.Values{"return_days": {"14"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `data-patch="cp:`+cafe.ID+`"`) {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		if got, _ := repo.GetCounterparty(ctx, cafe.ID); got.ReturnDays != 14 {
			t.Errorf("return days = %d, want 14", got.ReturnDays)
		}
		do("PUT", "/counterparties/"+cafe.ID+"/return-days", url.Values{"return_days": {""}})
		if got, _ := repo.GetCounterparty(ctx, cafe.ID); got.ReturnDays != 0 {
			t.Errorf("blank: return days = %d, want cleared", got.ReturnDays)
		}

		res, body = do("PUT", "/counterparties/"+cafe.ID+"/icon", url.Values{"icon": {"no-such-logo"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "No such logo") {
			t.Fatalf("status %d, unknown logo not refused: %s", res.StatusCode, body)
		}
		do("PUT", "/counterparties/"+cafe.ID+"/icon", url.Values{"icon": {" "}})
		if got, _ := repo.GetCounterparty(ctx, cafe.ID); got.Icon != "" {
			t.Errorf("blank: icon = %q, want none", got.Icon)
		}

		res, body = do("PUT", "/counterparties/"+cafe.ID+"/archive", url.Values{"from": {"details"}})
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "Unarchive") || !strings.Contains(body, `id="counterparties-archived" hx-swap-oob="afterbegin"`) {
			t.Fatalf("status %d, archive from details: %s", res.StatusCode, body)
		}
		do("PUT", "/counterparties/"+cafe.ID+"/archive", url.Values{"from": {"details"}})
	})
}
