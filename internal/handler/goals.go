package handler

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/numsutils"
	"github.com/omareloui/tyche/internal/slicesutils"
	"github.com/omareloui/tyche/web/views"
	"github.com/omareloui/tyche/web/views/components"
	"github.com/omareloui/tyche/web/views/form"
	"go.uber.org/zap"
)

func (h Handler) Goals(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	l := logger.FromCtx(r.Context())

	b, err := h.repo.GetBalances(r.Context())
	if err != nil {
		l.Error("fetching balances", zap.Error(err))
		return nil, err
	}
	l.Debug("fetched balances")

	curs, err := h.repo.GetCurrencies(r.Context())
	if err != nil {
		l.Error("fetching currencies", zap.Error(err))
		return nil, err
	}
	l.Debug("fetched balances")

	gls, err := h.repo.GetGoals(r.Context())
	if err != nil {
		l.Error("fetching goals", zap.Error(err))
		return nil, err
	}
	l.Info("fetched goals", zap.Int("count", len(gls)))

	cards, err := h.goalPlanCards(r, gls)
	if err != nil {
		return nil, err
	}

	items, err := h.repo.GetWishlistItems(r.Context())
	if err != nil {
		return nil, err
	}
	if err := h.resolveWishHolds(r.Context(), items, gls); err != nil {
		return nil, err
	}
	ws, err := h.repo.GetWorkSettings(r.Context())
	if err != nil {
		return nil, err
	}

	claims := getClaims(r.Context())
	// ?goal= opens the goal's details, e.g. when reloading the page.
	openID := r.URL.Query().Get(views.GoalDetailsParam)
	// ?wish= opens the wish's details, on the wishlist's tab.
	wishOpenID := r.URL.Query().Get(views.WishDetailsParam)
	// ?tab= is the open tab, the goals unless it's the wishlist.
	tab := views.GoalsTabGoals
	if r.URL.Query().Get("tab") == views.GoalsTabWishlist || wishOpenID != "" {
		tab = views.GoalsTabWishlist
	}

	wishes := views.GoalsWishes{
		Items: items,
		Work:  ws,
		FD:    mapWishlistItemToFD(dfltWishlistItem(&claims.DefaultCurrency), &errs.ValidationError{}),
	}
	return views.Goals(claims, b, h.mapGlToFD(dfltGoal(&claims.DefaultCurrency), &errs.ValidationError{}), gls, cards, curs, wishes, tab, openID, wishOpenID), nil
}

func (h Handler) Goal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}

	l := logger.FromCtx(r.Context())

	gl, err := h.repo.GetGoal(r.Context(), id)
	if err != nil {
		l.Error("fetching goal", zap.Error(err))
		return nil, err
	}
	l.Info("fetched goal")

	cards, err := h.goalPlanCards(r, []models.Goal{*gl})
	if err != nil {
		return nil, err
	}
	return views.Goal(gl, cards[gl.ID]), nil
}

// goalFrom is where the request's goal drawer was opened from:
// views.GoalFromDetails, or "" (the card).
func goalFrom(r *http.Request) string {
	if r.FormValue("from") == views.GoalFromDetails {
		return views.GoalFromDetails
	}
	return ""
}

// goalSaved closes a goal's saved drawer form, the answer replacing the
// card; opened from the goal's details, the answer is them again (see
// goalAnswer), in place of the form. Like every header, before writing the
// body.
func goalSaved(w http.ResponseWriter, r *http.Request, id string) {
	if goalFrom(r) != "" {
		w.Header().Set("HX-Retarget", "#"+components.DrawerSlot)
		w.Header().Set("HX-Reswap", "innerHTML")
		return
	}
	drawerSaved(w, "#"+views.GoalID(id), "outerHTML")
}

// goalAnswer answers a goal's saved drawer form: its card, or its details
// with the card out of band when opened from them.
func (h Handler) goalAnswer(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if goalFrom(r) == "" {
		return h.Goal(w, r)
	}
	gl, err := h.repo.GetGoal(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	cards, err := h.goalPlanCards(r, []models.Goal{*gl})
	if err != nil {
		return nil, err
	}
	if err := renderToBody(w, r, views.GoalCardOOB(gl, cards[gl.ID])); err != nil {
		return nil, err
	}
	return h.GoalDetails(w, r)
}

// GoalDetails is the goal in full, in a drawer: its progress, actions, plan
// (where it leads, the saving schedule, the loan) and history.
func (h Handler) GoalDetails(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}
	gl, err := h.repo.GetGoal(r.Context(), id)
	if err != nil {
		return nil, err
	}
	cards, err := h.goalPlanCards(r, []models.Goal{*gl})
	if err != nil {
		return nil, err
	}
	paces, err := h.repo.GetGoalPaces(r.Context(), []models.Goal{*gl})
	if err != nil {
		return nil, err
	}
	accs, err := h.repo.GetAccounts(r.Context())
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(accs))
	for _, a := range accs {
		names[a.ID] = a.Name
	}
	return views.GoalDetails(gl, cards[gl.ID], paces[gl.ID], names), nil
}

