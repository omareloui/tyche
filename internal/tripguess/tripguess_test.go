package tripguess

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/models"
)

func testIn() In {
	day := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	return In{
		Origin: Place{City: "Cairo", Country: "Egypt", Code: "EG"},
		Stops: []Stop{
			{Place: Place{City: "Rome", Country: "Italy", Code: "IT"}, Nights: 3, By: models.TripFlight, Currency: "EUR"},
			{Place: Place{City: "Florence", Country: "Italy", Code: "IT"}, Nights: 2, By: models.TripTrain, Currency: "EUR", Daily: true},
		},
		ReturnBy: models.TripFlight, StartsOn: day, EndsOn: day.AddDate(0, 0, 5),
		Adults: 2, Rooms: 1, Style: models.TripMid, Currency: "EGP",
	}
}

func TestParse(t *testing.T) {
	in := testIn()
	ans := "```json\n" + `{
		"legs": [{"km": 2100, "ticket_per_person": 9000, "tolls": 0}, {"km": 270, "ticket_per_person": -5, "tolls": 0}, {"km": 99999, "ticket_per_person": 9500, "tolls": 0}, {"km": 1}],
		"stops": [
			{"lodging_per_room_night": 120, "food_per_person_day": 50, "local_transport_per_person_day": 8, "activities_per_person_day": 20, "parking_per_day": 0},
			{"lodging_per_room_night": 100, "food_per_person_day": 45, "local_transport_per_person_day": 6, "activities_per_person_day": 15, "parking_per_day": 0}
		],
		"visa_per_person": 4500, "insurance_per_person": 800, "fuel_price": 0, "car_rental_per_day": 0, "per100": 0, "notes": " Easter "
	}` + "\n```"
	e, err := Parse(ans, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Legs) != 3 || e.Legs[1].TicketPerPerson != 0 || e.Legs[2].Km != 0 || e.Legs[2].TicketPerPerson != 9500 {
		t.Errorf("legs = %+v", e.Legs)
	}
	// Rome's daily costs are known already (from the user's spending).
	if e.Stops[0].FoodPerPersonDay != 0 || e.Stops[0].LodgingPerRoomNight != 120 || e.Stops[1].FoodPerPersonDay != 45 {
		t.Errorf("stops = %+v", e.Stops)
	}
	if e.Notes != "Easter" || e.VisaPerPerson != 4500 {
		t.Errorf("estimate = %+v", e)
	}

	if _, err := Parse(`{"legs": [], "stops": []}`, in); !errors.Is(err, ErrNoEstimate) {
		t.Errorf("short answer: %v", err)
	}
	if _, err := Parse("nope", in); !errors.Is(err, ErrNoEstimate) {
		t.Errorf("unreadable: %v", err)
	}
}

func TestKey(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	a, b := testIn(), testIn()
	b.Origin.City = "  CAIRO "
	if a.Key(now) != b.Key(now) {
		t.Error("typing changed the key")
	}
	b.Adults = 3
	if a.Key(now) == b.Key(now) {
		t.Error("travelers didn't change the key")
	}
	if a.Key(now) == a.Key(now.AddDate(0, 1, 0)) {
		t.Error("the month didn't change the key")
	}
	if !strings.HasPrefix(a.Key(now), keyVersion) {
		t.Error("no version")
	}
}

func TestPrompt(t *testing.T) {
	in := testIn()
	p := Prompt(in)
	for _, want := range []string{"Cairo, Egypt → Rome, Italy by flight", "Rome, Italy → Florence, Italy by train", "back Florence, Italy → Cairo, Egypt", "for stop(s) 1 answer 0", "in EGP"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q:\n%s", want, p)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	in := testIn()
	in.Stops = in.Stops[:1]
	if !in.RoundTrip() || in.legs() != 1 {
		t.Fatal("not a round trip")
	}
	if p := Prompt(in); !strings.Contains(p, "Cairo, Egypt ⇄ Rome, Italy by flight") || !strings.Contains(p, "a single item for the round trip") {
		t.Errorf("prompt:\n%s", p)
	}
	in.Stops[0].Daily = true
	e, err := Parse(`{"legs": [{"km": 2100, "ticket_per_person": 9800, "tolls": 0}], "stops": [{"lodging_per_room_night": 100, "food_per_person_day": 0, "local_transport_per_person_day": 0, "activities_per_person_day": 0, "parking_per_day": 0}]}`, in)
	if err != nil || len(e.Legs) != 1 || e.Legs[0].TicketPerPerson != 9800 {
		t.Errorf("parse = %+v, %v", e, err)
	}
}
