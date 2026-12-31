package handler

import (
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// subErrs are the refusals of moving lines in and out of sub transactions
// the user is told as they are.
var subErrs = []error{
	models.ErrSubNotAllowed, models.ErrSubNoPick, models.ErrSubBadPick, models.ErrSubUnits,
	models.ErrSubEmpty, models.ErrSubExceeds, models.ErrSubLines, models.ErrSubInto,
	models.ErrSubCurrency, models.ErrSubFollows, models.ErrSubParent, models.ErrSubRescan,
}

// subRefusal is err as told to the user, "" when it's not one of subErrs.
func subRefusal(err error) string {
	for _, e := range subErrs {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return ""
}

// subbableTx is the path's transaction, a 422 when no line can move out of
// it.
func (h Handler) subbableTx(r *http.Request) (*models.Transaction, error) {
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}
	tx, err := h.repo.GetTransaction(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, resperr.New(http.StatusNotFound, "Transaction not found")
	}
	if err != nil {
		return nil, err
	}
	if !tx.CanHaveSubs() {
		return nil, resperr.New(http.StatusUnprocessableEntity, models.ErrSubNotAllowed.Error())
	}
	return tx, nil
}

// parseSubPicks reads the picked lines (pick, their ids) and how many units
// of each (units_<id>, all of them when missing).
func parseSubPicks(r *http.Request, tx *models.Transaction) []models.SubPick {
	var picks []models.SubPick
	for _, id := range r.Form["pick"] {
		id = strings.TrimSpace(id)
		if id == "" || slices.ContainsFunc(picks, func(p models.SubPick) bool { return p.LineID == id }) {
			continue
		}
		p := models.SubPick{LineID: id}
		if v := strings.TrimSpace(r.FormValue("units_" + id)); v != "" {
			u, err := strconv.ParseFloat(v, 64)
			if err != nil {
				u = -1 // refused by MoveLines
			}
			p.Units = u
		}
		picks = append(picks, p)
	}
	return picks
}

// subInto is the sub transaction of tx the lines go into (into), nil for a
// new one.
func subInto(r *http.Request, tx *models.Transaction) (*models.Transaction, error) {
	into := strings.TrimSpace(r.FormValue("into"))
	if into == "" || into == views.SubIntoNew {
		return nil, nil
	}
	for i := range tx.Subs {
		if tx.Subs[i].ID == into {
			return &tx.Subs[i], nil
		}
	}
	return nil, models.ErrSubInto
}

// subPreview works out what moving the picked lines does, as saving will.
func subPreview(tx *models.Transaction, into *models.Transaction, picks []models.SubPick) *views.SubPreview {
	acc := &tx.Account.Currency
	cur := models.TxItemsCurrency(tx.Items, acc)
	p := &views.SubPreview{Cur: cur, Acc: acc}
	if len(picks) == 0 {
		return p
	}
	var intoItems []models.TxItem
	if into != nil {
		intoItems = into.Items
	}
	np, ns, err := models.MoveLines(tx.Items, intoItems, picks, cur)
	if err != nil {
		p.Error = err.Error()
		return p
	}
	var others [][]models.TxItem
	for i := range tx.Subs {
		if into == nil || tx.Subs[i].ID != into.ID {
			others = append(others, tx.Subs[i].Items)
		}
	}
	rate := models.PurchaseRate(np, append(slices.Clone(others), ns), tx.Amount, acc)
	p.Lines = ns
	p.Amount = models.SubAmount(ns, rate, acc)
	othersTotal := 0.0
	for _, o := range others {
		othersTotal += models.SubAmount(o, rate, acc)
	}
	p.Left = acc.Round(tx.Amount - tx.Reimbursed - othersTotal - p.Amount)
	switch {
	case p.Amount <= 0:
		p.Error = models.ErrSubEmpty.Error()
	case p.Left < -0.005:
		p.Error = models.ErrSubExceeds.Error()
	}
	return p
}

// subPanel is the "Move items out" panel, in the open details drawer or a
// drawer of its own.
func (h Handler) subPanel(r *http.Request, tx *models.Transaction, fd views.SubMoveFD) (templ.Component, error) {
	ctx := r.Context()
	cats, err := h.repo.GetCategories(ctx)
	if err != nil {
		return nil, err
	}
	cps, err := h.repo.GetCounterparties(ctx)
	if err != nil {
		return nil, err
	}
	into, err := subInto(r, tx)
	if err != nil {
		into = nil
	}
	if fd.Preview == nil {
		fd.Preview = subPreview(tx, into, parseSubPicks(r, tx))
	}
	if r.Header.Get("HX-Target") == txDetailsPanel {
		return views.SubMovePanel(tx, cats, cps, fd), nil
	}
	return views.SubMoveDrawer(tx, cats, cps, fd), nil
}

// GetSubMove opens the panel moving lines of the path's expense out to a
// sub transaction (into one of them with ?into=).
func (h Handler) GetSubMove(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	tx, err := h.subbableTx(r)
	if err != nil {
		return nil, err
	}
	fd := views.NewSubMoveFD(tx)
	if into := r.URL.Query().Get("into"); into != "" {
		fd.Into = into
	}
	return h.subPanel(r, tx, fd)
}

// PreviewSubMove answers what moving the picked lines makes.
func (h Handler) PreviewSubMove(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	tx, err := h.subbableTx(r)
	if err != nil {
		return nil, err
	}
	if err := r.ParseForm(); err != nil {
		return nil, resperr.New(http.StatusBadRequest, "Invalid form")
	}
	into, err := subInto(r, tx)
	if err != nil {
		return views.SubMovePreviewBody(&views.SubPreview{Error: err.Error(), Acc: &tx.Account.Currency, Cur: &tx.Account.Currency}), nil
	}
	return views.SubMovePreviewBody(subPreview(tx, into, parseSubPicks(r, tx))), nil
}

// CreateSub moves the picked lines (pick, units_<id>) of the path's expense
// into a new sub transaction (category_id, counterparty_id, description,
// for_person) or into one of its own (into), answering its details with the
// list out of band; refused, the panel again with why.
func (h Handler) CreateSub(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	tx, err := h.subbableTx(r)
	if err != nil {
		return nil, err
	}
	if err := r.ParseForm(); err != nil {
		return nil, resperr.New(http.StatusBadRequest, "Invalid form")
	}
	fd := views.SubMoveFD{
		Into:           strings.TrimSpace(r.FormValue("into")),
		CategoryID:     strings.TrimSpace(r.FormValue("category_id")),
		CounterpartyID: strings.TrimSpace(r.FormValue("counterparty_id")),
		Description:    strings.TrimSpace(r.FormValue("description")),
		ForPerson:      strings.TrimSpace(r.FormValue("for_person")),
	}
	refuse := func(msg string) (templ.Component, error) {
		fd.Error = msg
		return h.subPanel(r, tx, fd)
	}

	into, err := subInto(r, tx)
	if err != nil {
		return refuse(err.Error())
	}
	picks := parseSubPicks(r, tx)
	if p := subPreview(tx, into, picks); p.Error != "" || len(picks) == 0 {
		if len(picks) == 0 {
			return refuse(models.ErrSubNoPick.Error())
		}
		fd.Preview = p
		return refuse(p.Error)
	}

	var f repository.SubFields
	if into == nil {
		if f, err = h.subFields(r, &fd); err != nil {
			if msg := subRefusal(err); msg != "" {
				return refuse(msg)
			}
			var re *resperr.RespError
			if errors.As(err, &re) {
				return refuse(re.Message)
			}
			return nil, err
		}
	}
	intoID := ""
	if into != nil {
		intoID = into.ID
	}
	subID, err := h.repo.CreateSubTransaction(ctx, tx.ID, intoID, picks, f)
	if err != nil {
		if msg := subRefusal(err); msg != "" {
			return refuse(msg)
		}
		l.Error("moving lines to a sub transaction", zap.Error(err))
		return nil, err
	}
	l.Info("moved lines to a sub transaction", zap.String("sub_id", subID), zap.Int("lines", len(picks)))

	// The purchase as it was (its subs with it), and the sub made or added to.
	if err := h.txListChangedOOB(w, r, []*models.Transaction{tx}, tx.ID, subID); err != nil {
		return nil, err
	}
	d, err := h.txDetails(ctx, tx.ID)
	if err != nil {
		return nil, err
	}
	return views.TxDetailsPanel(d, &getClaims(ctx).DefaultCurrency), nil
}

// subFields reads a new sub transaction's fields of the form.
func (h Handler) subFields(r *http.Request, fd *views.SubMoveFD) (repository.SubFields, error) {
	ctx := r.Context()
	f := repository.SubFields{Description: fd.Description}
	if len([]rune(f.Description)) > 500 {
		return f, resperr.New(http.StatusUnprocessableEntity, "The description is too long.")
	}
	if fd.CategoryID != "" {
		cats, err := h.repo.GetCategories(ctx)
		if err != nil {
			return f, err
		}
		i := slices.IndexFunc(cats, func(c models.Category) bool { return c.ID == fd.CategoryID })
		if i < 0 || !slices.Contains(cats[i].Kinds, models.ExpenseTxKind.CategoryKind()) {
			return f, resperr.New(http.StatusUnprocessableEntity, "Pick an expense category.")
		}
		f.Category = &cats[i]
	}
	if fd.CounterpartyID != "" {
		cp, err := h.repo.GetCounterparty(ctx, fd.CounterpartyID)
		if err != nil {
			return f, resperr.New(http.StatusUnprocessableEntity, "Pick a counterparty from the list.")
		}
		f.Counterparty = cp
		if f.Category == nil {
			f.Category = cp.DefaultCategoryFor(models.ExpenseTxKind)
		}
	}
	switch fd.ForPerson {
	case "", views.ForOthersMe:
	case views.ForOthersSomeone:
		f.ForOthers = true
	default:
		cp, err := h.repo.GetCounterparty(ctx, fd.ForPerson)
		if err != nil || cp.IsMerchant {
			return f, resperr.New(http.StatusUnprocessableEntity, "Pick who it's for from the list.")
		}
		f.ForOthers, f.ForPerson = true, cp
	}
	return f, nil
}

// MoveSubLineBack moves a sub transaction's item line back to its purchase,
// answering the sub's details (its parent's once it has no item left) with
// the list out of band.
func (h Handler) MoveSubLineBack(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	id, itemID := r.PathValue("id"), r.PathValue("itemID")
	if id == "" || itemID == "" {
		return nil, errs.ErrInvalidID
	}
	// The sub (dropped once it has no line left), and its purchase.
	before, err := h.txSnapshots(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, resperr.New(http.StatusNotFound, "Transaction not found")
	}
	if err != nil {
		return nil, err
	}
	parentID, gone, err := h.repo.MoveSubLinesBack(ctx, id, []string{itemID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, resperr.New(http.StatusNotFound, "Transaction not found")
	}
	if err != nil {
		if msg := subRefusal(err); msg != "" {
			return nil, resperr.New(http.StatusUnprocessableEntity, msg)
		}
		logger.FromCtx(ctx).Error("moving a line back", zap.Error(err))
		return nil, err
	}
	if err := h.txListChangedOOB(w, r, before, id, parentID); err != nil {
		return nil, err
	}
	show := id
	if gone {
		show = parentID
	}
	d, err := h.txDetails(ctx, show)
	if err != nil {
		return nil, err
	}
	return views.TxDetailsPanel(d, &getClaims(ctx).DefaultCurrency), nil
}

// getEditSub is a sub transaction's edit form: what's its own only.
func (h Handler) getEditSub(r *http.Request, tx *models.Transaction) (templ.Component, error) {
	cats, err := h.repo.GetCategories(r.Context())
	if err != nil {
		return nil, err
	}
	cps, err := h.repo.GetCounterparties(r.Context())
	if err != nil {
		return nil, err
	}
	fd := views.SubEditFDOf(tx, h.tagSuggestions(r.Context()))
	from := txEditFrom(r)
	if r.Header.Get("HX-Target") == txDetailsPanel {
		from = views.TxEditFromDetails
		return views.SubEditPanel(tx, fd, cats, cps, from), nil
	}
	return views.SubEditDrawer(tx, fd, cats, cps), nil
}

// editSub saves a sub transaction's edit form: its category, counterparty,
// description and tags (the rest is its parent's or its lines').
func (h Handler) editSub(w http.ResponseWriter, r *http.Request, old *models.Transaction) (templ.Component, error) {
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	sfd := views.SubMoveFD{
		CategoryID:     strings.TrimSpace(r.FormValue("category_id")),
		CounterpartyID: strings.TrimSpace(r.FormValue("counterparty_id")),
		Description:    strings.TrimSpace(r.FormValue("description")),
	}
	fd := views.SubEditFD{
		CategoryID: sfd.CategoryID, CounterpartyID: sfd.CounterpartyID, Description: sfd.Description,
		Tags: r.FormValue("tags"), TagSuggestions: h.tagSuggestions(ctx),
	}
	answer := func() (templ.Component, error) {
		cats, err := h.repo.GetCategories(ctx)
		if err != nil {
			return nil, err
		}
		cps, err := h.repo.GetCounterparties(ctx)
		if err != nil {
			return nil, err
		}
		return views.SubEditPanel(old, fd, cats, cps, txEditFrom(r)), nil
	}
	f, err := h.subFields(r, &sfd)
	if err != nil {
		var re *resperr.RespError
		if errors.As(err, &re) {
			fd.Error = re.Message
			return answer()
		}
		return nil, err
	}

	tx := *old
	tx.Category, tx.Counterparty, tx.Description = f.Category, f.Counterparty, f.Description
	tx.Tags = parseTxTags(r)
	if err := h.repo.UpdateTransaction(ctx, old, &tx); err != nil {
		var valerr *errs.ValidationError
		if errors.As(err, &valerr) || subRefusal(err) != "" {
			fd.Error = err.Error()
			if msg := subRefusal(err); msg != "" {
				fd.Error = msg
			}
			return answer()
		}
		l.Error("updating sub transaction", zap.Error(err))
		return nil, err
	}
	l.Info("updated sub transaction")

	d, err := h.txDetails(ctx, old.ID)
	if err != nil {
		return nil, err
	}
	addHXTrigger(w, drawerSavedEvent)
	if err := h.txListChangedOOB(w, r, []*models.Transaction{old}, old.ID); err != nil {
		return nil, err
	}
	return views.TxDetailsPanel(d, &getClaims(ctx).DefaultCurrency), nil
}