func (h Handler) CreateGoal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	l := logger.FromCtx(r.Context())

	gl, err := h.mapFDToGoal(r)
	if err != nil {
		l.Error("parsing form to goal", zap.Error(err))
		return nil, err
	}

	gl.ID = idgen.New()
	gl.CreatedAt = time.Now()

	curs, err := h.repo.GetAllCurrencies(r.Context())
	if err != nil {
		l.Error("fetching currencies", zap.Error(err))
		return nil, err
	}
	l.Debug("fetched balances")

	shownCurs := slicesutils.Filter(curs, func(cur models.Currency) bool { return cur.IsShown })

	claims := getClaims(r.Context())
	renderForm := func(valerr *errs.ValidationError) templ.Component {
		return views.CreateGoalForm(h.mapGlToFD(gl, valerr), shownCurs, &claims.DefaultCurrency)
	}

	if err := gl.SanitizeAndValidate(h.sani, h.valid); err != nil {
		var valerr errs.ValidationError
		if errors.As(err, &valerr) {
			l.Error("create goal validation", zap.Error(valerr), zap.Any("errors", valerr.Errors))
			return renderForm(&valerr), nil
		}
		l.Error("sanitizing goal", zap.Error(err))
		return nil, err
	}

	if err = h.repo.CreateGoal(r.Context(), gl); err != nil {
		var valerr *errs.ValidationError
		if errors.As(err, &valerr) {
			return renderForm(valerr), nil
		}
		l.Error("creating goal", zap.Error(err))
		return nil, err
	}
	l.Info("created goal", zap.String("id", gl.ID))
	drawerCreated(w)

	if gl, err = h.repo.GetGoal(r.Context(), gl.ID); err != nil {
		return nil, err
	}
	if err = renderToBody(w, r, views.GoalOOB(gl, nil)); err != nil {
		l.Error("rendering OOB to body", zap.Error(err))
		return nil, err
	}
	l.Debug("rendered goal")

	if err = h.renderGoalsSummaryOOB(w, r); err != nil {
		return nil, err
	}

	return views.CreateGoalForm(h.mapGlToFD(dfltGoal(&claims.DefaultCurrency), &errs.ValidationError{}), shownCurs, &claims.DefaultCurrency), nil
}

func (h Handler) GetEditGoal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}

	l := logger.FromCtx(r.Context())

	curs, err := h.repo.GetCurrencies(r.Context())
	if err != nil {
		l.Error("fetching currencies", zap.Error(err))
		return nil, err
	}
	l.Debug("fetched balances")

	gl, err := h.repo.GetGoal(r.Context(), id)
	if err != nil {
		l.Error("fetching goal", zap.Error(err))
		return nil, err
	}
	l.Info("fetched goal")

	claims := getClaims(r.Context())
	fd := h.mapGlToFD(gl, &errs.ValidationError{})
	fd.From = goalFrom(r)
	return views.EditGoal(id, fd, curs, &claims.DefaultCurrency), nil
}

func (h Handler) EditGoal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}

	l := logger.FromCtx(r.Context())

	gl, err := h.mapFDToGoal(r)
	if err != nil {
		l.Error("parsing form to goal", zap.Error(err))
		return nil, err
	}

	gl.ID = id

	curs, err := h.repo.GetAllCurrencies(r.Context())
	if err != nil {
		l.Error("fetching currencies for updating goal", zap.Error(err))
		return nil, err
	}
	shownCurs := slicesutils.Filter(curs, func(cur models.Currency) bool { return cur.IsShown })

	if cur := slicesutils.Find(curs, func(cur models.Currency) bool { return cur.ID == gl.Currency.ID }); cur != nil {
		gl.Currency = *cur
	}

	claims := getClaims(r.Context())
	renderForm := func(valerr *errs.ValidationError) templ.Component {
		fd := h.mapGlToFD(gl, valerr)
		fd.From = goalFrom(r)
		return views.EditGoalForm(id, fd, shownCurs, &claims.DefaultCurrency)
	}

	if err := gl.SanitizeAndValidate(h.sani, h.valid); err != nil {
		var valerr errs.ValidationError
		if errors.As(err, &valerr) {
			l.Error("update goal validation", zap.Error(valerr), zap.Any("errors", valerr.Errors))
			return renderForm(&valerr), nil
		}
		l.Error("sanitizing goal", zap.Error(err))
		return nil, err
	}

	if err = h.repo.UpdateGoal(r.Context(), gl); err != nil {
		var valerr *errs.ValidationError
		if errors.As(err, &valerr) {
			return renderForm(valerr), nil
		}
		l.Error("updating goal", zap.Error(err))
		return nil, err
	}
	l.Info("updated goal", zap.String("id", gl.ID))
	goalSaved(w, r, id)

	if err := h.renderGoalsSummaryOOB(w, r); err != nil {
		return nil, err
	}

	return h.goalAnswer(w, r)
}

