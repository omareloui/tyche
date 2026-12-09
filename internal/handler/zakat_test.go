package handler

import (
	"math"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/fxrate"
	"github.com/omareloui/tyche/internal/hijri"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/web/views"
)

func zakatLine(d *views.ZakatData, key string) *models.ZakatLine {
	for i := range d.Lines {
		if d.Lines[i].Key == key {
			return &d.Lines[i]
		}
	}
	return nil
}

func TestZakat(t *testing.T) {
	e := newPickEnv(t)
	def := strings.ToLower(e.acc.Currency.String)
	// A troy ounce of gold 100,000, of silver 1,000.
	t.Cleanup(fxrate.SetRates(map[string]map[string]float64{
		"xau": {def: 100000},
		"xag": {def: 1000},
		def:   {"xau": 1.0 / 100000, "xag": 1.0 / 1000},
	}))

	xau, err := e.repo.GetCurrencyByString(e.ctx, "XAU")
	if err != nil {
		t.Fatal(err)
	}
	kinds, err := e.repo.GetAccountKinds(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	kind := func(k models.AccKind) models.AccountKind {
		for _, kd := range kinds {
			if kd.Enum == k {
				return kd
			}
		}
		t.Fatalf("no kind %v", k)
		return models.AccountKind{}
	}
	gold := &models.Account{ID: idgen.New(), Name: "Gold", Currency: *xau, Kind: kind(models.AccKindCash), Amount: 2, SmsRefs: []string{}}
	card := &models.Account{ID: idgen.New(), Name: "Card", Currency: e.acc.Currency, Kind: kind(models.AccKindCreditCard), Amount: -300, SmsRefs: []string{}}
	for _, a := range []*models.Account{gold, card} {
		if err := e.repo.CreateAccount(e.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	// 10,000 in the bank.
	inc := &models.Transaction{
		ID: idgen.New(), Account: e.acc, Amount: 10000, Kind: models.IncomeTxKind,
		ScheduledTo: time.Now().UTC().AddDate(0, 0, -1), FulfilledAt: time.Now().UTC(),
	}
	if err := e.repo.CreateTransaction(e.ctx, inc, nil, nil); err != nil {
		t.Fatal(err)
	}
	accs, err := e.repo.GetAccounts(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var bank float64
	for _, a := range accs {
		if a.ID == e.acc.ID {
			bank = a.Amount
		}
	}

	s, err := e.repo.GetZakatSettings(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.h.zakatData(e.ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	g, c := zakatLine(d, "acc:"+gold.ID), zakatLine(d, "acc:"+card.ID)
	if g == nil || g.Group != models.ZakatMetals || math.Abs(g.Value-200000) > 1e-6 {
		t.Fatalf("gold line = %+v", g)
	}
	if c == nil || c.Group != models.ZakatDebts || c.Value != 300 {
		t.Fatalf("card line = %+v", c)
	}
	want := bank + 200000 - 300
	if math.Abs(d.Result.Wealth-want) > 1e-6 || math.Abs(d.Result.Due-want*0.025) > 1e-6 {
		t.Fatalf("result = %+v, want wealth %v", d.Result, want)
	}
	if math.Abs(d.Result.NisabSilver-595/models.GramsPerTroyOunce*1000) > 1e-6 {
		t.Fatalf("nisab = %v", d.Result.NisabSilver)
	}

	// The form: the gold left out (worn), debts not taken off, the due day
	// ten days ago.
	dueDay := e.h.userToday(e.ctx).AddDate(0, 0, -10)
	form := url.Values{
		"nisab": {"gold"},
		"hawl":  {dueDay.Format(time.DateOnly)},
		"line":  {"acc:" + gold.ID, "acc:" + card.ID, "acc:" + e.acc.ID},
		// Only the bank and the card checked; the bank typed over.
		"include":             {"acc:" + card.ID, "acc:" + e.acc.ID},
		"adj.acc:" + e.acc.ID: {"25,000"},
		"include_holdings":    {"1"},
		"count_receivables":   {"1"},
	}
	w, r := e.put("/tools/zakat", form, nil)
	if _, err := e.h.SaveZakat(w, r); err != nil {
		t.Fatal(err)
	}
	s, err = e.repo.GetZakatSettings(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	hd := hijri.FromGregorian(dueDay)
	if s.Nisab != models.NisabGold || s.HawlMonth != hd.Month || s.HawlDay != hd.Day ||
		!s.IsExcluded("acc:"+gold.ID) || s.IsExcluded("acc:"+card.ID) ||
		s.Prefs.Adjust["acc:"+e.acc.ID] != 25000 || s.Prefs.Rules.DeductDebts {
		t.Fatalf("settings = %+v", s)
	}
	if d, err = e.h.zakatData(e.ctx, s); err != nil {
		t.Fatal(err)
	}
	// 25,000 under gold's nisab (85 g at 100,000 an ounce ≈ 273,286).
	if d.Result.Wealth != 25000 || d.Result.Due != 0 || !d.CanLock || !d.LastDue.Equal(hd.Gregorian()) {
		t.Fatalf("after the form: %+v, can lock %v, last due %v", d.Result, d.CanLock, d.LastDue)
	}

	// Silver's nisab (595 g ≈ 19,130): due 625, locked for the year that fell due.
	form.Set("nisab", "silver")
	w, r = e.put("/tools/zakat", form, nil)
	if _, err := e.h.SaveZakat(w, r); err != nil {
		t.Fatal(err)
	}
	lock := httptest.NewRequest("POST", "/tools/zakat/years", nil).WithContext(e.ctx)
	if _, err := e.h.LockZakatYear(httptest.NewRecorder(), lock); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.LockZakatYear(httptest.NewRecorder(), lock); statusOf(err) != 409 {
		t.Fatalf("locking twice: %v", err)
	}

	// The category made, 100 paid: 525 left.
	cr := httptest.NewRequest("POST", "/tools/zakat/category", nil).WithContext(e.ctx)
	if _, err := e.h.CreateZakatCategory(httptest.NewRecorder(), cr); err != nil {
		t.Fatal(err)
	}
	pay := url.Values{"account_id": {e.acc.ID}, "amount": {"100"}}
	pr := httptest.NewRequest("POST", "/tools/zakat/pay", strings.NewReader(pay.Encode())).WithContext(e.ctx)
	pr.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if _, err := e.h.PayZakat(httptest.NewRecorder(), pr); err != nil {
		t.Fatal(err)
	}
	if s, err = e.repo.GetZakatSettings(e.ctx); err != nil {
		t.Fatal(err)
	}
	if d, err = e.h.zakatData(e.ctx, s); err != nil {
		t.Fatal(err)
	}
	if len(d.Years) != 1 || d.Years[0].Due != 625 || d.Years[0].Paid != 100 || d.Owed != 525 || d.CanLock {
		t.Fatalf("after paying: years %+v, owed %v, can lock %v", d.Years, d.Owed, d.CanLock)
	}

	// Unlocked: the payment goes ahead to the coming year.
	del := httptest.NewRequest("DELETE", "/tools/zakat/years/x", nil).WithContext(e.ctx)
	del.SetPathValue("id", d.Years[0].ID)
	if _, err := e.h.DeleteZakatYear(httptest.NewRecorder(), del); err != nil {
		t.Fatal(err)
	}
	if d, err = e.h.zakatData(e.ctx, s); err != nil {
		t.Fatal(err)
	}
	if len(d.Years) != 0 || d.Advance != 100 || !d.CanLock {
		t.Fatalf("after unlocking: years %d, advance %v", len(d.Years), d.Advance)
	}
}
