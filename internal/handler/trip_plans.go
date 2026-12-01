package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/colguess"
	"github.com/omareloui/tyche/internal/costofliving"
	"github.com/omareloui/tyche/internal/countries"
	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/fxrate"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/internal/tripguess"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// tripOf is the path's trip plan, 404 when gone.
func (h Handler) tripOf(r *http.Request) (*models.TripPlan, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}
	p, err := h.repo.GetTripPlan(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, resperr.New(http.StatusNotFound, "Trip plan not found")
	}
	return p, err
}

// homeCountry is the user's country, from their time zone.
func homeCountry(ctx context.Context) countries.Country {
	tz := ""
	if c := getClaims(ctx); c != nil {
		tz = c.Timezone
	}
	if c, ok := countries.FromTimezone(tz); ok {
		return c
	}
	c, _ := countries.FromTimezone(models.DefaultTimezone)
	return c
}

// tripData is everything the plan's page shows.
func (h Handler) tripData(ctx context.Context, p *models.TripPlan) (*views.TripData, error) {
	d := &views.TripData{
		Plan:   p,
		Totals: p.Totals(),
		Today:  h.userToday(ctx),
		AIOn:   h.tripGuess != nil,
	}
	if c := getClaims(ctx); c != nil {
		d.MonthStart = c.MonthStart
	}
	if d.AIOn {
		if tenantID, err := repository.TenantIDFromCtx(ctx); err == nil {
			d.AILeft, d.AILimit, _ = h.repo.AICallsLeft(ctx, tenantID, models.ScanTripEstimate, h.ocrCfg.TripEstimatesPerMonth, time.Now())
		}
	}
	if p.TagID != "" {
		t, err := h.repo.GetTag(ctx, p.TagID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if t != nil {
			sums, err := h.tagSummaries(ctx, []models.Tag{*t}, t.ID)
			if err != nil {
				return nil, err
			}
			d.Tag = sums[t.ID]
			groups, err := h.repo.CategoryColGroups(ctx)
			if err != nil {
				return nil, err
			}
			d.VsActual = p.VsActual(d.Totals, d.Tag, groups)
		}
	} else {
		tags, err := h.repo.GetTags(ctx)
		if err != nil {
			return nil, err
		}
		for _, t := range tags {
			if !t.IsArchived() {
				d.Tags = append(d.Tags, t)
			}
		}
	}
	if p.GoalID != "" {
		gl, err := h.repo.GetGoal(ctx, p.GoalID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		d.Goal = gl
	}
	return d, nil
}

// tripPrices are each stop's prices against the trip's origin's: the
// city's when the cost of living calculator estimated it this month, else
// the countries' price data (free, no AI). refs are the countries' levels
// for the AI's prompt.
func (h Handler) tripPrices(ctx context.Context, p *models.TripPlan, byCode map[string]models.Currency) (map[string]models.TripPrices, map[string]*colguess.Reference) {
	prices := map[string]models.TripPrices{}
	refs := map[string]*colguess.Reference{}
	home, ok := countries.ByISO2(p.OriginCountry)
	if !ok {
		return prices, refs
	}
	data := costofliving.Current()
	now := time.Now()
	for _, s := range p.Stops {
		target, ok := countries.ByISO2(s.Country)
		if !ok {
			continue
		}
		cur, ok := byCode[target.Currency]
		if !ok {
			continue
		}
		market, err := fxrate.GetFxRate(home.Currency, target.Currency)
		if err != nil || market <= 0 {
			continue
		}
		r, year, err := data.Ratios(home.ISO3, target.ISO3, now.Year())
		if err == nil {
			refs[s.ID] = colguess.NewReference(r, market, year)
			prices[s.ID] = models.TripPrices{Ratios: r, Currency: &cur, Market: market, Basis: target.Name + "'s prices (World Bank, " + strconv.Itoa(year) + ")"}
		}
		if p.OriginCity != "" && s.City != "" {
			e, err := h.repo.GetColCityEstimate(ctx, colguess.Key(p.OriginCity, home.ISO2, s.City, target.ISO2, now))
			if err == nil && e != nil {
				if cr := e.Ratios(market); cr != nil {
					prices[s.ID] = models.TripPrices{Ratios: cr, Currency: &cur, Market: market, Basis: s.City + "'s prices (your city estimate)"}
				}
			}
		}
	}
	return prices, refs
}

// fillTripFromPrices puts the stops' daily costs worked out of the user's
// own spending and the places' prices, free. It answers the stops it
// filled and the countries' levels.
func (h Handler) fillTripFromPrices(ctx context.Context, p *models.TripPlan) (map[string]bool, map[string]*colguess.Reference, error) {
	home, ok := countries.ByISO2(p.OriginCountry)
	if !ok || len(p.Stops) == 0 {
		return nil, nil, nil
	}
	curs, err := h.repo.GetAllCurrencies(ctx)
	if err != nil {
		return nil, nil, err
	}
	byCode := make(map[string]models.Currency, len(curs))
	for _, c := range curs {
		byCode[c.String] = c
	}
	prices, refs := h.tripPrices(ctx, p, byCode)
	basket, err := h.repo.GetColBasket(ctx, home.Currency, time.Now())
	if err != nil {
		return nil, nil, err
	}
	sp := models.NewTripSpending(basket.Categories, home.Currency, basket.Months)
	filled := p.FillFromPrices(sp, prices, idgen.New)
	return filled, refs, nil
}

// TripPlans is the trip planner: every plan, and a form for a new one.
func (h Handler) TripPlans(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	b, err := h.repo.GetBalances(ctx)
	if err != nil {
		return nil, err
	}
	today := h.userToday(ctx)
	plans, err := h.repo.GetTripPlans(ctx, today)
	if err != nil {
		return nil, err
	}
	curs, err := h.repo.GetCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	cards := make([]views.TripCard, len(plans))
	for i, p := range plans {
		cards[i] = views.TripCard{Plan: p, Totals: p.Totals()}
	}
	return views.TripPlans(getClaims(ctx), b, cards, h.newTripFD(ctx), curs, today), nil
}

// newTripFD is a new plan's form: from home, next week, two adults.
func (h Handler) newTripFD(ctx context.Context) *views.TripFD {
	home := homeCountry(ctx)
	today := h.userToday(ctx)
	claims := getClaims(ctx)
	v := url.Values{}
	v.Set("origin_country", home.ISO2)
	v.Set("starts_on", today.AddDate(0, 0, 7).Format(time.DateOnly))
	v.Set("ends_on", today.AddDate(0, 0, 11).Format(time.DateOnly))
	v.Set("adults", "2")
	v.Set("rooms", "1")
	v.Set("style", string(models.TripMid))
	v.Set("by", string(models.TripFlight))
	v.Set("return_by", string(models.TripFlight))
	v.Set("fuel", string(models.TripPetrol))
	v.Set("contingency", "10")
	if claims != nil {
		v.Set("currency_id", claims.DefaultCurrency.ID)
	}
	return &views.TripFD{Values: v}
}

func tripFDOf(r *http.Request) *views.TripFD {
	v := url.Values{}
	for k, vs := range r.PostForm {
		v[k] = vs
	}
	return &views.TripFD{Values: v, Errors: map[string]string{}}
}

func parseDay(s string) (time.Time, bool) {
	d, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	return d, err == nil
}

// readTrip reads the plan's trip form into p, its problems in fd.
func (h Handler) readTrip(ctx context.Context, r *http.Request, p *models.TripPlan, fd *views.TripFD) {
	f := r.PostForm
	p.Name = f.Get("name")
	var ok bool
	if p.StartsOn, ok = parseDay(f.Get("starts_on")); !ok {
		fd.Errors["starts_on"] = "Pick a day"
	}
	if p.EndsOn, ok = parseDay(f.Get("ends_on")); !ok {
		fd.Errors["ends_on"] = "Pick a day"
	}
	p.OriginCity = f.Get("origin_city")
	p.OriginCountry = f.Get("origin_country")
	if _, ok := countries.ByISO2(p.OriginCountry); !ok {
		p.OriginCountry = ""
	}
	p.Nationality = f.Get("nationality")
	if _, ok := countries.ByISO2(p.Nationality); !ok {
		p.Nationality = p.OriginCountry
	}
	num := func(name string, dst *int) {
		n, err := parseIntIfExists(f.Get(name))
		if err != nil {
			fd.Errors[name] = "Check the number"
		}
		*dst = n
	}
	num("adults", &p.Adults)
	num("children", &p.Children)
	num("rooms", &p.Rooms)
	p.Style = models.TripStyle(f.Get("style"))
	p.ReturnBy = models.TripMode(f.Get("return_by"))
	if c, err := parseFloatIfExists(f.Get("contingency")); err == nil {
		p.Contingency = c
	} else {
		fd.Errors["contingency"] = "Check the percent"
	}
	p.Note = f.Get("note")
	if id := f.Get("currency_id"); id != "" {
		cur, err := h.repo.GetCurrency(ctx, id)
		if err != nil {
			fd.Errors["currency_id"] = "Pick a currency"
		} else {
			p.Currency = *cur
		}
	}
	if p.Currency.ID == "" {
		p.Currency = getClaims(ctx).DefaultCurrency
	}
	p.Vehicle = &models.TripVehicle{
		Fuel:   models.TripFuel(f.Get("fuel")),
		Rental: f.Get("rental") != "",
		Model:  f.Get("car_model"),
	}
	if v, err := parseFloatIfExists(f.Get("per100")); err == nil {
		p.Vehicle.Per100 = v
	} else {
		fd.Errors["per100"] = "Check the number"
	}
	if !p.Drives() && f.Get("by") != string(models.TripCar) {
		p.Vehicle = nil
	}
}

// tripErrorField is the form field a plan's problem is shown under.
func tripErrorField(err error) string {
	switch {
	case errors.Is(err, models.ErrTripName):
		return "name"
	case errors.Is(err, models.ErrTripDays), errors.Is(err, models.ErrTripLong):
		return "ends_on"
	case errors.Is(err, models.ErrTripTravelers):
		return "adults"
	case errors.Is(err, models.ErrTripRooms):
		return "rooms"
	case errors.Is(err, models.ErrTripOrigin):
		return "origin_country"
	case errors.Is(err, models.ErrTripPlace):
		return "country"
	case errors.Is(err, models.ErrTripNights):
		return "nights"
	case errors.Is(err, models.ErrTripMode):
		return "by"
	case errors.Is(err, models.ErrTripAmount):
		return "amount"
	case errors.Is(err, models.ErrTripKind):
		return "kind"
	}
	return "form"
}

// problem puts err's message under its field, false when it's not a plan's
// problem.
func tripProblem(fd *views.TripFD, err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	fd.Errors[tripErrorField(err)] = strings.ToUpper(msg[:1]) + msg[1:]
	return true
}

// CreateTripPlan creates a plan from the new plan's form, its destination
// its first stop (all the nights), its daily costs filled from the user's
// spending, and opens it.
func (h Handler) CreateTripPlan(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		return nil, resperr.New(http.StatusBadRequest, "Invalid form")
	}
	fd := tripFDOf(r)
	p := &models.TripPlan{}
	h.readTrip(ctx, r, p, fd)
	stop := models.TripStop{
		ID: idgen.New(), City: r.PostForm.Get("city"), Country: r.PostForm.Get("country"),
		By: models.TripMode(r.PostForm.Get("by")), Nights: p.Nights(),
	}
	if _, ok := countries.ByISO2(stop.Country); !ok {
		stop.Country = ""
	}
	p.Stops = []models.TripStop{stop}
	if stop.By == models.TripCar && p.Vehicle == nil {
		p.Vehicle = &models.TripVehicle{Fuel: models.TripPetrol}
	}
	if len(fd.Errors) == 0 {
		if !tripProblem(fd, p.Validate()) {
			tripProblem(fd, p.Stops[0].Validate())
		}
	}
	if len(fd.Errors) > 0 {
		return h.tripCreateForm(ctx, fd)
	}
	if _, _, err := h.fillTripFromPrices(ctx, p); err != nil {
		logger.FromCtx(ctx).Error("filling a trip from prices", zap.Error(err))
	}
	if err := h.repo.SaveTripPlan(ctx, p); err != nil {
		return nil, err
	}
	logger.FromCtx(ctx).Info("created trip plan", zap.String("id", p.ID), zap.Int("lines", len(p.Lines)))
	w.Header().Set("HX-Redirect", views.TripURL(p.ID))
	return templ.NopComponent, nil
}

func (h Handler) tripCreateForm(ctx context.Context, fd *views.TripFD) (templ.Component, error) {
	curs, err := h.repo.GetCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	return views.CreateTripForm(fd, curs), nil
}

// TripPlanPage is a plan's page.
func (h Handler) TripPlanPage(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	b, err := h.repo.GetBalances(ctx)
	if err != nil {
		return nil, err
	}
	if tripLacksCalc(p) {
		// Lines worked out before they kept how: worked out again.
		if err := h.saveTrip(ctx, p); err != nil {
			return nil, err
		}
	}
	d, err := h.tripData(ctx, p)
	if err != nil {
		return nil, err
	}
	return views.TripPage(getClaims(ctx), b, d), nil
}

// tripBody answers a change of the plan with its page's body again (the
// drawer closed), with notice on top ("" none).
func (h Handler) tripBody(w http.ResponseWriter, ctx context.Context, p *models.TripPlan, notice string) (templ.Component, error) {
	d, err := h.tripData(ctx, p)
	if err != nil {
		return nil, err
	}
	d.Notice = notice
	drawerSaved(w, "#"+views.TripBodyID, "outerHTML")
	return views.TripBody(d), nil
}

// saveTrip saves the plan, its daily costs filled from the user's spending
// again (a new stop, another style).
func (h Handler) saveTrip(ctx context.Context, p *models.TripPlan) error {
	if _, _, err := h.fillTripFromPrices(ctx, p); err != nil {
		logger.FromCtx(ctx).Error("filling a trip from prices", zap.Error(err))
	}
	return h.repo.SaveTripPlan(ctx, p)
}

// GetEditTripPlan is the plan's trip form, in a drawer.
func (h Handler) GetEditTripPlan(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	curs, err := h.repo.GetCurrencies(r.Context())
	if err != nil {
		return nil, err
	}
	return views.EditTrip(p.ID, views.TripFDOfPlan(p), curs), nil
}

// EditTripPlan saves the plan's trip form.
func (h Handler) EditTripPlan(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	if err := r.ParseForm(); err != nil {
		return nil, resperr.New(http.StatusBadRequest, "Invalid form")
	}
	fd := tripFDOf(r)
	oldNights := p.Nights()
	h.readTrip(ctx, r, p, fd)
	if len(p.Stops) == 1 && p.Stops[0].Nights == oldNights {
		// A single stop holding every night keeps doing so.
		p.Stops[0].Nights = p.Nights()
	}
	if len(fd.Errors) == 0 {
		tripProblem(fd, p.Validate())
	}
	if len(fd.Errors) > 0 {
		curs, err := h.repo.GetCurrencies(ctx)
		if err != nil {
			return nil, err
		}
		return views.EditTripForm(p.ID, fd, curs), nil
	}
	if err := h.saveTrip(ctx, p); err != nil {
		return nil, err
	}
	logger.FromCtx(ctx).Info("edited trip plan", zap.String("id", p.ID))
	return h.tripBody(w, ctx, p, "")
}

// DeleteTripPlan deletes the plan (its tag and goal stay), back to the
// plans.
func (h Handler) DeleteTripPlan(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	if err := h.repo.DeleteTripPlan(r.Context(), p.ID); err != nil {
		return nil, err
	}
	logger.FromCtx(r.Context()).Info("deleted trip plan", zap.String("id", p.ID))
	w.Header().Set("HX-Redirect", views.TripsURL)
	return templ.NopComponent, nil
}

// DuplicateTripPlan copies the plan (its stops and lines, not its tag nor
// goal) to try another way of going, and opens the copy.
func (h Handler) DuplicateTripPlan(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	cp := *p
	cp.ID, cp.TagID, cp.GoalID = "", "", ""
	cp.Name = copyName(p.Name)
	ids := map[string]string{}
	cp.Stops = make([]models.TripStop, len(p.Stops))
	for i, s := range p.Stops {
		ids[s.ID] = idgen.New()
		s.ID = ids[s.ID]
		cp.Stops[i] = s
	}
	cp.Lines = make([]models.TripLine, len(p.Lines))
	for i, l := range p.Lines {
		l.ID = idgen.New()
		if l.StopID != "" {
			l.StopID = ids[l.StopID]
		}
		cp.Lines[i] = l
	}
	cp.Filled = nil
	for _, k := range p.Filled {
		stop, kind, _ := strings.Cut(k, "|")
		if stop != "" {
			stop = ids[stop]
		}
		cp.Filled = append(cp.Filled, models.TripFillKey(stop, models.TripLineKind(kind)))
	}
	if p.Vehicle != nil {
		v := *p.Vehicle
		cp.Vehicle = &v
	}
	if err := h.repo.SaveTripPlan(r.Context(), &cp); err != nil {
		return nil, err
	}
	logger.FromCtx(r.Context()).Info("duplicated trip plan", zap.String("id", p.ID), zap.String("copy_id", cp.ID))
	w.Header().Set("HX-Redirect", views.TripURL(cp.ID))
	return templ.NopComponent, nil
}

// copyName is a copy's name, within the name's limit.
func copyName(name string) string {
	const suffix = " (copy)"
	r := []rune(name)
	if n := models.MaxTripNameLen - len([]rune(suffix)); len(r) > n {
		r = r[:n]
	}
	return string(r) + suffix
}

// stopOf is the plan's stop of the path, 404 when gone.
func stopOf(r *http.Request, p *models.TripPlan) (*models.TripStop, error) {
	s := p.Stop(r.PathValue("sid"))
	if s == nil {
		return nil, resperr.New(http.StatusNotFound, "Stop not found")
	}
	return s, nil
}

// GetNewTripStop is a new stop's form, in a drawer.
func (h Handler) GetNewTripStop(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	v := url.Values{}
	v.Set("nights", strconv.Itoa(max(p.UnplacedNights(), 0)))
	v.Set("by", string(models.TripFlight))
	if n := len(p.Stops); n > 0 {
		v.Set("by", string(p.Stops[n-1].By))
	}
	return views.TripStopDrawer(p, "", &views.TripFD{Values: v}), nil
}

// GetEditTripStop is the stop's form, in a drawer.
func (h Handler) GetEditTripStop(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	s, err := stopOf(r, p)
	if err != nil {
		return nil, err
	}
	return views.TripStopDrawer(p, s.ID, views.TripFDOfStop(s)), nil
}

// readStop reads the stop's form into s.
func readStop(r *http.Request, s *models.TripStop, fd *views.TripFD) {
	f := r.PostForm
	s.City, s.Country, s.By = f.Get("city"), f.Get("country"), models.TripMode(f.Get("by"))
	if _, ok := countries.ByISO2(s.Country); !ok {
		s.Country = ""
	}
	n, err := parseIntIfExists(f.Get("nights"))
	if err != nil {
		fd.Errors["nights"] = "Check the nights"
	}
	s.Nights = n
	km, err := parseFloatIfExists(f.Get("km"))
	switch {
	case err != nil:
		fd.Errors["km"] = "Check the distance"
	case km > 0 && km != s.Km:
		s.Km, s.KmBy = km, models.TripByUser
	case km == 0 && s.KmBy == models.TripByUser:
		s.Km, s.KmBy = 0, ""
	}
	if !fd.HasErrors() {
		tripProblem(fd, s.Validate())
	}
}

// SaveTripStop adds a stop (no sid) or saves it.
func (h Handler) SaveTripStop(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	if err := r.ParseForm(); err != nil {
		return nil, resperr.New(http.StatusBadRequest, "Invalid form")
	}
	fd := tripFDOf(r)
	sid := r.PathValue("sid")
	var s *models.TripStop
	if sid == "" {
		if len(p.Stops) >= models.MaxTripStops {
			return nil, resperr.New(http.StatusUnprocessableEntity, "A trip has at most 10 stops")
		}
		p.Stops = append(p.Stops, models.TripStop{ID: idgen.New()})
		s = &p.Stops[len(p.Stops)-1]
	} else if s, err = stopOf(r, p); err != nil {
		return nil, err
	}
	readStop(r, s, fd)
	if s.By == models.TripCar && p.Vehicle == nil {
		p.Vehicle = &models.TripVehicle{Fuel: models.TripPetrol}
	}
	if fd.HasErrors() {
		return views.TripStopForm(p, sid, fd), nil
	}
	if err := h.saveTrip(ctx, p); err != nil {
		return nil, err
	}
	logger.FromCtx(ctx).Info("saved trip stop", zap.String("id", p.ID), zap.Int("stops", len(p.Stops)))
	return h.tripBody(w, ctx, p, "")
}

// DeleteTripStop deletes the stop and its lines.
func (h Handler) DeleteTripStop(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	s, err := stopOf(r, p)
	if err != nil {
		return nil, err
	}
	p.DeleteStop(s.ID)
	if err := h.repo.SaveTripPlan(ctx, p); err != nil {
		return nil, err
	}
	return h.tripBody(w, ctx, p, "")
}

// MoveTripStop moves the stop a place earlier (?dir=up) or later.
func (h Handler) MoveTripStop(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	s, err := stopOf(r, p)
	if err != nil {
		return nil, err
	}
	p.MoveStop(s.ID, r.URL.Query().Get("dir") == "up")
	if err := h.repo.SaveTripPlan(ctx, p); err != nil {
		return nil, err
	}
	return h.tripBody(w, ctx, p, "")
}

// lineOf is the plan's line of the path, 404 when gone.
func lineOf(r *http.Request, p *models.TripPlan) (*models.TripLine, error) {
	l := p.Line(r.PathValue("lid"))
	if l == nil {
		return nil, resperr.New(http.StatusNotFound, "Line not found")
	}
	return l, nil
}

func (h Handler) tripLineDrawer(ctx context.Context, p *models.TripPlan, lid string, fd *views.TripFD, form bool) (templ.Component, error) {
	// Every currency: a stop's local one may not be among the shown.
	curs, err := h.repo.GetAllCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	cats, err := h.repo.GetCategories(ctx)
	if err != nil {
		return nil, err
	}
	if form {
		return views.TripLineForm(p, lid, fd, curs, cats), nil
	}
	return views.TripLineDrawer(p, lid, fd, curs, cats), nil
}

// GetNewTripLine is a new line's form (?stop= its stop), in a drawer.
func (h Handler) GetNewTripLine(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	v := url.Values{}
	v.Set("stop_id", r.URL.Query().Get("stop"))
	v.Set("kind", string(models.TripOther))
	v.Set("unit", string(models.TripPerTrip))
	v.Set("currency_id", p.Currency.ID)
	return h.tripLineDrawer(r.Context(), p, "", &views.TripFD{Values: v}, false)
}

// GetEditTripLine is the line's form, in a drawer.
func (h Handler) GetEditTripLine(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	l, err := lineOf(r, p)
	if err != nil {
		return nil, err
	}
	return h.tripLineDrawer(r.Context(), p, l.ID, views.TripFDOfLine(l), false)
}

// SaveTripLine adds a line (no lid) or saves it: an estimate the user
// changed kept as its suggestion.
func (h Handler) SaveTripLine(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	if err := r.ParseForm(); err != nil {
		return nil, resperr.New(http.StatusBadRequest, "Invalid form")
	}
	fd := tripFDOf(r)
	f := r.PostForm
	lid := r.PathValue("lid")
	l := &models.TripLine{ID: idgen.New(), Source: models.TripByUser}
	if lid != "" {
		if l, err = lineOf(r, p); err != nil {
			return nil, err
		}
	}
	oldStop := l.StopID
	l.Kind, l.Label, l.Unit = models.TripLineKind(f.Get("kind")), f.Get("label"), models.TripUnit(f.Get("unit"))
	l.CategoryID = f.Get("category_id")
	if stop := f.Get("stop_id"); stop == "" || p.Stop(stop) != nil {
		l.StopID = stop
	}
	amount, err := parseFloatIfExists(f.Get("amount"))
	if err != nil {
		fd.Errors["amount"] = "Check the amount"
	}
	cur, err := h.repo.GetCurrency(ctx, f.Get("currency_id"))
	if err != nil {
		fd.Errors["currency_id"] = "Pick a currency"
	}
	l.Qty = nil
	if q := strings.TrimSpace(f.Get("qty")); q != "" {
		v, err := strconv.ParseFloat(q, 64)
		if err != nil {
			fd.Errors["qty"] = "Check the quantity"
		} else if v != p.Qty(l) {
			l.Qty = &v
		}
	}
	if !fd.HasErrors() {
		l.Override(amount, cur)
		tripProblem(fd, l.Validate())
	}
	if fd.HasErrors() {
		return h.tripLineDrawer(ctx, p, lid, fd, true)
	}
	if lid == "" {
		if len(p.Lines) >= models.MaxTripLines {
			return nil, resperr.New(http.StatusUnprocessableEntity, "A trip has at most 100 lines")
		}
		p.Lines = append(p.Lines, *l)
	}
	if err := h.repo.SaveTripPlan(ctx, p); err != nil {
		return nil, err
	}
	if lid != "" && oldStop != l.StopID {
		// Moved to another stop: both groups changed.
		return h.tripBody(w, ctx, p, "")
	}
	return h.tripGroupAnswer(w, ctx, p, l.StopID, true)
}

// tripGroupAnswer answers a line's change with its group's lines again
// (the drawer closed when from one), the summary out of band.
func (h Handler) tripGroupAnswer(w http.ResponseWriter, ctx context.Context, p *models.TripPlan, stopID string, drawer bool) (templ.Component, error) {
	d, err := h.tripData(ctx, p)
	if err != nil {
		return nil, err
	}
	if drawer {
		drawerSaved(w, "#"+views.TripGroupID(stopID), "outerHTML")
	}
	return joinComponents(views.TripGroup(d, stopID), views.TripSummaryOOB(d)), nil
}

// DeleteTripLine deletes the line (an estimate isn't made again).
func (h Handler) DeleteTripLine(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	l, err := lineOf(r, p)
	if err != nil {
		return nil, err
	}
	stopID := l.StopID
	p.DeleteLine(l.ID)
	if err := h.repo.SaveTripPlan(r.Context(), p); err != nil {
		return nil, err
	}
	return h.tripGroupAnswer(w, r.Context(), p, stopID, false)
}

// ResetTripLine puts the estimate back in a line the user changed.
func (h Handler) ResetTripLine(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	l, err := lineOf(r, p)
	if err != nil {
		return nil, err
	}
	cur, err := h.repo.GetCurrencyByString(ctx, l.SuggestedCurrency)
	if err != nil || !l.Reset(cur) {
		return nil, resperr.New(http.StatusUnprocessableEntity, "There's no estimate to put back")
	}
	if err := h.repo.SaveTripPlan(ctx, p); err != nil {
		return nil, err
	}
	return h.tripGroupAnswer(w, ctx, p, l.StopID, false)
}

// tripGuessTimeout bounds an estimate's AI call.
const tripGuessTimeout = 150 * time.Second

// EstimateTripPlan fills the plan: first the stops' daily costs from the
// user's spending and the places' prices (free), then, when the AI is on,
// what they can't price (tickets, lodging, fuel, visa…), within the user's
// monthly estimates; the same trip's estimate of the month is reused.
func (h Handler) EstimateTripPlan(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	filled, refs, err := h.fillTripFromPrices(ctx, p)
	if err != nil {
		return nil, err
	}
	notice := ""
	if h.tripGuess == nil {
		notice = "Daily costs worked out from your spending. AI estimates are off, add the rest by hand."
	} else if len(p.Stops) == 0 {
		notice = "Add a stop first."
	} else {
		e, msg, err := h.estimateTrip(ctx, p, filled, refs, r.FormValue("refresh") != "")
		if err != nil {
			return nil, err
		}
		notice = msg
		if e != nil {
			curs, err := h.tripStopCurrencies(ctx, p)
			if err != nil {
				return nil, err
			}
			p.ApplyEstimate(e, curs, time.Now(), idgen.New)
		}
	}
	if err := h.repo.SaveTripPlan(ctx, p); err != nil {
		return nil, err
	}
	l.Info("estimated trip plan", zap.String("id", p.ID), zap.Int("lines", len(p.Lines)))
	return h.tripBody(w, ctx, p, notice)
}

// tripStopCurrencies are the stops' local currencies (the plan's when
// unknown), the ones the AI's stop prices are in.
func (h Handler) tripStopCurrencies(ctx context.Context, p *models.TripPlan) (map[string]*models.Currency, error) {
	curs, err := h.repo.GetAllCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	byCode := map[string]*models.Currency{}
	for i := range curs {
		byCode[curs[i].String] = &curs[i]
	}
	out := map[string]*models.Currency{}
	for _, s := range p.Stops {
		out[s.ID] = &p.Currency
		if c, ok := countries.ByISO2(s.Country); ok {
			if cur, ok := byCode[c.Currency]; ok {
				out[s.ID] = cur
			}
		}
	}
	return out, nil
}

// tripGuessIn is what the AI estimates of the plan: the daily costs only of
// the stops the user's spending didn't price.
func (h Handler) tripGuessIn(ctx context.Context, p *models.TripPlan, filled map[string]bool, refs map[string]*colguess.Reference) (tripguess.In, error) {
	curs, err := h.tripStopCurrencies(ctx, p)
	if err != nil {
		return tripguess.In{}, err
	}
	place := func(city, code string) tripguess.Place {
		c, _ := countries.ByISO2(code)
		return tripguess.Place{City: city, Country: c.Name, Code: code}
	}
	in := tripguess.In{
		Origin:   place(p.OriginCity, p.OriginCountry),
		ReturnBy: p.ReturnBy, StartsOn: p.StartsOn, EndsOn: p.EndsOn,
		Adults: p.Adults, Children: p.Children, Rooms: p.Rooms, Style: p.Style,
		Currency: p.Currency.String,
	}
	if c, ok := countries.ByISO2(p.Nationality); ok {
		in.Nationality = c.Name
	}
	if p.Drives() && p.Vehicle != nil {
		v := *p.Vehicle
		in.Vehicle = &v
	}
	for _, s := range p.Stops {
		in.Stops = append(in.Stops, tripguess.Stop{
			Place: place(s.City, s.Country), Nights: s.Nights, By: s.By,
			Currency: curs[s.ID].String, Daily: !filled[s.ID], Ref: refs[s.ID],
		})
	}
	return in, nil
}

// estimateTrip is the AI's estimate of the plan (cached for the month),
// else a message for the user (nil, msg) of why there's none.
func (h Handler) estimateTrip(ctx context.Context, p *models.TripPlan, filled map[string]bool, refs map[string]*colguess.Reference, refresh bool) (*models.TripEstimate, string, error) {
	l := logger.FromCtx(ctx)
	in, err := h.tripGuessIn(ctx, p, filled, refs)
	if err != nil {
		return nil, "", err
	}
	key := in.Key(time.Now())
	tenantID, err := repository.TenantIDFromCtx(ctx)
	if err != nil {
		return nil, "", err
	}
	if !refresh {
		if e, err := h.repo.GetTripEstimate(ctx, key); err == nil && e != nil {
			if err := h.repo.RecordReceiptScan(ctx, models.ReceiptScan{TenantID: tenantID, Kind: models.ScanTripEstimate, Model: e.Model, OK: true, Cached: true}); err != nil {
				l.Error("recording a cached trip estimate", zap.Error(err))
			}
			return e, "", nil
		}
	}
	left, limit, err := h.repo.AICallsLeft(ctx, tenantID, models.ScanTripEstimate, h.ocrCfg.TripEstimatesPerMonth, time.Now())
	if err != nil {
		return nil, "", err
	}
	if left <= 0 {
		return nil, "You've had " + strconv.Itoa(limit) + " trips estimated this month, the most you can. It starts again on the 1st. The daily costs from your spending are in.", nil
	}

	callCtx, cancel := context.WithTimeout(ctx, tripGuessTimeout)
	defer cancel()
	started := time.Now()
	e, usage, callErr := h.tripGuess.Estimate(callCtx, in)
	took := time.Since(started)
	scan := models.ReceiptScan{
		TenantID:      tenantID,
		Kind:          models.ScanTripEstimate,
		Model:         h.tripGuess.Model(),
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
		l.Error("recording a trip estimate", zap.Error(err))
	}
	if callErr != nil {
		l.Error("estimating a trip", zap.Error(callErr), zap.Duration("took", took))
		return nil, "Couldn't estimate the trip right now, try again in a bit. The daily costs from your spending are in.", nil
	}
	if err := h.repo.SetTripEstimate(ctx, key, e); err != nil {
		l.Error("keeping a trip estimate", zap.Error(err))
	}
	l.Info("estimated a trip's prices", zap.Int("legs", len(e.Legs)), zap.Int("stops", len(e.Stops)), zap.Int("sources", len(e.Sources)),
		zap.Bool("searched", e.Searched), zap.Int("search_queries", usage.SearchQueries), zap.Duration("took", took))
	return e, "", nil
}

// CreateTripTag creates the tag tracking the trip: its name and days, its
// total the budget, tagging the transactions in its days.
func (h Handler) CreateTripTag(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	if p.TagID != "" {
		return nil, resperr.New(http.StatusUnprocessableEntity, "The trip has a tag already")
	}
	total := p.Totals().Total
	starts, ends := p.StartsOn, p.EndsOn
	t := &models.Tag{
		Name: p.Name, StartsOn: &starts, EndsOn: &ends, AutoTag: true,
		Note: "Planned in the trip planner: [" + p.Name + "](" + views.TripURL(p.ID) + ")",
	}
	if total > 0 {
		t.Budget, t.BudgetCurrency = &total, &p.Currency
	}
	if err := t.SanitizeAndValidate(h.sani, h.valid); err != nil {
		return h.tripBody(w, ctx, p, "Couldn't make the tag: "+respMsg(err))
	}
	err = h.repo.CreateTripTag(ctx, p, t)
	if errors.Is(err, repository.ErrTagTaken) {
		return h.tripBody(w, ctx, p, "A tag is named "+p.Name+" already: link it instead, or rename the trip.")
	}
	if err != nil {
		return nil, err
	}
	logger.FromCtx(ctx).Info("created trip tag", zap.String("id", p.ID), zap.String("tag_id", t.ID))
	return h.tripBody(w, ctx, p, "")
}

// LinkTripTag links the trip to a tag (tag_id, "" unlinks it).
func (h Handler) LinkTripTag(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	id := r.FormValue("tag_id")
	if id != "" {
		if _, err := h.repo.GetTag(ctx, id); err != nil {
			return nil, resperr.New(http.StatusNotFound, "Tag not found")
		}
	}
	p.TagID = id
	if err := h.repo.SaveTripPlan(ctx, p); err != nil {
		return nil, err
	}
	return h.tripBody(w, ctx, p, "")
}

// SetTripTagBudget sets the trip's tag's budget to the plan's total.
func (h Handler) SetTripTagBudget(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	if p.TagID == "" {
		return nil, resperr.New(http.StatusUnprocessableEntity, "The trip has no tag")
	}
	t, err := h.repo.GetTag(ctx, p.TagID)
	if err != nil {
		return nil, err
	}
	total := p.Totals().Total
	t.Budget, t.BudgetCurrency = &total, &p.Currency
	if total <= 0 {
		t.Budget, t.BudgetCurrency = nil, nil
	}
	if err := h.repo.SaveTag(ctx, t); err != nil {
		return nil, err
	}
	logger.FromCtx(ctx).Info("set trip tag budget", zap.String("id", p.ID), zap.String("tag_id", t.ID))
	return h.tripBody(w, ctx, p, "")
}

// CreateTripGoal creates a goal saving the trip's total by its first day:
// a deposit a month until then.
func (h Handler) CreateTripGoal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	p, err := h.tripOf(r)
	if err != nil {
		return nil, err
	}
	if p.GoalID != "" {
		return nil, resperr.New(http.StatusUnprocessableEntity, "The trip has a goal already")
	}
	total := p.Totals().Total
	if total <= 0 {
		return h.tripBody(w, ctx, p, "Plan some costs first.")
	}
	today := h.userToday(ctx)
	gl := &models.Goal{ID: idgen.New(), Name: p.Name, Price: total, Currency: p.Currency}
	if err := gl.SanitizeAndValidate(h.sani, h.valid); err != nil {
		return h.tripBody(w, ctx, p, "Couldn't make the goal: "+respMsg(err))
	}
	plan := &models.GoalPlan{Mode: models.GoalPlanSave, StartsOn: time.Now(), Months: p.GoalMonths(getClaims(ctx).MonthStart, today)}
	plan.Monthly = plan.Sized(total).Monthly
	gl.Plan = plan
	if err := h.repo.CreateTripGoal(ctx, p, gl); err != nil {
		return nil, err
	}
	logger.FromCtx(ctx).Info("created trip goal", zap.String("id", p.ID), zap.String("goal_id", gl.ID), zap.Int("months", plan.Months))
	return h.tripBody(w, ctx, p, "")
}

// SetTripGuess turns the trip estimates on (nil keeps them off).
func (h *Handler) SetTripGuess(e tripguess.Estimator) {
	h.tripGuess = e
}

// tripLacksCalc tells a line estimated from the user's spending lacks how
// it was worked out (made before lines kept it).
func tripLacksCalc(p *models.TripPlan) bool {
	for _, l := range p.Lines {
		if l.Source == models.TripByPrices && l.Calc == nil {
			return true
		}
	}
	return false
}
