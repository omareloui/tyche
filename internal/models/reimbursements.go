package models

import (
	"errors"
	"time"
)

var (
	ErrReimbursementKinds        = errors.New("only an income can reimburse an expense")
	ErrReimbursementGoal         = errors.New("goal expenses can't be reimbursed")
	ErrReimbursementCurrency     = errors.New("the income and the expense must be in the same currency")
	ErrReimbursementExceeds      = errors.New("the reimbursements would exceed the expense")
	ErrReimbursementTransferPair = errors.New("transfers between your accounts can't be reimbursed")
)

// ReimbursableExpense is an expense an income can be linked to as its
// reimbursement.
type ReimbursableExpense struct {
	ID            string
	Title         string
	Subtitle      string
	Category      string
	CategoryColor string
	Account       string
	Amount        float64
	// Reimbursed is what the incomes received paid back of it, Pending the
	// paybacks still scheduled (from PendingPerson first, "" when unnamed).
	Reimbursed      float64
	Pending         float64
	PendingPerson   string
	PendingPersonID string
	Currency        Currency
	ScheduledTo     time.Time
}

func (e *ReimbursableExpense) ViewAmount() string {
	return e.Currency.Format(e.Amount)
}

func (e *ReimbursableExpense) ViewNetAmount() string {
	return e.Currency.Format(e.Amount - e.Reimbursed)
}

func (e *ReimbursableExpense) ViewPending() string {
	return e.Currency.Format(e.Pending)
}

// PaybackShort is what's left pending when an income of amount takes the
// expense's paybacks, 0 when it covers them.
func (e *ReimbursableExpense) PaybackShort(amount float64) float64 {
	if short := e.Pending - amount; short > 0.005 {
		return short
	}
	return 0
}
