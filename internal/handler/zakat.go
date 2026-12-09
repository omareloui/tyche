package handler

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/hijri"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// ZakatCalc is the zakat calculator: the user's wealth line by line, the
// nisab, what's due on the coming due day and the years locked and paid.
func (h Handler) ZakatCalc(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	b, err := h.repo.GetBalances(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.repo.GetZakatSettings(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.zakatData(ctx, s)
	if err != nil {
		return nil, err
	}
	return views.ZakatCalc(getClaims(ctx), b, d), nil
}

// SaveZakat saves the calculator's form (the settings and the lines kept or
// typed over) and answers the result.
func (h Handler) SaveZakat(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		return nil, resperr.New(http.StatusBadRequest, "Invalid form")
	}
	s, err := h.repo.GetZakatSettings(ctx)
	if err != nil {
		return nil, err
	}
	bad := readZakatForm(r.PostForm, &s)
	if err := h.repo.SaveZakatSettings(ctx, s); err != nil {
		return nil, err
	}
	d, err := h.zakatData(ctx, s)
	if err != nil {
		return nil, err
	}
	d.Error = bad
	return views.ZakatResultSwap(d), nil
}

// readZakatForm reads the form into s, telling the fields it couldn't read.
func readZakatForm(f url.Values, s *models.ZakatSettings) string {
	var bad []string
	s.Nisab = models.ParseNisabBasis(f.Get("nisab"))
	s.CategoryID = strings.TrimSpace(f.Get("category_id"))
	if v := strings.TrimSpace(f.Get("hawl")); v == "" {
		s.HawlMonth, s.HawlDay = 0, 0
	} else if day, ok := parseDay(v); ok {
		hd := hijri.FromGregorian(day)
		s.HawlMonth, s.HawlDay = hd.Month, hd.Day
	} else {
		bad = append(bad, "the due day")
	}

	p := &s.Prefs
	p.Rules = models.ZakatRules{
		DeductDebts:      f.Get("deduct_debts") != "",
		CountReceivables: f.Get("count_receivables") != "",
		IncludeHoldings:  f.Get("include_holdings") != "",
	}
	// The lines shown: the ones not checked are left out, the others' typed
	// amounts kept over the app's.
	shown := f["line"]
	kept := f["include"]
	p.Excluded = slices.DeleteFunc(p.Excluded, func(k string) bool { return slices.Contains(shown, k) })
	if p.Adjust == nil {
		p.Adjust = map[string]float64{}
	}
	for _, k := range shown {
		if !slices.Contains(kept, k) {
			p.Excluded = append(p.Excluded, k)
		}
		v := strings.TrimSpace(f.Get("adj." + k))
		if v == "" {
			delete(p.Adjust, k)
			continue
		}
		if a, ok := parseZakatAmount(v); ok {
			p.Adjust[k] = a
		} else {
			bad = append(bad, "an amount")
		}
	}
	for name, dst := range map[string]*float64{"extra_assets": &p.ExtraAssets, "extra_debts": &p.ExtraDebts} {
		v := strings.TrimSpace(f.Get(name))
		if v == "" {
			*dst = 0
		} else if a, ok := parseZakatAmount(v); ok {
			*dst = a
		} else {
			bad = append(bad, "an extra amount")
		}
	}
	if len(bad) == 0 {
		return ""
	}
	return "Check " + strings.Join(slices.Compact(bad), ", ") + "."
}

// parseZakatAmount reads a non-negative amount, 0 included.
func parseZakatAmount(s string) (float64, bool) {
	if strings.Trim(s, "0.,") == "" {
		return 0, true
	}
	v, ok := parseColAmount(s)
	return v, ok && v >= 0
}

// CreateZakatCategory makes the "Zakat" expense category and picks it for
// the payments.
func (h Handler) CreateZakatCategory(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	s, err := h.repo.GetZakatSettings(ctx)
	if err != nil {
		return nil, err
	}
	cats, err := h.repo.GetCategories(ctx)
	if err != nil {
		return nil, err
	}
	if c := zakatCategoryByName(cats); c != nil {
		s.CategoryID = c.ID
	} else {
		cat := &models.Category{
			ID:    idgen.New(),
			Name:  "Zakat",
			Color: models.GetRandomCategoryColor(),
			Kinds: []models.TxKind{models.ExpenseTxKind},
		}
		if err := h.repo.CreateCategory(ctx, cat); err != nil {
			return nil, err
		}
		s.CategoryID = cat.ID
	}
	if err := h.repo.SaveZakatSettings(ctx, s); err != nil {
		return nil, err
	}
	d, err := h.zakatData(ctx, s)
	if err != nil {
		return nil, err
	}
	return views.ZakatCategorySwap(d), nil
}

// LockZakatYear locks the year that fell due last: what it comes to now is
// what's owed for it.
func (h Handler) LockZakatYear(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	s, err := h.repo.GetZakatSettings(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.zakatData(ctx, s)
	if err != nil {
		return nil, err
	}
	if !d.CanLock {
		return nil, resperr.New(http.StatusConflict, "No year to lock: set the due day, or wait for it.")
	}
	y := &models.ZakatYear{
		ID:        idgen.New(),
		HijriYear: d.LastDueYear,
		DueOn:     d.LastDue,
		Currency:  d.Currency,
		Wealth:    d.Result.Wealth,
		Nisab:     d.Result.Nisab,
		Due:       d.Result.Due,
		Lines:     slices.DeleteFunc(slices.Clone(d.Lines), func(l models.ZakatLine) bool { return !l.Counts() }),
	}
	if err := h.repo.CreateZakatYear(ctx, y); err != nil {
		if errors.Is(err, repository.ErrZakatYearLocked) {
			return nil, resperr.New(http.StatusConflict, "That year is locked already.")
		}
		return nil, err
	}
	logger.FromCtx(ctx).Info("zakat year locked", zap.String("id", y.ID), zap.Int("lines", len(y.Lines)))
	if d, err = h.zakatData(ctx, s); err != nil {
		return nil, err
	}
	return views.ZakatResultSwap(d), nil
}

// DeleteZakatYear unlocks a year.
func (h Handler) DeleteZakatYear(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	if err := h.repo.DeleteZakatYear(ctx, r.PathValue("id")); err != nil {
		return nil, err
	}
	s, err := h.repo.GetZakatSettings(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.zakatData(ctx, s)
	if err != nil {
		return nil, err
	}
	return views.ZakatResultSwap(d), nil
}

// PayZakat records zakat paid: an expense of the zakat category out of the
// picked account.
func (h Handler) PayZakat(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	s, err := h.repo.GetZakatSettings(ctx)
	if err != nil {
		return nil, err
	}
	if s.CategoryID == "" {
		return nil, resperr.New(http.StatusBadRequest, "Pick the category zakat is recorded in first.")
	}
	cat, err := h.repo.GetCategory(ctx, s.CategoryID)
	if err != nil {
		return nil, resperr.New(http.StatusBadRequest, "Pick the category zakat is recorded in first.")
	}
	accs, err := h.repo.GetAccounts(ctx)
	if err != nil {
		return nil, err
	}
	accID := r.FormValue("account_id")
	i := slices.IndexFunc(accs, func(a models.Account) bool { return a.ID == accID && !a.IsArchive })
	if i < 0 {
		return nil, resperr.New(http.StatusBadRequest, "Pick the account it's paid from.")
	}
	amount, ok := parseColAmount(strings.TrimSpace(r.FormValue("amount")))
	if !ok || amount <= 0 {
		return nil, resperr.New(http.StatusBadRequest, "Type the amount paid.")
	}
	today := h.userToday(ctx)
	day := today
	if v := strings.TrimSpace(r.FormValue("day")); v != "" {
		if day, ok = parseDay(v); !ok {
			return nil, resperr.New(http.StatusBadRequest, "Check the day.")
		}
	}
	acc := accs[i]
	tx := &models.Transaction{
		ID:          idgen.New(),
		Kind:        models.ExpenseTxKind,
		Account:     acc,
		Amount:      acc.Currency.Round(amount),
		Category:    cat,
		Description: "Zakat",
		ScheduledTo: day,
		CreatedAt:   time.Now(),
	}
	if !day.After(today) {
		tx.FulfilledAt = tx.CreatedAt
	}
	if err := h.repo.CreateTransaction(ctx, tx, nil, nil); err != nil {
		return nil, err
	}
	logger.FromCtx(ctx).Info("zakat paid", zap.String("tx_id", tx.ID))
	d, err := h.zakatData(ctx, s)
	if err != nil {
		return nil, err
	}
	balances, err := h.repo.GetBalances(ctx)
	if err != nil {
		return nil, err
	}
	return joinComponents(views.ZakatResultSwap(d), views.BalanceOOB(balances, &d.Currency)), nil
}

func zakatCategoryByName(cats []models.Category) *models.Category {
	for i := range cats {
		if strings.EqualFold(strings.TrimSpace(cats[i].Name), "zakat") && cats[i].HasKind(models.ExpenseTxKind) {
			return &cats[i]
		}
	}
	return nil
}

// zakatData works the calculator out by the settings s.
func (h Handler) zakatData(ctx context.Context, s models.ZakatSettings) (*views.ZakatData, error) {
	claims := getClaims(ctx)
	def := claims.DefaultCurrency
	today := h.userToday(ctx)
	d := &views.ZakatData{Currency: def, Settings: s, Today: today, TodayHijri: hijri.FromGregorian(today)}

	accs, err := h.repo.GetAccounts(ctx)
	if err != nil {
		return nil, err
	}
	goals, err := h.repo.GetUnfulfilledGoals(ctx)
	if err != nil {
		return nil, err
	}
	owed, err := h.repo.GetZakatReceivables(ctx)
	if err != nil {
		return nil, err
	}
	loans, err := h.repo.GetZakatLoanDue(ctx, today.AddDate(1, 0, 0))
	if err != nil {
		return nil, err
	}
	d.Lines = zakatLines(def, accs, goals, owed, loans)
	models.ApplyZakatSettings(d.Lines, s)
	for i := range accs {
		if !accs[i].IsArchive && !accs[i].IsDeleted() {
			d.Accounts = append(d.Accounts, accs[i])
		}
	}

	gold, _ := models.Convert(1, &models.Currency{String: "XAU"}, def.String)
	silver, _ := models.Convert(1, &models.Currency{String: "XAG"}, def.String)
	if def.String == "XAU" || def.String == "XAG" {
		gold, silver = 0, 0
	}
	d.GoldOz, d.SilverOz = gold, silver
	res := models.ComputeZakat(d.Lines, s, gold, silver)
	d.Result = &res

	cats, err := h.repo.GetCategories(ctx)
	if err != nil {
		return nil, err
	}
	for i := range cats {
		if cats[i].HasKind(models.ExpenseTxKind) {
			d.Categories = append(d.Categories, cats[i])
		}
		if cats[i].ID == s.CategoryID {
			d.Category = &cats[i]
		}
	}
	if d.Category == nil {
		d.Settings.CategoryID = ""
		d.ZakatCategory = zakatCategoryByName(cats)
	}

	if !s.HasHawl() {
		return d, nil
	}
	// The coming due day (today's included) and the one before it.
	d.NextDue, d.NextDueYear = hijri.Next(today, s.HawlMonth, s.HawlDay)
	d.LastDueYear = d.NextDueYear - 1
	d.LastDue = hijri.Anniversary(d.LastDueYear, s.HawlMonth, s.HawlDay)
	if d.NextDue.Equal(today) {
		d.LastDue, d.LastDueYear = d.NextDue, d.NextDueYear
		d.NextDueYear++
		d.NextDue = hijri.Anniversary(d.NextDueYear, s.HawlMonth, s.HawlDay)
	}
	d.DaysLeft = int(d.NextDue.Sub(today).Hours() / 24)

	years, err := h.repo.GetZakatYears(ctx)
	if err != nil {
		return nil, err
	}
	d.CanLock = !slices.ContainsFunc(years, func(y models.ZakatYear) bool { return y.HijriYear == d.LastDueYear })
	d.LockLate = int(today.Sub(d.LastDue).Hours() / 24)

	// Zakat paid from the start of the oldest year tracked: the one locked
	// first, else the hawl running now.
	from := d.LastDue
	if len(years) > 0 && years[0].DueOn.Before(from) {
		from = years[0].DueOn
	}
	from = from.AddDate(0, 0, -354)
	if d.Category != nil {
		sums, err := h.repo.GetZakatPaid(ctx, d.Category.ID, from)
		if err != nil {
			return nil, err
		}
		for _, sm := range sums {
			if v, ok := models.Convert(sm.Total, &sm.Currency, def.String); ok {
				d.Paid += v
			}
		}
	}
	for i := range years {
		if years[i].Currency.String != def.String {
			if v, ok := models.Convert(years[i].Due, &years[i].Currency, def.String); ok {
				years[i].Due = v
			}
		}
	}
	d.Advance = models.ApplyZakatPayments(years, d.Paid)
	for i := range years {
		d.Owed += years[i].Left
	}
	slices.Reverse(years)
	d.Years = years
	return d, nil
}

// zakatLines are the lines the app knows of: the accounts and goals' money
// by what they hold, the debts due and the money owed to the user.
func zakatLines(def models.Currency, accs []models.Account, goals []models.Goal, owed, loans []repository.ZakatSum) []models.ZakatLine {
	var lines []models.ZakatLine
	add := func(key, label string, g models.ZakatGroup, cur models.Currency, native float64) {
		l := models.ZakatLine{Key: key, Label: label, Group: g, Currency: cur, Native: native}
		if v, ok := models.Convert(native, &cur, def.String); ok {
			l.AppValue = v
		} else {
			l.NoRate = true
		}
		l.Jewelry = g == models.ZakatMetals
		lines = append(lines, l)
	}
	held := func(cur models.Currency) models.ZakatGroup {
		switch {
		case cur.IsMetal():
			return models.ZakatMetals
		case cur.Kind == models.CurrencyKindCrypto:
			return models.ZakatHoldings
		}
		return models.ZakatCash
	}
	for _, a := range accs {
		if a.IsDeleted() || a.Amount == 0 {
			continue
		}
		key := "acc:" + a.ID
		switch a.Kind.Enum {
		case models.AccKindDebt, models.AccKindGamyaa:
			if a.Amount > 0 {
				add(key, a.Name, models.ZakatReceivables, a.Currency, a.Amount)
			} else {
				add(key, a.Name, models.ZakatDebts, a.Currency, -a.Amount)
			}
		default:
			if a.Amount < 0 {
				add(key, a.Name, models.ZakatDebts, a.Currency, -a.Amount)
			} else {
				add(key, a.Name, held(a.Currency), a.Currency, a.Amount)
			}
		}
	}
	for _, g := range goals {
		goalAccs := g.Holdings
		if g.Account != nil {
			goalAccs = append([]models.Account{*g.Account}, goalAccs...)
		}
		for _, a := range goalAccs {
			if a.Amount <= 0 || a.IsDeleted() {
				continue
			}
			add("acc:"+a.ID, "Goal: "+g.Name, held(a.Currency), a.Currency, a.Amount)
		}
	}
	for _, o := range owed {
		if o.Total > 0 {
			add("paybacks:"+o.Currency.String, "Paybacks pending", models.ZakatReceivables, o.Currency, o.Total)
		}
	}
	for _, o := range loans {
		if o.Total > 0 {
			add("loans:"+o.Currency.String, "Loan payments in the next year", models.ZakatDebts, o.Currency, o.Total)
		}
	}
	// Grouped in the groups' order, the biggest first.
	slices.SortStableFunc(lines, func(a, b models.ZakatLine) int {
		if ga, gb := slices.Index(models.ZakatGroups, a.Group), slices.Index(models.ZakatGroups, b.Group); ga != gb {
			return ga - gb
		}
		switch {
		case a.AppValue > b.AppValue:
			return -1
		case a.AppValue < b.AppValue:
			return 1
		}
		return 0
	})
	return lines
}
