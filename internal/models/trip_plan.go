package models

import (
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

// TripMode is how a leg of a trip is traveled.
type TripMode string

const (
	TripFlight TripMode = "flight"
	TripCar    TripMode = "car"
	TripTrain  TripMode = "train"
	TripBus    TripMode = "bus"
	TripFerry  TripMode = "ferry"
	// TripNoReturn is a one way trip's return.
	TripNoReturn TripMode = "none"
)

// TripModeInfo describes a mode.
type TripModeInfo struct {
	Mode  TripMode
	Label string
}

// TripModes are the modes a leg takes (TripNoReturn aside).
var TripModes = []TripModeInfo{
	{TripFlight, "Flight"},
	{TripCar, "Car"},
	{TripTrain, "Train"},
	{TripBus, "Bus"},
	{TripFerry, "Ferry"},
}

// ValidTripMode tells m is a mode (TripNoReturn only when none is true).
func ValidTripMode(m TripMode, none bool) bool {
	return (none && m == TripNoReturn) || slices.ContainsFunc(TripModes, func(i TripModeInfo) bool { return i.Mode == m })
}

// Label names the mode.
func (m TripMode) Label() string {
	for _, i := range TripModes {
		if i.Mode == m {
			return i.Label
		}
	}
	return "One way"
}

// TripStyle is how comfortably the trip is traveled, scaling the daily costs.
type TripStyle string

const (
	TripBudget  TripStyle = "budget"
	TripMid     TripStyle = "mid"
	TripComfort TripStyle = "comfort"
	TripLuxury  TripStyle = "luxury"
)

// TripStyleInfo describes a style: its name and how it scales the daily
// costs worked out of the user's own spending.
type TripStyleInfo struct {
	Style  TripStyle
	Label  string
	Factor float64
}

// TripStyles are the styles, cheapest first.
var TripStyles = []TripStyleInfo{
	{TripBudget, "Budget", 0.8},
	{TripMid, "Mid-range", 1},
	{TripComfort, "Comfort", 1.4},
	{TripLuxury, "Luxury", 2},
}

// Info is the style's description (mid-range's when unknown).
func (s TripStyle) Info() TripStyleInfo {
	for _, i := range TripStyles {
		if i.Style == s {
			return i
		}
	}
	return TripStyles[1]
}

// TripFuel is what a car runs on.
type TripFuel string

const (
	TripPetrol   TripFuel = "petrol"
	TripDiesel   TripFuel = "diesel"
	TripHybrid   TripFuel = "hybrid"
	TripElectric TripFuel = "electric"
)

// TripFuels are the fuels with a usual consumption per 100 km (liters, kWh
// for electric), the default until the user or the AI tells.
var TripFuels = []struct {
	Fuel   TripFuel
	Label  string
	Per100 float64
}{
	{TripPetrol, "Petrol", 7.5},
	{TripDiesel, "Diesel", 6},
	{TripHybrid, "Hybrid", 4.8},
	{TripElectric, "Electric", 17},
}

// TripVehicle is the car a trip drives.
type TripVehicle struct {
	// Rental is a car rented for the trip, else the user's own.
	Rental bool     `json:"rental,omitempty"`
	Fuel   TripFuel `json:"fuel"`
	// Per100 is its consumption per 100 km (liters, kWh when electric), 0
	// for the fuel's usual one.
	Per100 float64 `json:"per100,omitempty"`
	// Model is the car's make and model, for the AI to guess its consumption.
	Model string `json:"model,omitempty"`
}

// Electric tells it charges rather than fuels.
func (v *TripVehicle) Electric() bool { return v != nil && v.Fuel == TripElectric }

// Consumption is its consumption per 100 km, the fuel's usual one when not
// set.
func (v *TripVehicle) Consumption() float64 {
	if v == nil {
		return 0
	}
	if v.Per100 > 0 {
		return v.Per100
	}
	for _, f := range TripFuels {
		if f.Fuel == v.Fuel {
			return f.Per100
		}
	}
	return TripFuels[0].Per100
}

// TripSource is where a line's amount (or a leg's distance) comes from.
type TripSource string

const (
	// TripByUser was typed (or overridden) by the user.
	TripByUser TripSource = "user"
	// TripByPrices was worked out of the user's spending and the places'
	// price levels (the cost of living data), free.
	TripByPrices TripSource = "prices"
	// TripByAI was estimated by the AI.
	TripByAI TripSource = "ai"
)

// TripUnit is what a line's amount is per, its quantity worked out of the
// trip unless set.
type TripUnit string

const (
	TripPerTrip      TripUnit = "trip"
	TripPerNight     TripUnit = "night"
	TripPerRoomNight TripUnit = "room_night"
	TripPerDay       TripUnit = "day"
	TripPerPerson    TripUnit = "person"
	TripPerPersonDay TripUnit = "person_day"
	// TripPerLiter and TripPerKWh are fuel's and charging's, their quantity
	// the driven distance over the car's consumption.
	TripPerLiter TripUnit = "liter"
	TripPerKWh   TripUnit = "kwh"
)

// TripUnitInfo describes a unit.
type TripUnitInfo struct {
	Unit  TripUnit
	Label string
}

// TripUnits are the units with their labels.
var TripUnits = []TripUnitInfo{
	{TripPerTrip, "for the trip"},
	{TripPerNight, "per night"},
	{TripPerRoomNight, "per room, per night"},
	{TripPerDay, "per day"},
	{TripPerPerson, "per person"},
	{TripPerPersonDay, "per person, per day"},
	{TripPerLiter, "per liter"},
	{TripPerKWh, "per kWh"},
}

// ValidTripUnit tells u is a unit.
func ValidTripUnit(u TripUnit) bool {
	return slices.ContainsFunc(TripUnits, func(i TripUnitInfo) bool { return i.Unit == u })
}

// Label is the unit's label.
func (u TripUnit) Label() string {
	for _, i := range TripUnits {
		if i.Unit == u {
			return i.Label
		}
	}
	return ""
}

// TripBucket groups lines (and the trip's spending, once tagged) for the
// totals and the plan against what was spent.
type TripBucket string

const (
	TripBucketTransport  TripBucket = "transport"
	TripBucketStay       TripBucket = "stay"
	TripBucketFood       TripBucket = "food"
	TripBucketActivities TripBucket = "activities"
	TripBucketOther      TripBucket = "other"
)

// TripBuckets are the buckets, in order, with their labels.
var TripBuckets = []struct {
	Bucket TripBucket
	Label  string
}{
	{TripBucketTransport, "Getting there & around"},
	{TripBucketStay, "Stay"},
	{TripBucketFood, "Food"},
	{TripBucketActivities, "Activities"},
	{TripBucketOther, "Other"},
}

// Label is the bucket's label.
func (b TripBucket) Label() string {
	for _, i := range TripBuckets {
		if i.Bucket == b {
			return i.Label
		}
	}
	return "Other"
}

// TripLineKind is what a line pays for.
type TripLineKind string

const (
	TripFlights        TripLineKind = "flight"
	TripTickets        TripLineKind = "tickets"
	TripFuelCost       TripLineKind = "fuel"
	TripCharging       TripLineKind = "charging"
	TripTolls          TripLineKind = "tolls"
	TripParking        TripLineKind = "parking"
	TripCarRental      TripLineKind = "car_rental"
	TripLodging        TripLineKind = "lodging"
	TripFood           TripLineKind = "food"
	TripLocalTransport TripLineKind = "local_transport"
	TripActivities     TripLineKind = "activities"
	TripVisa           TripLineKind = "visa"
	TripInsurance      TripLineKind = "insurance"
	TripShopping       TripLineKind = "shopping"
	TripOther          TripLineKind = "other"
)

// TripKindInfo describes a kind: its label, usual unit and bucket.
type TripKindInfo struct {
	Kind   TripLineKind
	Label  string
	Unit   TripUnit
	Bucket TripBucket
	// ColGroup is the cost of living group its spending falls in, matching
	// the trip's spending categories to it once tagged.
	ColGroup ColGroup
}

// TripKinds are the kinds, in the order shown.
var TripKinds = []TripKindInfo{
	{TripFlights, "Flights", TripPerPerson, TripBucketTransport, ColTransport},
	{TripTickets, "Train, bus & ferry tickets", TripPerPerson, TripBucketTransport, ColTransport},
	{TripFuelCost, "Fuel", TripPerLiter, TripBucketTransport, ColTransport},
	{TripCharging, "Charging", TripPerKWh, TripBucketTransport, ColTransport},
	{TripTolls, "Tolls", TripPerTrip, TripBucketTransport, ColTransport},
	{TripParking, "Parking", TripPerDay, TripBucketTransport, ColTransport},
	{TripCarRental, "Car rental", TripPerDay, TripBucketTransport, ColTransport},
	{TripLocalTransport, "Getting around", TripPerPersonDay, TripBucketTransport, ColTransport},
	{TripLodging, "Lodging", TripPerRoomNight, TripBucketStay, ColRestaurants},
	{TripFood, "Food & drinks", TripPerPersonDay, TripBucketFood, ColRestaurants},
	{TripActivities, "Activities & sights", TripPerPersonDay, TripBucketActivities, ColRecreation},
	{TripVisa, "Visa", TripPerPerson, TripBucketOther, ColMisc},
	{TripInsurance, "Travel insurance", TripPerPerson, TripBucketOther, ColHealth},
	{TripShopping, "Shopping & gifts", TripPerTrip, TripBucketOther, ColClothing},
	{TripOther, "Other", TripPerTrip, TripBucketOther, ColAverage},
}

// Info describes the kind (other's when unknown).
func (k TripLineKind) Info() TripKindInfo {
	for _, i := range TripKinds {
		if i.Kind == k {
			return i
		}
	}
	return TripKinds[len(TripKinds)-1]
}

// ValidTripKind tells k is a kind.
func ValidTripKind(k TripLineKind) bool {
	return slices.ContainsFunc(TripKinds, func(i TripKindInfo) bool { return i.Kind == k })
}

// TripStop is a place the trip stays at, reached by a leg.
type TripStop struct {
	ID string `json:"id"`
	// City and Country (ISO 3166 alpha-2) of the place.
	City    string `json:"city"`
	Country string `json:"country"`
	Nights  int    `json:"nights"`
	// By is how the leg reaching it is traveled.
	By TripMode `json:"by"`
	// Km is the leg's distance, KmBy who told it.
	Km   float64    `json:"km,omitempty"`
	KmBy TripSource `json:"km_by,omitempty"`
}

// Place names the stop.
func (s *TripStop) Place() string {
	if s.City != "" {
		return s.City
	}
	return s.Country
}

// TripLine is a cost of the trip: an amount per unit (Qty worked out of the
// trip unless set), of a stop or the whole trip.
type TripLine struct {
	ID string `json:"id"`
	// StopID is the stop it's for, "" for the whole trip.
	StopID string       `json:"stop_id,omitempty"`
	Kind   TripLineKind `json:"kind"`
	// Label names it, the kind's label when empty.
	Label        string   `json:"label,omitempty"`
	Amount       float64  `json:"amount"`
	CurrencyCode string   `json:"currency"`
	Currency     Currency `json:"-"`
	Unit         TripUnit `json:"unit"`
	// Qty overrides the quantity worked out of the trip.
	Qty    *float64   `json:"qty,omitempty"`
	Source TripSource `json:"source"`
	// Basis tells how an estimated amount was worked out.
	Basis string `json:"basis,omitempty"`
	// Suggested is the last estimate of a line the user overrode (0 = none),
	// in SuggestedCurrency, by SuggestedBy: shown next to it, put back by a
	// reset.
	Suggested         float64    `json:"suggested,omitempty"`
	SuggestedCurrency string     `json:"suggested_currency,omitempty"`
	SuggestedBy       TripSource `json:"suggested_by,omitempty"`
	SuggestedBasis    string     `json:"suggested_basis,omitempty"`
	// CategoryID is the category its spending goes in, matching the trip's
	// spending to it once tagged ("" = by the kind's group).
	CategoryID string `json:"category_id,omitempty"`
	// Calc is how the last estimate from the user's spending was worked
	// out, nil without one.
	Calc *TripPriceCalc `json:"calc,omitempty"`
}

// TripPriceCalc is how a daily amount was worked out of the user's
// spending: each group's monthly spending at home (over Months months, in
// HomeCurrency) at the place's prices (Ratio of its currency per home's),
// times the style's Factor.
type TripPriceCalc struct {
	HomeCurrency string           `json:"home_currency"`
	Months       int              `json:"months"`
	Groups       []TripPriceGroup `json:"groups"`
	Style        TripStyle        `json:"style"`
	Factor       float64          `json:"factor"`
	Basis        string           `json:"basis"`
	// Market is the place's currency per home's at the market rate, to tell
	// how much pricier it is (0 unknown).
	Market float64 `json:"market,omitempty"`
	// Skipped are the categories left out of the daily spending (travel
	// and things bought, not spent a day).
	Skipped []string `json:"skipped,omitempty"`
}

// TripPriceGroup is a group's part of a daily amount, with its categories.
type TripPriceGroup struct {
	Group      ColGroup       `json:"group"`
	Monthly    float64        `json:"monthly"`
	Ratio      float64        `json:"ratio"`
	Categories []TripPriceCat `json:"categories,omitempty"`
}

// TripPriceCat is a category's monthly spending in a group.
type TripPriceCat struct {
	Name    string  `json:"name"`
	Monthly float64 `json:"monthly"`
}

// Pricier is how many times the place's prices of the group are home's at
// the market rate (0 unknown).
func (c *TripPriceCalc) Pricier(g TripPriceGroup) float64 {
	if c.Market <= 0 {
		return 0
	}
	return g.Ratio / c.Market
}

// Daily is the group's daily spending at home.
func (g TripPriceGroup) Daily() float64 { return g.Monthly / tripDaysPerMonth }

// There is the group's daily spending at the place's prices.
func (g TripPriceGroup) There() float64 { return g.Daily() * g.Ratio }

// DaysPerMonth is the days a month's spending is spread over.
func (c *TripPriceCalc) DaysPerMonth() float64 { return tripDaysPerMonth }

// HomeDaily is the daily spending at home of every group.
func (c *TripPriceCalc) HomeDaily() float64 {
	v := 0.0
	for _, g := range c.Groups {
		v += g.Daily()
	}
	return v
}

// There is the daily spending at the place's prices, before the style.
func (c *TripPriceCalc) There() float64 {
	v := 0.0
	for _, g := range c.Groups {
		v += g.There()
	}
	return v
}

// Name is its label, the kind's when it has none.
func (l *TripLine) Name() string {
	if l.Label != "" {
		return l.Label
	}
	return l.Kind.Info().Label
}

// Estimated tells it holds an estimate (not typed by the user).
func (l *TripLine) Estimated() bool { return l.Source == TripByPrices || l.Source == TripByAI }

// TripEstimateInfo is what the last AI estimate said beside its amounts.
type TripEstimateInfo struct {
	Model   string      `json:"model,omitempty"`
	At      time.Time   `json:"at"`
	Notes   string      `json:"notes,omitempty"`
	Sources []ColSource `json:"sources,omitempty"`
	// Searched tells the AI searched the web for it.
	Searched bool `json:"searched,omitempty"`
}

// TripDetails are a plan's details (stored as JSON).
type TripDetails struct {
	OriginCity    string `json:"origin_city"`
	OriginCountry string `json:"origin_country"`
	// Nationality (ISO 3166 alpha-2) is the travelers' passport's, for the
	// visa.
	Nationality string    `json:"nationality,omitempty"`
	Adults      int       `json:"adults"`
	Children    int       `json:"children,omitempty"`
	Rooms       int       `json:"rooms"`
	Style       TripStyle `json:"style"`
	// ReturnBy is how the way back is traveled (TripNoReturn for a one way
	// trip), ReturnKm its distance.
	ReturnBy   TripMode     `json:"return_by"`
	ReturnKm   float64      `json:"return_km,omitempty"`
	ReturnKmBy TripSource   `json:"return_km_by,omitempty"`
	Vehicle    *TripVehicle `json:"vehicle,omitempty"`
	// Contingency is the percent added on top for the unexpected.
	Contingency float64    `json:"contingency"`
	Stops       []TripStop `json:"stops"`
	Lines       []TripLine `json:"lines"`
	// Filled are the lines estimates made (TripFillKey): one the user
	// deleted isn't made again.
	Filled   []string          `json:"filled,omitempty"`
	Estimate *TripEstimateInfo `json:"estimate,omitempty"`
	Note     string            `json:"note,omitempty"`
}

// TripPlan is a trip's plan.
type TripPlan struct {
	ID       string
	Name     string
	StartsOn time.Time
	EndsOn   time.Time
	// Currency is the one the plan totals in.
	Currency Currency
	// TagID is the tag tracking the trip's spending, GoalID the goal saving
	// for it ("" without).
	TagID, GoalID string
	TripDetails
	CreatedAt, UpdatedAt time.Time
}

// Trip plan limits.
const (
	MaxTripNameLen   = 60
	MaxTripStops     = 10
	MaxTripLines     = 100
	MaxTripTravelers = 30
	MaxTripDays      = 366
	// tripDaysPerMonth turns monthly spending into a day's.
	tripDaysPerMonth = 365.25 / 12
)

// Trip plan errors, each its own message.
var (
	ErrTripName      = errors.New("give the trip a name")
	ErrTripDays      = errors.New("the last day must be on or after the first")
	ErrTripLong      = errors.New("a trip is at most a year long")
	ErrTripTravelers = errors.New("check the travelers")
	ErrTripRooms     = errors.New("check the rooms")
	ErrTripOrigin    = errors.New("pick where the trip starts from")
	ErrTripPlace     = errors.New("pick the stop's country")
	ErrTripNights    = errors.New("check the nights")
	ErrTripMode      = errors.New("pick how it's traveled")
	ErrTripAmount    = errors.New("check the amount")
	ErrTripKind      = errors.New("pick what it pays for")
	ErrTripStops     = errors.New("a trip has at most 10 stops")
	ErrTripLines     = errors.New("a trip has at most 100 lines")
)

// Validate checks and tidies the plan's trip (not its stops' or lines'),
// answering the first problem.
func (p *TripPlan) Validate() error {
	p.Name = strings.Join(strings.Fields(p.Name), " ")
	p.OriginCity = strings.Join(strings.Fields(p.OriginCity), " ")
	p.Note = strings.TrimSpace(p.Note)
	switch {
	case p.Name == "" || len([]rune(p.Name)) > MaxTripNameLen:
		return ErrTripName
	case p.EndsOn.Before(p.StartsOn):
		return ErrTripDays
	case p.Days() > MaxTripDays:
		return ErrTripLong
	case p.Adults < 1 || p.Children < 0 || p.Travelers() > MaxTripTravelers:
		return ErrTripTravelers
	case p.Rooms < 1 || p.Rooms > MaxTripTravelers:
		return ErrTripRooms
	case p.OriginCountry == "":
		return ErrTripOrigin
	case !ValidTripMode(p.ReturnBy, true):
		return ErrTripMode
	case len(p.Stops) > MaxTripStops:
		return ErrTripStops
	case len(p.Lines) > MaxTripLines:
		return ErrTripLines
	}
	if p.Contingency < 0 || p.Contingency > 100 || math.IsNaN(p.Contingency) {
		p.Contingency = 0
	}
	p.Style = p.Style.Info().Style
	if p.Drives() {
		if p.Vehicle == nil {
			p.Vehicle = &TripVehicle{Fuel: TripPetrol}
		}
		if p.Vehicle.Per100 < 0 || p.Vehicle.Per100 > 100 {
			p.Vehicle.Per100 = 0
		}
		p.Vehicle.Model = strings.TrimSpace(p.Vehicle.Model)
	}
	return nil
}

// Validate checks and tidies a stop.
func (s *TripStop) Validate() error {
	s.City = strings.Join(strings.Fields(s.City), " ")
	switch {
	case s.Country == "":
		return ErrTripPlace
	case s.Nights < 0 || s.Nights > MaxTripDays:
		return ErrTripNights
	case !ValidTripMode(s.By, false):
		return ErrTripMode
	}
	if s.Km < 0 || math.IsNaN(s.Km) {
		s.Km = 0
	}
	return nil
}

// Validate checks and tidies a line.
func (l *TripLine) Validate() error {
	l.Label = strings.Join(strings.Fields(l.Label), " ")
	switch {
	case !ValidTripKind(l.Kind):
		return ErrTripKind
	case l.Amount < 0 || math.IsNaN(l.Amount) || math.IsInf(l.Amount, 0):
		return ErrTripAmount
	case l.Qty != nil && (*l.Qty < 0 || math.IsNaN(*l.Qty)):
		return ErrTripAmount
	}
	if !ValidTripUnit(l.Unit) {
		l.Unit = l.Kind.Info().Unit
	}
	if l.Label == l.Kind.Info().Label {
		l.Label = ""
	}
	return nil
}

// Nights is how many nights the trip is.
func (p *TripPlan) Nights() int {
	return max(int(p.EndsOn.Sub(p.StartsOn).Hours()/24+0.5), 0)
}

// Days is how many days the trip is, both ends counted.
func (p *TripPlan) Days() int { return p.Nights() + 1 }

// Travelers is how many travel.
func (p *TripDetails) Travelers() int { return p.Adults + p.Children }

// StopNights are the nights spent at the stops.
func (p *TripDetails) StopNights() int {
	n := 0
	for _, s := range p.Stops {
		n += s.Nights
	}
	return n
}

// UnplacedNights are the trip's nights at no stop (negative when the stops
// have more).
func (p *TripPlan) UnplacedNights() int { return p.Nights() - p.StopNights() }

// Drives tells a leg (or the way back) is driven.
func (p *TripDetails) Drives() bool {
	if p.ReturnBy == TripCar {
		return true
	}
	return slices.ContainsFunc(p.Stops, func(s TripStop) bool { return s.By == TripCar })
}

// DrivenKm is the distance the trip drives: its car legs and way back.
func (p *TripDetails) DrivenKm() float64 {
	km := 0.0
	for _, s := range p.Stops {
		if s.By == TripCar {
			km += s.Km
		}
	}
	if p.ReturnBy == TripCar {
		km += p.ReturnKm
	}
	return km
}

// Stop is the stop of id, nil when none.
func (p *TripDetails) Stop(id string) *TripStop {
	if id == "" {
		return nil
	}
	for i := range p.Stops {
		if p.Stops[i].ID == id {
			return &p.Stops[i]
		}
	}
	return nil
}

// Line is the line of id, nil when none.
func (p *TripDetails) Line(id string) *TripLine {
	for i := range p.Lines {
		if p.Lines[i].ID == id {
			return &p.Lines[i]
		}
	}
	return nil
}

// StopLines are the stop's lines ("" the whole trip's).
func (p *TripDetails) StopLines(stopID string) []*TripLine {
	var out []*TripLine
	for i := range p.Lines {
		if p.Lines[i].StopID == stopID {
			out = append(out, &p.Lines[i])
		}
	}
	return out
}

// DeleteStop drops the stop and its lines.
func (p *TripDetails) DeleteStop(id string) {
	p.Stops = slices.DeleteFunc(p.Stops, func(s TripStop) bool { return s.ID == id })
	p.Lines = slices.DeleteFunc(p.Lines, func(l TripLine) bool { return l.StopID == id })
}

// DeleteLine drops the line.
func (p *TripDetails) DeleteLine(id string) {
	p.Lines = slices.DeleteFunc(p.Lines, func(l TripLine) bool { return l.ID == id })
}

// MoveStop moves the stop one place earlier (up) or later.
func (p *TripDetails) MoveStop(id string, up bool) {
	i := slices.IndexFunc(p.Stops, func(s TripStop) bool { return s.ID == id })
	j := i + 1
	if up {
		j = i - 1
	}
	if i < 0 || j < 0 || j >= len(p.Stops) {
		return
	}
	p.Stops[i], p.Stops[j] = p.Stops[j], p.Stops[i]
}

// stopDays are the days spent at the stop: its nights, the last stop's
// counting the day the trip ends.
func (p *TripPlan) stopDays(s *TripStop) int {
	if len(p.Stops) > 0 && p.Stops[len(p.Stops)-1].ID == s.ID {
		return s.Nights + 1
	}
	return s.Nights
}

// Qty is the line's quantity: the one set, else worked out of the trip (or
// its stop) by its unit.
func (p *TripPlan) Qty(l *TripLine) float64 {
	if l.Qty != nil {
		return *l.Qty
	}
	nights, days := float64(p.Nights()), float64(p.Days())
	if s := p.Stop(l.StopID); s != nil {
		nights, days = float64(s.Nights), float64(p.stopDays(s))
	}
	people := float64(p.Travelers())
	switch l.Unit {
	case TripPerNight:
		return nights
	case TripPerRoomNight:
		return nights * float64(p.Rooms)
	case TripPerDay:
		return days
	case TripPerPerson:
		return people
	case TripPerPersonDay:
		return people * days
	case TripPerLiter, TripPerKWh:
		return math.Round(p.DrivenKm()*p.Vehicle.Consumption()/100*10) / 10
	default:
		return 1
	}
}

// LineTotal is the line's amount times its quantity, in its currency.
func (p *TripPlan) LineTotal(l *TripLine) float64 { return l.Amount * p.Qty(l) }

// TripTotals are a plan's totals, in its currency.
type TripTotals struct {
	Currency Currency
	// Lines are each line's total (by id), Stops each stop's ("" the whole
	// trip's lines).
	Lines    map[string]float64
	Stops    map[string]float64
	Buckets  map[TripBucket]float64
	Subtotal float64
	// Contingency is the part on top for the unexpected.
	Contingency float64
	Total       float64
	// Partial tells a line's currency had no rate to the plan's, left out.
	Partial bool
}

// Totals sums the plan up in its currency, at today's rates.
func (p *TripPlan) Totals() *TripTotals {
	t := &TripTotals{
		Currency: p.Currency,
		Lines:    map[string]float64{},
		Stops:    map[string]float64{},
		Buckets:  map[TripBucket]float64{},
	}
	for i := range p.Lines {
		l := &p.Lines[i]
		cur := l.Currency
		if cur.String == "" {
			cur.String = l.CurrencyCode
		}
		v, ok := Convert(p.LineTotal(l), &cur, p.Currency.String)
		if !ok {
			t.Partial = true
			continue
		}
		t.Lines[l.ID] = v
		t.Stops[l.StopID] += v
		t.Buckets[l.Kind.Info().Bucket] += v
		t.Subtotal += v
	}
	t.Contingency = t.Subtotal * p.Contingency / 100
	t.Total = p.Currency.Round(t.Subtotal + t.Contingency)
	return t
}

// TripFillKey keys an estimated line: its stop and kind.
func TripFillKey(stopID string, k TripLineKind) string { return stopID + "|" + string(k) }

// TripFill is an estimated amount for a line.
type TripFill struct {
	StopID   string
	Kind     TripLineKind
	Amount   float64
	Currency *Currency
	Unit     TripUnit
	Source   TripSource
	Basis    string
	// Label names the line ("" the kind's).
	Label string
	// Calc is how an estimate from the user's spending was worked out.
	Calc *TripPriceCalc
}

// Fill puts an estimate in its line: a new one the first time (none made
// before, not deleted since), else in the line of its stop and kind. A line
// the user typed keeps its amount, the estimate suggested beside it. An AI
// estimate doesn't replace the prices' (the free one first). newID makes a
// line's id.
func (p *TripDetails) Fill(f TripFill, newID func() string) {
	if f.Amount <= 0 || f.Currency == nil || f.Currency.String == "" || math.IsNaN(f.Amount) || math.IsInf(f.Amount, 0) {
		return
	}
	amount := f.Currency.Round(f.Amount)
	key := TripFillKey(f.StopID, f.Kind)
	i := slices.IndexFunc(p.Lines, func(l TripLine) bool { return l.StopID == f.StopID && l.Kind == f.Kind })
	if i < 0 {
		if slices.Contains(p.Filled, key) || len(p.Lines) >= MaxTripLines {
			return
		}
		p.Lines = append(p.Lines, TripLine{
			ID: newID(), StopID: f.StopID, Kind: f.Kind, Amount: amount,
			CurrencyCode: f.Currency.String, Currency: *f.Currency, Unit: f.Unit,
			Source: f.Source, Basis: f.Basis, Calc: f.Calc, Label: f.Label,
		})
		p.Filled = append(p.Filled, key)
		return
	}
	l := &p.Lines[i]
	if f.Calc != nil {
		l.Calc = f.Calc
	}
	switch {
	case l.Source == TripByUser:
		l.Suggested, l.SuggestedCurrency, l.SuggestedBy, l.SuggestedBasis = amount, f.Currency.String, f.Source, f.Basis
	case l.Source == TripByPrices && f.Source == TripByAI:
	default:
		l.Amount, l.CurrencyCode, l.Currency, l.Unit, l.Qty = amount, f.Currency.String, *f.Currency, f.Unit, nil
		l.Source, l.Basis, l.Label = f.Source, f.Basis, f.Label
		l.Suggested, l.SuggestedCurrency, l.SuggestedBy, l.SuggestedBasis = 0, "", "", ""
	}
	if !slices.Contains(p.Filled, key) {
		p.Filled = append(p.Filled, key)
	}
}

// Override sets a line's amount by the user, keeping an estimate it held as
// its suggestion.
func (l *TripLine) Override(amount float64, cur *Currency) {
	if l.Estimated() && (amount != l.Amount || cur.String != l.CurrencyCode) {
		l.Suggested, l.SuggestedCurrency, l.SuggestedBy, l.SuggestedBasis = l.Amount, l.CurrencyCode, l.Source, l.Basis
		l.Source, l.Basis = TripByUser, ""
	} else if !l.Estimated() {
		l.Source = TripByUser
	}
	l.Amount, l.CurrencyCode, l.Currency = amount, cur.String, *cur
}

// Reset puts the suggested estimate back in the line, false without one.
func (l *TripLine) Reset(cur *Currency) bool {
	if l.Suggested <= 0 || cur == nil {
		return false
	}
	l.Amount, l.CurrencyCode, l.Currency = l.Suggested, cur.String, *cur
	l.Source, l.Basis, l.Qty = l.SuggestedBy, l.SuggestedBasis, nil
	l.Suggested, l.SuggestedCurrency, l.SuggestedBy, l.SuggestedBasis = 0, "", "", ""
	return true
}

// TripPrices are a stop's prices against home's: the ratios (stop's
// currency per home's) from a city estimate or the countries' price data.
type TripPrices struct {
	Ratios   *ColRatios
	Currency *Currency
	// Basis names where the ratios come from ("Japan's prices, 2024").
	Basis string
	// Market is the stop's currency per home's at the market rate.
	Market float64
}

// TripDailyKinds are the daily lines worked out of the user's spending, by
// the cost of living groups they weigh.
var TripDailyKinds = []struct {
	Kind   TripLineKind
	Groups []ColGroup
	What   string
}{
	{TripFood, []ColGroup{ColRestaurants, ColFood}, "food"},
	{TripLocalTransport, []ColGroup{ColTransport}, "transport"},
	{TripActivities, []ColGroup{ColRecreation}, "going out"},
}

// TripSpending is the user's spending the daily lines are worked out of:
// monthly per group, in Currency (home's), averaged over Months months.
type TripSpending struct {
	Monthly  map[ColGroup]float64
	Currency string
	Months   int
	// Categories are each group's, Skipped the ones left out.
	Categories map[ColGroup][]TripPriceCat
	Skipped    []string
}

// tripSkipWords tell a category isn't a day's spending on a trip: travel
// itself (the plan's own lines) and things bought rather than spent a day.
var tripSkipWords = []string{
	"flight", "airline", "hotel", "airbnb", "hostel", "lodging", "accommodation", "booking", "visa",
	"travel", "trip", "vacation", "holiday",
	"electronic", "gadget", "subscription", "streaming", "netflix", "spotify", "gift", "pet", "toy",
}

// TripSkipsCategory tells the category's spending stays out of a trip's
// daily costs.
func TripSkipsCategory(name string) bool {
	n := strings.ToLower(name)
	for _, w := range tripSkipWords {
		if colKeywordIn(n, w) {
			return true
		}
	}
	return false
}

// NewTripSpending is the user's spending per group (cats: their basket,
// in cur over months), the categories TripSkipsCategory left out.
func NewTripSpending(cats []ColCategory, cur string, months int) TripSpending {
	sp := TripSpending{Monthly: map[ColGroup]float64{}, Categories: map[ColGroup][]TripPriceCat{}, Currency: cur, Months: months}
	for _, c := range cats {
		if c.Monthly <= 0 {
			continue
		}
		if TripSkipsCategory(c.Name) {
			sp.Skipped = append(sp.Skipped, c.Name)
			continue
		}
		sp.Monthly[c.Group] += c.Monthly
		sp.Categories[c.Group] = append(sp.Categories[c.Group], TripPriceCat{Name: c.Name, Monthly: c.Monthly})
	}
	return sp
}

// FillFromPrices puts the daily lines of each stop with prices: the user's
// daily spending of their groups at the stop's prices, scaled by the trip's
// style, per person. It answers the stops it filled.
func (p *TripPlan) FillFromPrices(sp TripSpending, prices map[string]TripPrices, newID func() string) map[string]bool {
	filled := map[string]bool{}
	factor := p.Style.Info().Factor
	for _, s := range p.Stops {
		pr, ok := prices[s.ID]
		if !ok || pr.Ratios == nil || pr.Currency == nil {
			continue
		}
		for _, d := range TripDailyKinds {
			calc := &TripPriceCalc{
				HomeCurrency: sp.Currency, Months: sp.Months, Style: p.Style.Info().Style, Factor: factor,
				Basis: pr.Basis, Market: pr.Market, Skipped: sp.Skipped,
			}
			for _, g := range d.Groups {
				if m := sp.Monthly[g]; m > 0 {
					calc.Groups = append(calc.Groups, TripPriceGroup{Group: g, Monthly: m, Ratio: pr.Ratios.Group(g), Categories: sp.Categories[g]})
				}
			}
			v := calc.There()
			if v <= 0 {
				// Nothing spent in its groups (any more): no estimate.
				p.Lines = slices.DeleteFunc(p.Lines, func(l TripLine) bool {
					return l.StopID == s.ID && l.Kind == d.Kind && l.Source == TripByPrices
				})
				continue
			}
			filled[s.ID] = true
			p.Fill(TripFill{
				StopID: s.ID, Kind: d.Kind, Amount: v * factor, Currency: pr.Currency,
				Unit: TripPerPersonDay, Source: TripByPrices,
				Basis: "Your daily " + d.What + " spending at " + pr.Basis, Calc: calc,
			}, newID)
		}
	}
	return filled
}

// TripActual is a bucket's planned amount against what the trip's tag
// spent in it, in the plan's currency.
type TripActual struct {
	Bucket         TripBucket
	Planned, Spent float64
}

// Over tells it spent more than planned.
func (a TripActual) Over() bool { return a.Spent > a.Planned }

// TripVsActual is the plan against what its tag spent.
type TripVsActual struct {
	Rows []TripActual
	// Planned is the plan's total (contingency included), Spent the tag's.
	Planned, Spent float64
	// Partial tells some spending had no rate to the plan's currency.
	Partial bool
}

// tripStayWords tell a "restaurants & hotels" category is the stay's.
var tripStayWords = []string{"hotel", "airbnb", "lodging", "accommodation", "hostel", "motel", "booking", "stay"}

// TripBucketOfCategory is the bucket a category's spending falls in: the
// one of the plan's lines put in it, else its cost of living group's.
func (p *TripDetails) TripBucketOfCategory(c *Category, groups map[string]ColGroup) TripBucket {
	if c == nil {
		return TripBucketOther
	}
	for _, l := range p.Lines {
		if l.CategoryID == c.ID {
			return l.Kind.Info().Bucket
		}
	}
	switch groups[c.ID] {
	case ColTransport:
		return TripBucketTransport
	case ColRestaurants:
		name := strings.ToLower(c.Name)
		for _, w := range tripStayWords {
			if strings.Contains(name, w) {
				return TripBucketStay
			}
		}
		return TripBucketFood
	case ColFood:
		return TripBucketFood
	case ColRecreation:
		return TripBucketActivities
	}
	return TripBucketOther
}

// VsActual puts the plan's buckets against what its tag's summary spent
// (groups: the categories' cost of living groups), in the plan's currency.
// The contingency counts in Other.
func (p *TripPlan) VsActual(t *TripTotals, s *TagSummary, groups map[string]ColGroup) *TripVsActual {
	spent := map[TripBucket]float64{}
	out := &TripVsActual{Planned: t.Total, Partial: s.Partial}
	for _, c := range s.ByCategory {
		v, ok := Convert(c.Amount, &s.Currency, p.Currency.String)
		if !ok {
			out.Partial = true
			continue
		}
		spent[p.TripBucketOfCategory(c.Category, groups)] += v
		out.Spent += v
	}
	for _, b := range TripBuckets {
		planned := t.Buckets[b.Bucket]
		if b.Bucket == TripBucketOther {
			planned += t.Contingency
		}
		if planned > 0 || spent[b.Bucket] > 0 {
			out.Rows = append(out.Rows, TripActual{Bucket: b.Bucket, Planned: planned, Spent: spent[b.Bucket]})
		}
	}
	return out
}

// GoalMonths is how many monthly deposits save for the trip by its first
// day, from today: the user's months between, at least one.
func (p *TripPlan) GoalMonths(ms MonthStart, today time.Time) int {
	n := 0
	for m := ms.Of(today); m.To.Before(p.StartsOn) || m.To.Equal(p.StartsOn); m = ms.Of(m.To) {
		n++
	}
	return max(n, 1)
}

// StopDays are the stop's first day (arriving) and last (leaving): the
// trip's first day after the nights of the stops before it.
func (p *TripPlan) StopDays(id string) (arrive, leave time.Time) {
	arrive = p.StartsOn
	for _, s := range p.Stops {
		if s.ID == id {
			return arrive, arrive.AddDate(0, 0, s.Nights)
		}
		arrive = arrive.AddDate(0, 0, s.Nights)
	}
	return p.StartsOn, p.EndsOn
}

// RoundTrip tells the trip goes to a single stop and back the same way:
// its two legs are one round trip (a round trip ticket, both ways' tolls).
func (p *TripDetails) RoundTrip() bool {
	return len(p.Stops) == 1 && p.ReturnBy == p.Stops[0].By
}