// goalMoneyDir reads which way money moves in a goal's money form.
func goalMoneyDir(r *http.Request) views.GoalMoneyDir {
	switch d := views.GoalMoneyDir(r.FormValue("dir")); d {
	case views.GoalWithdraw, views.GoalDeleteMove:
		return d
	}
	return views.GoalDeposit
}

// goalMoneyAccounts are the accounts money can move between with a goal.
func goalMoneyAccounts(accs []models.Account) []models.Account {
	return slicesutils.Filter(accs, func(a models.Account) bool {
		return !a.IsArchive && a.Kind.Enum != models.AccKindDebt && a.Kind.Enum != models.AccKindGamyaa
	})
}

// goalAndAccounts is the goal of the request's id with the accounts its money
// can move from or to.
func (h Handler) goalAndAccounts(r *http.Request) (*models.Goal, []models.Account, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, nil, errs.ErrInvalidID
	}
	gl, err := h.repo.GetGoal(r.Context(), id)
	if err != nil {
		return nil, nil, err
	}
	accs, err := h.repo.GetAccounts(r.Context())
	if err != nil {
		return nil, nil, err
	}
	return gl, goalMoneyAccounts(accs), nil
}

// GetGoalMoneyForm is the drawer putting money in the goal (deposit) or
// taking some out (withdraw).
func (h Handler) GetGoalMoneyForm(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	gl, accs, err := h.goalAndAccounts(r)
	if err != nil {
		return nil, err
	}
	dir := goalMoneyDir(r)
	fd := &views.GoalMoneyFD{From: goalFrom(r), ScheduledTo: form.FDInput{Value: time.Now().Format(time.DateOnly)}}
	if a := defaultGoalAccount(accs); a != nil {
		fd.AccountID.Value = a.ID
	}
	if dir == views.GoalDeposit {
		goalMoneyPrefill(r, gl, accs, fd)
	}
	if dir == views.GoalWithdraw {
		src := goalWithdrawSource(gl, "")
		fd.HoldingID.Value = src.ID
		// The account of the holding's currency, if any.
		if a := slicesutils.Find(accs, func(a models.Account) bool { return a.Currency.String == src.Currency.String }); a != nil && src.ID != gl.Account.ID {
			fd.AccountID.Value = a.ID
		}
		fd.Amount.Value = formatFloatIfNonZero(src.Amount)
		fd.OtherAmount.Value = goalOtherAmount(&src.Currency, accs, fd.AccountID.Value, src.Amount)
	}
	return views.GoalMoneyForm(gl, dir, fd, accs), nil
}

// goalWithdrawSource is the goal's account a withdraw takes from: the one of
// id, else its own with money, else the first with money, else its own.
func goalWithdrawSource(gl *models.Goal, id string) *models.Account {
	if a := gl.AccountByID(id); a != nil {
		return a
	}
	if funded := gl.Funded(); len(funded) > 0 {
		return gl.AccountByID(funded[0].ID)
	}
	return gl.Account
}

// goalMoneyPrefill fills the deposit form from the query (a plan's next
// deposit): the account and the amount the goal receives (goal_amount, in
// its currency), in the account's currency.
func goalMoneyPrefill(r *http.Request, gl *models.Goal, accs []models.Account, fd *views.GoalMoneyFD) {
	q := r.URL.Query()
	if id := q.Get("account_id"); slicesutils.Find(accs, func(a models.Account) bool { return a.ID == id }) != nil {
		fd.AccountID.Value = id
	}
	amount, err := parseFloatIfExists(q.Get("goal_amount"))
	if err != nil || amount <= 0 {
		return
	}
	fd.Amount.Value = formatFloatIfNonZero(amount)
	a := slicesutils.Find(accs, func(a models.Account) bool { return a.ID == fd.AccountID.Value })
	if a == nil || a.Currency.String == gl.Currency.String {
		return
	}
	if rate := gl.Currency.FxRate(a.Currency.String); rate > 0 {
		fd.Amount.Value = formatFloatIfNonZero(models.RoundCents(amount * rate))
	}
}

