package models

import (
	"fmt"
	"strconv"
	"strings"
)

// PersonSettledBills is how many bills a person paid back in full their
// "Owes you" receipt lists under the pending ones.
const PersonSettledBills = 5

// PersonOwedBill is a bill someone pays back (part of): a split bill's share,
// something bought for them, or an expense they reimburse.
type PersonOwedBill struct {
	Tx *Transaction
	// Split tells it's a split bill: Items and Charges are their share's.
	Split bool
	// Items and Charges are their part of the bill's lines (all of them when
	// bought for them), in LinesCur; none for a plain reimbursement.
	Items, Charges []SplitLine
	LinesCur       *Currency
	// Owed is what their paybacks of it add up to (scheduled or paid), Paid
	// the fulfilled ones', in the expense's account currency.
	Owed, Paid float64
	// Pending are their paybacks still scheduled.
	Pending []Transaction
	// Share is what their split share comes to now, in the account's
	// currency (split bills only): it differs from Owed when the split
	// changed after asking them.
	Share float64
}

// ShareDiffers tells their split share isn't what they were asked.
func (b *PersonOwedBill) ShareDiffers() bool {
	return b.Split && b.Currency().Round(b.Share-b.Owed) != 0
}

// Currency is the one Owed and Paid are in.
func (b *PersonOwedBill) Currency() *Currency { return &b.Tx.Account.Currency }

// Left is what they still owe of it.
func (b *PersonOwedBill) Left() float64 { return max(b.Currency().Round(b.Owed-b.Paid), 0) }

// Merchant is the bill's merchant's name, empty when none.
func (b *PersonOwedBill) Merchant() string {
	if b.Tx.Counterparty == nil {
		return ""
	}
	return b.Tx.Counterparty.Name
}

// Title is what the bill was: its merchant and description.
func (b *PersonOwedBill) Title() string {
	parts := make([]string, 0, 2)
	if m := b.Merchant(); m != "" {
		parts = append(parts, m)
	}
	if d := strings.TrimSpace(b.Tx.Description); d != "" {
		parts = append(parts, d)
	}
	if len(parts) == 0 {
		return "Expense"
	}
	return strings.Join(parts, " · ")
}

// NewPersonOwedBill works out what person owes of tx (with its items and
// reimbursements loaded); split is its bill split (nil or no people when not
// split).
func NewPersonOwedBill(tx *Transaction, split *TxSplit, person string) PersonOwedBill {
	b := PersonOwedBill{Tx: tx, LinesCur: TxItemsCurrency(tx.Items, &tx.Account.Currency)}
	for _, re := range tx.Reimbursements {
		if re.Counterparty == nil || re.Counterparty.ID != person {
			continue
		}
		b.Owed += re.Amount
		if re.FulfilledAt.IsZero() {
			b.Pending = append(b.Pending, re)
		} else {
			b.Paid += re.Amount
		}
	}
	acc := b.Currency()
	b.Owed, b.Paid = acc.Round(b.Owed), acc.Round(b.Paid)

	switch {
	case split != nil && len(split.People) > 0:
		b.Split = true
		res := split.Compute()
		b.LinesCur = res.LinesCur
		for _, sh := range res.Others() {
			if sh.Person.ID == person {
				b.Items, b.Charges, b.Share = sh.Items, sh.Charges, sh.Total
				break
			}
		}
	case tx.ForOthers:
		for i := range tx.Items {
			it := &tx.Items[i]
			ln := SplitLine{Label: it.Label(), Total: it.Total, Part: it.Total, Of: 1}
			if !it.Kind.IsCharge() {
				b.Items = append(b.Items, ln)
			} else if !it.Included && it.Total != 0 {
				ln.Of = 0
				b.Charges = append(b.Charges, ln)
			}
		}
	}
	return b
}

// PersonOwed is what someone owes the user: the bills they're still to pay
// back, the last ones they paid in full and their Debt accounts' balances.
type PersonOwed struct {
	Person  *Counterparty
	Pending []PersonOwedBill
	Settled []PersonOwedBill
	// Debts are their Debt accounts with a balance: positive = lent to them,
	// negative = borrowed from them.
	Debts []Account
}

