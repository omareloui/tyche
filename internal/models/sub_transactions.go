package models

import (
	"errors"
	"math"
	"strings"

	"github.com/omareloui/tyche/internal/idgen"
)

// A sub transaction is part of an expense's lines (its parent's) moved out of
// it, e.g. the electronics of a supermarket receipt, so analyses count them
// in their own category, counterparty, tags, or not at all when bought for
// someone. The parent keeps the money moved (its balance effect, amount,
// bank match): a sub never moves a balance and mirrors the parent's account,
// dates, kind (an expense) and past data flag; its amount is its lines',
// converted with the purchase's own rate (PurchaseRate) when they're in
// another currency. Every analysis counts the parent net of its subs
// (Transaction.AnalysisAmount), so the purchase is counted once.
//
// Lines move, never copied (so items' stats never count one twice), and the
// charges by percentage (a rated VAT, service or tip) and the discounts
// (rated or not: they're off the items) follow the items they're on: each
// gives the sub its share of it, by the moved items' part of the parent's
// subtotal; flat charges (a delivery fee, rounding) stay on the parent. Shares are subtracted once rounded, so the lines always add
// up to what they did.

var (
	ErrSubNotAllowed = errors.New("only a fulfilled expense of yours can have items moved out of it (not a recurring one, a goal's, a loan's payment, a transfer's leg, a reimbursement, one bought for someone or by someone, nor a bill split with people)")
	ErrSubNoPick     = errors.New("pick the items to move")
	ErrSubBadPick    = errors.New("pick items of this transaction")
	ErrSubUnits      = errors.New("pick a whole number of units, fewer than the line has")
	ErrSubEmpty      = errors.New("the items picked come to nothing")
	ErrSubExceeds    = errors.New("those items come to more than what's left of the purchase")
	ErrSubLines      = errors.New("a separated transaction's lines can only move back to its purchase")
	ErrSubInto       = errors.New("move them into one of this purchase's separated transactions")
	ErrSubCurrency   = errors.New("a purchase's lines are all in one currency, its separated transactions' too")
	ErrSubFollows    = errors.New("a separated transaction follows its purchase: change the purchase instead")
	ErrSubParent     = errors.New("a purchase with separated items stays a fulfilled expense of yours: move its items back first")
	ErrSubRescan     = errors.New("move the separated items back before scanning its receipt again")
)

// subEpsilon absorbs float rounding when comparing amounts.
const subEpsilon = 0.005

// maxSubDescription is how long a sub transaction's default description
// (its items' names) gets.
const maxSubDescription = 200

// IsSub tells it's a sub transaction (its lines moved out of ParentID).
func (t *Transaction) IsSub() bool {
	return t.ParentID != ""
}

// HasSubs tells some of its lines were moved out to sub transactions.
func (t *Transaction) HasSubs() bool {
	return t.SubsCount > 0
}

// LinesAmount is what its own lines stand for: its amount less its sub
// transactions', the lines of those being theirs.
func (t *Transaction) LinesAmount() float64 {
	return t.Amount - t.SubsTotal
}

// CanHaveSubs tells lines can be moved out of it into sub transactions: a
// fulfilled expense of the user's, editable, not a sub itself, a recurring
// one's occurrence (rewritten by its schedule), a transfer's leg, a
// reimbursement, a loan's payment, bought for someone (the whole of it is
// theirs) nor a bill split with people (its shares are the whole
// purchase's: split the subs instead).
func (t *Transaction) CanHaveSubs() bool {
	return t.KeepsSubs() && t.BulkLock() == TxBulkLockNone && t.SplitPeople == 0 && !t.IsBoughtFor()
}

// KeepsSubs tells a purchase with sub transactions can keep them after a
// change: still a fulfilled expense of the user's, not a goal's, a transfer's
// leg, a reimbursement, a loan's payment, a recurring one's occurrence nor
// bought for someone.
func (t *Transaction) KeepsSubs() bool {
	return t.Kind == ExpenseTxKind && !t.FulfilledAt.IsZero() && !t.IsGoalTx() &&
		!t.IsSub() && !t.IsTransferLeg() && !t.IsReimbursement() && !t.IsLoanPayment() && !t.ForOthers &&
		t.RecurrentTxID == "" && t.RecurrentTx == nil
}

