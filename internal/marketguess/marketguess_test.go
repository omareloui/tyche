package marketguess_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/marketguess"
)

var egypt = marketguess.In{Country: "Egypt", Code: "eg", Currency: "egp"}

func TestKey(t *testing.T) {
	dec := time.Date(2026, time.December, 9, 0, 0, 0, 0, time.UTC)
	k := egypt.Key(dec)
	if !strings.HasPrefix(k, "v1|EG|EGP|") || !strings.HasSuffix(k, "2026-12") {
		t.Errorf("key = %q", k)
	}
	if k == egypt.Key(dec.AddDate(0, 1, 0)) {
		t.Error("a month later has the same key")
	}
}

func TestParse(t *testing.T) {
	now := time.Date(2026, time.December, 9, 0, 0, 0, 0, time.UTC)
	m, err := marketguess.Parse("```json\n"+`{"petrol": 19.25, "diesel": -3, "cd_1y": 18, "car_loan_flat": 500,
		"property_growth": 22, "car_licensing": 3500, "notes": " Rates were cut. "}`+"\n```", egypt, now)
	if err != nil {
		t.Fatal(err)
	}
	if m.Petrol != 19.25 || m.Diesel != 0 || m.CD1y != 18 || m.CarLoanFlat != 0 || m.PropertyGrowth != 22 || m.CarLicensing != 3500 {
		t.Errorf("numbers = %+v", m)
	}
	if m.Country != "EG" || m.Currency != "EGP" || !m.AsOf.Equal(now) || m.Notes != "Rates were cut." || m.BuiltIn {
		t.Errorf("meta = %+v", m)
	}

	for _, bad := range []string{"not json", `{"notes": "nothing found"}`} {
		if _, err := marketguess.Parse(bad, egypt, now); !errors.Is(err, marketguess.ErrNoEstimate) {
			t.Errorf("Parse(%q) err = %v", bad, err)
		}
	}
}