// Empty tells there's nothing to show.
func (o *PersonOwed) Empty() bool {
	return o == nil || len(o.Pending) == 0 && len(o.Settled) == 0 && len(o.Debts) == 0
}

// PendingIDs are the paybacks still scheduled of every pending bill.
func (o *PersonOwed) PendingIDs() []string {
	var ids []string
	for _, b := range o.Pending {
		for _, p := range b.Pending {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// OwedTotal is an amount in a currency, totals never summed across them.
type OwedTotal struct {
	Currency *Currency
	Amount   float64
}

// Totals is what they owe per currency (in the order first met): the pending
// bills' left, plus the debts' balances when withDebt.
func (o *PersonOwed) Totals(withDebt bool) []OwedTotal {
	var out []OwedTotal
	add := func(c *Currency, amount float64) {
		for i := range out {
			if out[i].Currency.ID == c.ID {
				out[i].Amount = c.Round(out[i].Amount + amount)
				return
			}
		}
		out = append(out, OwedTotal{Currency: c, Amount: c.Round(amount)})
	}
	for i := range o.Pending {
		add(o.Pending[i].Currency(), o.Pending[i].Left())
	}
	if withDebt {
		for i := range o.Debts {
			add(&o.Debts[i].Currency, o.Debts[i].Amount)
		}
	}
	return out
}

// Text is the receipt as plain text, to send them: each pending bill with its
// lines, what's paid and left, the debts when withDebt, then the total.
func (o *PersonOwed) Text(withDebt bool) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "What you owe me, %s\n", o.Person.Name)
	for i := range o.Pending {
		b := &o.Pending[i]
		acc := b.Currency()
		fmt.Fprintf(&sb, "\n%s · %s\n", b.Tx.ScheduledTo.Format("Jan 2, 2006"), b.Title())
		for _, ln := range b.Items {
			fmt.Fprintf(&sb, "  %s%s: %s\n", ln.Label, SplitLineOf(ln), b.LinesCur.Format(ln.Part))
		}
		for _, ln := range b.Charges {
			fmt.Fprintf(&sb, "  %s: %s\n", ln.Label, b.LinesCur.Format(ln.Part))
		}
		if b.LinesCur.ID != acc.ID && len(b.Items)+len(b.Charges) > 0 {
			fmt.Fprintf(&sb, "  In %s: %s\n", acc.String, acc.Format(b.Owed))
		} else if b.Paid == 0 {
			fmt.Fprintf(&sb, "  Total: %s\n", acc.Format(b.Owed))
		}
		if b.ShareDiffers() {
			fmt.Fprintf(&sb, "  (The share comes to %s now)\n", acc.Format(b.Share))
		}
		if b.Paid > 0 {
			fmt.Fprintf(&sb, "  Owed: %s, paid: %s, left: %s\n", acc.Format(b.Owed), acc.Format(b.Paid), acc.Format(b.Left()))
		}
	}
	if withDebt {
		for i := range o.Debts {
			d := &o.Debts[i]
			if d.Amount > 0 {
				fmt.Fprintf(&sb, "\nLent: %s\n", d.Currency.Format(d.Amount))
			} else {
				fmt.Fprintf(&sb, "\nI owe you: %s\n", d.Currency.Format(-d.Amount))
			}
		}
	}
	totals := o.Totals(withDebt)
	parts := make([]string, 0, len(totals))
	for _, t := range totals {
		parts = append(parts, t.Currency.Format(t.Amount))
	}
	if len(parts) > 0 {
		fmt.Fprintf(&sb, "\nTotal: %s", strings.Join(parts, " + "))
	}
	return sb.String()
}

// SplitLineOf is how a line is shared, e.g. " · 2 of 3" (its units) or
// " · ÷3" (equally), empty when whole.
func SplitLineOf(ln SplitLine) string {
	switch {
	case ln.Qty > 0:
		return fmt.Sprintf(" · %s of %s", strconv.FormatFloat(ln.Units, 'f', -1, 64), strconv.FormatFloat(ln.Qty, 'f', -1, 64))
	case ln.Of > 1:
		return fmt.Sprintf(" · ÷%d", ln.Of)
	}
	return ""
}
