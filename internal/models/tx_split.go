package models

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
)

// SplitMe is the user among the people sharing an item of a split bill.
const SplitMe = "me"

// SplitEveryone is the share value marking an item shared by everyone in the
// split (TxItem.SharedByAll).
const SplitEveryone = "all"

var ErrSplitNotSplittable = errors.New("only an expense of yours can be split")

// SplitPerson is someone a bill is split with: a counterparty, or the user
// (ID SplitMe).
type SplitPerson struct {
	ID    string
	Name  string
	Icon  string
	Color string
}

func (p *SplitPerson) IsMe() bool { return p.ID == SplitMe }

// CanSplit tells the transaction's bill can be split with people: an expense
// of the user's (not locked, a reimbursement or a transfer's leg).
func (t *Transaction) CanSplit() bool {
	return t.Kind == ExpenseTxKind && !t.IsLocked() && !t.IsTransferLeg() && !t.IsReimbursement() && !t.ForOthers && !t.HasSubs()
}

// TxSplit is a transaction's bill split between the user and People, by its
// lines' shares (TxItem.SharedByAll / SharedWith).
type TxSplit struct {
	Tx     *Transaction
	People []SplitPerson
}

// SplitLine is someone's part of a line of the bill.
type SplitLine struct {
	Label string
	// Total is the whole line's, Part its share of it.
	Total, Part float64
	// Of is how many share it (items), 0 for a charge.
	Of int
	// Units is how many of the item's Qty units are theirs, when shared by
	// units (ItemByUnits).
	Units, Qty float64
}

// ItemShare is someone sharing an item of a split bill (Person a
// counterparty id, SplitMe for the user), with their units of it. Rest puts
// them among the ones sharing equally the units nobody took of an item
// shared by its units (Units unused); someone can have both.
type ItemShare struct {
	Person string
	Units  float64
	Rest   bool
}

// maxSplitUnits is the most units an item is shared by.
const maxSplitUnits = 99

// ItemByUnits tells the item is shared by its units (a whole quantity of 2 or
// more, e.g. 2 of 3 burgers), else by who had it, equally.
func ItemByUnits(it *TxItem) bool {
	return !it.Kind.IsCharge() && it.Quantity > 1 && it.Quantity <= maxSplitUnits && it.Quantity == math.Trunc(it.Quantity)
}

// SplitShare is what someone's part of the bill comes to.
type SplitShare struct {
	Person SplitPerson
	// Items are the items they share, Charges their part of each charge.
	Items, Charges []SplitLine
	Subtotal       float64
	// Total is what they owe, in the account's currency (converted with the
	// transaction's rate when the lines are in another); the user's takes the
	// rounding, so the shares add up to the lines' total (the transaction's
	// amount when converted).
	Total float64
	// Requested is what the expense's reimbursements from them add up to,
	// Paid the fulfilled ones', Pending the scheduled ones' (left out for the
	// user).
	Requested, Paid, Pending float64
}

// Left is what's still to be requested from them.
func (s *SplitShare) Left() float64 {
	if s.Person.IsMe() {
		return 0
	}
	return max(s.Total-s.Requested, 0)
}

// Target is what should be pending from them: their share less what they
// paid, none for the user.
func (s *SplitShare) Target() float64 {
	if s.Person.IsMe() {
		return 0
	}
	return max(s.Total-s.Paid, 0)
}

// OffTarget tells their pending paybacks don't come to Target: more to
// request, or pending ones to raise or lower (the share changed).
func (s *SplitShare) OffTarget() bool {
	if s.Person.IsMe() {
		return false
	}
	d := s.Target() - s.Pending
	return d > 0.005 || (d < -0.005 && s.Pending > 0)
}

// SplitResult is a split bill worked out.
type SplitResult struct {
	// Shares are the user's first, then the people's in order.
	Shares []SplitShare
	// Total is the lines' (TxItemsTotal) in the account's currency (the
	// transaction's amount when they're in another, Foreign), Mismatch
	// telling it isn't the transaction's amount.
	Total    float64
	Mismatch bool
	// LinesCur is the currency the lines (and the shares' Items/Charges/
	// Subtotal) are in, LinesTotal what they add up to in it; the shares'
	// Total, Requested and Paid are in the account's.
	LinesCur   *Currency
	LinesTotal float64
	Foreign    bool
}

