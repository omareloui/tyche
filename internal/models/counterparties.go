package models

import (
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

// MaxReturnDays is the longest return window a merchant has (its
// ReturnDays' max).
const MaxReturnDays = 365

type Counterparty struct {
	ID      string   `validate:"required"`
	Name    string   `validate:"required,not_blank" conform:"trim,titlecase"`
	Aliases []string `validate:"dive,not_blank"`
	Icon    string   `conform:"trim,lower"`
	Color   string
	// IsMerchant enables auto-detecting the brand icon.
	IsMerchant bool
	// DefaultCategory is used for new transactions without a category.
	DefaultCategory *Category `validate:"-"`
	// IsArchived hides it from the pickers, its transactions keep it.
	IsArchived bool
	// Rating is a merchant's stars, 1 to 5, 0 when unrated.
	Rating int `validate:"min=0,max=5"`
	// PriceLevel is how pricey a merchant is, 1 ($) to 4 ($$$$), 0 when unset.
	PriceLevel int `validate:"min=0,max=4"`
	// ReturnDays is a merchant's usual return window, prefilling its new
	// purchases' (ReturnUntilFor), 0 when none.
	ReturnDays int `validate:"min=0,max=365"`
	// Labels group it, e.g. Restaurant or Online store, to filter by.
	Labels []string `validate:"max=20,dive,not_blank,max=40"`
	// Note is free text about any counterparty.
	Note string `validate:"max=1000" conform:"trim"`
	// Locations are a merchant's branches, in order.
	Locations []CounterpartyLocation `validate:"dive"`
	CreatedAt time.Time
}

// CounterpartyLabelSuggestions are offered as labels besides the ones in use.
var CounterpartyLabelSuggestions = []string{
	"Online store", "Restaurant", "Cafe", "Supermarket", "Pharmacy", "Transport",
	"Subscription", "Utilities", "Clothing", "Electronics", "Health", "Entertainment",
	"Family", "Friend", "Work",
}

// CounterpartyLabels are the labels in use, sorted case-insensitively, each
// once (with the casing it's first found with).
func CounterpartyLabels(cps []Counterparty) []string {
	seen := map[string]bool{}
	labels := []string{}
	for _, cp := range cps {
		for _, l := range cp.Labels {
			if key := strings.ToLower(l); !seen[key] {
				seen[key] = true
				labels = append(labels, l)
			}
		}
	}
	slices.SortFunc(labels, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return labels
}

// MatchLabelCasing writes the labels as the known ones they match
// case-insensitively, so "restaurant" filters with "Restaurant".
func MatchLabelCasing(labels, known []string) []string {
	byKey := make(map[string]string, len(known))
	for _, k := range known {
		byKey[strings.ToLower(k)] = k
	}
	out := make([]string, len(labels))
	for i, l := range labels {
		if k, ok := byKey[strings.ToLower(l)]; ok {
			l = k
		}
		out[i] = l
	}
	return out
}

// MaxRating is the most stars a merchant can get.
const MaxRating = 5

// MaxPriceLevel is the priciest a merchant can be ($$$$).
const MaxPriceLevel = 4

// priceLevelNames name the price levels, from 1.
var priceLevelNames = [MaxPriceLevel]string{"Cheap", "Moderate", "Pricey", "Very expensive"}

// PriceLevelSigns is the level as dollar signs, "" when unset.
func PriceLevelSigns(level int) string {
	if level < 1 || level > MaxPriceLevel {
		return ""
	}
	return strings.Repeat("$", level)
}

// PriceLevelName names the level, e.g. Moderate, "" when unset.
func PriceLevelName(level int) string {
	if level < 1 || level > MaxPriceLevel {
		return ""
	}
	return priceLevelNames[level-1]
}

// CounterpartyLocation is a merchant's branch.
type CounterpartyLocation struct {
	ID      string
	Label   string `validate:"required,not_blank,max=100" conform:"trim"`
	Address string `validate:"max=300" conform:"trim"`
	MapsURL string `validate:"omitempty,http_url,max=2000" conform:"trim"`
	// Lat and Lng place the branch on a map; nil when unknown.
	Lat, Lng *float64
	// GeoURL is what Lat and Lng were looked up from (GeoKey).
	GeoURL string
	// GeoSource is where Lat and Lng come from, GeoNone when unplaced.
	GeoSource GeoSource
}

// GeoSource is where a location's coordinates come from.
type GeoSource string

const (
	GeoNone GeoSource = ""
	// GeoLink is read from the maps link.
	GeoLink GeoSource = "link"
	// GeoGeocode is the address or place name looked up: approximate.
	GeoGeocode GeoSource = "geocode"
	// GeoManual is placed by the user.
	GeoManual GeoSource = "manual"
)

// HasCoords reports whether the location can be placed on a map.
func (l *CounterpartyLocation) HasCoords() bool {
	return l.Lat != nil && l.Lng != nil
}

// GeoKey is what the location's coordinates are looked up from: its maps
// link, else its address; "" when neither.
func (l *CounterpartyLocation) GeoKey() string {
	if l.MapsURL != "" {
		return l.MapsURL
	}
	if l.Address != "" {
		return "addr:" + l.Address
	}
	return ""
}

// NeedsGeo reports whether the location wasn't looked up yet (or its link or
// address changed since).
func (l *CounterpartyLocation) NeedsGeo() bool {
	return l.GeoKey() != "" && l.GeoURL != l.GeoKey()
}

// GeoApprox reports whether the location's coordinates are a guess.
func (l *CounterpartyLocation) GeoApprox() bool {
	return l.GeoSource == GeoGeocode
}

// MapsLink is the location's maps url, else a maps search of its address
// (or label).
func (l *CounterpartyLocation) MapsLink() string {
	if l.MapsURL != "" {
		return l.MapsURL
	}
	q := l.Address
	if q == "" {
		q = l.Label
	}
	return "https://www.google.com/maps/search/?api=1&query=" + url.QueryEscape(q)
}

// DefaultCategoryFor returns the default category if it applies to the
// transaction kind, nil otherwise.
func (cp *Counterparty) DefaultCategoryFor(kind TxKind) *Category {
	if cp == nil || cp.DefaultCategory == nil || cp.DefaultCategory.ID == "" {
		return nil
	}
	catKind := kind.CategoryKind()
	if !cp.DefaultCategory.HasKind(catKind) {
		return nil
	}
	return &Category{ID: cp.DefaultCategory.ID, Kinds: []TxKind{catKind}}
}

// Absorb adds the other counterparty's name and aliases to the aliases,
// skipping blanks and case-insensitive duplicates, adds its labels and note, and takes
// its default category, rating and price level if this merchant has none. Locations are
// moved separately.
func (cp *Counterparty) Absorb(other *Counterparty) {
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(cp.Name)): true}
	aliases := []string{}
	for _, a := range slices.Concat(cp.Aliases, []string{other.Name}, other.Aliases) {
		a = strings.TrimSpace(a)
		key := strings.ToLower(a)
		if a == "" || seen[key] {
			continue
		}
		seen[key] = true
		aliases = append(aliases, a)
	}
	cp.Aliases = aliases

	for _, l := range other.Labels {
		if !slices.ContainsFunc(cp.Labels, func(c string) bool { return strings.EqualFold(c, l) }) {
			cp.Labels = append(cp.Labels, l)
		}
	}

	switch {
	case other.Note == "" || other.Note == cp.Note:
	case cp.Note == "":
		cp.Note = other.Note
	default:
		cp.Note += "\n\n" + other.Note
	}

	if cp.IsMerchant && cp.DefaultCategory == nil {
		cp.DefaultCategory = other.DefaultCategory
	}
	if cp.IsMerchant && cp.Rating == 0 {
		cp.Rating = other.Rating
	}
	if cp.IsMerchant && cp.PriceLevel == 0 {
		cp.PriceLevel = other.PriceLevel
	}
	if cp.IsMerchant && cp.ReturnDays == 0 {
		cp.ReturnDays = other.ReturnDays
	}
}

func (cp *Counterparty) SanitizeAndValidate(sani *sanitizer.Sanitizer, valid *valid.Validator) error {
	if err := sani.SanitizeStruct(cp); err != nil {
		return errs.ErrSanitizer
	}
	if valerr := valid.Validate(cp); valerr != nil {
		return *valerr
	}
	return nil
}
