// Package tripguess has Gemini estimate a trip's prices (grounded on Google
// Search) for the trip planner: tickets, lodging, distances, fuel, tolls, a
// tourist visa, insurance, and the daily costs of the stops the user's own
// spending can't price. Only an estimate: the page says it may be unreliable.
package tripguess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/omareloui/tyche/internal/colguess"
	"github.com/omareloui/tyche/internal/gemini"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"go.uber.org/zap"
)

// ErrNoEstimate is an answer that can't be used.
var ErrNoEstimate = errors.New("couldn't estimate the trip")

// Place is a city of a country.
type Place struct {
	City string
	// Country is the country's name, Code its ISO 3166 alpha-2 code.
	Country, Code string
}

func (p Place) String() string {
	if p.City == "" {
		return p.Country
	}
	return p.City + ", " + p.Country
}

// Stop is a place the trip stays at, reached by By.
type Stop struct {
	Place
	Nights int
	By     models.TripMode
	// Currency is the one its prices are asked in (ISO 4217).
	Currency string
	// Daily tells its daily costs (food, getting around, activities) are
	// wanted: the user's spending couldn't price them.
	Daily bool
	// Ref is its prices against the origin's (colguess.Reference), nil
	// without them.
	Ref *colguess.Reference
}

// In is the trip to estimate.
type In struct {
	Origin      Place
	Nationality string
	Stops       []Stop
	ReturnBy    models.TripMode
	StartsOn    time.Time
	EndsOn      time.Time
	Adults      int
	Children    int
	Rooms       int
	Style       models.TripStyle
	// Vehicle is the car driven, nil when no leg is.
	Vehicle *models.TripVehicle
	// Currency is the plan's (ISO 4217): the legs' and the trip's prices.
	Currency string
}

// keyVersion starts the cache keys, bumped when the prompt changes what the
// answers mean.
// (v2: tells whether the model searched; v3: a round trip one leg).
const keyVersion = "v3|"

// Key is the cache key of an estimate: the trip (places normalized) and the
// month it's asked in.
func (in In) Key(now time.Time) string {
	type stop struct {
		City, Code, By, Cur string
		Nights              int
		Daily               bool
	}
	k := struct {
		Origin, OriginCode, Nationality, Return, Style, Cur string
		From, To                                            string
		Adults, Children, Rooms                             int
		Vehicle                                             *models.TripVehicle
		Stops                                               []stop
	}{
		Origin: colguess.NormalizeCity(in.Origin.City), OriginCode: in.Origin.Code, Nationality: in.Nationality,
		Return: string(in.ReturnBy), Style: string(in.Style), Cur: in.Currency,
		From: in.StartsOn.Format(time.DateOnly), To: in.EndsOn.Format(time.DateOnly),
		Adults: in.Adults, Children: in.Children, Rooms: in.Rooms, Vehicle: in.Vehicle,
	}
	if k.Vehicle != nil {
		v := *k.Vehicle
		v.Model = strings.ToLower(strings.Join(strings.Fields(v.Model), " "))
		k.Vehicle = &v
	}
	for _, s := range in.Stops {
		k.Stops = append(k.Stops, stop{colguess.NormalizeCity(s.City), s.Code, string(s.By), s.Currency, s.Nights, s.Daily})
	}
	b, _ := json.Marshal(k)
	sum := sha256.Sum256(b)
	return keyVersion + hex.EncodeToString(sum[:]) + "|" + now.UTC().Format("2006-01")
}

// Estimator estimates (an interface so tests fake it).
type Estimator interface {
	Estimate(ctx context.Context, in In) (*models.TripEstimate, gemini.Usage, error)
	Model() string
}

// Client estimates with Gemini.
type Client struct {
	*gemini.Client
}

// New is a client of the model, nil without an API key.
func New(apiKey, model, thinkingLevel string) *Client {
	c := gemini.New(apiKey, model, thinkingLevel)
	if c == nil {
		return nil
	}
	return &Client{Client: c}
}

func num(desc string) map[string]any { return map[string]any{"type": "number", "description": desc} }

var responseSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"legs": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"km":                num("the leg's distance by its mode, in km"),
					"ticket_per_person": num("one ticket for the leg (flight, train, bus or ferry), 0 when driven"),
					"tolls":             num("the tolls of driving the leg, 0 when not driven"),
				},
				"required": []string{"km", "ticket_per_person", "tolls"},
			},
		},
		"stops": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"lodging_per_room_night":         num("a room for a night"),
					"food_per_person_day":            num("a person's food and drinks for a day"),
					"local_transport_per_person_day": num("a person's getting around for a day"),
					"activities_per_person_day":      num("a person's sights and activities for a day"),
					"parking_per_day":                num("parking a car for a day, 0 when not driving"),
				},
				"required": []string{"lodging_per_room_night", "food_per_person_day", "local_transport_per_person_day", "activities_per_person_day", "parking_per_day"},
			},
		},
		"visa_per_person":      num("a tourist visa's fees for all the stops, 0 when none is needed"),
		"insurance_per_person": num("travel insurance for the whole trip"),
		"fuel_price":           num("a liter of fuel (a kWh when electric) along the way, 0 when not driving"),
		"car_rental_per_day":   num("renting the car for a day, 0 when not renting"),
		"per100":               num("the car's consumption per 100 km (liters, kWh when electric), 0 when unknown"),
		"notes":                map[string]any{"type": "string"},
	},
	"required": []string{"legs", "stops", "visa_per_person", "insurance_per_person", "fuel_price", "car_rental_per_day", "per100", "notes"},
}

// Prompt asks for the trip's prices.
func Prompt(in In) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Estimate what this trip will cost, booking today, using recent prices (airline and booking sites, rail operators, fuel prices, official visa fees).\n\n")
	fmt.Fprintf(&b, "- From: %s\n", in.Origin)
	fmt.Fprintf(&b, "- Dates: %s to %s\n", in.StartsOn.Format("Mon 2 Jan 2006"), in.EndsOn.Format("Mon 2 Jan 2006"))
	fmt.Fprintf(&b, "- Travelers: %d adult(s)", in.Adults)
	if in.Children > 0 {
		fmt.Fprintf(&b, ", %d child(ren)", in.Children)
	}
	fmt.Fprintf(&b, ", in %d room(s)\n", in.Rooms)
	fmt.Fprintf(&b, "- Style: %s\n", in.Style.Info().Label)
	if in.Nationality != "" {
		fmt.Fprintf(&b, "- Passport: %s\n", in.Nationality)
	}
	if v := in.Vehicle; v != nil {
		own := "their own"
		if v.Rental {
			own = "a rented"
		}
		fmt.Fprintf(&b, "- Car: %s %s car", own, v.Fuel)
		if v.Model != "" {
			fmt.Fprintf(&b, " (%s)", v.Model)
		}
		b.WriteString("\n")
	}
	if in.RoundTrip() {
		s := in.Stops[0]
		fmt.Fprintf(&b, "\nThe trip: %s ⇄ %s by %s, a round trip there on %s and back on %s, staying %d night(s); the stop's prices in %s\n",
			in.Origin, s.Place, strings.ToLower(s.By.Label()), in.StartsOn.Format("Mon 2 Jan 2006"), in.EndsOn.Format("Mon 2 Jan 2006"), s.Nights, s.Currency)
	} else {
		b.WriteString("\nThe legs, in order:\n")
		from := in.Origin
		for i, s := range in.Stops {
			fmt.Fprintf(&b, "%d. %s → %s by %s, staying %d night(s); its prices in %s\n", i+1, from, s.Place, strings.ToLower(s.By.Label()), s.Nights, s.Currency)
			from = s.Place
		}
		if in.ReturnBy != models.TripNoReturn {
			fmt.Fprintf(&b, "%d. back %s → %s by %s\n", len(in.Stops)+1, from, in.Origin, strings.ToLower(in.ReturnBy.Label()))
		}
	}

	fmt.Fprintf(&b, "\nWhat to find:\n")
	if in.RoundTrip() {
		fmt.Fprintf(&b, "- legs: a single item for the round trip, in %s: km (one way, by its mode), ticket_per_person (the cheapest economy round trip ticket for both dates, 0 when driven), tolls (driving both ways, 0 when not driven)\n", in.Currency)
	} else {
		fmt.Fprintf(&b, "- legs: one per leg above, in the same order (%d), in %s: km (by the leg's mode), ticket_per_person (a one way economy ticket, 0 when driven), tolls (driving it, 0 when not driven)\n", in.legs(), in.Currency)
	}
	fmt.Fprintf(&b, "- stops: one per stop above, in the same order (%d), each in the stop's own currency named above: lodging_per_room_night (for the style), food_per_person_day, local_transport_per_person_day, activities_per_person_day, parking_per_day (0 when not driving)", len(in.Stops))
	var skip []string
	for i, s := range in.Stops {
		if !s.Daily {
			skip = append(skip, fmt.Sprint(i+1))
		}
	}
	if len(skip) > 0 {
		fmt.Fprintf(&b, "; for stop(s) %s answer 0 for food, local transport and activities (known already)", strings.Join(skip, ", "))
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "- In %s: visa_per_person (a tourist visa's fees for every stop together, 0 when the passport needs none), insurance_per_person (the whole trip), fuel_price (a liter, a kWh when electric, 0 when not driving), car_rental_per_day (0 when not renting), per100 (the car's consumption per 100 km, 0 when unknown)\n", in.Currency)
	b.WriteString("- notes: one or two short sentences on what drives the cost (season, events, booking ahead)\n\n")

	var refs []string
	for i, s := range in.Stops {
		if s.Ref != nil {
			refs = append(refs, fmt.Sprintf("stop %d: %.2f", i+1, s.Ref.Overall))
		}
	}
	if len(refs) > 0 {
		fmt.Fprintf(&b, "For reference, the World Bank's price levels against %s at today's market rate (1 = as expensive, 1.5 = 50%% pricier): %s. Keep the stops' prices in line with them.\n\n", in.Origin.Country, strings.Join(refs, ", "))
	}
	b.WriteString("Every amount must be zero or positive.")
	return b.String()
}

