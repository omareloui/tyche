package handler

import (
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/repository"
)

func rate(v float64) *float64 { return &v }

// receipt is a fulfilled expense today of perfume 200, electronics 800,
// VAT 14% (140) and a flat delivery of 50: 1190, in cat.
func (e *pickEnv) receipt(t *testing.T, cat *models.Category) *models.Transaction {
	t.Helper()
	now := time.Now().UTC()
	tx := &models.Transaction{
		ID: idgen.New(), Account: e.acc, Amount: 1190, Kind: models.ExpenseTxKind,
		Category: cat, ScheduledTo: now, FulfilledAt: now,
		Items: []models.TxItem{
			{ID: idgen.New(), Name: "Perfume", Quantity: 1, UnitPrice: 200, Total: 200},
			{ID: idgen.New(), Name: "Electronics", Quantity: 1, UnitPrice: 800, Total: 800},
			{ID: idgen.New(), Kind: models.TxItemVAT, Rate: rate(14), Quantity: 1, UnitPrice: 140, Total: 140},
			{ID: idgen.New(), Kind: models.TxItemDelivery, Quantity: 1, UnitPrice: 50, Total: 50},
		},
	}
	if err := e.repo.CreateTransaction(e.ctx, tx, nil, nil); err != nil {
		t.Fatal(err)
	}
	return tx
}

