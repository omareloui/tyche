package views

import (
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/csvimport"
	"github.com/omareloui/tyche/internal/models"
)

func TestCSVMatchDeltas(t *testing.T) {
	acc := &models.Account{Currency: models.Currency{String: "EGP"}}
	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	row := func(d time.Time, amount, moved float64, exDay time.Time) CSVPreviewRow {
		return CSVPreviewRow{
			Row:      csvimport.Row{Date: d, Amount: -amount},
			Tx:       &models.Transaction{Amount: amount},
			Existing: &csvimport.Existing{Day: exDay, Moved: moved, Out: true},
		}
	}
	tests := []struct {
		name         string
		pr           CSVPreviewRow
		days, amount string
	}{
		{"same", row(day, 100, 100, day), "Same day", "Same amount"},
		{"after, more", row(day, 100, 103.2, day.AddDate(0, 0, 2)), "2 days after", acc.Currency.Format(3.2) + " more"},
		{"before, less", row(day, 100, 99.5, day.AddDate(0, 0, -1)), "1 day before", acc.Currency.Format(0.5) + " less"},
		{"row with a time", row(day.Add(15*time.Hour), 100, 100, day), "Same day", "Same amount"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			days, amount := csvMatchDeltas(acc, tt.pr)
			if days != tt.days || amount != tt.amount {
				t.Errorf("got %q, %q; want %q, %q", days, amount, tt.days, tt.amount)
			}
		})
	}
}
