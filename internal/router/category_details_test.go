package router_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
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

func TestCategoryDetailsHTTP(t *testing.T) {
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
	cat := &models.Category{
		ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZB", Name: "Coffee", Color: "amber",
		Kinds: []models.TxKind{models.ExpenseTxKind}, BudgetAmount: 500, BudgetCurrency: egp, CreatedAt: time.Now(),
	}
	if err := repo.CreateCategory(ctx, cat); err != nil {
		t.Fatal(err)
	}
	cafe := &models.Counterparty{ID: "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZC", Name: "Cafe", IsMerchant: true}
	if err := repo.CreateCounterparty(ctx, cafe); err != nil {
		t.Fatal(err)
	}
	for i, amount := range []float64{120, 80} {
		tx := &models.Transaction{
			ID: []string{"01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZD", "01K8KQZ4N1XQ5WJ5M3Q6G7Y8ZE"}[i], Account: *bank, Amount: amount,
			Kind: models.ExpenseTxKind, Description: "Flat white", Category: cat, Counterparty: cafe,
			ScheduledTo: time.Now(), FulfilledAt: time.Now(),
		}
		if err := repo.CreateTransaction(ctx, tx, nil, nil); err != nil {
			t.Fatal(err)
		}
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

	// ?cat= opens the details on load.
	if _, body := do("GET", "/categories?cat="+cat.ID); !strings.Contains(body, `hx-get="/categories/`+cat.ID+`/details" hx-trigger="load"`) {
		t.Error("?cat= doesn't open the details on load")
	}

	res, body := do("GET", "/categories/"+cat.ID+"/details")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("details status = %d: %s", res.StatusCode, body)
	}
	for _, want := range []string{
		`data-url-param="cat" data-url-value="` + cat.ID + `"`,
		"Budget this month",
		"Where it went",
		">Cafe<",
		"/transactions?category=" + cat.ID,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("details lack %q", want)
		}
	}
	if !strings.Contains(body, "200") {
		t.Error("details don't sum the month's 200 spent")
	}
	if strings.Contains(body, "See all") {
		t.Error("details offer See all with every transaction listed")
	}

	if !strings.Contains(body, `id="category-days-`+cat.ID+`"`) || !strings.Contains(body, `hx-get="/categories/`+cat.ID+`/days?month=`) {
		t.Error("details lack the day chart, or the month bars don't load their days")
	}
	month := time.Now().Format("2006-01")
	if res, days := do("GET", "/categories/"+cat.ID+"/days?month="+month); res.StatusCode != http.StatusOK || !strings.Contains(days, "By day") || !strings.Contains(days, "Cafe") {
		t.Errorf("days = %d: %s", res.StatusCode, days)
	}
	if !strings.Contains(body, `aria-current="true"`) {
		t.Error("details don't mark the current month's bar")
	}
	prev := time.Now().AddDate(0, -1, 0).Format("2006-01")
	if _, days := do("GET", "/categories/"+cat.ID+"/days?month="+prev); !strings.Contains(days, `id="category-months-`+cat.ID+`" hx-swap-oob="true"`) ||
		!regexp.MustCompile(`aria-current="true"[^>]*hx-get="/categories/`+cat.ID+`/days\?month=`+prev+`"`).MatchString(days) {
		t.Error("picking a month doesn't mark its bar in the monthly chart")
	}

	today := time.Now().Format(time.DateOnly)
	if _, days := do("GET", "/categories/"+cat.ID+"/days?month="+month+"&from="+today+"&to="+today); !strings.Contains(days, ">Clear<") ||
		!strings.Contains(days, "data-picked") || !strings.Contains(days, "category="+cat.ID) {
		t.Error("picking days doesn't break them down")
	}

	// Deleting from the details closes them.
	res, _ = do("DELETE", "/categories/"+cat.ID+"?from=details")
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("HX-Trigger"), "drawer-saved") {
		t.Errorf("delete from details = %d, HX-Trigger %q; want drawer-saved", res.StatusCode, res.Header.Get("HX-Trigger"))
	}
}