// Others are the people's shares, the user's left out.
func (r *SplitResult) Others() []SplitShare {
	if len(r.Shares) == 0 {
		return nil
	}
	return r.Shares[1:]
}

// PaybackChange is a person's pending payback of a split bill brought to
// their share: From what was pending (0 = none, one scheduled), To what is
// now (0 = dropped).
type PaybackChange struct {
	PersonID string
	From, To float64
}

// ToRequest are the shares whose pending paybacks don't come to what they
// owe (OffTarget): nothing requested yet, or the split changed since.
func (r *SplitResult) ToRequest() []SplitShare {
	var out []SplitShare
	for _, s := range r.Others() {
		if s.OffTarget() {
			out = append(out, s)
		}
	}
	return out
}

// ChargeSplitMode is how a charge of a split bill is shared.
type ChargeSplitMode uint8

const (
	// ChargeSplitDefault is by share for a charge with a rate (a percentage
	// on the prices, e.g. VAT 14%), else equally.
	ChargeSplitDefault ChargeSplitMode = iota
	// ChargeSplitByShare follows what each one's items come to.
	ChargeSplitByShare
	// ChargeSplitEqually is the same for each one picked for it
	// (TxItem.SharedWith), everyone when none is.
	ChargeSplitEqually
)

// ChargeSplitModeOf is a stored mode, the default when unknown.
func ChargeSplitModeOf(v int64) ChargeSplitMode {
	if m := ChargeSplitMode(v); m <= ChargeSplitEqually {
		return m
	}
	return ChargeSplitDefault
}

// ChargeByShare tells the charge is split by what each one's items come to,
// else equally per head.
func ChargeByShare(it *TxItem) bool {
	switch it.SplitMode {
	case ChargeSplitByShare:
		return true
	case ChargeSplitEqually:
		return false
	default:
		return it.Rate != nil
	}
}

// ParseChargeSplitMode reads a charge's toggle ("share" or "equal"), saved
// as the default when it's the charge's default.
func ParseChargeSplitMode(it *TxItem, v string) ChargeSplitMode {
	var byShare bool
	switch v {
	case "share":
		byShare = true
	case "equal":
	default:
		return it.SplitMode
	}
	if byShare == (it.Rate != nil) {
		return ChargeSplitDefault
	}
	if byShare {
		return ChargeSplitByShare
	}
	return ChargeSplitEqually
}

// units are each head's units of the item (the user first, then the
// people): 1 each when shared by everyone; by units, each one's own (in the
// split, up to the quantity) plus their part of the rest, shared equally
// between its heads (restHeads); else 1 for each one it's shared with still
// in the split, the user's alone when none.
func (s *TxSplit) units(it *TxItem, at map[string]int, heads int) []float64 {
	u := make([]float64, heads)
	if it.SharedByAll {
		for i := range u {
			u[i] = 1
		}
		return u
	}
	if ItemByUnits(it) {
		own, left := ownUnits(it, at, heads)
		copy(u, own)
		rest := restHeads(it, at)
		for _, i := range rest {
			u[i] += left / float64(len(rest))
		}
		return u
	}
	found := false
	for _, sh := range it.SharedWith {
		if sh.Rest {
			continue
		}
		if i, ok := at[sh.Person]; ok {
			u[i] = 1
			found = true
		}
	}
	if !found {
		u[0] = 1
	}
	return u
}

// ownUnits are each head's own units of an item shared by its units (in the
// split, whole, up to the quantity in order) and the units left.
func ownUnits(it *TxItem, at map[string]int, heads int) ([]float64, float64) {
	u := make([]float64, heads)
	left := it.Quantity
	for _, sh := range it.SharedWith {
		if i, ok := at[sh.Person]; ok && !sh.Rest && sh.Units > 0 {
			n := min(math.Trunc(sh.Units), left)
			u[i] += n
			left -= n
		}
	}
	return u, left
}