func defaultGoalAccount(accs []models.Account) *models.Account {
	if a := slicesutils.Find(accs, func(a models.Account) bool { return a.IsDefault }); a != nil {
		return a
	}
	if len(accs) > 0 {
		return &accs[0]
	}
	return nil
}

// goalOtherAmount is amount (of from) converted to the currency of the
// account of accID (formatted for the form), "" when there's no rate or no
// conversion.
func goalOtherAmount(from *models.Currency, accs []models.Account, accID string, amount float64) string {
	a := slicesutils.Find(accs, func(a models.Account) bool { return a.ID == accID })
	if a == nil || a.Currency.String == from.String || amount == 0 {
		return ""
	}
	rate := from.FxRate(a.Currency.String)
	if rate == 0 {
		return ""
	}
	return formatFloatIfNonZero(numsutils.Round(amount * rate))
}

// GoalMoneyInputs renders the money form's amounts again for the picked
// accounts (so currencies).
func (h Handler) GoalMoneyInputs(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	gl, accs, err := h.goalAndAccounts(r)
	if err != nil {
		return nil, err
	}
	dir := goalMoneyDir(r)
	fd := &views.GoalMoneyFD{
		Amount:      form.FDInput{Value: r.FormValue("amount")},
		AccountID:   form.FDInput{Value: r.FormValue("account_id")},
		HoldingID:   form.FDInput{Value: r.FormValue("holding_id")},
		OtherAmount: form.FDInput{Value: r.FormValue("to_amount")},
	}
	switch dir {
	case views.GoalWithdraw:
		src := goalWithdrawSource(gl, fd.HoldingID.Value)
		fd.HoldingID.Value = src.ID
		trigger := r.Header.Get("HX-Trigger-Name")
		if trigger == "holding_id" {
			fd.Amount.Value = formatFloatIfNonZero(src.Amount)
		}
		if trigger == "amount" || trigger == "account_id" || trigger == "holding_id" || fd.OtherAmount.Value == "" {
			amt, _ := parseFloatIfExists(fd.Amount.Value)
			fd.OtherAmount.Value = goalOtherAmount(&src.Currency, accs, fd.AccountID.Value, amt)
		}
	case views.GoalDeleteMove:
		if funded := gl.Funded(); len(funded) == 1 {
			fd.OtherAmount.Value = goalOtherAmount(&funded[0].Currency, accs, fd.AccountID.Value, funded[0].Amount)
		}
	}
	return views.GoalMoneyInputs(gl, dir, fd, accs), nil
}

