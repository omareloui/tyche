package models

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// TxBulkEdit is what a bulk edit of the transactions list changes; nil
// fields are kept as they are.
type TxBulkEdit struct {
	// Category is set on the transactions whose kind it allows, ClearCategory
	// removes it instead.
	Category      *Category
	ClearCategory bool
	// Counterparty is set, ClearCounterparty removes it instead.
	Counterparty      *Counterparty
	ClearCounterparty bool
	// Account moves them to it: the expenses, incomes and refunds in its
	// currency (their amount, lines and reimbursements staying as they are),
	// but transfer pairs' legs.
	Account *Account
	// Date is the day to move them to, their time of day kept.
	Date *time.Time
	// Description replaces theirs, "" removing it.
	Description *string
	// Review marks them reviewed or sends them back to review.
	Review TxBulkReview
	// AddTags are tag names added (new ones created on saving), RemoveTags
	// the ones removed (any case).
	AddTags, RemoveTags []string
}

// TxBulkReview is what a bulk edit does to the transactions' review.
type TxBulkReview string

const (
	TxBulkReviewKeep  TxBulkReview = ""
	TxBulkReviewDone  TxBulkReview = "reviewed"
	TxBulkReviewNeeds TxBulkReview = "needs"
)

// ParseTxBulkReview is the review of a bulk edit form's value, false when
// it's none of them.
func ParseTxBulkReview(s string) (TxBulkReview, bool) {
	switch r := TxBulkReview(s); r {
	case TxBulkReviewKeep, TxBulkReviewDone, TxBulkReviewNeeds:
		return r, true
	}
	return TxBulkReviewKeep, false
}

// TxBulkDescription is what a bulk edit does to the transactions'
// descriptions.
type TxBulkDescription string

const (
	TxBulkDescriptionKeep  TxBulkDescription = ""
	TxBulkDescriptionSet   TxBulkDescription = "set"
	TxBulkDescriptionClear TxBulkDescription = "clear"
)

// ParseTxBulkDescription is the description mode of a bulk edit form's
// value, false when it's none of them.
func ParseTxBulkDescription(s string) (TxBulkDescription, bool) {
	switch d := TxBulkDescription(s); d {
	case TxBulkDescriptionKeep, TxBulkDescriptionSet, TxBulkDescriptionClear:
		return d, true
	}
	return TxBulkDescriptionKeep, false
}

// TxBulkSkip is why (part of) a bulk edit was left out of a transaction.
type TxBulkSkip string

const (
	TxBulkSkipLocked       TxBulkSkip = "locked"
	TxBulkSkipCategory     TxBulkSkip = "category doesn't fit"
	TxBulkSkipCounterparty TxBulkSkip = "takes no counterparty"
	TxBulkSkipAhead        TxBulkSkip = "fulfilled can't be ahead"
	TxBulkSkipAccount      TxBulkSkip = "can't move to the account"
	// TxBulkSkipSub is an account or a day asked of a sub transaction,
	// which follows its parent's.
	TxBulkSkipSub TxBulkSkip = "follows its purchase"
)

// TxBulkLock is why a transaction can't be bulk edited at all, empty when
// it can.
type TxBulkLock string

const (
	TxBulkLockNone       TxBulkLock = ""
	TxBulkLockAdjustment TxBulkLock = "adjustment"
	TxBulkLockGoal       TxBulkLock = "goal"
	TxBulkLockDeleted    TxBulkLock = "deleted"
)

// BulkLock is why tx can't be bulk edited: a balance correction (signed,
// made by fixing balances), a goal's (made by its actions) or a deleted
// account's.
func (t *Transaction) BulkLock() TxBulkLock {
	switch {
	case t.Kind == AdjustmentTxKind:
		return TxBulkLockAdjustment
	case t.IsGoalTx():
		return TxBulkLockGoal
	case t.IsLocked():
		return TxBulkLockDeleted
	}
	return TxBulkLockNone
}

// DateEditable tells tx can move to another day on its own (the details'
// date pick): as a bulk edit can, and a balance correction too, as moving
// it changes only the balance's history, never today's.
func (t *Transaction) DateEditable() bool {
	if t.IsSub() {
		return false
	}
	l := t.BulkLock()
	return l == TxBulkLockNone || l == TxBulkLockAdjustment
}

// DescribeBulkLocks tells how many of each lock there are, e.g. "2 balance
// corrections, 1 goal transaction".
func DescribeBulkLocks(counts map[TxBulkLock]int) string {
	names := []struct {
		lock         TxBulkLock
		one, several string
	}{
		{TxBulkLockAdjustment, "balance correction", "balance corrections"},
		{TxBulkLockGoal, "goal transaction", "goal transactions"},
		{TxBulkLockDeleted, "transaction of a deleted account", "transactions of deleted accounts"},
	}
	var parts []string
	for _, n := range names {
		switch c := counts[n.lock]; {
		case c == 1:
			parts = append(parts, "1 "+n.one)
		case c > 1:
			parts = append(parts, fmt.Sprintf("%d %s", c, n.several))
		}
	}
	return strings.Join(parts, ", ")
}

