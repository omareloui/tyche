package models

import (
	"math"
	"slices"
	"testing"
	"time"
)

func splitTx(items []TxItem, amount float64) *Transaction {
	return &Transaction{Kind: ExpenseTxKind, Amount: amount, Items: items}
}

// with shares an item with ids, 1 unit each.
func with(ids ...string) []ItemShare {
	out := make([]ItemShare, len(ids))
	for i, id := range ids {
		out[i] = ItemShare{Person: id, Units: 1}
	}
	return out
}

func shareTotals(r SplitResult) map[string]float64 {
	out := map[string]float64{}
	for _, s := range r.Shares {
		out[s.Person.ID] = s.Total
	}
	return out
}

func TestTxSplitCompute(t *testing.T) {
	ali := SplitPerson{ID: "ali", Name: "Ali"}
	sara := SplitPerson{ID: "sara", Name: "Sara"}

	tests := []struct {
		name   string
		items  []TxItem
		people []SplitPerson
		want   map[string]float64
	}{
		{
			name:   "unassigned items are the user's",
			items:  []TxItem{{Name: "Burger", Total: 200}, {Name: "Juice", Total: 50, SharedWith: with("ali")}},
			people: []SplitPerson{ali},
			want:   map[string]float64{SplitMe: 200, "ali": 50},
		},
		{
			name:   "an item shared by some splits equally among them",
			items:  []TxItem{{Name: "Pizza", Total: 300, SharedWith: with(SplitMe, "sara")}, {Name: "Soda", Total: 30, SharedWith: with("ali")}},
			people: []SplitPerson{ali, sara},
			want:   map[string]float64{SplitMe: 150, "ali": 30, "sara": 150},
		},
		{
			name:   "an item for the table is everyone's, also the ones added later",
			items:  []TxItem{{Name: "Fries", Total: 90, SharedByAll: true}},
			people: []SplitPerson{ali, sara},
			want:   map[string]float64{SplitMe: 30, "ali": 30, "sara": 30},
		},
		{
			name: "percentage charges go by share, flat ones per head",
			items: []TxItem{
				{Name: "Steak", Total: 300, SharedWith: with("ali")},
				{Name: "Salad", Total: 100},
				{Kind: TxItemService, Rate: ptr(12), Total: 48},
				{Kind: TxItemVAT, Rate: ptr(14), Total: 62.72},
				{Kind: TxItemDiscount, Total: -40},
				{Kind: TxItemTip, Total: 20},
				{Kind: TxItemDelivery, Total: 10},
			},
			people: []SplitPerson{ali},
			// Ali: 300 + 36 + 47.04 - 20 + 10 + 5 (the discount without a
			// rate per head); the user the rest.
			want: map[string]float64{SplitMe: 122.68, "ali": 378.04},
		},
		{
			name: "a charge's toggle wins over its default",
			items: []TxItem{
				{Name: "Steak", Total: 300, SharedWith: with("ali")},
				{Name: "Salad", Total: 100},
				{Kind: TxItemVAT, Rate: ptr(14), Total: 56, SplitMode: ChargeSplitEqually},
				{Kind: TxItemDelivery, Total: 40, SplitMode: ChargeSplitByShare},
			},
			people: []SplitPerson{ali},
			// Ali: 300 + 28 + 30; the user 100 + 28 + 10.
			want: map[string]float64{SplitMe: 138, "ali": 358},
		},
		{
			name: "a charge shared equally goes to the ones picked for it",
			items: []TxItem{
				{Name: "Steak", Total: 300, SharedWith: with("ali")},
				{Name: "Salad", Total: 100, SharedWith: with("sara")},
				{Kind: TxItemTip, Total: 30, SplitMode: ChargeSplitEqually, SharedWith: []ItemShare{{Person: SplitMe, Units: 1}}},
				{Kind: TxItemDelivery, Total: 40, SharedWith: with("ali", "sara")},
			},
			people: []SplitPerson{ali, sara},
			// The tip the user's alone, the delivery Ali's and Sara's.
			want: map[string]float64{SplitMe: 30, "ali": 320, "sara": 120},
		},
		{
			name: "a charge shared equally picked for nobody still in the split is everyone's",
			items: []TxItem{
				{Name: "Steak", Total: 300, SharedWith: with("ali")},
				{Kind: TxItemTip, Total: 30, SharedWith: with("gone")},
			},
			people: []SplitPerson{ali, sara},
			want:   map[string]float64{SplitMe: 10, "ali": 310, "sara": 10},
		},
		{
			name: "a charge shared by share ignores its picks",
			items: []TxItem{
				{Name: "Steak", Total: 300, SharedWith: with("ali")},
				{Name: "Salad", Total: 100},
				{Kind: TxItemVAT, Rate: ptr(10), Total: 40, SharedWith: []ItemShare{{Person: SplitMe, Units: 1}}},
			},
			people: []SplitPerson{ali},
			want:   map[string]float64{SplitMe: 110, "ali": 330},
		},
		{
			name: "charges included in the prices add nothing",
			items: []TxItem{
				{Name: "Coffee", Total: 60, SharedWith: with("ali")},
				{Name: "Cake", Total: 40},
				{Kind: TxItemVAT, Rate: ptr(14), Total: 14, Included: true},
			},
			people: []SplitPerson{ali},
			want:   map[string]float64{SplitMe: 40, "ali": 60},
		},
		{
			name:   "the user takes the rounding",
			items:  []TxItem{{Name: "Platter", Total: 100, SharedByAll: true}},
			people: []SplitPerson{ali, sara},
			want:   map[string]float64{SplitMe: 33.34, "ali": 33.33, "sara": 33.33},
		},
		{
			name:   "an item with a quantity is shared by its units, the rest the user's",
			items:  []TxItem{{Name: "Burger", Quantity: 3, UnitPrice: 100, Total: 300, SharedWith: []ItemShare{{Person: "ali", Units: 1}, {Person: "sara", Units: 1}}}},
			people: []SplitPerson{ali, sara},
			want:   map[string]float64{SplitMe: 100, "ali": 100, "sara": 100},
		},
		{
			name: "the units nobody took shared by the ones picked",
			// 5 burgers: Ali 1, Sara 1, the other 3 by the user and Ali.
			items: []TxItem{{Name: "Burger", Quantity: 5, UnitPrice: 100, Total: 500, SharedWith: []ItemShare{
				{Person: "ali", Units: 1}, {Person: "sara", Units: 1}, {Person: SplitMe, Rest: true}, {Person: "ali", Rest: true},
			}}},
			people: []SplitPerson{ali, sara},
			want:   map[string]float64{SplitMe: 150, "ali": 250, "sara": 100},
		},
		{
			name: "the user's own units plus the rest by everyone",
			items: []TxItem{{Name: "Beer", Quantity: 6, UnitPrice: 10, Total: 60, SharedWith: []ItemShare{
				{Person: SplitMe, Units: 3}, {Person: SplitMe, Rest: true}, {Person: "ali", Rest: true}, {Person: "sara", Rest: true},
			}}},
			people: []SplitPerson{ali, sara},
			want:   map[string]float64{SplitMe: 40, "ali": 10, "sara": 10},
		},
		{
			name: "the rest picked for people no longer in the split is the user's",
			items: []TxItem{{Name: "Beer", Quantity: 4, UnitPrice: 10, Total: 40, SharedWith: []ItemShare{
				{Person: "ali", Units: 1}, {Person: "gone", Rest: true},
			}}},
			people: []SplitPerson{ali},
			want:   map[string]float64{SplitMe: 30, "ali": 10},
		},
		{
			name:   "units past the quantity are dropped",
			items:  []TxItem{{Name: "Beer", Quantity: 4, UnitPrice: 50, Total: 200, SharedWith: []ItemShare{{Person: "ali", Units: 3}, {Person: "sara", Units: 2}}}},
			people: []SplitPerson{ali, sara},
			want:   map[string]float64{SplitMe: 0, "ali": 150, "sara": 50},
		},
		{
			name:   "an item with a quantity can still be everyone's",
			items:  []TxItem{{Name: "Bread", Quantity: 2, UnitPrice: 15, Total: 30, SharedByAll: true}},
			people: []SplitPerson{ali},
			want:   map[string]float64{SplitMe: 15, "ali": 15},
		},
		{
			name:   "shares of people not in the split anymore go back to the user",
			items:  []TxItem{{Name: "Tea", Total: 25, SharedWith: with("gone")}, {Name: "Water", Total: 10, SharedWith: with("gone", "ali")}},
			people: []SplitPerson{ali},
			want:   map[string]float64{SplitMe: 25, "ali": 10},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := TxSplit{Tx: splitTx(tt.items, TxItemsTotal(tt.items)), People: tt.people}
			r := s.Compute()
			got := shareTotals(r)
			var sum float64
			for id, w := range tt.want {
				if !near(got[id], w) {
					t.Errorf("%s owes %v, want %v", id, got[id], w)
				}
			}
			for _, sh := range r.Shares {
				sum += sh.Total
			}
			if !near(math.Round(sum*100)/100, r.Total) {
				t.Errorf("shares add up to %v, want the lines' %v", sum, r.Total)
			}
			if r.Mismatch {
				t.Error("mismatch, want none")
			}
		})
	}
}