// goalMoneyTx builds the transfer of a goal's money form: from the account
// to the goal (deposit, its account of the same currency set by
// Repository.DepositToGoal) or from one of the goal's accounts to the
// account (withdraw). It answers the form's errors, if any.
func (h Handler) goalMoneyTx(r *http.Request, gl *models.Goal, accs []models.Account, dir views.GoalMoneyDir) (*models.Transaction, *views.GoalMoneyFD) {
	fd := &views.GoalMoneyFD{
		From:        goalFrom(r),
		Amount:      form.FDInput{Value: r.FormValue("amount")},
		AccountID:   form.FDInput{Value: r.FormValue("account_id")},
		HoldingID:   form.FDInput{Value: r.FormValue("holding_id")},
		OtherAmount: form.FDInput{Value: r.FormValue("to_amount")},
		ScheduledTo: form.FDInput{Value: r.FormValue("scheduled_to")},
	}
	failed := false
	fail := func(in *form.FDInput, msg string) {
		in.Error = msg
		failed = true
	}

	amount, err := parseFloatIfExists(fd.Amount.Value)
	if err != nil || amount <= 0 {
		fail(&fd.Amount, "Value has to be more than 0")
	}

	acc := slicesutils.Find(accs, func(a models.Account) bool { return a.ID == fd.AccountID.Value })
	if acc == nil {
		fail(&fd.AccountID, "This field is required")
	}

	var src *models.Account
	otherAmount := amount
	day := time.Now()
	if dir == views.GoalDeposit {
		if day, err = parseDateOnlyIfExists(fd.ScheduledTo.Value); err != nil || day.IsZero() {
			fail(&fd.ScheduledTo, "This field is required")
		}
	} else {
		src = goalWithdrawSource(gl, fd.HoldingID.Value)
		fd.HoldingID.Value = src.ID
		if amount > numsutils.Round(src.Amount) {
			fail(&fd.Amount, errs.ValidationField{Tag: "gt_goal_balance", Param: src.Currency.Format(src.Amount)}.String())
		}
		if acc != nil && acc.Currency.String != src.Currency.String {
			otherAmount, err = parseFloatIfExists(fd.OtherAmount.Value)
			if err != nil || otherAmount <= 0 {
				fail(&fd.OtherAmount, "Value has to be more than 0")
			}
		}
	}

	if failed {
		return nil, fd
	}

	tx := &models.Transaction{
		ID:          idgen.New(),
		Kind:        models.TransferTxKind,
		Account:     *acc,
		Amount:      amount,
		ToAmount:    otherAmount,
		Description: gl.Name,
		ScheduledTo: day,
		CreatedAt:   time.Now(),
	}
	if dir != views.GoalDeposit {
		tx.Account, tx.ToAccount = *src, acc
	}
	// A withdraw is now, a deposit on the picked day.
	if dir != views.GoalDeposit || !tx.ScheduledTo.After(h.userToday(r.Context())) {
		tx.FulfilledAt = tx.CreatedAt
	}
	return tx, nil
}

// goalDeleteTxs are the transfers moving what's left in each of the goal's
// accounts to the picked account before deleting it: the amount the form
// says when a single account of another currency has money, else at today's
// rate. It answers the form's errors, if any.
func goalDeleteTxs(r *http.Request, gl *models.Goal, accs []models.Account) ([]models.Transaction, *views.GoalMoneyFD) {
	fd := &views.GoalMoneyFD{
		AccountID:   form.FDInput{Value: r.FormValue("account_id")},
		OtherAmount: form.FDInput{Value: r.FormValue("to_amount")},
	}
	acc := slicesutils.Find(accs, func(a models.Account) bool { return a.ID == fd.AccountID.Value })
	if acc == nil {
		fd.AccountID.Error = "This field is required"
		return nil, fd
	}
	funded := gl.Funded()
	var txs []models.Transaction
	for _, src := range funded {
		to := src.Amount
		if src.Currency.String != acc.Currency.String {
			if len(funded) == 1 {
				amt, err := parseFloatIfExists(fd.OtherAmount.Value)
				if err != nil || amt <= 0 {
					fd.OtherAmount.Error = "Value has to be more than 0"
					return nil, fd
				}
				to = amt
			} else if rate := src.Currency.FxRate(acc.Currency.String); rate > 0 {
				to = models.RoundCents(src.Amount * rate)
			} else {
				fd.AccountID.Error = "No exchange rate from " + strings.ToUpper(src.Currency.String) + ": withdraw it first"
				return nil, fd
			}
		}
		now := time.Now()
		txs = append(txs, models.Transaction{
			ID: idgen.New(), Kind: models.TransferTxKind,
			Account: src, ToAccount: acc, Amount: src.Amount, ToAmount: to,
			Description: gl.Name, ScheduledTo: now, FulfilledAt: now, CreatedAt: now,
		})
	}
	return txs, nil
}

// MoveGoalMoney puts money in the goal or takes some out, a transfer
// between an account and the goal's.
func (h Handler) MoveGoalMoney(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	l := logger.FromCtx(r.Context())

	gl, accs, err := h.goalAndAccounts(r)
	if err != nil {
		return nil, err
	}
	dir := goalMoneyDir(r)
	if dir == views.GoalDeleteMove {
		return nil, errs.ErrInvalidID
	}

	tx, fd := h.goalMoneyTx(r, gl, accs, dir)
	if fd != nil {
		return views.GoalMoneyFormFields(gl, dir, fd, accs), nil
	}

	if dir == views.GoalDeposit {
		err = h.repo.DepositToGoal(r.Context(), gl, tx)
	} else {
		err = h.repo.CreateTransaction(r.Context(), tx, nil, nil)
	}
	if err != nil {
		l.Error("moving goal money", zap.String("id", tx.ID), zap.String("goal", gl.ID), zap.Error(err))
		return nil, err
	}
	goalSaved(w, r, gl.ID)

	if !tx.FulfilledAt.IsZero() {
		if err := h.getAndRenderBalancesOOB(w, r); err != nil {
			return nil, err
		}
	}
	if err := h.renderGoalsSummaryOOB(w, r); err != nil {
		return nil, err
	}
	return h.goalAnswer(w, r)
}

