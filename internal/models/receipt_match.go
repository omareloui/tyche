package models

import (
	"math"
	"strings"
	"time"
	"unicode"
)

const (
	// ReceiptMatchDays is how far a receipt's day and a transaction's may be
	// apart for it to be likely the receipt's (a card charge posted later).
	ReceiptMatchDays = 3
	// ReceiptMatchShare is how far apart their amounts may be (a tip
	// added, a rate).
	ReceiptMatchShare = 0.05
	// ReceiptCandidateDays is how far around the receipt's day the
	// transactions to attach it to are listed when not searching.
	ReceiptCandidateDays = 14
)

// CanTakeReceipt tells a shared receipt can be attached to it from the
// picker: an expense of its own (not locked, a sub transaction or one with
// some, a transfer leg nor a reimbursement), whose lines it then replaces.
func (t *Transaction) CanTakeReceipt() bool {
	return t.Kind == ExpenseTxKind && !t.IsLocked() && !t.IsSub() && !t.HasSubs() &&
		!t.IsTransferLeg() && !t.IsReimbursement()
}

// ReceiptMatch is what a receipt read: its day (zero when it has none), its
// total in the transaction's account's currency (0 when unknown, e.g. no
// rate), its total in the currency printed (Code, "" = the account's) and
// its merchant as printed.
type ReceiptMatch struct {
	Day      time.Time
	Total    float64
	Code     string
	Printed  float64
	Merchant string
}

// ReceiptLikely tells tx is likely the receipt's: dated within
// ReceiptMatchDays of it, for its total (within ReceiptMatchShare, the
// foreign amount paid when the receipt is in that currency) or at its
// merchant.
func ReceiptLikely(tx *Transaction, m ReceiptMatch) bool {
	if m.Day.IsZero() || !nearDay(tx.ScheduledTo, m.Day, ReceiptMatchDays) {
		return false
	}
	if tx.Original != nil && m.Code != "" && strings.EqualFold(tx.Original.Currency, m.Code) &&
		closeAmount(tx.Original.Amount, m.Printed) {
		return true
	}
	if closeAmount(tx.Amount-tx.FxFee, m.Total) || closeAmount(tx.Amount, m.Total) {
		return true
	}
	return tx.Counterparty != nil && merchantMatches(tx.Counterparty, m.Merchant)
}

func nearDay(a, b time.Time, days int) bool {
	da := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	db := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return math.Abs(da.Sub(db).Hours()) <= float64(days*24)
}

func closeAmount(a, b float64) bool {
	a, b = math.Abs(a), math.Abs(b)
	if a == 0 || b == 0 {
		return false
	}
	return math.Abs(a-b) <= ReceiptMatchShare*math.Max(a, b)
}

// merchantMatches tells the merchant printed is the counterparty: its name
// or an alias in it, or it in them, letters and digits only (e.g.
// "CARREFOUR MAADI" is Carrefour).
func merchantMatches(cp *Counterparty, printed string) bool {
	p := matchKey(printed)
	if len(p) < 3 {
		return false
	}
	for _, n := range append([]string{cp.Name}, cp.Aliases...) {
		k := matchKey(n)
		if len(k) >= 3 && (strings.Contains(p, k) || strings.Contains(k, p)) {
			return true
		}
	}
	return false
}

func matchKey(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}