func TestTxSplitRequested(t *testing.T) {
	ali := &Counterparty{ID: "ali"}
	tx := splitTx([]TxItem{{Name: "Pizza", Total: 200, SharedByAll: true}}, 210)
	tx.Reimbursements = []Transaction{
		{Amount: 60, Counterparty: ali, FulfilledAt: time.Now()},
		{Amount: 20, Counterparty: ali},
		{Amount: 5}, // no counterparty, nobody's
	}
	s := TxSplit{Tx: tx, People: []SplitPerson{{ID: "ali"}, {ID: "sara"}}}
	r := s.Compute()
	if !r.Mismatch {
		t.Error("no mismatch, want the lines (200) not adding up to the amount (210)")
	}
	// 200 / 3: 66.67 each, the user 66.66.
	a := r.Shares[1]
	if a.Requested != 80 || a.Paid != 60 {
		t.Errorf("ali requested %v paid %v, want 80 and 60", a.Requested, a.Paid)
	}
	if a.Left() != 0 {
		t.Errorf("ali left %v, want 0 (requested more than the share)", a.Left())
	}
	// Ali's pending 20 comes down to what's left of the share once paid.
	if a.Pending != 20 || !near(a.Target(), 6.67) || !a.OffTarget() {
		t.Errorf("ali pending %v target %v, want 20 lowered to 6.67", a.Pending, a.Target())
	}
	req := r.ToRequest()
	if len(req) != 2 || req[0].Person.ID != "ali" || req[1].Person.ID != "sara" || !near(req[1].Target(), 66.67) {
		t.Errorf("to request = %+v, want ali's lowered and sara's 66.67", req)
	}
	if !near(r.Shares[0].Total, 66.66) {
		t.Errorf("the user's share = %v, want 66.66", r.Shares[0].Total)
	}
}