// goalBuyDeps are the expense categories and the counterparties for the
// goal's purchase.
func (h Handler) goalBuyDeps(r *http.Request) ([]models.Category, []models.Counterparty, error) {
	cats, err := h.repo.GetCategories(r.Context())
	if err != nil {
		return nil, nil, err
	}
	cps, err := h.repo.GetCounterparties(r.Context())
	if err != nil {
		return nil, nil, err
	}
	cats = slicesutils.Filter(cats, func(c models.Category) bool { return slices.Contains(c.Kinds, models.ExpenseTxKind) })
	return cats, cps, nil
}

// GetGoalFulfillForm is the drawer recording the goal's purchase.
func (h Handler) GetGoalFulfillForm(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	gl, accs, err := h.goalAndAccounts(r)
	if err != nil {
		return nil, err
	}
	cats, cps, err := h.goalBuyDeps(r)
	if err != nil {
		return nil, err
	}
	fd := &views.GoalBuyFD{
		Amount:      form.FDInput{Value: formatFloatIfNonZero(numsutils.Round(min(gl.Balance(), gl.Price)))},
		Description: form.FDInput{Value: gl.Name},
		ScheduledTo: form.FDInput{Value: time.Now().Format(time.DateOnly)},
		Conversions: goalConversionInputs(r, gl, true),
	}
	loan := goalLoan(gl)
	if loan != nil {
		// The loan pays the rest: the goal pays what's due on the day.
		fd.Amount.Value = formatFloatIfNonZero(numsutils.Round(min(gl.Balance(), loan.PaidOnDay())))
		fd.ScheduleLoan.Value = "on"
		if a := defaultGoalAccount(accs); a != nil {
			fd.LoanAccountID.Value = a.ID
		}
	}
	return views.GoalBuyForm(gl, fd, cats, cps, loan, accs), nil
}

// goalConversionInputs are the buy form's amounts of the goal's holdings
// with money once converted to its currency (convert_<account id>), at
// today's rate when prefill.
func goalConversionInputs(r *http.Request, gl *models.Goal, prefill bool) map[string]*form.FDInput {
	res := map[string]*form.FDInput{}
	for _, h := range gl.Holdings {
		if numsutils.Round(h.Amount) <= 0 {
			continue
		}
		in := &form.FDInput{Value: r.FormValue("convert_" + h.ID)}
		if prefill {
			in.Value = formatFloatIfNonZero(numsutils.Round(gl.ValueOf(h.Amount, &h.Currency)))
		}
		res[h.ID] = in
	}
	return res
}

// goalConversions are the transfers converting the goal's holdings to its
// currency before buying it (the buy form's amounts), with what they bring
// in. Failing, the inputs hold the errors.
func goalConversions(gl *models.Goal, ins map[string]*form.FDInput, day time.Time) ([]models.Transaction, float64, bool) {
	var txs []models.Transaction
	var total float64
	ok := true
	for _, h := range gl.Holdings {
		in := ins[h.ID]
		if in == nil {
			continue
		}
		amt, err := parseFloatIfExists(in.Value)
		if err != nil || amt <= 0 {
			in.Error, ok = "Value has to be more than 0", false
			continue
		}
		total += amt
		txs = append(txs, models.Transaction{
			ID: idgen.New(), Kind: models.TransferTxKind,
			Account: h, ToAccount: gl.Account, Amount: h.Amount, ToAmount: amt,
			Description: gl.Name, ScheduledTo: day, FulfilledAt: time.Now(), CreatedAt: time.Now(),
		})
	}
	return txs, total, ok
}

// goalLoan is the loan of the goal's plan, nil without one.
func goalLoan(gl *models.Goal) *models.InstallmentSchedule {
	loan, err := gl.Plan.LoanSchedule(gl.Price)
	if err != nil {
		return nil
	}
	return loan
}