func (e *pickEnv) balance(t *testing.T) float64 {
	t.Helper()
	accs, err := e.repo.GetAccounts(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range accs {
		if a.ID == e.acc.ID {
			return a.Amount
		}
	}
	t.Fatal("account gone")
	return 0
}

func (e *pickEnv) tx(t *testing.T, id string) *models.Transaction {
	t.Helper()
	tx, err := e.repo.GetTransaction(e.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

func (e *pickEnv) spentIn(t *testing.T, f models.TxFilter) float64 {
	t.Helper()
	s, err := e.repo.GetTransactionsSummary(e.ctx, f, &e.acc.Currency)
	if err != nil {
		t.Fatal(err)
	}
	return s.Out
}

func (e *pickEnv) categoryAmount(t *testing.T, catID string) float64 {
	t.Helper()
	s, err := e.repo.GetCategorySpending(e.ctx, time.Now().UTC(), &e.acc.Currency)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range s.Items {
		if it.Category != nil && it.Category.ID == catID {
			return it.Amount
		}
	}
	return 0
}

func lineNamed(items []models.TxItem, name string) *models.TxItem {
	for i := range items {
		if items[i].Name == name {
			return &items[i]
		}
	}
	return nil
}

func approx(a, b float64) bool { return math.Abs(a-b) < 0.005 }

// TestSubTransactionAnalytics is the plan's example: the electronics moved
// out of a 1190 shopping receipt count 912 (with their VAT share) in their
// category, the shopping 278, and the money moved stays 1190 once.
func TestSubTransactionAnalytics(t *testing.T) {
	e := newPickEnv(t)
	shopping := e.category(t, models.ExpenseTxKind, "")
	electronics := e.category(t, models.ExpenseTxKind, shopping.ID)
	before := e.balance(t)
	parent := e.receipt(t, shopping)
	if got := e.balance(t); !approx(got, before-1190) {
		t.Fatalf("balance %v, want %v", got, before-1190)
	}
	tv := lineNamed(e.tx(t, parent.ID).Items, "Electronics")

	subID, err := e.repo.CreateSubTransaction(e.ctx, parent.ID, "", []models.SubPick{{LineID: tv.ID}},
		repository.SubFields{Category: electronics})
	if err != nil {
		t.Fatal(err)
	}

	if got := e.balance(t); !approx(got, before-1190) {
		t.Errorf("balance %v after separating, want %v", got, before-1190)
	}
	sub := e.tx(t, subID)
	if sub.Amount != 912 || sub.ParentID != parent.ID || sub.Category.ID != electronics.ID {
		t.Errorf("sub = %v in %v of %q", sub.Amount, sub.Category, sub.ParentID)
	}
	if v := lineNamed(sub.Items, "Electronics"); v == nil || v.ID != tv.ID {
		t.Errorf("sub lines = %+v", sub.Items)
	}
	p := e.tx(t, parent.ID)
	if p.SubsTotal != 912 || p.SubsCount != 1 || len(p.Subs) != 1 || !approx(p.AnalysisAmount(), 278) {
		t.Errorf("parent subs %v (%d), analysis %v", p.SubsTotal, p.SubsCount, p.AnalysisAmount())
	}
	if lineNamed(p.Items, "Electronics") != nil {
		t.Error("the line stayed on the parent")
	}

	if got := e.categoryAmount(t, shopping.ID); !approx(got, 278) {
		t.Errorf("shopping = %v, want 278", got)
	}
	if got := e.categoryAmount(t, electronics.ID); !approx(got, 912) {
		t.Errorf("electronics = %v, want 912", got)
	}
	if got := e.spentIn(t, models.TxFilter{}); !approx(got, 1190) {
		t.Errorf("spent = %v, want 1190", got)
	}
	if got := e.spentIn(t, models.TxFilter{CategoryID: shopping.ID}); !approx(got, 278) {
		t.Errorf("spent in shopping = %v, want 278", got)
	}
	if got := e.spentIn(t, models.TxFilter{CategoryID: electronics.ID}); !approx(got, 912) {
		t.Errorf("spent in electronics = %v, want 912", got)
	}

	// The list: nested under the parent, unless the filter tells them apart.
	page, err := e.repo.GetTransactionsPage(e.ctx, models.TxFilter{}, time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rows int
	for _, tx := range page.History {
		if tx.ID == subID {
			t.Error("the sub is a row of its own in the unfiltered list")
		}
		if tx.ID == parent.ID {
			rows++
			if len(tx.Subs) != 1 || tx.Subs[0].ID != subID || !tx.SubsNested {
				t.Errorf("parent's subs = %+v", tx.Subs)
			}
		}
	}
	if rows != 1 {
		t.Errorf("parent rows = %d", rows)
	}
	page, err = e.repo.GetTransactionsPage(e.ctx, models.TxFilter{CategoryID: electronics.ID}, time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.History) != 1 || page.History[0].ID != subID {
		t.Errorf("electronics list = %d rows", len(page.History))
	}
	s, err := e.repo.GetTransactionsSummary(e.ctx, models.TxFilter{}, &e.acc.Currency)
	if err != nil {
		t.Fatal(err)
	}
	if s.Count != 1 {
		t.Errorf("summary counts %d rows, want the parent's only", s.Count)
	}

	// Moves no money: not a bank row to match.
	dups, err := e.repo.GetCSVDupCandidates(e.ctx, e.acc.ID, time.Now().AddDate(0, 0, -2), time.Now().AddDate(0, 0, 2))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dups {
		if d.ID == subID {
			t.Error("a sub is a CSV duplicate candidate")
		}
	}
	hist, err := e.repo.GetAccountHistory(e.ctx, &e.acc, models.AccountHistoryRange{All: true})
	if err != nil {
		t.Fatal(err)
	}
	var out float64
	for _, d := range hist.Days {
		out += d.Out
	}
	if !approx(out, 1190) {
		t.Errorf("the account's history moved %v out, want 1190", out)
	}
}

func TestSubTransactionFollowsParent(t *testing.T) {
	e := newPickEnv(t)
	shopping := e.category(t, models.ExpenseTxKind, "")
	parent := e.receipt(t, shopping)
	tv := lineNamed(e.tx(t, parent.ID).Items, "Electronics")
	subID, err := e.repo.CreateSubTransaction(e.ctx, parent.ID, "", []models.SubPick{{LineID: tv.ID}}, repository.SubFields{})
	if err != nil {
		t.Fatal(err)
	}
	before := e.balance(t)

	// Moving the purchase a day back moves the sub; its amount can go down
	// to what the sub takes, not below.
	old := e.tx(t, parent.ID)
	moved := *old
	moved.ScheduledTo = old.ScheduledTo.AddDate(0, 0, -1)
	moved.Amount = 1100
	moved.Items = nil
	if err := e.repo.UpdateTransaction(e.ctx, old, &moved); err != nil {
		t.Fatal(err)
	}
	sub := e.tx(t, subID)
	if !sub.ScheduledTo.Equal(moved.ScheduledTo) || sub.Amount != 912 {
		t.Errorf("sub on %v for %v, want %v for 912", sub.ScheduledTo, sub.Amount, moved.ScheduledTo)
	}
	if got := e.balance(t); !approx(got, before+90) {
		t.Errorf("balance %v, want %v", got, before+90)
	}
	old = e.tx(t, parent.ID)
	low := *old
	low.Amount = 900
	low.Items = nil
	err = e.repo.UpdateTransaction(e.ctx, old, &low)
	var valerr *errs.ValidationError
	if !errors.As(err, &valerr) || valerr.Errors["Amount"].Tag != "lt_subs" {
		t.Errorf("amount below the subs: %v", err)
	}
	income := *old
	income.Kind = models.IncomeTxKind
	income.Category, income.Items = nil, nil
	if err := e.repo.UpdateTransaction(e.ctx, old, &income); !errors.As(err, &valerr) {
		t.Errorf("a parent turned an income: %v", err)
	}
	if p := e.tx(t, parent.ID); p.Amount != 1100 || p.Kind != models.ExpenseTxKind {
		t.Errorf("refused edits changed it: %v %v", p.Amount, p.Kind)
	}

	// A sub's own edit can't move its amount, account nor date.
	sub = e.tx(t, subID)
	edit := *sub
	edit.Amount, edit.Description = 1, "TV"
	edit.ScheduledTo = sub.ScheduledTo.AddDate(0, 0, -5)
	if err := e.repo.UpdateTransaction(e.ctx, sub, &edit); err != nil {
		t.Fatal(err)
	}
	if got := e.tx(t, subID); got.Amount != 912 || got.Description != "TV" || !got.ScheduledTo.Equal(sub.ScheduledTo) {
		t.Errorf("sub after edit: %v %q %v", got.Amount, got.Description, got.ScheduledTo)
	}
	if got := e.balance(t); !approx(got, before+90) {
		t.Errorf("balance moved by a sub's edit: %v", got)
	}

	// Past data follows the parent.
	if err := e.repo.SetTransactionHistorical(e.ctx, parent.ID, true); err != nil {
		t.Fatal(err)
	}
	if !e.tx(t, subID).Historical {
		t.Error("the sub isn't past data with its parent")
	}
	if err := e.repo.SetTransactionHistorical(e.ctx, parent.ID, false); err != nil {
		t.Fatal(err)
	}

	// Lines of a sub only move back.
	if err := e.repo.AddTxItem(e.ctx, subID, &models.TxItem{Name: "X", Quantity: 1, Total: 5}); !errors.Is(err, models.ErrSubLines) {
		t.Errorf("adding a line to a sub: %v", err)
	}
}

func TestSubTransactionMergeBack(t *testing.T) {
	e := newPickEnv(t)
	shopping := e.category(t, models.ExpenseTxKind, "")
	parent := e.receipt(t, shopping)
	before := e.balance(t)
	items := e.tx(t, parent.ID).Items
	tv := lineNamed(items, "Electronics")
	perfume := lineNamed(items, "Perfume")
	subID, err := e.repo.CreateSubTransaction(e.ctx, parent.ID, "", []models.SubPick{{LineID: tv.ID}}, repository.SubFields{})
	if err != nil {
		t.Fatal(err)
	}
	// More into the same one.
	if _, err := e.repo.CreateSubTransaction(e.ctx, parent.ID, subID, []models.SubPick{{LineID: perfume.ID}}, repository.SubFields{}); err != nil {
		t.Fatal(err)
	}
	if got := e.tx(t, subID).Amount; got != 1140 {
		t.Errorf("sub = %v, want 1140", got)
	}
	// One back.
	if _, gone, err := e.repo.MoveSubLinesBack(e.ctx, subID, []string{perfume.ID}); err != nil || gone {
		t.Fatal(err, gone)
	}
	if got := e.tx(t, subID).Amount; got != 912 {
		t.Errorf("sub = %v, want 912", got)
	}

	// A payback of the sub goes to the parent when it's merged back.
	sub := e.tx(t, subID)
	if err := e.repo.SetForOthers(e.ctx, subID, true, nil, true, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if got := e.spentIn(t, models.TxFilter{}); !approx(got, 278) {
		t.Errorf("spent with the sub bought for someone = %v, want 278", got)
	}
	if err := e.repo.DeleteTransaction(e.ctx, sub); err != nil {
		t.Fatal(err)
	}
	if _, err := e.repo.GetTransaction(e.ctx, subID); err == nil {
		t.Error("the sub is still there")
	}
	p := e.tx(t, parent.ID)
	if p.SubsCount != 0 || len(p.Items) != 4 || !approx(models.TxItemsTotal(p.Items), 1190) {
		t.Errorf("parent after merging back: %d subs, lines %+v", p.SubsCount, p.Items)
	}
	if p.Reimbursed != 912 {
		t.Errorf("parent reimbursed %v, want the sub's payback 912", p.Reimbursed)
	}
	if got := e.balance(t); !approx(got, before) {
		t.Errorf("balance %v, want %v", got, before)
	}

	// Deleting the purchase takes its subs.
	tv = lineNamed(p.Items, "Electronics")
	subID, err = e.repo.CreateSubTransaction(e.ctx, parent.ID, "", []models.SubPick{{LineID: tv.ID}}, repository.SubFields{})
	if err == nil {
		t.Fatal("separating more than the reimbursements leave should be refused")
	}
	if !errors.Is(err, models.ErrSubExceeds) {
		t.Fatalf("err = %v", err)
	}
	if err := e.repo.DeleteTransaction(e.ctx, p); err != nil {
		t.Fatal(err)
	}
	if got := e.balance(t); !approx(got, before+1190) {
		t.Errorf("balance %v, want %v", got, before+1190)
	}
}

func TestSubTransactionDeleteCascades(t *testing.T) {
	e := newPickEnv(t)
	parent := e.receipt(t, e.category(t, models.ExpenseTxKind, ""))
	tv := lineNamed(e.tx(t, parent.ID).Items, "Electronics")
	subID, err := e.repo.CreateSubTransaction(e.ctx, parent.ID, "", []models.SubPick{{LineID: tv.ID}}, repository.SubFields{})
	if err != nil {
		t.Fatal(err)
	}
	before := e.balance(t)
	sub := e.tx(t, subID)
	// Both selected: the parent's delete takes the sub.
	if err := e.repo.DeleteTransactions(e.ctx, []*models.Transaction{sub, e.tx(t, parent.ID)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.repo.GetTransaction(e.ctx, subID); err == nil {
		t.Error("the sub outlived its parent")
	}
	if got := e.balance(t); !approx(got, before+1190) {
		t.Errorf("balance %v, want %v", got, before+1190)
	}
}

func TestSubTransactionRefusals(t *testing.T) {
	e := newPickEnv(t)
	cat := e.category(t, models.ExpenseTxKind, "")
	plain := e.expense(t, cat)
	if _, err := e.repo.CreateSubTransaction(e.ctx, plain.ID, "", []models.SubPick{{LineID: "x"}}, repository.SubFields{}); !errors.Is(err, models.ErrSubBadPick) {
		t.Errorf("unknown line: %v", err)
	}
	parent := e.receipt(t, cat)
	if _, err := e.repo.CreateSubTransaction(e.ctx, parent.ID, "", nil, repository.SubFields{}); !errors.Is(err, models.ErrSubNoPick) {
		t.Errorf("no pick: %v", err)
	}
	tv := lineNamed(e.tx(t, parent.ID).Items, "Electronics")
	subID, err := e.repo.CreateSubTransaction(e.ctx, parent.ID, "", []models.SubPick{{LineID: tv.ID}}, repository.SubFields{})
	if err != nil {
		t.Fatal(err)
	}
	// A sub has no subs, and lines go into the purchase's subs only.
	if _, err := e.repo.CreateSubTransaction(e.ctx, subID, "", []models.SubPick{{LineID: tv.ID}}, repository.SubFields{}); !errors.Is(err, models.ErrSubNotAllowed) {
		t.Errorf("sub of a sub: %v", err)
	}
	perfume := lineNamed(e.tx(t, parent.ID).Items, "Perfume")
	if _, err := e.repo.CreateSubTransaction(e.ctx, parent.ID, plain.ID, []models.SubPick{{LineID: perfume.ID}}, repository.SubFields{}); !errors.Is(err, models.ErrSubInto) {
		t.Errorf("into another tx: %v", err)
	}
	// Neither can be bought for someone / bill split... (the predicates)
	if p := e.tx(t, parent.ID); p.CanBeForOthers() || p.CanSplit() {
		t.Error("a parent can't be bought for someone nor bill split")
	}
}

// TestCreateSubHandler goes through the panel's endpoints: the preview tells
// what saving makes.
func TestCreateSubHandler(t *testing.T) {
	e := newPickEnv(t)
	shopping := e.category(t, models.ExpenseTxKind, "")
	electronics := e.category(t, models.ExpenseTxKind, shopping.ID)
	parent := e.receipt(t, shopping)
	tv := lineNamed(e.tx(t, parent.ID).Items, "Electronics")
	form := url.Values{"pick": {tv.ID}, "into": {"new"}, "category_id": {electronics.ID}, "description": {"TV"}, "for_person": {"me"}}

	r := httptest.NewRequest("POST", "/", strings.NewReader(form.Encode())).WithContext(e.ctx)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("HX-Request", "true")
	r.SetPathValue("id", parent.ID)
	w := httptest.NewRecorder()
	c, err := e.h.PreviewSubMove(w, r)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := c.Render(e.ctx, &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "912") || !strings.Contains(b.String(), "278") {
		t.Errorf("preview doesn't tell 912 / 278: %s", b.String())
	}

	w, r = e.put("/", form, map[string]string{"id": parent.ID})
	r.Method = "POST"
	if _, err := e.h.CreateSub(w, r); err != nil {
		t.Fatal(err)
	}
	p := e.tx(t, parent.ID)
	if len(p.Subs) != 1 || p.Subs[0].Amount != 912 || p.Subs[0].Description != "TV" || p.Subs[0].Category.ID != electronics.ID {
		t.Fatalf("subs = %+v", p.Subs)
	}
	subID := p.Subs[0].ID

	// A sub's form edits only its own fields.
	w, r = e.put("/", url.Values{"category_id": {shopping.ID}, "description": {"Telly"}, "amount": {"1"}, "tags": {""}}, map[string]string{"id": subID})
	if _, err := e.h.EditTransaction(w, r); err != nil {
		t.Fatal(err)
	}
	if s := e.tx(t, subID); s.Description != "Telly" || s.Category.ID != shopping.ID || s.Amount != 912 {
		t.Errorf("sub after its form: %q %v %v", s.Description, s.Category.ID, s.Amount)
	}

	// Duplicating a sub is refused; its move-back answers the parent.
	r = httptest.NewRequest("GET", "/", nil).WithContext(e.ctx)
	r.SetPathValue("id", subID)
	if _, err := e.h.DuplicateTransaction(httptest.NewRecorder(), r); statusOf(err) != 422 {
		t.Errorf("duplicate a sub: %v", err)
	}
	w, r = e.put("/", nil, map[string]string{"id": subID, "itemID": tv.ID})
	if _, err := e.h.MoveSubLineBack(w, r); err != nil {
		t.Fatal(err)
	}
	if p := e.tx(t, parent.ID); p.SubsCount != 0 {
		t.Errorf("the sub emptied stayed: %d", p.SubsCount)
	}
}

// TestSubViewsRender renders what shows a purchase with separated items and
// a separated transaction: their details, the panel and the list rows.
func TestSubViewsRender(t *testing.T) {
	e := newPickEnv(t)
	shopping := e.category(t, models.ExpenseTxKind, "")
	parent := e.receipt(t, shopping)
	tv := lineNamed(e.tx(t, parent.ID).Items, "Electronics")
	subID, err := e.repo.CreateSubTransaction(e.ctx, parent.ID, "", []models.SubPick{{LineID: tv.ID}}, repository.SubFields{Description: "TV"})
	if err != nil {
		t.Fatal(err)
	}
	render := func(name string, path map[string]string, call func(w http.ResponseWriter, r *http.Request) (templ.Component, error), target string) string {
		t.Helper()
		r := httptest.NewRequest("GET", "/transactions", nil).WithContext(e.ctx)
		r.Header.Set("HX-Request", "true")
		if target != "" {
			r.Header.Set("HX-Target", target)
		}
		for k, v := range path {
			r.SetPathValue(k, v)
		}
		w := httptest.NewRecorder()
		c, err := call(w, r)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var b strings.Builder
		if err := c.Render(e.ctx, &b); err != nil {
			t.Fatalf("%s render: %v", name, err)
		}
		return b.String()
	}
	if html := render("parent details", map[string]string{"id": parent.ID}, e.h.TransactionDetails, txDetailsPanel); !strings.Contains(html, "Separated items (1)") || !strings.Contains(html, "TV") {
		t.Errorf("parent details miss the separated items")
	}
	if html := render("sub details", map[string]string{"id": subID}, e.h.TransactionDetails, ""); !strings.Contains(html, "Part of") || !strings.Contains(html, "/move-back") {
		t.Errorf("sub details miss its purchase / move back")
	}
	if html := render("panel", map[string]string{"id": parent.ID}, e.h.GetSubMove, txDetailsPanel); !strings.Contains(html, "Move items out") || !strings.Contains(html, "Perfume") {
		t.Errorf("panel misses the parent's items")
	}
	if html := render("sub edit", map[string]string{"id": subID}, e.h.GetEditTransaction, txDetailsPanel); !strings.Contains(html, "Edit separated items") {
		t.Errorf("sub edit isn't its own form")
	}
	if html := render("list", nil, func(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
		return e.h.transactionsList(r)
	}, ""); !strings.Contains(html, "1 separated") || !strings.Contains(html, "openSubs") {
		t.Errorf("list misses the nested sub")
	}
}
