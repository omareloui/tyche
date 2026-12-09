package models

import (
	"errors"
	"regexp"
	"time"

	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/parceltrack"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/valid"
)

// MaxShipmentLabelLen is a shipment label's longest.
const MaxShipmentLabelLen = 100

// ErrShipmentNumber is a tracking number carriers wouldn't take.
var ErrShipmentNumber = errors.New("a tracking number is 5 to 50 letters, digits or dashes")

var shipmentNumber = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{3,48}[A-Z0-9]$`)

// Shipment is a parcel the user tracks, maybe bought in a transaction.
type Shipment struct {
	ID string
	// Carrier is the parceltrack scraper's key.
	Carrier string `validate:"required"`
	Number  string `validate:"-"`
	Label   string `validate:"max=100" conform:"trim"`
	// TransactionID is the transaction it was bought in, empty when none.
	TransactionID string     `validate:"-"`
	ArchivedAt    *time.Time `validate:"-"`
	CreatedAt     time.Time  `validate:"-"`

	// Read with it: the transaction's day and description, and its merchant.
	TxDay         *time.Time    `validate:"-"`
	TxDescription string        `validate:"-"`
	Merchant      *Counterparty `validate:"-"`
	// CarrierInfo is the carrier's name and logo, Parcel its tracking (nil
	// before the first check), both read with it.
	CarrierInfo parceltrack.Carrier `validate:"-"`
	Parcel      *parceltrack.Parcel `validate:"-"`
}

func (s *Shipment) IsArchived() bool { return s.ArchivedAt != nil }

// CarrierName is the carrier for people.
func (s *Shipment) CarrierName() string {
	if s.CarrierInfo.Name != "" {
		return s.CarrierInfo.Name
	}
	return parceltrack.CarrierName(s.Carrier)
}

// TrackURL is the carrier's own tracking page of it, empty when none.
func (s *Shipment) TrackURL() string {
	c := s.CarrierInfo
	if c.Key == "" {
		c = parceltrack.CarrierOf(s.Carrier)
	}
	return c.URL(s.Number)
}

// Ref is its parcel's carrier and number.
func (s *Shipment) Ref() parceltrack.Ref {
	return parceltrack.Ref{Carrier: s.Carrier, Number: s.Number}
}

// Status is its parcel's, not found before the first check.
func (s *Shipment) Status() parceltrack.Status {
	if s.Parcel == nil {
		return parceltrack.StatusNotFound
	}
	return s.Parcel.Status
}

// InTransit tells a live parcel not arrived yet: shown on the dashboard.
func (s *Shipment) InTransit() bool {
	return !s.IsArchived() && !s.Status().Final()
}

// Title is what it's called: its label, else its merchant's name, else its
// transaction's description, else its number.
func (s *Shipment) Title() string {
	switch {
	case s.Label != "":
		return s.Label
	case s.Merchant != nil && s.Merchant.Name != "":
		return s.Merchant.Name
	case s.TxDescription != "":
		return s.TxDescription
	default:
		return s.Number
	}
}

func (s *Shipment) SanitizeAndValidate(sani *sanitizer.Sanitizer, valid *valid.Validator) error {
	if err := sani.SanitizeStruct(s); err != nil {
		return errs.ErrSanitizer
	}
	s.Number = parceltrack.NormalizeNumber(s.Number)
	if !shipmentNumber.MatchString(s.Number) {
		return ErrShipmentNumber
	}
	if valerr := valid.Validate(s); valerr != nil {
		return *valerr
	}
	return nil
}
