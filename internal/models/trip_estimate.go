package models

import (
	"slices"
	"time"
)

// TripEstimate is the AI's estimate of a trip's prices. The legs' and the
// trip's amounts are in the plan's currency, each stop's in its own (the
// ones the prompt named).
type TripEstimate struct {
	// Legs are the legs reaching each stop, in order, then the way back.
	Legs  []TripLegEstimate  `json:"legs"`
	Stops []TripStopEstimate `json:"stops"`
	// VisaPerPerson is a tourist visa's fees for the trip's places (0 when
	// none is needed).
	VisaPerPerson      float64 `json:"visa_per_person"`
	InsurancePerPerson float64 `json:"insurance_per_person"`
	// FuelPrice is a liter's (a kWh's when electric) along the way.
	FuelPrice       float64 `json:"fuel_price"`
	CarRentalPerDay float64 `json:"car_rental_per_day"`
	// Per100 is the car's consumption per 100 km, when its model was given.
	Per100 float64 `json:"per100"`
	Notes  string  `json:"notes"`
	// Searched tells the AI searched the web for it (else it answered from
	// what it knew).
	Searched bool        `json:"searched,omitempty"`
	Sources  []ColSource `json:"sources,omitempty"`
	Model    string      `json:"model,omitempty"`
}

// TripLegEstimate is a leg's: its distance, a ticket's price (flown or by
// train, bus or ferry) and the tolls of driving it.
type TripLegEstimate struct {
	Km              float64 `json:"km"`
	TicketPerPerson float64 `json:"ticket_per_person"`
	Tolls           float64 `json:"tolls"`
}

// TripStopEstimate is a stop's daily prices, in its currency.
type TripStopEstimate struct {
	LodgingPerRoomNight    float64 `json:"lodging_per_room_night"`
	FoodPerPersonDay       float64 `json:"food_per_person_day"`
	LocalPerPersonDay      float64 `json:"local_transport_per_person_day"`
	ActivitiesPerPersonDay float64 `json:"activities_per_person_day"`
	ParkingPerDay          float64 `json:"parking_per_day"`
}

// tripTicketKind is the line paying a leg traveled by m, false when driven.
func tripTicketKind(m TripMode) (TripLineKind, bool) {
	switch m {
	case TripFlight:
		return TripFlights, true
	case TripTrain, TripBus, TripFerry:
		return TripTickets, true
	}
	return "", false
}

// ApplyEstimate puts the AI's estimate in the plan: the legs' distances (but
// the user's), and its prices in their lines (TripDetails.Fill: the user's
// amounts and the prices' daily ones kept). stopCur are the stops'
// currencies, the plan's when missing.
func (p *TripPlan) ApplyEstimate(e *TripEstimate, stopCur map[string]*Currency, at time.Time, newID func() string) {
	basis := TripBasisAI
	if !e.Searched {
		basis = TripBasisAINoSearch
	}
	planCur := &p.Currency
	fill := func(stopID string, k TripLineKind, amount float64, cur *Currency, unit TripUnit) {
		p.Fill(TripFill{StopID: stopID, Kind: k, Amount: amount, Currency: cur, Unit: unit, Source: TripByAI, Basis: basis}, newID)
	}
	leg := func(i int) TripLegEstimate {
		if i < len(e.Legs) {
			return e.Legs[i]
		}
		return TripLegEstimate{}
	}
	if p.RoundTrip() {
		p.applyRoundTrip(leg(0), fill)
	} else {
		p.applyLegs(leg, fill)
	}
	for i := range p.Stops {
		if i >= len(e.Stops) {
			break
		}
		s, se := &p.Stops[i], e.Stops[i]
		cur := stopCur[s.ID]
		if cur == nil {
			cur = planCur
		}
		if s.Nights > 0 {
			fill(s.ID, TripLodging, se.LodgingPerRoomNight, cur, TripPerRoomNight)
		}
		fill(s.ID, TripFood, se.FoodPerPersonDay, cur, TripPerPersonDay)
		fill(s.ID, TripLocalTransport, se.LocalPerPersonDay, cur, TripPerPersonDay)
		fill(s.ID, TripActivities, se.ActivitiesPerPersonDay, cur, TripPerPersonDay)
		if p.Drives() {
			fill(s.ID, TripParking, se.ParkingPerDay, cur, TripPerDay)
		}
	}

	fill("", TripVisa, e.VisaPerPerson, planCur, TripPerPerson)
	fill("", TripInsurance, e.InsurancePerPerson, planCur, TripPerPerson)
	if p.Drives() {
		if p.Vehicle != nil && p.Vehicle.Per100 == 0 && e.Per100 > 0 && e.Per100 < 100 {
			p.Vehicle.Per100 = e.Per100
		}
		if p.Vehicle.Electric() {
			fill("", TripCharging, e.FuelPrice, planCur, TripPerKWh)
		} else {
			fill("", TripFuelCost, e.FuelPrice, planCur, TripPerLiter)
		}
		if p.Vehicle != nil && p.Vehicle.Rental {
			fill("", TripCarRental, e.CarRentalPerDay, planCur, TripPerDay)
		}
	}
	p.Estimate = &TripEstimateInfo{Model: e.Model, At: at, Notes: e.Notes, Sources: e.Sources, Searched: e.Searched}
}