// RoundTrip tells the trip goes to a single stop and back the same way:
// one round trip leg.
func (in In) RoundTrip() bool {
	return len(in.Stops) == 1 && in.ReturnBy == in.Stops[0].By
}

// legs is how many legs the answer has.
func (in In) legs() int {
	if in.RoundTrip() {
		return 1
	}
	if in.ReturnBy == models.TripNoReturn {
		return len(in.Stops)
	}
	return len(in.Stops) + 1
}

// Estimate asks the model, grounded on Google Search; when the model refuses
// the search with a JSON answer, it asks again without it.
func (c *Client) Estimate(ctx context.Context, in In) (*models.TripEstimate, gemini.Usage, error) {
	parts := []gemini.Part{{Text: Prompt(in)}}
	ans, usage, err := c.GenerateGrounded(ctx, parts, responseSchema)
	if err == nil && ans.SearchErr != nil {
		logger.FromCtx(ctx).Warn("answered without searching the web", zap.String("kind", "trip"), zap.Error(ans.SearchErr))
	}
	if err != nil {
		return nil, usage, err
	}
	e, err := Parse(ans.Text, in)
	if err != nil {
		return nil, usage, fmt.Errorf("%w (finish reason %s)", err, ans.FinishReason)
	}
	for _, s := range ans.Sources {
		if len(e.Sources) >= 10 {
			break
		}
		e.Sources = append(e.Sources, models.ColSource{Title: s.Title, URL: s.URL})
	}
	e.Model = c.Model()
	e.Searched = ans.Searched
	return e, usage, nil
}

// maxAmount bounds an amount (any currency): beyond it, an answer's mistake.
const maxAmount = 1e9

func clean(v float64) float64 {
	if v < 0 || v > maxAmount || v != v {
		return 0
	}
	return v
}

// Parse reads and checks an answer: one leg per leg and one stop per stop,
// amounts out of range zeroed.
func Parse(text string, in In) (*models.TripEstimate, error) {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimSuffix(strings.TrimPrefix(text, "```"), "```")
	var e models.TripEstimate
	if err := json.Unmarshal([]byte(text), &e); err != nil {
		return nil, fmt.Errorf("%w: unreadable answer", ErrNoEstimate)
	}
	if len(e.Legs) < in.legs() || len(e.Stops) < len(in.Stops) {
		return nil, fmt.Errorf("%w: %d legs, %d stops", ErrNoEstimate, len(e.Legs), len(e.Stops))
	}
	e.Legs, e.Stops = e.Legs[:in.legs()], e.Stops[:len(in.Stops)]
	for i := range e.Legs {
		l := &e.Legs[i]
		l.Km, l.TicketPerPerson, l.Tolls = clean(l.Km), clean(l.TicketPerPerson), clean(l.Tolls)
		if l.Km > 40000 {
			l.Km = 0
		}
	}
	for i := range e.Stops {
		s := &e.Stops[i]
		s.LodgingPerRoomNight, s.FoodPerPersonDay = clean(s.LodgingPerRoomNight), clean(s.FoodPerPersonDay)
		s.LocalPerPersonDay, s.ActivitiesPerPersonDay = clean(s.LocalPerPersonDay), clean(s.ActivitiesPerPersonDay)
		s.ParkingPerDay = clean(s.ParkingPerDay)
		if !in.Stops[i].Daily {
			s.FoodPerPersonDay, s.LocalPerPersonDay, s.ActivitiesPerPersonDay = 0, 0, 0
		}
	}
	e.VisaPerPerson, e.InsurancePerPerson = clean(e.VisaPerPerson), clean(e.InsurancePerPerson)
	e.FuelPrice, e.CarRentalPerDay = clean(e.FuelPrice), clean(e.CarRentalPerDay)
	if e.Per100 = clean(e.Per100); e.Per100 >= 100 {
		e.Per100 = 0
	}
	e.Notes = strings.TrimSpace(e.Notes)
	if r := []rune(e.Notes); len(r) > 500 {
		e.Notes = string(r[:500])
	}
	return &e, nil
}