// FulfillGoal records buying the goal, an expense out of its account, and
// marks it achieved.
func (h Handler) FulfillGoal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	l := logger.FromCtx(r.Context())
	gl, accs, err := h.goalAndAccounts(r)
	if err != nil {
		return nil, err
	}
	id := gl.ID
	if !gl.FulfilledAt.IsZero() {
		return h.Goal(w, r)
	}
	cats, cps, err := h.goalBuyDeps(r)
	if err != nil {
		return nil, err
	}

	fd := &views.GoalBuyFD{
		Amount:         form.FDInput{Value: r.FormValue("amount")},
		CategoryID:     form.FDInput{Value: r.FormValue("category_id")},
		CounterpartyID: form.FDInput{Value: r.FormValue("counterparty_id")},
		Description:    form.FDInput{Value: r.FormValue("description")},
		ScheduledTo:    form.FDInput{Value: r.FormValue("scheduled_to")},
		ScheduleLoan:   form.FDInput{Value: r.FormValue("schedule_loan")},
		LoanAccountID:  form.FDInput{Value: r.FormValue("loan_account_id")},
		Conversions:    goalConversionInputs(r, gl, false),
	}
	loan := goalLoan(gl)
	withLoan := loan != nil && parseBoolean(fd.ScheduleLoan.Value)
	var loanAcc *models.Account
	failed := false
	if withLoan {
		if loanAcc = slicesutils.Find(accs, func(a models.Account) bool { return a.ID == fd.LoanAccountID.Value }); loanAcc == nil {
			fd.LoanAccountID.Error, failed = "This field is required", true
		}
	}
	day, dayErr := parseDateOnlyIfExists(fd.ScheduledTo.Value)
	conversions, converted, ok := goalConversions(gl, fd.Conversions, day)
	failed = failed || !ok
	// What it holds once its holdings are converted.
	balance := gl.Account.Amount + converted
	amount, err := parseFloatIfExists(fd.Amount.Value)
	switch {
	// A loan with nothing down needs no purchase out of the goal.
	case withLoan && err == nil && amount == 0:
	case err != nil || amount <= 0:
		fd.Amount.Error, failed = "Value has to be more than 0", true
	case ok && amount > numsutils.Round(balance):
		fd.Amount.Error, failed = errs.ValidationField{Tag: "gt_goal_balance", Param: gl.Currency.Format(balance)}.String(), true
	}
	switch {
	case dayErr != nil || day.IsZero():
		fd.ScheduledTo.Error, failed = "This field is required", true
	case day.After(h.userToday(r.Context())):
		fd.ScheduledTo.Error, failed = errs.ValidationField{Tag: "future_date"}.String(), true
	}
	if failed {
		return views.GoalBuyFormFields(gl, fd, cats, cps, loan, accs), nil
	}

	purchase := &models.Transaction{
		ID:          idgen.New(),
		Kind:        models.ExpenseTxKind,
		Account:     *gl.Account,
		Amount:      amount,
		Description: fd.Description.Value,
		ScheduledTo: day,
		FulfilledAt: time.Now(),
		CreatedAt:   time.Now(),
	}
	if c := slicesutils.Find(cats, func(c models.Category) bool { return c.ID == fd.CategoryID.Value }); c != nil {
		purchase.Category = c
	}
	if cp := slicesutils.Find(cps, func(c models.Counterparty) bool { return c.ID == fd.CounterpartyID.Value }); cp != nil {
		purchase.Counterparty = cp
		applyCounterpartyDefaultCategory(purchase, cps)
	}

	var loanTxs []models.Transaction
	if withLoan {
		tmpl := &models.Transaction{Account: *loanAcc, Kind: models.ExpenseTxKind, Category: purchase.Category, Counterparty: purchase.Counterparty}
		rate := 1.0
		if loanAcc.Currency.String != gl.Currency.String {
			if rate = gl.Currency.FxRate(loanAcc.Currency.String); rate == 0 {
				rate = 1
			}
		}
		name := fd.Description.Value
		if name == "" {
			name = gl.Name
		}
		loanTxs = planPaymentTxs(name, loan, tmpl, day, 0, rate)
	}
	if amount == 0 {
		purchase = nil
	}

	if err := h.repo.FulfillGoal(r.Context(), gl, conversions, purchase, loanTxs); err != nil {
		l.Error("fulfilling goal", zap.Error(err))
		return nil, err
	}
	// The card moves to the achieved section.
	drawerSaved(w, "#"+views.GoalID(id), "outerHTML")
	return h.moveGoal(w, r, id)
}

// UnfulfillGoal undoes buying the goal: its purchase is deleted and the
// money goes back in it.
func (h Handler) UnfulfillGoal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}
	gl, err := h.repo.GetGoal(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if err := h.repo.UnfulfillGoal(r.Context(), gl); err != nil {
		return nil, err
	}
	return h.moveGoal(w, r, id)
}

