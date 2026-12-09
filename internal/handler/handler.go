package handler

import (
	"github.com/omareloui/tyche/internal/badge"
	"github.com/omareloui/tyche/internal/colguess"
	"github.com/omareloui/tyche/internal/config"
	"github.com/omareloui/tyche/internal/costofliving"
	"github.com/omareloui/tyche/internal/fxrate"
	"github.com/omareloui/tyche/internal/mapsgeo"
	"github.com/omareloui/tyche/internal/parceltrack"
	"github.com/omareloui/tyche/internal/merchantguess"
	"github.com/omareloui/tyche/internal/receiptocr"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/smsguess"
	"github.com/omareloui/tyche/internal/smstemplates"
	"github.com/omareloui/tyche/internal/splitguess"
	"github.com/omareloui/tyche/internal/sqlguess"
	"github.com/omareloui/tyche/internal/statementocr"
	"github.com/omareloui/tyche/internal/taxguess"
	"github.com/omareloui/tyche/internal/marketguess"
	"github.com/omareloui/tyche/internal/tripguess"
	"github.com/omareloui/tyche/internal/txguess"
	"github.com/omareloui/tyche/internal/valid"
	"github.com/omareloui/tyche/internal/vault"
	"github.com/omareloui/tyche/internal/visaguess"
)

type Handler struct {
	repo  *repository.Repository
	valid *valid.Validator
	sani  *sanitizer.Sanitizer
	fxJob *fxrate.Job
	// smsTemplates are the shared sms templates.
	smsTemplates *smstemplates.Store
	// vaults are the keys of the encrypted tenant databases.
	vaults *vault.Store
	// badges push the installed apps' badge counts.
	badges *badge.Notifier
	// ocr reads receipts, nil when off; ocrCfg its prices and limit.
	ocr    receiptocr.Reader
	ocrCfg config.ReceiptOCR
	// smsGuess guesses unparsed sms' templates, nil when off (its prices and
	// limit in ocrCfg).
	smsGuess smsguess.Guesser
	// colJob fetches the cost of living data; colGuess estimates cities'
	// prices, nil when off (its prices and limit in ocrCfg).
	colJob   *costofliving.Job
	colGuess colguess.Estimator
	// taxGuess looks up the salary calculator's tax rules of the countries
	// without built in ones, nil when off (its prices and limit in ocrCfg).
	taxGuess taxguess.Guesser
	// visaGuess looks up the visa readiness tool's requirements of the
	// visas without built in ones, nil when off (its prices and limit in
	// ocrCfg).
	visaGuess visaguess.Guesser
	// merchantGuess matches the sms' unknown merchants, nil when off (its
	// prices and limit in ocrCfg).
	merchantGuess merchantguess.Guesser
	// txGuess reads quick add's texts into transactions, nil when off (its
	// prices and limit in ocrCfg).
	txGuess txguess.Guesser
	// splitGuess reads a split bill from a sentence, nil when off.
	splitGuess splitguess.Guesser
	// sqlGuess turns the console's questions into SQL, nil when off.
	sqlGuess sqlguess.Guesser
	// statements reads PDF bank statements into imports, nil when off.
	statements statementocr.Reader
	// tripGuess estimates the trip planner's prices, nil when off (its
	// prices and limit in ocrCfg).
	tripGuess tripguess.Estimator
	// marketGuess looks a country's market numbers up for the big purchase
	// tools, nil when off.
	marketGuess marketguess.Estimator
	// geo places the merchants' branches on a map from their maps links or
	// addresses.
	geo mapsgeo.Resolver

	// parcels tracks the shipments' parcels, nil when off.
	parcels *parceltrack.Service
}

// SetParcels turns tracking shipments on (tests pass one with a fake
// scraper).
func (h *Handler) SetParcels(s *parceltrack.Service) {
	h.parcels = s
}

// SetMapsGeo replaces the branches' coordinates lookup (tests fake it).
func (h *Handler) SetMapsGeo(r mapsgeo.Resolver) {
	h.geo = r
}

// SetReceiptOCR turns reading receipts on (a nil reader keeps it off).
func (h *Handler) SetReceiptOCR(reader receiptocr.Reader, cfg config.ReceiptOCR) {
	h.ocr = reader
	h.ocrCfg = cfg
}

func New(repo *repository.Repository, valid *valid.Validator, sani *sanitizer.Sanitizer, fxJob *fxrate.Job, smsTemplates *smstemplates.Store, badges *badge.Notifier) *Handler {
	return &Handler{repo: repo, valid: valid, sani: sani, fxJob: fxJob, smsTemplates: smsTemplates, vaults: repo.Vaults(), badges: badges, geo: mapsgeo.Locate}
}