func (e *TxBulkEdit) IsZero() bool {
	return e.Category == nil && !e.ClearCategory && e.Counterparty == nil &&
		!e.ClearCounterparty && e.Account == nil && e.Date == nil && e.Description == nil && e.Review == TxBulkReviewKeep &&
		len(e.AddTags) == 0 && len(e.RemoveTags) == 0
}

// applyTags is tags with the edit's tags added and removed (by name, any
// case), nil (left alone) when the edit has no tags.
func (e *TxBulkEdit) applyTags(tags []Tag) []Tag {
	if len(e.AddTags) == 0 && len(e.RemoveTags) == 0 {
		return nil
	}
	out := make([]Tag, 0, len(tags)+len(e.AddTags))
	for _, t := range tags {
		if !slices.ContainsFunc(e.RemoveTags, func(n string) bool { return strings.EqualFold(n, t.Name) }) {
			out = append(out, t)
		}
	}
	for _, n := range e.AddTags {
		if slices.ContainsFunc(e.RemoveTags, func(r string) bool { return strings.EqualFold(r, n) }) ||
			slices.ContainsFunc(out, func(t Tag) bool { return strings.EqualFold(t.Name, n) }) {
			continue
		}
		out = append(out, Tag{Name: n})
	}
	return out
}

// Apply is tx with the edit, and why parts of it were skipped (the whole of
// it for locked ones). today is the user's, as Handler.userToday: a fulfilled
// transaction can't move ahead of it.
func (e *TxBulkEdit) Apply(tx *Transaction, today time.Time) (*Transaction, []TxBulkSkip) {
	if tx.BulkLock() != TxBulkLockNone {
		return nil, []TxBulkSkip{TxBulkSkipLocked}
	}
	out := *tx
	out.Tags = e.applyTags(tx.Tags)
	var skips []TxBulkSkip
	// Transfers and debts take no category nor counterparty (Transaction's
	// validation).
	noRefs := tx.Kind == TransferTxKind || tx.Kind == DebtTxKind

	switch {
	case e.ClearCategory:
		out.Category = nil
	case e.Category != nil:
		if noRefs || !slices.Contains(e.Category.Kinds, tx.Kind.CategoryKind()) {
			skips = append(skips, TxBulkSkipCategory)
		} else {
			out.Category = e.Category
		}
	}

	switch {
	case e.ClearCounterparty:
		out.Counterparty = nil
	case e.Counterparty != nil:
		if noRefs {
			skips = append(skips, TxBulkSkipCounterparty)
		} else {
			out.Counterparty = e.Counterparty
		}
	}

	if e.Account != nil && e.Account.ID != tx.Account.ID {
		if tx.IsSub() {
			skips = append(skips, TxBulkSkipSub)
		} else if noRefs || tx.Kind == AdjustmentTxKind || tx.ToAccount != nil || tx.IsTransferLeg() ||
			e.Account.Currency.ID != tx.Account.Currency.ID {
			skips = append(skips, TxBulkSkipAccount)
		} else {
			out.Account = *e.Account
		}
	}

	if e.Description != nil {
		out.Description = *e.Description
	}

	if e.Date != nil {
		if tx.IsSub() {
			skips = append(skips, TxBulkSkipSub)
		} else if !tx.FulfilledAt.IsZero() && e.Date.After(today) {
			skips = append(skips, TxBulkSkipAhead)
		} else {
			out.ScheduledTo = KeepTimeOfDay(*e.Date, tx.ScheduledTo)
		}
	}
	return &out, skips
}

// KeepTimeOfDay is date at the time of day of timeOf, e.g. to keep a
// transaction's order within its day when only its day is picked.
func KeepTimeOfDay(date, timeOf time.Time) time.Time {
	if date.IsZero() || timeOf.IsZero() {
		return date
	}
	y, m, d := date.Date()
	return time.Date(y, m, d, timeOf.Hour(), timeOf.Minute(), timeOf.Second(), timeOf.Nanosecond(), timeOf.Location())
}

// ParseTimeOfDay reads a time of day (HH:MM) as minutes since midnight.
func ParseTimeOfDay(s string) (int, bool) {
	m := parseFilterTime(s)
	if m == nil {
		return 0, false
	}
	return *m, true
}

// AtTimeOfDay is day's date (as stored, in its own zone) at minute minutes
// past midnight in loc: a transaction's day given the time picked in the
// user's zone.
func AtTimeOfDay(day time.Time, minute int, loc *time.Location) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d, minute/60, minute%60, 0, 0, loc)
}

// ShownTime is the time of day a transaction shows: when it was fulfilled,
// else when it's scheduled; zero when a scheduled one has no time of day.
func (t *Transaction) ShownTime() time.Time {
	if !t.FulfilledAt.IsZero() {
		return t.FulfilledAt
	}
	if HasTimeOfDay(t.ScheduledTo) {
		return t.ScheduledTo
	}
	return time.Time{}
}

// HasTimeOfDay tells t carries a time of day: anything but midnight, the
// date-only days picked in forms.
func HasTimeOfDay(t time.Time) bool {
	return !t.IsZero() && t.Hour()+t.Minute()+t.Second()+t.Nanosecond() != 0
}
