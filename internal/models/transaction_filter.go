package models

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TxStatus narrows transactions by whether they're done or need review.
type TxStatus string

const (
	TxStatusAny       TxStatus = ""
	TxStatusScheduled TxStatus = "scheduled"
	TxStatusFulfilled TxStatus = "fulfilled"
	TxStatusReview    TxStatus = "review"
)

// TxSource narrows transactions by how they were added.
type TxSource string

const (
	TxSourceAny    TxSource = ""
	TxSourceSMS    TxSource = "sms"
	TxSourceImport TxSource = "import"
	// TxSourceQuick are the quick added ones (from a sentence).
	TxSourceQuick  TxSource = "quick"
	TxSourceManual TxSource = "manual"
)

// TxReceipt narrows transactions by whether they have a receipt's image.
type TxReceipt string

const (
	TxReceiptAny     TxReceipt = ""
	TxReceiptWith    TxReceipt = "with"
	TxReceiptWithout TxReceipt = "without"
)

// TxFor narrows transactions by whether the user bought them for someone
// else (see bought_for_others.go).
type TxFor string

const (
	TxForAny    TxFor = ""
	TxForOthers TxFor = "others"
	TxForMine   TxFor = "mine"
)

// TxPayback narrows transactions by the ones paying them back
// (reimbursements: a split's shares, what was bought for someone): any of
// them, waiting for one still scheduled, or paid back with none pending.
type TxPayback string

const (
	TxPaybackAny     TxPayback = ""
	TxPaybackWith    TxPayback = "with"
	TxPaybackPending TxPayback = "pending"
	TxPaybackPaid    TxPayback = "paid"
)

// TxNote narrows transactions by whether they have a note.
type TxNote string

const (
	TxNoteAny     TxNote = ""
	TxNoteWith    TxNote = "with"
	TxNoteWithout TxNote = "without"
)

// TxPaid narrows transactions by the currency they were paid in: another
// one than their account's (foreign, see foreign.go) or the account's.
type TxPaid string

const (
	TxPaidAny     TxPaid = ""
	TxPaidForeign TxPaid = "foreign"
	TxPaidLocal   TxPaid = "local"
)

// TxWindow narrows expenses by their return / warranty windows (see
// return_warranty.go).
type TxWindow string

const (
	TxWindowAny            TxWindow = ""
	TxWindowReturnOpen     TxWindow = "return_open"
	TxWindowWarrantyActive TxWindow = "warranty_active"
)

// Query keys of the transactions filters, also the form field names.
const (
	TxFilterQ            = "q"
	TxFilterKind         = "kind"
	TxFilterAccount      = "account"
	TxFilterCategory     = "category"
	TxFilterCounterparty = "counterparty"
	TxFilterGoal         = "goal"
	TxFilterItem         = "item"
	TxFilterImport       = "import"
	TxFilterTag          = "tag"
	TxFilterStatus       = "status"
	TxFilterSource       = "source"
	TxFilterReceipt      = "receipt"
	TxFilterNote         = "note"
	TxFilterPaid         = "paid"
	TxFilterFor          = "for"
	TxFilterPayback      = "payback"
	TxFilterWindow       = "window"
	TxFilterFrom         = "from"
	TxFilterTo           = "to"
	TxFilterMin          = "min"
	TxFilterMax          = "max"
	TxFilterTimeFrom     = "time_from"
	TxFilterTimeTo       = "time_to"
)

// TxFilterNone is the value of the category and counterparty filters
// matching the transactions without one.
const TxFilterNone = UncategorizedKey

const txFilterDate = "2006-01-02"

// TxTimePreset is a named time of day range of the filter.
type TxTimePreset struct {
	Label    string
	From, To int
}

// TxTimePresets are the time of day filter's ranges picked in one tap.
var TxTimePresets = []TxTimePreset{
	{"Morning", 5 * 60, 11*60 + 59},
	{"Afternoon", 12 * 60, 16*60 + 59},
	{"Evening", 17 * 60, 21*60 + 59},
	{"Night", 22 * 60, 4*60 + 59},
}

// TxFilter is what the transactions list is narrowed by, kept in the page's
// query string. The zero value matches everything.
type TxFilter struct {
	Q              string
	Kind           TxKind
	AccountID      string
	CategoryID     string
	CounterpartyID string
	GoalID         string
	// ItemID matches the transactions with a line of the item (Item).
	ItemID string
	// ImportID matches the transactions of a CSV / PDF import.
	ImportID string
	// TagID matches the transactions carrying the tag.
	TagID   string
	Status  TxStatus
	Source  TxSource
	Receipt TxReceipt
	Note    TxNote
	Paid    TxPaid
	Window  TxWindow
	For     TxFor
	Payback TxPayback
	// Today is the user's today the windows are compared with, set by the
	// repository (never in the query string).
	Today time.Time
	// From and To are inclusive days, zero for no bound.
	From, To time.Time
	// MinAmount and MaxAmount bound the amount, in the account's currency.
	MinAmount, MaxAmount *float64
	// TimeFrom and TimeTo bound the time of day (minutes since midnight,
	// both inclusive, nil for no bound) in the user's time zone: a range
	// past midnight (22:00–02:00) wraps. Transactions without a time of day
	// don't match it.
	TimeFrom, TimeTo *int
	// Timezone is the user's the times are read in, set by the repository
	// (never in the query string).
	Timezone string
}

