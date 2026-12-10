// Package parceltrack tracks parcels by reading the carriers' own tracking
// pages, one Scraper per carrier. Carriers block clients calling too often, so
// every check goes through a Tracker (one request per carrier at a time, spaced
// out, paused after being refused) and the results are kept in the shared
// database (Service), checked again in the background (Job) and never on a page
// load.
package parceltrack

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"
)

// Status is where a parcel is, as told by its newest event.
type Status string

const (
	StatusNotFound        Status = "not_found"
	StatusInfoReceived    Status = "info_received"
	StatusInTransit       Status = "in_transit"
	StatusOutForDelivery  Status = "out_for_delivery"
	StatusPickup          Status = "pickup"
	StatusDeliveryFailure Status = "delivery_failure"
	StatusDelivered       Status = "delivered"
	StatusReturned        Status = "returned"
	StatusException       Status = "exception"
)

// Final is a status the parcel won't leave: it's no longer checked (keep
// ListParcelsToCheck in sync).
func (s Status) Final() bool {
	return s == StatusDelivered || s == StatusReturned
}

// Label is the status for people.
func (s Status) Label() string {
	switch s {
	case StatusInfoReceived:
		return "Label created"
	case StatusInTransit:
		return "In transit"
	case StatusOutForDelivery:
		return "Out for delivery"
	case StatusPickup:
		return "Ready for pickup"
	case StatusDeliveryFailure:
		return "Delivery failed"
	case StatusDelivered:
		return "Delivered"
	case StatusReturned:
		return "Returned"
	case StatusException:
		return "Needs attention"
	default:
		return "Not found yet"
	}
}

// Event is a line of a parcel's history.
type Event struct {
	At          time.Time `json:"at"`
	Description string    `json:"description"`
}

// Info is a parcel's tracking as the carrier shows it, events newest first.
type Info struct {
	Status Status
	Events []Event
}

// Scraper reads a carrier's tracking of a number.
type Scraper interface {
	// Key identifies the carrier in the database ("a1post").
	Key() string
	// Name is the carrier for people ("A1 Post").
	Name() string
	// Track gives the parcel's tracking: ErrNotFound when the carrier doesn't
	// know the number (yet), ErrBlocked when it refuses to answer, ErrLayout
	// when its page isn't the one expected.
	Track(ctx context.Context, number string) (*Info, error)
}

var (
	// ErrNotFound is a number the carrier doesn't know, maybe not yet.
	ErrNotFound = errors.New("parcel not found")
	// ErrBlocked is a carrier refusing or failing to answer (403, 429, 5xx):
	// it's left alone for a while.
	ErrBlocked = errors.New("carrier refused the request")
	// ErrLayout is a page not looking like it used to: the scraper needs an
	// update.
	ErrLayout = errors.New("carrier page layout changed")
	// ErrPaused is a check skipped since the carrier refused the last ones.
	ErrPaused = errors.New("carrier paused after refusing requests")
	// ErrUnknownCarrier is a carrier without a scraper.
	ErrUnknownCarrier = errors.New("unknown carrier")
)

// carriers are the carriers with a scraper, by key: their name, logo (a
// brand icon's slug, web/brand-icons, and its color) and tracking page.
var carriers = map[string]Carrier{
	"4px":    {Key: "4px", Name: "4PX", Icon: "4px", Color: "FF6400", TrackURL: "https://track.4px.com/#/result/0/%s"},
	"a1post": {Key: "a1post", Name: "A1 Post", Icon: "a1post", Color: "FBA511", TrackURL: a1Endpoint + "/%s"},
}

// CarrierOf is the carrier, its key as its name when unknown.
func CarrierOf(key string) Carrier {
	if c, ok := carriers[key]; ok {
		return c
	}
	return Carrier{Key: key, Name: key}
}

// CarrierName is the carrier for people, its key when unknown.
func CarrierName(key string) string { return CarrierOf(key).Name }

// Carrier is a carrier parcels can be tracked with.
type Carrier struct {
	Key  string
	Name string
	// Icon is its logo's brand icon slug, Color the logo's color (hex
	// without #); empty when none.
	Icon, Color string
	// TrackURL is its tracking page, %s the number; empty when none.
	TrackURL string
}

// URL is the carrier's tracking page of the number, empty when it has none.
func (c Carrier) URL(number string) string {
	if c.TrackURL == "" {
		return ""
	}
	return fmt.Sprintf(c.TrackURL, url.PathEscape(number))
}