func TestParseSplitItemShare(t *testing.T) {
	people := []string{"ali", "sara"}
	tests := []struct {
		name   string
		values []string
		rest   []string
		qty    float64
		want   SplitItemShare
	}{
		{"nobody is the user's", nil, nil, 0, SplitItemShare{}},
		{"the user alone is kept, as picked", []string{SplitMe}, nil, 0, SplitItemShare{With: with(SplitMe)}},
		{"everyone wins", []string{"ali", SplitEveryone}, nil, 0, SplitItemShare{All: true}},
		{"people not in the split are dropped", []string{"ali", "bob", "ali"}, nil, 0, SplitItemShare{With: with("ali")}},
		{"the user with others", []string{SplitMe, "sara"}, nil, 0, SplitItemShare{With: with(SplitMe, "sara")}},
		{"units up to the quantity", []string{"ali:2", "sara:3", SplitMe + ":1"}, nil, 3, SplitItemShare{With: []ItemShare{{Person: "ali", Units: 2}, {Person: "sara", Units: 1}}}},
		{"no units, no share", []string{"ali:0", "sara", "bob:1"}, nil, 3, SplitItemShare{}},
		{"everyone by units too", []string{"ali:1", SplitEveryone}, nil, 3, SplitItemShare{All: true}},
		{"the user's own units", []string{SplitMe + ":2", "ali:1"}, nil, 5, SplitItemShare{With: []ItemShare{{Person: SplitMe, Units: 2}, {Person: "ali", Units: 1}}}},
		{"the rest picked", []string{"ali:1"}, []string{"", SplitMe, "sara", "bob"}, 5, SplitItemShare{With: []ItemShare{{Person: "ali", Units: 1}, {Person: SplitMe, Rest: true}, {Person: "sara", Rest: true}}}},
		{"the rest by everyone", nil, []string{SplitEveryone}, 5, SplitItemShare{With: []ItemShare{{Person: SplitMe, Rest: true}, {Person: "ali", Rest: true}, {Person: "sara", Rest: true}}}},
		{"the rest the user's alone is the default", nil, []string{"", SplitMe}, 5, SplitItemShare{}},
		{"no rest without units", []string{"ali"}, []string{"sara"}, 0, SplitItemShare{With: with("ali")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseSplitItemShare(tt.values, tt.rest, people, tt.qty)
			if got.All != tt.want.All || !slices.Equal(got.With, tt.want.With) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseChargeSplitMode(t *testing.T) {
	vat := &TxItem{Kind: TxItemVAT, Rate: ptr(14)}
	tip := &TxItem{Kind: TxItemTip, SplitMode: ChargeSplitByShare}
	tests := []struct {
		it   *TxItem
		v    string
		want ChargeSplitMode
	}{
		{vat, "share", ChargeSplitDefault},
		{vat, "equal", ChargeSplitEqually},
		{tip, "equal", ChargeSplitDefault},
		{tip, "share", ChargeSplitByShare},
		{tip, "", ChargeSplitByShare}, // not sent: kept
	}
	for _, tt := range tests {
		if got := ParseChargeSplitMode(tt.it, tt.v); got != tt.want {
			t.Errorf("%s %q = %v, want %v", tt.it.Label(), tt.v, got, tt.want)
		}
	}
}

func TestTxSplitComputeForeignLines(t *testing.T) {
	egp := Currency{ID: "egp", String: "EGP"}
	eur := &Currency{ID: "eur", String: "EUR"}
	ali := SplitPerson{ID: "ali", Name: "Ali"}
	sara := SplitPerson{ID: "sara", Name: "Sara"}

	items := []TxItem{
		{Name: "Pasta", Total: 10, SharedWith: with("ali")},
		{Name: "Pizza", Total: 10, SharedWith: with("sara")},
		{Name: "Wine", Total: 10.01},
	}
	SetTxItemsCurrency(items, eur, &egp)
	tx := splitTx(items, -1601.33)
	tx.Account = Account{Currency: egp}

	res := (&TxSplit{Tx: tx, People: []SplitPerson{ali, sara}}).Compute()
	if !res.Foreign || res.LinesCur != eur || res.LinesTotal != 30.01 {
		t.Fatalf("lines: foreign %v in %v of %v", res.Foreign, res.LinesCur, res.LinesTotal)
	}
	if res.Total != 1601.33 || res.Mismatch {
		t.Fatalf("total = %v (mismatch %v), want the amount", res.Total, res.Mismatch)
	}
	got := shareTotals(res)
	rate := 1601.33 / 30.01
	if want := math.Round(10*rate*100) / 100; got["ali"] != want || got["sara"] != want {
		t.Fatalf("shares = %v, want %v each converted at the tx's rate", got, want)
	}
	sum := 0.0
	for _, v := range got {
		sum += v
	}
	if math.Abs(sum-1601.33) > 1e-9 {
		t.Fatalf("shares add up to %v, want the amount (the user taking the rounding)", sum)
	}
	if res.Shares[1].Items[0].Part != 10 {
		t.Fatalf("parts stay in the lines' currency, got %v", res.Shares[1].Items[0].Part)
	}
}