// LockSubFields keeps on tx, a sub transaction's edit, what it takes from
// its parent or its lines (old): its kind, amount, account, dates, paid in
// currency, lines and receipt. Only its category, counterparty,
// description, note, tags and windows change.
func LockSubFields(old, tx *Transaction) {
	tx.ParentID = old.ParentID
	tx.Kind, tx.Amount = old.Kind, old.Amount
	tx.Account, tx.ToAccount, tx.ToAmount = old.Account, old.ToAccount, old.ToAmount
	tx.ScheduledTo, tx.FulfilledAt, tx.Historical = old.ScheduledTo, old.FulfilledAt, old.Historical
	tx.Original, tx.FxFee = old.Original, old.FxFee
	tx.Items, tx.ReceiptID = nil, ""
	tx.RecurrentTx, tx.RecurrentTxID = nil, old.RecurrentTxID
}

// CanDuplicate tells it can be duplicated as is: not locked, a balance
// correction nor a sub transaction (part of a purchase, not one).
func (t *Transaction) CanDuplicate() bool {
	return t.Kind != AdjustmentTxKind && !t.IsLocked() && !t.IsSub()
}

// SubPick is a line picked to move to a sub transaction: Units of it, the
// whole line when 0 (or all of its units).
type SubPick struct {
	LineID string
	Units  float64
}

func subRounder(cur *Currency) func(float64) float64 {
	if cur != nil {
		return cur.Round
	}
	return func(v float64) float64 { return math.Round(v*100) / 100 }
}

func cloneTxItems(items []TxItem) []TxItem {
	if len(items) == 0 {
		return nil
	}
	return append([]TxItem(nil), items...)
}

func hasProducts(items []TxItem) bool {
	for _, it := range items {
		if !it.Kind.IsCharge() {
			return true
		}
	}
	return false
}