// ParseTxFilter reads the filter from a query string, ignoring bad values.
func ParseTxFilter(v url.Values) TxFilter {
	f := TxFilter{
		Q:              strings.TrimSpace(v.Get(TxFilterQ)),
		Kind:           GetTxKindFromString(v.Get(TxFilterKind)),
		AccountID:      strings.TrimSpace(v.Get(TxFilterAccount)),
		CategoryID:     strings.TrimSpace(v.Get(TxFilterCategory)),
		CounterpartyID: strings.TrimSpace(v.Get(TxFilterCounterparty)),
		GoalID:         strings.TrimSpace(v.Get(TxFilterGoal)),
		ItemID:         strings.TrimSpace(v.Get(TxFilterItem)),
		ImportID:       strings.TrimSpace(v.Get(TxFilterImport)),
		TagID:          strings.TrimSpace(v.Get(TxFilterTag)),
	}
	switch s := TxStatus(v.Get(TxFilterStatus)); s {
	case TxStatusScheduled, TxStatusFulfilled, TxStatusReview:
		f.Status = s
	}
	switch s := TxSource(v.Get(TxFilterSource)); s {
	case TxSourceSMS, TxSourceImport, TxSourceQuick, TxSourceManual:
		f.Source = s
	}
	switch s := TxReceipt(v.Get(TxFilterReceipt)); s {
	case TxReceiptWith, TxReceiptWithout:
		f.Receipt = s
	}
	switch s := TxFor(v.Get(TxFilterFor)); s {
	case TxForOthers, TxForMine:
		f.For = s
	}
	switch s := TxPayback(v.Get(TxFilterPayback)); s {
	case TxPaybackWith, TxPaybackPending, TxPaybackPaid:
		f.Payback = s
	}
	switch s := TxNote(v.Get(TxFilterNote)); s {
	case TxNoteWith, TxNoteWithout:
		f.Note = s
	}
	switch s := TxPaid(v.Get(TxFilterPaid)); s {
	case TxPaidForeign, TxPaidLocal:
		f.Paid = s
	}
	switch s := TxWindow(v.Get(TxFilterWindow)); s {
	case TxWindowReturnOpen, TxWindowWarrantyActive:
		f.Window = s
	}
	f.From = parseFilterDate(v.Get(TxFilterFrom))
	f.To = parseFilterDate(v.Get(TxFilterTo))
	f.MinAmount = parseFilterAmount(v.Get(TxFilterMin))
	f.MaxAmount = parseFilterAmount(v.Get(TxFilterMax))
	f.TimeFrom = parseFilterTime(v.Get(TxFilterTimeFrom))
	f.TimeTo = parseFilterTime(v.Get(TxFilterTimeTo))
	return f
}

// parseFilterTime reads a time of day (HH:MM) as minutes since midnight.
func parseFilterTime(s string) *int {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return nil
	}
	m := t.Hour()*60 + t.Minute()
	return &m
}