// restHeads are the heads sharing the units of an item nobody took: its
// rest rows still in the split, the user alone when none.
func restHeads(it *TxItem, at map[string]int) []int {
	var out []int
	for _, sh := range it.SharedWith {
		if i, ok := at[sh.Person]; ok && sh.Rest && !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	if len(out) == 0 {
		return []int{0}
	}
	slices.Sort(out)
	return out
}

// Compute works out everyone's share: each item split among who shares it,
// the charges not included in the prices by share or per head
// (ChargeByShare), per head of the ones picked for it (everyone when none).
//
// The lines may be in another currency than the account's: the parts then
// stay in theirs, each one's total converted with the transaction's own rate
// (TxItemsRate), so the shares add up to its amount and the reimbursements
// asked are in the account's currency.
func (s *TxSplit) Compute() SplitResult {
	acc := &s.Tx.Account.Currency
	cur := TxItemsCurrency(s.Tx.Items, acc)
	foreign := TxItemsForeign(s.Tx.Items, acc)
	rate := TxItemsRate(s.Tx.Items, s.Tx.Amount, acc)
	heads := 1 + len(s.People)
	shares := make([]SplitShare, heads)
	shares[0].Person = SplitPerson{ID: SplitMe, Name: "You"}
	at := map[string]int{SplitMe: 0}
	for i, p := range s.People {
		shares[i+1].Person = p
		at[p.ID] = i + 1
	}

	raw := make([]float64, heads)
	for i := range s.Tx.Items {
		it := &s.Tx.Items[i]
		if it.Kind.IsCharge() {
			continue
		}
		units := s.units(it, at, heads)
		var all float64
		of := 0
		for _, n := range units {
			all += n
			if n > 0 {
				of++
			}
		}
		for o, n := range units {
			if n <= 0 {
				continue
			}
			part := it.Total * n / all
			ln := SplitLine{Label: it.Label(), Total: it.Total, Part: cur.Round(part), Of: of}
			if ItemByUnits(it) && !it.SharedByAll {
				ln.Units, ln.Qty = n, it.Quantity
			}
			shares[o].Items = append(shares[o].Items, ln)
			shares[o].Subtotal += part
			raw[o] += part
		}
	}

	sub := TxItemsSubtotal(s.Tx.Items)
	for i := range s.Tx.Items {
		it := &s.Tx.Items[i]
		if !it.Kind.IsCharge() || it.Included || it.Total == 0 {
			continue
		}
		byShare := ChargeByShare(it)
		payers := s.chargePayers(it, at, heads)
		n := 0
		for _, p := range payers {
			if p {
				n++
			}
		}
		for o := range shares {
			part := it.Total / float64(n)
			if byShare && math.Abs(sub) > 0.000001 {
				part = it.Total * shares[o].Subtotal / sub
			} else if !payers[o] {
				continue
			}
			if math.Abs(part) < 0.000001 {
				continue
			}
			shares[o].Charges = append(shares[o].Charges, SplitLine{Label: it.Label(), Total: it.Total, Part: cur.Round(part)})
			raw[o] += part
		}
	}

	linesTotal := cur.Round(TxItemsTotal(s.Tx.Items))
	total := linesTotal
	if foreign {
		total = acc.Round(math.Abs(s.Tx.Amount))
	}
	others := 0.0
	for o := 1; o < heads; o++ {
		shares[o].Subtotal = cur.Round(shares[o].Subtotal)
		shares[o].Total = acc.Round(raw[o] * rate)
		others += shares[o].Total
	}
	shares[0].Subtotal = cur.Round(shares[0].Subtotal)
	shares[0].Total = acc.Round(total - others)

	for _, re := range s.Tx.Reimbursements {
		if re.Counterparty == nil {
			continue
		}
		if o, ok := at[re.Counterparty.ID]; ok && o > 0 {
			shares[o].Requested += re.Amount
			if !re.FulfilledAt.IsZero() {
				shares[o].Paid += re.Amount
			} else {
				shares[o].Pending += re.Amount
			}
		}
	}

	return SplitResult{
		Shares: shares, Total: total, Mismatch: TxItemsMismatch(s.Tx.Items, s.Tx.Amount, acc),
		LinesCur: cur, LinesTotal: linesTotal, Foreign: foreign,
	}
}

// chargePayers are the heads (the user first, then the people) a charge
// shared equally is split between: the ones picked for it still in the
// split, everyone when none is (or when shared by everyone).
func (s *TxSplit) chargePayers(it *TxItem, at map[string]int, heads int) []bool {
	p := make([]bool, heads)
	found := false
	if !it.SharedByAll {
		for _, sh := range it.SharedWith {
			if i, ok := at[sh.Person]; ok && !sh.Rest {
				p[i] = true
				found = true
			}
		}
	}
	if !found {
		for i := range p {
			p[i] = true
		}
	}
	return p
}

// ChargeShares is who a charge shared equally is split between, for its
// toggles: the ones picked for it still in the split, else SplitEveryone.
func (s *TxSplit) ChargeShares(it *TxItem) []string {
	if ids := s.ItemShares(it); len(ids) > 0 {
		return ids
	}
	return []string{SplitEveryone}
}

// ItemShares is how the item is shared, for its toggles: SplitEveryone, or
// the ids picked for it still in the split; none when nobody was (the
// user's, implicitly).
func (s *TxSplit) ItemShares(it *TxItem) []string {
	if it.SharedByAll {
		return []string{SplitEveryone}
	}
	at := s.heads()
	var ids []string
	for _, sh := range it.SharedWith {
		if _, ok := at[sh.Person]; ok && !sh.Rest && !slices.Contains(ids, sh.Person) {
			ids = append(ids, sh.Person)
		}
	}
	return ids
}

// ItemUnits are each one's own units of an item shared by units, by id
// (SplitMe the user's), and how many nobody took.
func (s *TxSplit) ItemUnits(it *TxItem) (map[string]int, int) {
	own, left := ownUnits(it, s.heads(), len(s.People)+1)
	out := map[string]int{}
	for i, n := range own {
		out[s.headID(i)] = int(n)
	}
	return out, int(left)
}

// ItemRest is who shares the units of an item nobody took, for its chips:
// SplitEveryone when everyone does, else their ids (SplitMe alone when
// none was picked).
func (s *TxSplit) ItemRest(it *TxItem) []string {
	heads := restHeads(it, s.heads())
	if len(heads) == len(s.People)+1 {
		return []string{SplitEveryone}
	}
	ids := make([]string, len(heads))
	for i, h := range heads {
		ids[i] = s.headID(h)
	}
	return ids
}

func (s *TxSplit) heads() map[string]int {
	at := map[string]int{SplitMe: 0}
	for i, p := range s.People {
		at[p.ID] = i + 1
	}
	return at
}

func (s *TxSplit) headID(i int) string {
	if i == 0 {
		return SplitMe
	}
	return s.People[i-1].ID
}

// SplitItemShare is how one item is shared, as saved.
type SplitItemShare struct {
	All  bool
	With []ItemShare
}

// ParseSplitItemShare reads an item's share values (SplitEveryone, SplitMe
// or counterparty ids, with ":<units>" when by units), keeping only the
// people in the split. Everyone wins over the rest. Shared by its units (qty
// > 0, ItemByUnits), each one's units are kept up to qty and rest (the same
// ids, SplitEveryone for all) are who share the units nobody took (none:
// the user); else the user picked alone counts as nobody (kept to show it).
func ParseSplitItemShare(values, rest, people []string, qty float64) SplitItemShare {
	if slices.Contains(values, SplitEveryone) {
		return SplitItemShare{All: true}
	}
	sh := parseSplitItemShare(values, people, qty)
	if qty <= 0 {
		return sh
	}
	heads := append([]string{SplitMe}, people...)
	if !slices.Contains(rest, SplitEveryone) {
		heads = slices.DeleteFunc(heads, func(id string) bool { return !slices.Contains(rest, id) })
	}
	// The user alone is the default: nothing to keep.
	if len(heads) == 1 && heads[0] == SplitMe {
		return sh
	}
	for _, id := range heads {
		sh.With = append(sh.With, ItemShare{Person: id, Rest: true})
	}
	return sh
}

func parseSplitItemShare(values []string, people []string, qty float64) SplitItemShare {
	var with []ItemShare
	left := qty
	for _, v := range values {
		id, n, hasUnits := strings.Cut(v, ":")
		known := id == SplitMe || slices.Contains(people, id)
		if !known || slices.ContainsFunc(with, func(sh ItemShare) bool { return sh.Person == id }) {
			continue
		}
		if qty <= 0 {
			with = append(with, ItemShare{Person: id, Units: 1})
			continue
		}
		units, err := strconv.Atoi(n)
		if !hasUnits || err != nil || units <= 0 || left <= 0 {
			continue
		}
		u := min(float64(units), left)
		left -= u
		with = append(with, ItemShare{Person: id, Units: u})
	}
	return SplitItemShare{With: with}
}