// The bases of the AI's lines: searched on the web, or from what the model
// knew.
const (
	TripBasisAI         = "AI estimate"
	TripBasisAINoSearch = "AI estimate, no web search"
)

// tripFiller fills a line with an AI estimate.
type tripFiller func(stopID string, k TripLineKind, amount float64, cur *Currency, unit TripUnit)

// applyLegs puts each leg's distance and ticket (or tolls), the way back's
// in the whole trip's lines.
func (p *TripPlan) applyLegs(leg func(int) TripLegEstimate, fill tripFiller) {
	planCur := &p.Currency
	for i := range p.Stops {
		s := &p.Stops[i]
		l := leg(i)
		if s.KmBy != TripByUser && l.Km > 0 {
			s.Km, s.KmBy = l.Km, TripByAI
		}
		if k, ok := tripTicketKind(s.By); ok {
			fill(s.ID, k, l.TicketPerPerson, planCur, TripPerPerson)
		} else {
			fill(s.ID, TripTolls, l.Tolls, planCur, TripPerTrip)
		}
	}
	if p.ReturnBy != TripNoReturn {
		l := leg(len(p.Stops))
		if p.ReturnKmBy != TripByUser && l.Km > 0 {
			p.ReturnKm, p.ReturnKmBy = l.Km, TripByAI
		}
		if k, ok := tripTicketKind(p.ReturnBy); ok {
			fill("", k, l.TicketPerPerson, planCur, TripPerPerson)
		} else {
			fill("", TripTolls, l.Tolls, planCur, TripPerTrip)
		}
	}

}

// applyRoundTrip puts a round trip's legs as one: the distance each way,
// one round trip ticket (or both ways' tolls) in the whole trip's lines,
// the stop's own estimated one dropped (from before).
func (p *TripPlan) applyRoundTrip(l TripLegEstimate, fill tripFiller) {
	s := &p.Stops[0]
	if s.KmBy != TripByUser && l.Km > 0 {
		s.Km, s.KmBy = l.Km, TripByAI
	}
	if p.ReturnKmBy != TripByUser && l.Km > 0 {
		p.ReturnKm, p.ReturnKmBy = l.Km, TripByAI
	}
	k, ticket := tripTicketKind(s.By)
	if !ticket {
		k = TripTolls
	}
	p.Lines = slices.DeleteFunc(p.Lines, func(x TripLine) bool {
		return x.StopID == s.ID && x.Kind == k && x.Estimated()
	})
	amount, unit := l.Tolls, TripPerTrip
	if ticket {
		amount, unit = l.TicketPerPerson, TripPerPerson
	}
	before := len(p.Lines)
	fill("", k, amount, &p.Currency, unit)
	for i := range p.Lines {
		if p.Lines[i].StopID == "" && p.Lines[i].Kind == k && (p.Lines[i].Estimated() || i >= before) {
			p.Lines[i].Label = "Round trip"
		}
	}
}
