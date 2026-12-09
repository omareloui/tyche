// Package marketguess has Gemini look a country's market numbers up
// (grounded on Google Search) for the big purchase tools: fuel and
// electricity prices, the central bank's and banks' rates, mortgages and
// car loans, home prices' growth and rents, cars' depreciation and running
// costs. Only an estimate: the tools say so and let every number be changed.
package marketguess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/omareloui/tyche/internal/gemini"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"go.uber.org/zap"
)

// ErrNoEstimate is an answer that can't be used.
var ErrNoEstimate = errors.New("couldn't look the market numbers up")

// In is the country to look up.
type In struct {
	// Country is the country's name, Code its ISO 3166 alpha-2 code,
	// Currency its ISO 4217 one (the prices').
	Country, Code, Currency string
}

// keyVersion starts the cache keys, bumped when the prompt changes what the
// answers mean.
const keyVersion = "v1|"

// Key is the cache key of a lookup: the country, its currency and the
// month it's asked in.
func (in In) Key(now time.Time) string {
	return keyVersion + strings.ToUpper(in.Code) + "|" + strings.ToUpper(in.Currency) + "|" + now.UTC().Format("2006-01")
}

// Estimator looks the numbers up (an interface so tests fake it).
type Estimator interface {
	Estimate(ctx context.Context, in In) (*models.MarketDefaults, gemini.Usage, error)
	Model() string
}

// Client looks up with Gemini.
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
		"petrol":              num("a liter of the most common petrol grade"),
		"diesel":              num("a liter of diesel"),
		"kwh_home":            num("a kWh of household electricity, at a typical home's tier"),
		"kwh_public":          num("a kWh at public EV fast chargers"),
		"policy_rate":         num("the central bank's overnight deposit rate, % a year"),
		"cd_1y":               num("a 1 year bank certificate of deposit's rate, % a year"),
		"cd_3y":               num("a 3 year bank certificate of deposit's rate, % a year"),
		"mortgage":            num("a bank's mortgage rate (reducing balance), % a year"),
		"mortgage_subsidized": num("a government mortgage program's rate, % a year, 0 when none"),
		"car_loan_flat":       num("the flat rate banks quote for a new car loan, % a year"),
		"property_growth":     num("how much residential property prices rose over the last 12 months, %"),
		"rent_yield":          num("a year's rent as a % of an apartment's price"),
		"car_depreciation":    num("how much a petrol car's resale price drops a year in the local money, %"),
		"ev_depreciation":     num("how much an electric car's resale price drops a year in the local money, %"),
		"car_insurance":       num("a year's comprehensive car insurance, % of the car's value"),
		"car_licensing":       num("a year's car license and registration fees for a mid-size car"),
		"notes":               map[string]any{"type": "string"},
	},
	"required": []string{
		"petrol", "diesel", "kwh_home", "kwh_public", "policy_rate", "cd_1y", "cd_3y", "mortgage",
		"mortgage_subsidized", "car_loan_flat", "property_growth", "rent_yield", "car_depreciation",
		"ev_depreciation", "car_insurance", "car_licensing", "notes",
	},
}

// Prompt asks for the country's numbers.
func Prompt(in In, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Look up today's (%s) market numbers in %s, from official and recent sources (the central bank, the fuel pricing committee, the electricity regulator, banks' sites, property indexes, car market and insurance sites).\n\n", now.Format("January 2006"), in.Country)
	fmt.Fprintf(&b, "Prices in %s:\n", in.Currency)
	b.WriteString("- petrol: a liter of the most common petrol grade (in Egypt, 92 octane)\n")
	b.WriteString("- diesel: a liter of diesel\n")
	b.WriteString("- kwh_home: a kWh of household electricity at a typical home's consumption tier\n")
	b.WriteString("- kwh_public: a kWh at public EV fast chargers\n")
	b.WriteString("- car_licensing: a year's car license and registration fees for a mid-size car\n\n")
	b.WriteString("Rates, as percentages a year (15 for 15%):\n")
	b.WriteString("- policy_rate: the central bank's overnight deposit rate\n")
	b.WriteString("- cd_1y, cd_3y: what the big banks' 1 and 3 year certificates of deposit pay (fixed, paid monthly)\n")
	b.WriteString("- mortgage: a bank's mortgage rate on the reducing balance\n")
	b.WriteString("- mortgage_subsidized: a government or central bank mortgage program's rate for middle incomes, 0 when none\n")
	b.WriteString("- car_loan_flat: the flat rate banks quote for a new car loan\n")
	b.WriteString("- property_growth: how much residential property prices rose over the last 12 months\n")
	b.WriteString("- rent_yield: a year's rent as a share of an apartment's price\n")
	b.WriteString("- car_depreciation, ev_depreciation: how much a petrol and an electric car's resale price drops a year, in the local money (it can be low where prices rise fast)\n")
	b.WriteString("- car_insurance: a year's comprehensive insurance as a share of the car's value\n\n")
	b.WriteString("- notes: one or two short sentences on what's moving these numbers (rate cuts, fuel price reviews)\n\n")
	b.WriteString("Every number must be zero or positive; 0 when it can't be found.")
	return b.String()
}

