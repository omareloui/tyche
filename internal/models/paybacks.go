package models

import (
	"encoding/json"
	"math"
	"time"
)

// A payback is an income scheduled to reimburse an expense (bought for
// someone, a split bill's share): pending until they pay. Their payment
// usually comes as its own income (an SMS, an import, typed by hand), which
// is matched to it: the income reimburses the expense in its place, the
// payback deleted (or lowered to what's still owed). The income keeps what
// it took (MatchedPayback) so unlinking it schedules it again.

// PaybackMatchTolerance is how far off a payment's amount can be from the
// payback it's matched to by itself (or flagged likely).
const PaybackMatchTolerance = 0.10

// PaybackMatchWindow is how long after the expense a payment is looked for.
const PaybackMatchWindow = 180 * 24 * time.Hour

// PendingPayback is a payback still pending, as matching reads it.
type PendingPayback struct {
	ID          string
	Amount      float64
	PersonID    string
	Description string
	ScheduledTo time.Time
	// ExpenseID is the expense it pays back, ExpenseDay its day.
	ExpenseID  string
	ExpenseDay time.Time
}

// TakenPayback is what a payment took of a pending payback.
type TakenPayback struct {
	ID string `json:"id"`
	// Taken is the amount it took of it, Deleted whether that was all of it
	// (the payback then deleted).
	Taken       float64   `json:"taken"`
	Deleted     bool      `json:"deleted,omitempty"`
	PersonID    string    `json:"person_id,omitempty"`
	Description string    `json:"description,omitempty"`
	ScheduledTo time.Time `json:"scheduled_to"`
}

// MatchedPayback is what an income matched to the paybacks of an expense
// took of them (transactions.matched_payback).
type MatchedPayback struct {
	// Auto tells it was matched by itself, on coming in.
	Auto bool `json:"auto,omitempty"`
	// SetCounterparty tells the income took the payback's person, having
	// none: unlinking clears it.
	SetCounterparty bool           `json:"set_counterparty,omitempty"`
	Paybacks        []TakenPayback `json:"paybacks"`
}

// ParseMatchedPayback reads transactions.matched_payback, nil when empty
// or unreadable.
func ParseMatchedPayback(s string) *MatchedPayback {
	if s == "" {
		return nil
	}
	var m MatchedPayback
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil
	}
	return &m
}

// JSON is its stored form.
func (m *MatchedPayback) JSON() string {
	b, _ := json.Marshal(m)
	return string(b)
}

// Taken is the total it took of the paybacks.
func (m *MatchedPayback) Taken() float64 {
	var total float64
	for _, p := range m.Paybacks {
		total += p.Taken
	}
	return total
}

// AbsorbPaybacks works out what a payment of amount (from personID, "" when
// unknown) takes of the pending paybacks of an expense: the one targeted
// (targetID) first, then the person's, then the others, oldest first; each
// taken whole while the amount covers it, the next lowered by what's left.
// settle takes all of the first one's person's (they're done paying) even
// past the amount. It returns what's taken, in order: a payback not
// Deleted is lowered by its Taken.
func AbsorbPaybacks(pending []PendingPayback, amount float64, personID, targetID string, settle bool) []TakenPayback {
	order := make([]PendingPayback, 0, len(pending))
	rank := func(p PendingPayback) int {
		switch {
		case targetID != "" && p.ID == targetID:
			return 0
		case personID != "" && p.PersonID == personID:
			return 1
		default:
			return 2
		}
	}
	for r := 0; r <= 2; r++ {
		for _, p := range pending {
			if rank(p) == r {
				order = append(order, p)
			}
		}
	}
	if len(order) == 0 {
		return nil
	}
	settleFor := order[0].PersonID

	const eps = 0.005
	left := amount
	var taken []TakenPayback
	for _, p := range order {
		t := TakenPayback{ID: p.ID, PersonID: p.PersonID, Description: p.Description, ScheduledTo: p.ScheduledTo}
		switch {
		case settle && p.PersonID == settleFor:
			t.Taken, t.Deleted = p.Amount, true
		case left >= p.Amount-eps:
			t.Taken, t.Deleted = p.Amount, true
		case left > eps:
			t.Taken = left
		default:
			continue
		}
		left = math.Max(0, left-t.Taken)
		taken = append(taken, t)
	}
	return taken
}

// PaybackLikely reports whether income may well be the payment of p: on or
// after the expense, within PaybackMatchWindow, from its person or about its
// amount.
func PaybackLikely(income *Transaction, p *PendingPayback) bool {
	if !paybackInWindow(income, p) {
		return false
	}
	return paybackSamePerson(income, p) || paybackAboutAmount(income, p)
}

// MatchesPayback reports whether income is surely the payment of p, to
// match it by itself: from its person, about its amount, in the window.
func MatchesPayback(income *Transaction, p *PendingPayback) bool {
	return income.Kind == IncomeTxKind && !income.FulfilledAt.IsZero() &&
		paybackInWindow(income, p) && paybackSamePerson(income, p) && paybackAboutAmount(income, p)
}

func paybackInWindow(income *Transaction, p *PendingPayback) bool {
	day := time.Date(p.ExpenseDay.Year(), p.ExpenseDay.Month(), p.ExpenseDay.Day(), 0, 0, 0, 0, p.ExpenseDay.Location())
	return !income.ScheduledTo.Before(day) && income.ScheduledTo.Sub(day) <= PaybackMatchWindow
}

func paybackSamePerson(income *Transaction, p *PendingPayback) bool {
	return p.PersonID != "" && income.Counterparty != nil && income.Counterparty.ID == p.PersonID
}

func paybackAboutAmount(income *Transaction, p *PendingPayback) bool {
	return p.Amount > 0 && math.Abs(income.Amount-p.Amount) <= p.Amount*PaybackMatchTolerance
}

// PaybackCandidate is an income received offered as a payback's payment.
type PaybackCandidate struct {
	Tx     Transaction
	Likely bool
}