// moveGoal moves the goal's card to its section after (un)fulfilling it.
// The card itself gets removed by the empty response.
func (h Handler) moveGoal(w http.ResponseWriter, r *http.Request, id string) (templ.Component, error) {
	gl, err := h.repo.GetGoal(r.Context(), id)
	if err != nil {
		return nil, err
	}
	cards, err := h.goalPlanCards(r, []models.Goal{*gl})
	if err != nil {
		return nil, err
	}
	if err := renderToBody(w, r, views.GoalOOB(gl, cards[gl.ID])); err != nil {
		return nil, err
	}
	if err := h.renderGoalsSummaryOOB(w, r); err != nil {
		return nil, err
	}
	return nil, nil
}

func (h Handler) renderGoalsSummaryOOB(w http.ResponseWriter, r *http.Request) error {
	gls, err := h.repo.GetGoals(r.Context())
	if err != nil {
		logger.FromCtx(r.Context()).Error("fetching goals for summary", zap.Error(err))
		return err
	}
	claims := getClaims(r.Context())
	return renderToBody(w, r, views.GoalsSummaryOOB(gls, &claims.DefaultCurrency))
}

// GetGoalDeleteForm is the drawer deleting a goal with money left in it,
// moving the money to an account first.
func (h Handler) GetGoalDeleteForm(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	gl, accs, err := h.goalAndAccounts(r)
	if err != nil {
		return nil, err
	}
	fd := &views.GoalMoneyFD{}
	funded := gl.Funded()
	if len(funded) > 0 {
		// The account of the money's currency, if any.
		if a := slicesutils.Find(accs, func(a models.Account) bool { return a.Currency.String == funded[0].Currency.String }); a != nil {
			fd.AccountID.Value = a.ID
		}
	}
	if fd.AccountID.Value == "" {
		if a := defaultGoalAccount(accs); a != nil {
			fd.AccountID.Value = a.ID
		}
	}
	if len(funded) == 1 {
		fd.OtherAmount.Value = goalOtherAmount(&funded[0].Currency, accs, fd.AccountID.Value, funded[0].Amount)
	}
	return views.GoalMoneyForm(gl, views.GoalDeleteMove, fd, accs), nil
}

// DeleteGoal deletes the goal, moving what's left in it to the picked
// account. Its accounts are kept (deleted) for their transactions' history.
func (h Handler) DeleteGoal(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	l := logger.FromCtx(r.Context())

	gl, accs, err := h.goalAndAccounts(r)
	if err != nil {
		return nil, err
	}

	var moves []models.Transaction
	if len(gl.Funded()) > 0 {
		var fd *views.GoalMoneyFD
		if moves, fd = goalDeleteTxs(r, gl, accs); fd != nil {
			return views.GoalMoneyFormFields(gl, views.GoalDeleteMove, fd, accs), nil
		}
	}

	if err := h.repo.DeleteGoal(r.Context(), gl, moves); err != nil {
		l.Error("deleting goal", zap.Error(err), zap.String("id", gl.ID))
		return nil, err
	}
	l.Info("deleted goal", zap.String("id", gl.ID))

	if len(moves) > 0 {
		drawerSaved(w, "#"+views.GoalID(gl.ID), "outerHTML")
		if err := h.getAndRenderBalancesOOB(w, r); err != nil {
			return nil, err
		}
	}
	if err := h.renderGoalsSummaryOOB(w, r); err != nil {
		return nil, err
	}

	return nil, nil
}

func (h Handler) mapGlToFD(gl *models.Goal, err *errs.ValidationError) *views.GoalFD {
	return &views.GoalFD{
		Name: form.FDInput{Value: gl.Name, Error: err.Errors.MsgFor("Name")},
		AmountFD: &form.AmountFD{
			Amount:     form.FDInput{Value: formatFloatIfNonZero(gl.Price), Error: err.Errors.MsgFor("Price")},
			CurrencyID: form.FDInput{Value: gl.Currency.ID, Error: err.Errors.MsgFor("Currency.ID")},
		},
	}
}

func (h Handler) mapFDToGoal(r *http.Request) (*models.Goal, error) {
	if err := r.ParseForm(); err != nil {
		return nil, err
	}

	amt, err := parseFloatIfExists(r.FormValue("amount"))
	if err != nil {
		return nil, err
	}

	return &models.Goal{
		Name:     r.FormValue("name"),
		Price:    amt,
		Currency: models.Currency{ID: r.FormValue("currency_id")},
	}, nil
}

func dfltGoal(dfltCur *models.Currency) *models.Goal {
	return &models.Goal{Currency: *dfltCur}
}