// Estimate asks the model, grounded on Google Search.
func (c *Client) Estimate(ctx context.Context, in In) (*models.MarketDefaults, gemini.Usage, error) {
	now := time.Now()
	ans, usage, err := c.GenerateGrounded(ctx, []gemini.Part{{Text: Prompt(in, now)}}, responseSchema)
	if err == nil && ans.SearchErr != nil {
		logger.FromCtx(ctx).Warn("answered without searching the web", zap.String("kind", "market"), zap.Error(ans.SearchErr))
	}
	if err != nil {
		return nil, usage, err
	}
	m, err := Parse(ans.Text, in, now)
	if err != nil {
		return nil, usage, fmt.Errorf("%w (finish reason %s)", err, ans.FinishReason)
	}
	for _, s := range ans.Sources {
		if len(m.Sources) >= 10 {
			break
		}
		m.Sources = append(m.Sources, models.ColSource{Title: s.Title, URL: s.URL})
	}
	m.Model = c.Model()
	m.Searched = ans.Searched
	return m, usage, nil
}

// maxPrice bounds a price (any currency): beyond it, an answer's mistake.
const maxPrice = 1e9

func price(v float64) float64 {
	if v < 0 || v > maxPrice || v != v {
		return 0
	}
	return v
}

// rate bounds a yearly rate (%).
func rate(v float64) float64 {
	if v < 0 || v > 200 || v != v {
		return 0
	}
	return v
}

// Parse reads and checks an answer, numbers out of range zeroed.
func Parse(text string, in In, now time.Time) (*models.MarketDefaults, error) {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimSuffix(strings.TrimPrefix(text, "```"), "```")
	var m models.MarketDefaults
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		return nil, fmt.Errorf("%w: unreadable answer", ErrNoEstimate)
	}
	m.Country, m.Currency, m.AsOf = strings.ToUpper(in.Code), strings.ToUpper(in.Currency), now.UTC()
	m.Petrol, m.Diesel, m.KWhHome, m.KWhPublic = price(m.Petrol), price(m.Diesel), price(m.KWhHome), price(m.KWhPublic)
	m.CarLicensing = price(m.CarLicensing)
	m.PolicyRate, m.CD1y, m.CD3y = rate(m.PolicyRate), rate(m.CD1y), rate(m.CD3y)
	m.Mortgage, m.MortgageSubsidized, m.CarLoanFlat = rate(m.Mortgage), rate(m.MortgageSubsidized), rate(m.CarLoanFlat)
	m.PropertyGrowth, m.RentYield = rate(m.PropertyGrowth), rate(m.RentYield)
	m.CarDepreciation, m.EVDepreciation, m.CarInsurance = rate(m.CarDepreciation), rate(m.EVDepreciation), rate(m.CarInsurance)
	if m.CD1y == 0 && m.PolicyRate == 0 && m.Petrol == 0 {
		return nil, fmt.Errorf("%w: no numbers", ErrNoEstimate)
	}
	m.Notes = strings.TrimSpace(m.Notes)
	if r := []rune(m.Notes); len(r) > 500 {
		m.Notes = string(r[:500])
	}
	m.Sources, m.Model, m.Searched, m.BuiltIn = nil, "", false, false
	return &m, nil
}
