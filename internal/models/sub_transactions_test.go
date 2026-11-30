package models

import (
	"errors"
	"math"
	"testing"
	"time"
)

// receipt is the plan's worked example: perfume 200, electronics 800, VAT
// 14% (140), delivery 50 flat = 1190.
func receipt() []TxItem {
	return []TxItem{
		{ID: "perfume", Name: "Perfume", Quantity: 1, UnitPrice: 200, Total: 200},
		{ID: "tv", Name: "Electronics", Quantity: 1, UnitPrice: 800, Total: 800},
		{ID: "vat", Kind: TxItemVAT, Rate: ptr(14), Quantity: 1, UnitPrice: 140, Total: 140},
		{ID: "delivery", Kind: TxItemDelivery, Quantity: 1, UnitPrice: 50, Total: 50},
	}
}

func lineByID(items []TxItem, id string) *TxItem {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

func chargeOf(items []TxItem, k TxItemKind) *TxItem {
	for i := range items {
		if items[i].Kind == k {
			return &items[i]
		}
	}
	return nil
}

func subNear(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestMoveLinesWorkedExample(t *testing.T) {
	orig := receipt()
	np, ns, err := MoveLines(orig, nil, []SubPick{{LineID: "tv"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if lineByID(np, "tv") != nil || lineByID(ns, "tv") == nil {
		t.Fatalf("tv not moved: parent %+v sub %+v", np, ns)
	}
	if v := chargeOf(np, TxItemVAT).Total; v != 28 {
		t.Errorf("parent VAT = %v, want 28", v)
	}
	sv := chargeOf(ns, TxItemVAT)
	if sv == nil || sv.Total != 112 || sv.OriginID != "vat" || sv.Rate == nil || *sv.Rate != 14 {
		t.Errorf("sub VAT = %+v, want 112 from vat at 14%%", sv)
	}
	if chargeOf(ns, TxItemDelivery) != nil || chargeOf(np, TxItemDelivery).Total != 50 {
		t.Error("the flat delivery fee must stay on the parent")
	}
	if got := TxItemsTotal(ns); got != 912 {
		t.Errorf("sub total = %v, want 912", got)
	}
	if got := TxItemsTotal(np) + TxItemsTotal(ns); got != TxItemsTotal(orig) {
		t.Errorf("lines total %v, want %v", got, TxItemsTotal(orig))
	}
	if got := SubAmount(ns, PurchaseRate(np, [][]TxItem{ns}, 1190, nil), nil); got != 912 {
		t.Errorf("sub amount = %v, want 912", got)
	}
	// The inputs are left as they were.
	if lineByID(orig, "tv") == nil || chargeOf(orig, TxItemVAT).Total != 140 {
		t.Error("MoveLines changed its input")
	}

	// Moving back restores the receipt.
	bp, bs, empty, err := MoveLinesBack(np, ns, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !empty || len(bs) != 0 {
		t.Errorf("sub not emptied: %+v", bs)
	}
	if got := TxItemsTotal(bp); got != 1190 {
		t.Errorf("back total = %v, want 1190", got)
	}
	if v := chargeOf(bp, TxItemVAT); v.Total != 140 || v.ID != "vat" {
		t.Errorf("back VAT = %+v", v)
	}
	if n := len(bp); n != 4 {
		t.Errorf("back lines = %d, want 4", n)
	}
}

func TestMoveLinesPartialUnits(t *testing.T) {
	parent := []TxItem{
		{ID: "soap", Name: "Soap", Quantity: 3, UnitPrice: 10, Total: 30},
		{ID: "milk", Name: "Milk", Quantity: 1, UnitPrice: 20, Total: 20},
	}
	np, ns, err := MoveLines(parent, nil, []SubPick{{LineID: "soap", Units: 1}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := lineByID(np, "soap")
	if p.Quantity != 2 || p.Total != 20 || p.UnitPrice != 10 {
		t.Errorf("parent soap = %+v", p)
	}
	if len(ns) != 1 || ns[0].OriginID != "soap" || ns[0].Quantity != 1 || ns[0].Total != 10 || ns[0].ID == "soap" {
		t.Errorf("sub = %+v", ns)
	}
	// One more joins the same line.
	np, ns, err = MoveLines(np, ns, []SubPick{{LineID: "soap", Units: 1}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ns) != 1 || ns[0].Quantity != 2 || ns[0].Total != 20 {
		t.Errorf("sub after a second unit = %+v", ns)
	}
	// Back merges into the parent's line.
	bp, _, empty, err := MoveLinesBack(np, ns, []string{ns[0].ID}, nil)
	if err != nil || !empty {
		t.Fatal(err, empty)
	}
	if s := lineByID(bp, "soap"); s.Quantity != 3 || s.Total != 30 {
		t.Errorf("soap back = %+v", s)
	}
	if len(bp) != 2 {
		t.Errorf("lines back = %+v", bp)
	}

	for _, u := range []float64{0.5, 3.5, 4, -1} {
		if _, _, err := MoveLines(parent, nil, []SubPick{{LineID: "soap", Units: u}}, nil); !errors.Is(err, ErrSubUnits) {
			t.Errorf("units %v: err %v", u, err)
		}
	}
	// 3 of 3 is the whole line.
	if _, ns, err := MoveLines(parent, nil, []SubPick{{LineID: "soap", Units: 3}}, nil); err != nil || ns[0].ID != "soap" {
		t.Errorf("whole by units: %v %+v", err, ns)
	}
}

func TestMoveLinesErrors(t *testing.T) {
	if _, _, err := MoveLines(receipt(), nil, nil, nil); !errors.Is(err, ErrSubNoPick) {
		t.Error(err)
	}
	for _, picks := range [][]SubPick{{{LineID: "nope"}}, {{LineID: "vat"}}, {{LineID: "tv"}, {LineID: "tv"}}, {{LineID: ""}}} {
		if _, _, err := MoveLines(receipt(), nil, picks, nil); !errors.Is(err, ErrSubBadPick) {
			t.Errorf("%+v: %v", picks, err)
		}
	}
	if _, _, _, err := MoveLinesBack(receipt(), receipt(), []string{"vat"}, nil); !errors.Is(err, ErrSubBadPick) {
		t.Error(err)
	}
}

func TestMoveLinesAllItems(t *testing.T) {
	np, ns, err := MoveLines(receipt(), nil, []SubPick{{LineID: "tv"}, {LineID: "perfume"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if chargeOf(np, TxItemVAT) != nil {
		t.Errorf("the parent's VAT left at 0 must go: %+v", np)
	}
	if chargeOf(ns, TxItemVAT).Total != 140 {
		t.Errorf("sub VAT = %+v", chargeOf(ns, TxItemVAT))
	}
	if TxItemsTotal(np) != 50 || TxItemsTotal(ns) != 1140 {
		t.Errorf("totals %v / %v", TxItemsTotal(np), TxItemsTotal(ns))
	}
	// Back, the VAT is written again.
	bp, _, _, err := MoveLinesBack(np, ns, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if TxItemsTotal(bp) != 1190 || chargeOf(bp, TxItemVAT).Total != 140 {
		t.Errorf("back = %+v", bp)
	}
}

func TestMoveLinesRoundingConserved(t *testing.T) {
	parent := []TxItem{
		{ID: "a", Name: "A", Quantity: 1, Total: 33.33},
		{ID: "b", Name: "B", Quantity: 1, Total: 33.33},
		{ID: "c", Name: "C", Quantity: 1, Total: 33.34},
		{ID: "svc", Kind: TxItemService, Rate: ptr(12), Total: 12},
		{ID: "vat", Kind: TxItemVAT, Rate: ptr(14), Total: 15.68, Included: true},
		{ID: "disc", Kind: TxItemDiscount, Rate: ptr(10), Total: -10},
	}
	np, s1, err := MoveLines(parent, nil, []SubPick{{LineID: "a"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	np, s2, err := MoveLines(np, nil, []SubPick{{LineID: "b"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []TxItemKind{TxItemService, TxItemVAT, TxItemDiscount} {
		sum := chargeOf(np, k).Total + chargeOf(s1, k).Total + chargeOf(s2, k).Total
		if !subNear(sum, chargeOf(parent, k).Total) {
			t.Errorf("%v: parts add up to %v, want %v", k, sum, chargeOf(parent, k).Total)
		}
	}
	if d := chargeOf(s1, TxItemDiscount).Total; d >= 0 {
		t.Errorf("a discount share stays negative: %v", d)
	}
	if !chargeOf(s1, TxItemVAT).Included {
		t.Error("an included VAT's share stays included")
	}
	got := TxItemsTotal(np) + TxItemsTotal(s1) + TxItemsTotal(s2)
	if !subNear(got, TxItemsTotal(parent)) {
		t.Errorf("total %v, want %v", got, TxItemsTotal(parent))
	}
	// Back one by one, the parent is whole again.
	np, _, _, _ = MoveLinesBack(np, s2, nil, nil)
	np, _, _, _ = MoveLinesBack(np, s1, nil, nil)
	for _, k := range []TxItemKind{TxItemService, TxItemVAT, TxItemDiscount} {
		if !subNear(chargeOf(np, k).Total, chargeOf(parent, k).Total) {
			t.Errorf("%v back = %v", k, chargeOf(np, k).Total)
		}
	}
}

func TestMoveLinesBackPartOfSub(t *testing.T) {
	np, ns, err := MoveLines(receipt(), nil, []SubPick{{LineID: "tv"}, {LineID: "perfume"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	bp, bs, empty, err := MoveLinesBack(np, ns, []string{"perfume"}, nil)
	if err != nil || empty {
		t.Fatal(err, empty)
	}
	if v := chargeOf(bp, TxItemVAT); v == nil || v.Total != 28 {
		t.Errorf("parent VAT = %+v, want 28", v)
	}
	if v := chargeOf(bs, TxItemVAT); v.Total != 112 {
		t.Errorf("sub VAT = %+v, want 112", v)
	}
	if !subNear(TxItemsTotal(bp)+TxItemsTotal(bs), 1190) {
		t.Error("lines changed total")
	}
}

func TestMoveLinesClearsShares(t *testing.T) {
	parent := receipt()
	parent[1].SharedByAll = true
	parent[1].SharedWith = []ItemShare{{Person: "x", Units: 1}}
	_, ns, _ := MoveLines(parent, nil, []SubPick{{LineID: "tv"}}, nil)
	if l := lineByID(ns, "tv"); l.SharedByAll || l.SharedWith != nil {
		t.Errorf("shares moved: %+v", l)
	}
}

func TestPurchaseRateForeign(t *testing.T) {
	eur := &Currency{ID: "eur", String: "EUR"}
	egp := &Currency{ID: "egp", String: "EGP"}
	lines := receipt()
	SetTxItemsCurrency(lines, eur, egp)
	// 1190 EUR charged 61,880 EGP (52 a euro).
	np, ns, err := MoveLines(lines, nil, []SubPick{{LineID: "tv"}}, eur)
	if err != nil {
		t.Fatal(err)
	}
	rate := PurchaseRate(np, [][]TxItem{ns}, 61880, egp)
	if !subNear(rate, 52) {
		t.Errorf("rate = %v, want 52", rate)
	}
	if got := SubAmount(ns, rate, egp); got != 47424 {
		t.Errorf("sub = %v, want 47424", got)
	}
	if PurchaseRate(receipt(), nil, 1190, egp) != 1 {
		t.Error("same currency lines are at 1")
	}
	if !PurchaseLinesUniform(np, [][]TxItem{ns}) {
		t.Error("one currency")
	}
	if PurchaseLinesUniform(receipt(), [][]TxItem{ns}) {
		t.Error("account's + EUR aren't one currency")
	}
}

func TestValidateSubs(t *testing.T) {
	if err := ValidateSubs(1190, 0, []Transaction{{Amount: 912}}); err != nil {
		t.Error(err)
	}
	if err := ValidateSubs(1190, 300, []Transaction{{Amount: 912}}); !errors.Is(err, ErrSubExceeds) {
		t.Error("over with the parent's reimbursements", err)
	}
	if err := ValidateSubs(1190, 0, []Transaction{{Amount: 0}}); !errors.Is(err, ErrSubEmpty) {
		t.Error(err)
	}
	if err := ValidateSubs(1190, 0, []Transaction{{Amount: 100, Reimbursed: 150}}); !errors.Is(err, ErrSubExceeds) {
		t.Error(err)
	}
}

func TestSubAnalysisAndPredicates(t *testing.T) {
	now := time.Now()
	parent := Transaction{Kind: ExpenseTxKind, Amount: 1190, Reimbursed: 100, SubsTotal: 912, SubsCount: 1, FulfilledAt: now}
	if got := parent.AnalysisAmount(); !subNear(got, 178) {
		t.Errorf("parent analysis = %v, want 178", got)
	}
	if parent.LinesAmount() != 278 || parent.NetAmount() != 1090 {
		t.Error(parent.LinesAmount(), parent.NetAmount())
	}
	sub := Transaction{Kind: ExpenseTxKind, Amount: 912, ParentID: "p", FulfilledAt: now}
	if sub.AnalysisAmount() != 912 {
		t.Error(sub.AnalysisAmount())
	}
	sub.ForOthers = true
	if sub.AnalysisAmount() != 912 {
		t.Error("a sub given as a gift counts whole")
	}
	sub.Reimbursed = 912
	if sub.AnalysisAmount() != 0 {
		t.Error("a sub bought for someone who pays it back counts 0")
	}

	ok := Transaction{Kind: ExpenseTxKind, FulfilledAt: now}
	if !ok.CanHaveSubs() {
		t.Error("a fulfilled expense can have subs")
	}
	for name, tx := range map[string]Transaction{
		"scheduled":   {Kind: ExpenseTxKind},
		"income":      {Kind: IncomeTxKind, FulfilledAt: now},
		"sub":         {Kind: ExpenseTxKind, FulfilledAt: now, ParentID: "p"},
		"recurrent":   {Kind: ExpenseTxKind, FulfilledAt: now, RecurrentTxID: "r"},
		"for others":  {Kind: ExpenseTxKind, FulfilledAt: now, ForOthers: true},
		"bill split":  {Kind: ExpenseTxKind, FulfilledAt: now, SplitPeople: 1},
		"pair leg":    {Kind: ExpenseTxKind, FulfilledAt: now, TransferPairID: "x"},
		"loan":        {Kind: ExpenseTxKind, FulfilledAt: now, LoanGoalID: "g"},
		"reimbursing": {Kind: ExpenseTxKind, FulfilledAt: now, ReimbursesID: "x"},
	} {
		if tx.CanHaveSubs() {
			t.Errorf("%s can't have subs", name)
		}
	}

	if parent.CanSplit() || parent.CanBeForOthers() {
		t.Error("a parent can't be bill split nor bought for someone")
	}
	sub.ForOthers = false
	if !sub.CanSplit() || !sub.CanBeForOthers() {
		t.Error("a sub can be bill split and bought for someone")
	}
	if sub.CanBeBoughtBy() || sub.CanBeHistorical() || sub.DateEditable() || sub.CanDuplicate() {
		t.Error("a sub follows its parent")
	}
}

func TestLockSubFields(t *testing.T) {
	old := Transaction{ParentID: "p", Kind: ExpenseTxKind, Amount: 10, Account: Account{ID: "a"}, ScheduledTo: time.Unix(1, 0)}
	tx := Transaction{Kind: IncomeTxKind, Amount: 99, Account: Account{ID: "b"}, ScheduledTo: time.Unix(2, 0),
		Items: []TxItem{{}}, ReceiptID: "r", Description: "new", Category: &Category{ID: "c"}}
	LockSubFields(&old, &tx)
	if tx.Kind != ExpenseTxKind || tx.Amount != 10 || tx.Account.ID != "a" || !tx.ScheduledTo.Equal(old.ScheduledTo) ||
		tx.Items != nil || tx.ReceiptID != "" || tx.ParentID != "p" {
		t.Errorf("locked fields changed: %+v", tx)
	}
	if tx.Description != "new" || tx.Category.ID != "c" {
		t.Error("its own fields must change")
	}
}

func TestBulkEditSkipsSubsAccountAndDate(t *testing.T) {
	sub := Transaction{ParentID: "p", Kind: ExpenseTxKind, Account: Account{ID: "a", Currency: Currency{ID: "egp"}}}
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	e := TxBulkEdit{Account: &Account{ID: "b", Currency: Currency{ID: "egp"}}, Date: &day, Description: ptrStr("x")}
	out, skips := e.Apply(&sub, day.AddDate(1, 0, 0))
	if out.Account.ID != "a" || !out.ScheduledTo.IsZero() || out.Description != "x" {
		t.Errorf("out = %+v", out)
	}
	if len(skips) != 2 || skips[0] != TxBulkSkipSub || skips[1] != TxBulkSkipSub {
		t.Errorf("skips = %v", skips)
	}
}

func ptrStr(s string) *string { return &s }

func TestNestsSubs(t *testing.T) {
	min := 1.0
	from := 600
	for _, c := range []struct {
		f    TxFilter
		want bool
	}{
		{TxFilter{}, true},
		{TxFilter{AccountID: "a", Kind: ExpenseTxKind, From: time.Now(), TimeFrom: &from, Status: TxStatusFulfilled}, true},
		{TxFilter{CategoryID: "c"}, false},
		{TxFilter{CounterpartyID: "c"}, false},
		{TxFilter{Q: "x"}, false},
		{TxFilter{TagID: "t"}, false},
		{TxFilter{Status: TxStatusReview}, false},
		{TxFilter{Source: TxSourceSMS}, false},
		{TxFilter{MinAmount: &min}, false},
		{TxFilter{For: TxForOthers}, false},
		{TxFilter{ItemID: "i"}, false},
	} {
		if got := c.f.NestsSubs(); got != c.want {
			t.Errorf("%+v: %v, want %v", c.f, got, c.want)
		}
	}
}

func TestFlattenSubsAndDescription(t *testing.T) {
	np, ns, _ := MoveLines(receipt(), nil, []SubPick{{LineID: "tv"}}, nil)
	flat := FlattenSubs(np, [][]TxItem{ns}, nil)
	if TxItemsTotal(flat) != 1190 || len(flat) != 4 {
		t.Errorf("flat = %+v", flat)
	}
	if d := SubDescription(ns); d != "Electronics" {
		t.Errorf("description = %q", d)
	}
}

// A flat discount is off the items: it follows them by share, so moving the
// last item out never leaves the purchase below nothing.
func TestMoveLinesFlatDiscountFollows(t *testing.T) {
	parent := []TxItem{
		{ID: "bracelet", Name: "Bracelet", Quantity: 1, UnitPrice: 300, Total: 300},
		{ID: "watch", Name: "Watch", Quantity: 1, UnitPrice: 100, Total: 100},
		{ID: "disc", Kind: TxItemDiscount, Name: "Discounts", Quantity: 1, UnitPrice: -40, Total: -40},
		{ID: "delivery", Kind: TxItemDelivery, Quantity: 1, UnitPrice: 18, Total: 18},
	}
	np, s1, err := MoveLines(parent, nil, []SubPick{{LineID: "bracelet"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if chargeOf(s1, TxItemDiscount).Total != -30 || chargeOf(np, TxItemDiscount).Total != -10 {
		t.Errorf("discount shares: sub %+v, parent %+v", s1, np)
	}
	if chargeOf(s1, TxItemDelivery) != nil {
		t.Errorf("the flat delivery stays: %+v", s1)
	}
	np, s2, err := MoveLines(np, nil, []SubPick{{LineID: "watch"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if chargeOf(np, TxItemDiscount) != nil || TxItemsTotal(np) != 18 {
		t.Errorf("parent left = %+v", np)
	}
	if TxItemsTotal(s2) != 90 {
		t.Errorf("sub = %+v", s2)
	}
	// Back, the discount is one line again.
	bp, _, _, err := MoveLinesBack(np, s2, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	bp, _, _, err = MoveLinesBack(bp, s1, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if TxItemsTotal(bp) != 378 || chargeOf(bp, TxItemDiscount).Total != -40 {
		t.Errorf("back = %+v", bp)
	}
}
