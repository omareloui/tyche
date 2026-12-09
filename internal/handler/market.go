package handler

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/costofliving"
	"github.com/omareloui/tyche/internal/countries"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/marketguess"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// marketGuessTimeout bounds a market lookup's AI call.
const marketGuessTimeout = 120 * time.Second

// marketCountry is the user's country, by their time zone (the default
// one's when unknown).
func marketCountry(ctx context.Context) countries.Country {
	tz := ""
	if claims := getClaims(ctx); claims != nil {
		tz = claims.Timezone
	}
	if c, ok := countries.FromTimezone(tz); ok {
		return c
	}
	c, _ := countries.FromTimezone(models.DefaultTimezone)
	return c
}

// marketInfo is the market numbers the big purchase tools start from: the
// latest looked up for the user's country, else the built in ones (nil M
// without any), and the inflation to expect there.
func (h Handler) marketInfo(ctx context.Context, today time.Time) (*views.MarketInfo, error) {
	c := marketCountry(ctx)
	info := &views.MarketInfo{Country: c, AIOn: h.marketGuess != nil}
	m, err := h.repo.GetLatestMarketDefaults(ctx, c.ISO2, c.Currency)
	if err != nil {
		return nil, err
	}
	if m == nil {
		if b, ok := models.BuiltInMarket(c.ISO2); ok {
			m = &b
		}
	}
	info.M = m
	rates := costofliving.Current().Inflation(c.ISO3)
	info.Inflation, info.HasInflation = models.ExpectedInflation(rates, today.Year())
	info.InflationYears = models.ExpectedInflationYears(rates, today.Year())
	return info, nil
}

// FetchMarket looks the user's country's market numbers up (once a month
// for everyone there, a call counted toward the user's monthly limit when
// not cached) and answers the tools' market card, the tool's result asked
// to refresh with them.
func (h Handler) FetchMarket(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	now := time.Now()
	info, err := h.marketInfo(ctx, now)
	if err != nil {
		return nil, err
	}
	if h.marketGuess == nil {
		info.Notice = "Looking the numbers up is off: change them in the form."
		return views.MarketCard(info), nil
	}
	m, msg, err := h.lookUpMarket(ctx, info.Country, now)
	if err != nil {
		return nil, err
	}
	info.Notice = msg
	if m != nil {
		info.M = m
		w.Header().Set("HX-Trigger", views.MarketUpdatedEvent)
	}
	return views.MarketCard(info), nil
}

// lookUpMarket is the country's market numbers of the month: cached, else
// asked to the AI within the user's monthly limit, else a message for the
// user (nil, msg) of why there are none.
func (h Handler) lookUpMarket(ctx context.Context, c countries.Country, now time.Time) (*models.MarketDefaults, string, error) {
	l := logger.FromCtx(ctx)
	in := marketguess.In{Country: c.Name, Code: c.ISO2, Currency: c.Currency}
	key := in.Key(now)
	tenantID, err := repository.TenantIDFromCtx(ctx)
	if err != nil {
		return nil, "", err
	}
	cached, err := h.repo.GetLatestMarketDefaults(ctx, c.ISO2, c.Currency)
	if err != nil {
		return nil, "", err
	}
	if cached != nil && cached.AsOf.UTC().Format("2006-01") == now.UTC().Format("2006-01") {
		if err := h.repo.RecordReceiptScan(ctx, models.ReceiptScan{TenantID: tenantID, Kind: models.ScanMarket, Model: cached.Model, OK: true, Cached: true}); err != nil {
			l.Error("recording cached market numbers", zap.Error(err))
		}
		return cached, "", nil
	}

	left, limit, err := h.repo.AICallsLeft(ctx, tenantID, models.ScanMarket, h.ocrCfg.MarketLookupsPerMonth, now)
	if err != nil {
		return nil, "", err
	}
	if left <= 0 {
		return nil, "You've had the market numbers looked up " + strconv.Itoa(limit) + " times this month, the most you can. It starts again on the 1st.", nil
	}

	callCtx, cancel := context.WithTimeout(ctx, marketGuessTimeout)
	defer cancel()
	started := time.Now()
	m, usage, callErr := h.marketGuess.Estimate(callCtx, in)
	took := time.Since(started)
	scan := models.ReceiptScan{
		TenantID:      tenantID,
		Kind:          models.ScanMarket,
		Model:         h.marketGuess.Model(),
		InputTokens:   usage.InputTokens,
		OutputTokens:  usage.OutputTokens,
		SearchQueries: usage.SearchQueries,
		CostMicros:    usage.CostMicros(h.ocrCfg.Prices()),
		OK:            callErr == nil,
	}
	if callErr != nil {
		scan.Error = callErr.Error()
	}
	if err := h.repo.RecordReceiptScan(ctx, scan); err != nil {
		l.Error("recording a market lookup", zap.Error(err))
	}
	if callErr != nil {
		l.Error("looking market numbers up", zap.Error(callErr), zap.Duration("took", took))
		return nil, "Couldn't look the numbers up right now, try again in a bit.", nil
	}
	if err := h.repo.SetMarketDefaults(ctx, key, m); err != nil {
		l.Error("keeping market numbers", zap.Error(err))
	}
	l.Info("looked market numbers up", zap.Int("sources", len(m.Sources)), zap.Bool("searched", m.Searched),
		zap.Int("search_queries", usage.SearchQueries), zap.Duration("took", took))
	return m, "", nil
}

// SetMarketGuess turns the market lookups on (nil keeps them off).
func (h *Handler) SetMarketGuess(e marketguess.Estimator) {
	h.marketGuess = e
}
