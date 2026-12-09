package models

import (
	"slices"
	"time"
)

// ZakatRate is the share of zakatable wealth due a lunar year.
const ZakatRate = 0.025

// The nisab: the least wealth zakat is due on, in grams.
const (
	NisabGoldGrams   = 85.0
	NisabSilverGrams = 595.0
)

// ZakatNisabBasis is the metal the nisab is weighed in.
type ZakatNisabBasis string

const (
	NisabSilver ZakatNisabBasis = "silver"
	NisabGold   ZakatNisabBasis = "gold"
)

// ParseNisabBasis reads a basis, silver (the default) for anything else.
func ParseNisabBasis(s string) ZakatNisabBasis {
	if ZakatNisabBasis(s) == NisabGold {
		return NisabGold
	}
	return NisabSilver
}

// ZakatGroup is what a line of the calculation is.
type ZakatGroup string

const (
	ZakatCash        ZakatGroup = "cash"
	ZakatMetals      ZakatGroup = "metals"
	ZakatHoldings    ZakatGroup = "holdings"
	ZakatReceivables ZakatGroup = "receivables"
	ZakatDebts       ZakatGroup = "debts"
)

// ZakatGroups are the groups in the order they're shown.
var ZakatGroups = []ZakatGroup{ZakatCash, ZakatMetals, ZakatHoldings, ZakatReceivables, ZakatDebts}

// Title is the group's heading.
func (g ZakatGroup) Title() string {
	switch g {
	case ZakatCash:
		return "Cash & bank"
	case ZakatMetals:
		return "Gold & silver"
	case ZakatHoldings:
		return "Crypto & other holdings"
	case ZakatReceivables:
		return "Owed to you"
	case ZakatDebts:
		return "Debts due"
	}
	return string(g)
}

// IsDebt tells the group's lines are taken off the wealth.
func (g ZakatGroup) IsDebt() bool { return g == ZakatDebts }

// ZakatRules are the rulings the user follows, each a toggle.
type ZakatRules struct {
	// DeductDebts takes the debts due (cards, borrowed money, a year's loan
	// payments) off the wealth.
	DeductDebts bool `json:"deduct_debts"`
	// CountReceivables counts money others owe the user.
	CountReceivables bool `json:"count_receivables"`
	// IncludeHoldings counts crypto and other holdings at market value.
	IncludeHoldings bool `json:"include_holdings"`
}

// DefaultZakatRules are the rules before the user picks any.
var DefaultZakatRules = ZakatRules{DeductDebts: true, CountReceivables: true, IncludeHoldings: true}

// ZakatPrefs are the user's choices on the lines.
type ZakatPrefs struct {
	Rules ZakatRules `json:"rules"`
	// Excluded are the keys of the lines left out (e.g. jewelry worn).
	Excluded []string `json:"excluded,omitempty"`
	// Adjust are the lines' values typed over the app's (in the default
	// currency), by key.
	Adjust map[string]float64 `json:"adjust,omitempty"`
	// ExtraAssets and ExtraDebts are amounts the app doesn't know of (in the
	// default currency): cash at home, business stock, a debt to someone.
	ExtraAssets float64 `json:"extra_assets,omitempty"`
	ExtraDebts  float64 `json:"extra_debts,omitempty"`
}

// ZakatSettings are the calculator's saved settings.
type ZakatSettings struct {
	Nisab ZakatNisabBasis
	// HawlMonth and HawlDay are the Hijri day zakat falls due each year (0 =
	// not set yet).
	HawlMonth, HawlDay int
	// CategoryID is the category zakat paid is recorded in ("" = none yet).
	CategoryID string
	Prefs      ZakatPrefs
}

// DefaultZakatSettings are the settings of a user who saved none.
func DefaultZakatSettings() ZakatSettings {
	return ZakatSettings{Nisab: NisabSilver, Prefs: ZakatPrefs{Rules: DefaultZakatRules}}
}

// HasHawl tells the due day is set.
func (s *ZakatSettings) HasHawl() bool { return s.HawlMonth > 0 && s.HawlDay > 0 }

// IsExcluded tells the line key is left out.
func (s *ZakatSettings) IsExcluded(key string) bool { return slices.Contains(s.Prefs.Excluded, key) }

// GroupOn tells the group's lines count under the rules.
func (s *ZakatSettings) GroupOn(g ZakatGroup) bool {
	switch g {
	case ZakatHoldings:
		return s.Prefs.Rules.IncludeHoldings
	case ZakatReceivables:
		return s.Prefs.Rules.CountReceivables
	case ZakatDebts:
		return s.Prefs.Rules.DeductDebts
	}
	return true
}