// FilterTimeString is a time of day bound as in the query string (HH:MM),
// "" when not set.
func FilterTimeString(m *int) string {
	if m == nil {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", *m/60, *m%60)
}

// HasTime tells the time of day is filtered.
// NestsSubs tells sub transactions are listed nested under their parent,
// not as rows of their own: when the filter only has what a sub always
// shares with its parent (dates, time of day, account, kind, fulfilled or
// not), so the parent's row stands for the whole purchase and the list's
// totals match the summary's. Any other filter can match a sub and not its
// parent (or the other way round): each is then a row of its own.
func (f *TxFilter) NestsSubs() bool {
	return f.Q == "" && f.CategoryID == "" && f.CounterpartyID == "" && f.GoalID == "" &&
		f.ItemID == "" && f.ImportID == "" && f.TagID == "" &&
		(f.Status == TxStatusAny || f.Status == TxStatusScheduled || f.Status == TxStatusFulfilled) &&
		f.Source == "" && f.Receipt == "" && f.Note == "" && f.Paid == "" && f.Window == TxWindowAny &&
		f.For == "" && f.Payback == "" && f.MinAmount == nil && f.MaxAmount == nil
}

func (f *TxFilter) HasTime() bool {
	return f.TimeFrom != nil || f.TimeTo != nil
}

// TimeRange is the time of day range as both bounds, the missing one the
// day's edge, ok false when not filtered.
func (f *TxFilter) TimeRange() (from, to int, ok bool) {
	if !f.HasTime() {
		return 0, 0, false
	}
	from, to = 0, 24*60-1
	if f.TimeFrom != nil {
		from = *f.TimeFrom
	}
	if f.TimeTo != nil {
		to = *f.TimeTo
	}
	return from, to, true
}

func parseFilterDate(s string) time.Time {
	t, err := time.Parse(txFilterDate, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}

// parseFilterAmount reads an amount, maybe typed with a currency symbol and
// thousands separators.
func parseFilterAmount(s string) *float64 {
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return -1
	}, s)
	if s == "" {
		return nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &n
}

// Values is the filter as a query string, without the empty ones.
func (f *TxFilter) Values() url.Values {
	v := url.Values{}
	set := func(k, val string) {
		if val != "" {
			v.Set(k, val)
		}
	}
	set(TxFilterQ, f.Q)
	if f.Kind != NilTxKind {
		set(TxFilterKind, f.Kind.String())
	}
	set(TxFilterAccount, f.AccountID)
	set(TxFilterCategory, f.CategoryID)
	set(TxFilterCounterparty, f.CounterpartyID)
	set(TxFilterGoal, f.GoalID)
	set(TxFilterItem, f.ItemID)
	set(TxFilterImport, f.ImportID)
	set(TxFilterTag, f.TagID)
	set(TxFilterStatus, string(f.Status))
	set(TxFilterSource, string(f.Source))
	set(TxFilterReceipt, string(f.Receipt))
	set(TxFilterNote, string(f.Note))
	set(TxFilterPaid, string(f.Paid))
	set(TxFilterWindow, string(f.Window))
	set(TxFilterFor, string(f.For))
	set(TxFilterPayback, string(f.Payback))
	set(TxFilterFrom, f.FromString())
	set(TxFilterTo, f.ToString())
	set(TxFilterMin, FilterAmountString(f.MinAmount))
	set(TxFilterMax, FilterAmountString(f.MaxAmount))
	set(TxFilterTimeFrom, FilterTimeString(f.TimeFrom))
	set(TxFilterTimeTo, FilterTimeString(f.TimeTo))
	return v
}

// Without is the filter's query string without the given keys, e.g. to
// clear one of them.
func (f *TxFilter) Without(keys ...string) string {
	v := f.Values()
	for _, k := range keys {
		v.Del(k)
	}
	return v.Encode()
}

func (f *TxFilter) IsZero() bool {
	return len(f.Values()) == 0
}

// ActiveCount is how many filters besides the search are set, the date range
// and amount range counting once each.
func (f *TxFilter) ActiveCount() int {
	v := f.Values()
	n := 0
	for _, k := range []string{TxFilterKind, TxFilterAccount, TxFilterCategory, TxFilterCounterparty, TxFilterGoal, TxFilterItem, TxFilterImport, TxFilterTag, TxFilterStatus, TxFilterSource, TxFilterReceipt, TxFilterNote, TxFilterPaid, TxFilterWindow, TxFilterFor, TxFilterPayback} {
		if v.Has(k) {
			n++
		}
	}
	if v.Has(TxFilterFrom) || v.Has(TxFilterTo) {
		n++
	}
	if v.Has(TxFilterMin) || v.Has(TxFilterMax) {
		n++
	}
	if v.Has(TxFilterTimeFrom) || v.Has(TxFilterTimeTo) {
		n++
	}
	return n
}

// KindValue is the kind as in the query string, "" for any.
func (f *TxFilter) KindValue() string {
	if f.Kind == NilTxKind {
		return ""
	}
	return f.Kind.String()
}

func (f *TxFilter) FromString() string {
	if f.From.IsZero() {
		return ""
	}
	return f.From.Format(txFilterDate)
}

func (f *TxFilter) ToString() string {
	if f.To.IsZero() {
		return ""
	}
	return f.To.Format(txFilterDate)
}

func FilterAmountString(n *float64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatFloat(*n, 'f', -1, 64)
}

// TxPage is a chunk of the transactions list.
type TxPage struct {
	// Upcoming are the unfulfilled transactions, only in the first chunk.
	Upcoming []Transaction
	// History are the fulfilled ones, newest first, whole (user's) months.
	History []Transaction
	// Until is the first day of the oldest month loaded so far, zero when
	// everything is.
	Until time.Time
	// HasMore tells if there are older transactions, from Until back.
	HasMore bool
	// NeedsReview counts all the transactions to review, unfiltered.
	NeedsReview int
	// MonthStart is the day the user's months, the list's sections, start
	// on.
	MonthStart MonthStart
}

// TxSummary is what a filter of the transactions list matches as a whole,
// in the default currency.
type TxSummary struct {
	// Count is how many rows the list shows; Scheduled of them aren't
	// fulfilled yet.
	Count, Scheduled int
	// In and Out are what the fulfilled ones earn and spend, following the
	// analysis rule.
	In, Out float64
	// Partial tells some currencies had no fx rate, left out of In and Out.
	Partial bool
}