func sameRate(a, b *float64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// followsItems tells the charge c is shared with the items it's on when they
// move: a rated one, or a discount (a flat one too: it's off the items, so
// leaving it on the purchase could take it below nothing).
func followsItems(c *TxItem) bool {
	return c.Kind.IsCharge() && (c.Rate != nil || c.Kind == TxItemDiscount)
}

// chargeFor is the index of the charge of items standing for the charge c
// of the other side: the one it came from / the one that came from it, else
// one alike (kind, rate, included, name), -1 when none.
func chargeFor(items []TxItem, c *TxItem) int {
	for i := range items {
		it := &items[i]
		if it.Kind.IsCharge() && ((c.OriginID != "" && it.ID == c.OriginID) || (it.OriginID != "" && it.OriginID == c.ID)) {
			return i
		}
	}
	for i := range items {
		it := &items[i]
		if it.Kind == c.Kind && sameRate(it.Rate, c.Rate) && it.Included == c.Included && it.Name == c.Name {
			return i
		}
	}
	return -1
}

// addToLine adds qty units costing total to the item line it.
func addToLine(it *TxItem, qty, total float64, round func(float64) float64) {
	it.Quantity += qty
	it.Total = round(it.Total + total)
	if it.Quantity != 0 {
		it.UnitPrice = round(it.Total / it.Quantity)
	}
}

// setChargeTotal sets the charge's total (its unit price too, a charge being
// one unit).
func setChargeTotal(it *TxItem, total float64) {
	it.Total, it.UnitPrice, it.Quantity = total, total, 1
}

func copyRate(r *float64) *float64 {
	if r == nil {
		return nil
	}
	v := *r
	return &v
}

// MoveLines moves the picked item lines of parent (the purchase's own lines)
// to sub (a sub transaction's, empty for a new one), with the rated charges'
// shares (see the package's comment), amounts rounded with cur (the lines'
// currency). A whole line keeps its ID; part of one becomes a sub line
// pointing at it (OriginID), added to the one already there. It returns
// both sides' new lines (sub's sorted), the inputs left as they were.
func MoveLines(parent, sub []TxItem, picks []SubPick, cur *Currency) (newParent, newSub []TxItem, err error) {
	if len(picks) == 0 {
		return nil, nil, ErrSubNoPick
	}
	round := subRounder(cur)
	np, ns := cloneTxItems(parent), cloneTxItems(sub)
	before := TxItemsSubtotal(np)

	seen := make(map[string]bool, len(picks))
	gone := make(map[string]bool, len(picks))
	var moved float64
	for _, p := range picks {
		i := -1
		for j := range np {
			if np[j].ID == p.LineID && p.LineID != "" {
				i = j
				break
			}
		}
		if i < 0 || np[i].Kind.IsCharge() || seen[p.LineID] {
			return nil, nil, ErrSubBadPick
		}
		seen[p.LineID] = true
		line := &np[i]
		whole := p.Units == 0 || p.Units == line.Quantity
		if !whole && (!ItemByUnits(line) || p.Units != math.Trunc(p.Units) || p.Units < 1 || p.Units >= line.Quantity) {
			return nil, nil, ErrSubUnits
		}

		qty, total := line.Quantity, line.Total
		if !whole {
			qty, total = p.Units, round(line.Total*p.Units/line.Quantity)
		}
		moved += total

		// A part already moved before: the rest joins it.
		into := -1
		for j := range ns {
			if !ns[j].Kind.IsCharge() && ns[j].OriginID == line.ID {
				into = j
				break
			}
		}
		switch {
		case into >= 0:
			addToLine(&ns[into], qty, total, round)
		case whole:
			mv := *line
			// A split's shares are its transaction's.
			mv.SharedByAll, mv.SharedWith = false, nil
			ns = append(ns, mv)
		default:
			ns = append(ns, TxItem{
				ID:            idgen.New(),
				OriginID:      line.ID,
				Kind:          TxItemProduct,
				Name:          line.Name,
				Quantity:      qty,
				Total:         total,
				UnitPrice:     round(total / qty),
				Currency:      line.Currency,
				ItemID:        line.ItemID,
				WarrantyUntil: line.WarrantyUntil,
			})
		}
		if whole {
			gone[line.ID] = true
		} else {
			addToLine(line, -qty, -total, round)
		}
	}

	if before != 0 {
		for i := range np {
			c := &np[i]
			if !followsItems(c) {
				continue
			}
			share := round(c.Total * moved / before)
			if share == 0 {
				continue
			}
			setChargeTotal(c, round(c.Total-share))
			if j := chargeFor(ns, c); j >= 0 {
				setChargeTotal(&ns[j], round(ns[j].Total+share))
				continue
			}
			ns = append(ns, TxItem{
				ID:        idgen.New(),
				OriginID:  c.ID,
				Kind:      c.Kind,
				Name:      c.Name,
				Quantity:  1,
				Total:     share,
				UnitPrice: share,
				Rate:      copyRate(c.Rate),
				Included:  c.Included,
				Currency:  c.Currency,
			})
		}
	}

	out := make([]TxItem, 0, len(np))
	left := false
	for _, it := range np {
		if !gone[it.ID] && !it.Kind.IsCharge() {
			left = true
		}
	}
	for _, it := range np {
		if gone[it.ID] {
			continue
		}
		// Nothing left for a rated charge to be on.
		if !left && followsItems(&it) && it.Total == 0 {
			continue
		}
		out = append(out, it)
	}
	return out, SortTxItems(ns), nil
}

// MoveLinesBack moves the sub's item lines lineIDs (every one when empty)
// back to parent, the purchase's own lines: a part of a line merges into the
// line it came from (else comes back as a line of its own), and the rated
// charges give back their share of them (all of them once no item is left).
// empty tells the sub has no item left: newSub then holds nothing.
func MoveLinesBack(parent, sub []TxItem, lineIDs []string, cur *Currency) (newParent, newSub []TxItem, empty bool, err error) {
	round := subRounder(cur)
	np, ns := cloneTxItems(parent), cloneTxItems(sub)
	if len(lineIDs) == 0 {
		for _, it := range ns {
			if !it.Kind.IsCharge() {
				lineIDs = append(lineIDs, it.ID)
			}
		}
	}
	before := TxItemsSubtotal(ns)

	var returned float64
	for _, id := range lineIDs {
		i := -1
		for j := range ns {
			if ns[j].ID == id && id != "" {
				i = j
				break
			}
		}
		if i < 0 || ns[i].Kind.IsCharge() {
			return nil, nil, false, ErrSubBadPick
		}
		line := ns[i]
		ns = append(ns[:i], ns[i+1:]...)
		returned += line.Total
		line.SharedByAll, line.SharedWith = false, nil

		into := -1
		if line.OriginID != "" {
			for j := range np {
				if np[j].ID == line.OriginID && !np[j].Kind.IsCharge() {
					into = j
					break
				}
			}
		}
		if into >= 0 {
			addToLine(&np[into], line.Quantity, line.Total, round)
			continue
		}
		line.OriginID = ""
		np = append(np, line)
	}

	empty = !hasProducts(ns)
	kept := ns[:0:0]
	for _, c := range ns {
		if !c.Kind.IsCharge() {
			kept = append(kept, c)
			continue
		}
		share := c.Total
		if !empty {
			if before == 0 || !followsItems(&c) {
				kept = append(kept, c)
				continue
			}
			share = round(c.Total * returned / before)
		}
		if share != 0 {
			if j := chargeFor(np, &c); j >= 0 {
				setChargeTotal(&np[j], round(np[j].Total+share))
			} else {
				back := c
				back.OriginID = ""
				if !empty {
					back.ID = idgen.New()
				}
				setChargeTotal(&back, share)
				np = append(np, back)
			}
		}
		if rest := round(c.Total - share); !empty && rest != 0 {
			setChargeTotal(&c, rest)
			kept = append(kept, c)
		}
	}
	if empty {
		kept = nil
	}
	return SortTxItems(np), SortTxItems(kept), empty, nil
}

// FlattenSubs is the purchase's lines as they were before any was moved out:
// parent's own with every sub's moved back, e.g. to duplicate it.
func FlattenSubs(parent []TxItem, subs [][]TxItem, cur *Currency) []TxItem {
	out := cloneTxItems(parent)
	for _, s := range subs {
		if !hasProducts(s) {
			continue
		}
		if np, _, _, err := MoveLinesBack(out, s, nil, cur); err == nil {
			out = np
		}
	}
	return out
}

// PurchaseRate is how much of the account's currency (acc) one of the
// purchase's lines' is: its amount over all its lines' total, the parent's
// own and its subs' (see TxItemsRate), 1 when they're in the account's
// currency.
func PurchaseRate(own []TxItem, subs [][]TxItem, amount float64, acc *Currency) float64 {
	total := TxItemsTotal(own)
	foreign := TxItemsForeign(own, acc)
	for _, s := range subs {
		total += TxItemsTotal(s)
		if len(s) > 0 {
			foreign = foreign || TxItemsForeign(s, acc)
		}
	}
	return ItemsRate(total, amount, foreign)
}

// SubAmount is a sub transaction's amount: its lines' total at the
// purchase's rate, rounded in its account's currency (acc).
func SubAmount(lines []TxItem, rate float64, acc *Currency) float64 {
	return subRounder(acc)(TxItemsTotal(lines) * rate)
}

// PurchaseLinesUniform tells every line of the purchase (its own and its
// subs') is in one currency.
func PurchaseLinesUniform(own []TxItem, subs [][]TxItem) bool {
	id, set := "", false
	for _, lines := range append([][]TxItem{own}, subs...) {
		for _, it := range lines {
			cur := ""
			if it.Currency != nil {
				cur = it.Currency.ID
			}
			if set && cur != id {
				return false
			}
			id, set = cur, true
		}
	}
	return true
}

// ValidateSubs checks a purchase's sub transactions still fit in it: each one
// comes to something, at least what reimburses it, and together with what
// reimburses the parent they're at most its amount.
func ValidateSubs(amount, reimbursed float64, subs []Transaction) error {
	total := reimbursed
	for _, s := range subs {
		if s.Amount <= 0 {
			return ErrSubEmpty
		}
		if s.Reimbursed > s.Amount+subEpsilon {
			return ErrSubExceeds
		}
		total += s.Amount
	}
	if total > amount+subEpsilon {
		return ErrSubExceeds
	}
	return nil
}

// SubDescription is a new sub transaction's description by default: its
// items' names.
func SubDescription(lines []TxItem) string {
	var names []string
	for _, it := range lines {
		if !it.Kind.IsCharge() && strings.TrimSpace(it.Name) != "" {
			names = append(names, strings.TrimSpace(it.Name))
		}
	}
	s := strings.Join(names, ", ")
	if r := []rune(s); len(r) > maxSubDescription {
		s = string(r[:maxSubDescription-1]) + "…"
	}
	return s
}