// ZakatLine is a line of the calculation: an account or a sum the app knows
// of, its value in the default currency.
type ZakatLine struct {
	Key   string     `json:"key"`
	Label string     `json:"label"`
	Group ZakatGroup `json:"group"`
	// Currency and Native are the amount in its own currency (a metal's in
	// troy ounces), always positive.
	Currency Currency `json:"-"`
	Native   float64  `json:"-"`
	// AppValue is Native in the default currency at today's rate; NoRate
	// tells there's none (AppValue 0 then).
	AppValue float64 `json:"-"`
	NoRate   bool    `json:"-"`
	// Value is what's counted: AppValue or the user's (Adjusted).
	Value    float64 `json:"value"`
	Adjusted bool    `json:"adjusted,omitempty"`
	// Excluded is the user leaving it out, GroupOff its group's rule.
	Excluded bool `json:"excluded,omitempty"`
	GroupOff bool `json:"group_off,omitempty"`
	// Jewelry tells a gold or silver line can be marked as worn jewelry.
	Jewelry bool `json:"-"`
}

// Counts tells the line counts toward the wealth.
func (l *ZakatLine) Counts() bool { return !l.Excluded && !l.GroupOff && l.Value != 0 }

// ApplyZakatSettings sets the lines' Value, Excluded and GroupOff by s.
func ApplyZakatSettings(lines []ZakatLine, s ZakatSettings) {
	for i := range lines {
		l := &lines[i]
		l.Value, l.Adjusted = l.AppValue, false
		if v, ok := s.Prefs.Adjust[l.Key]; ok && v >= 0 {
			l.Value, l.Adjusted = v, true
		}
		l.Excluded = s.IsExcluded(l.Key)
		l.GroupOff = !s.GroupOn(l.Group)
	}
}

// ZakatResult is what the lines come to.
type ZakatResult struct {
	Assets, Debts, Wealth float64
	// Nisab is the threshold by the picked basis, NisabGold and NisabSilver
	// both (0 without a rate).
	Nisab, NisabGold, NisabSilver float64
	Basis                         ZakatNisabBasis
	NoNisabRate                   bool
	Due                           float64
}

// AboveNisab tells zakat is due.
func (r *ZakatResult) AboveNisab() bool { return !r.NoNisabRate && r.Wealth >= r.Nisab && r.Wealth > 0 }

// Progress is the wealth's share of the nisab, 0 to 1.
func (r *ZakatResult) Progress() float64 {
	if r.Nisab <= 0 {
		return 0
	}
	return min(max(r.Wealth/r.Nisab, 0), 1)
}

// ComputeZakat works out zakat on the lines (ApplyZakatSettings'd), the
// user's extra amounts and the nisab by s, the metals priced per troy ounce
// in the default currency (0 = no rate).
func ComputeZakat(lines []ZakatLine, s ZakatSettings, goldOz, silverOz float64) ZakatResult {
	r := ZakatResult{Basis: s.Nisab}
	for i := range lines {
		l := &lines[i]
		if !l.Counts() {
			continue
		}
		if l.Group.IsDebt() {
			r.Debts += l.Value
		} else {
			r.Assets += l.Value
		}
	}
	r.Assets += max(s.Prefs.ExtraAssets, 0)
	if s.Prefs.Rules.DeductDebts {
		r.Debts += max(s.Prefs.ExtraDebts, 0)
	}
	r.Wealth = r.Assets - r.Debts

	r.NisabGold = FromUnit(NisabGoldGrams, MetalUnitGram) * goldOz
	r.NisabSilver = FromUnit(NisabSilverGrams, MetalUnitGram) * silverOz
	r.Nisab = r.NisabSilver
	if s.Nisab == NisabGold {
		r.Nisab = r.NisabGold
	}
	r.NoNisabRate = r.Nisab <= 0
	if r.AboveNisab() {
		r.Due = r.Wealth * ZakatRate
	}
	return r
}

// ZakatYear is a year's zakat locked on its due day: what it came to then.
type ZakatYear struct {
	ID        string
	HijriYear int
	DueOn     time.Time
	Currency  Currency
	Wealth    float64
	Nisab     float64
	Due       float64
	Lines     []ZakatLine
	CreatedAt time.Time

	// Paid and Left are worked out from the payments (ApplyZakatPayments).
	Paid, Left float64
}

// ApplyZakatPayments spreads paid over the years, oldest first, each taking
// what it has left; what's over is an advance on the coming year.
func ApplyZakatPayments(years []ZakatYear, paid float64) (advance float64) {
	slices.SortFunc(years, func(a, b ZakatYear) int { return a.DueOn.Compare(b.DueOn) })
	for i := range years {
		y := &years[i]
		y.Paid = min(max(paid, 0), y.Due)
		y.Left = y.Due - y.Paid
		paid -= y.Paid
	}
	return max(paid, 0)
}
