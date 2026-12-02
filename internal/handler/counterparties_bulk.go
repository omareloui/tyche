package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"github.com/omareloui/tyche/web/views/form"
	"go.uber.org/zap"
)

// cpCardsOOB moves the counterparties' cards to their lists out of band
// (removed, then added on top of the list they're in now) and removes the
// cards of gone, the ones of ids no longer there.
func (h Handler) cpCardsOOB(ctx context.Context, changed, gone []string) (templ.Component, error) {
	var comps []templ.Component
	for _, id := range gone {
		comps = append(comps, views.CounterpartyDeleteOOB(id))
	}
	for _, id := range changed {
		cp, err := h.repo.GetCounterparty(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			comps = append(comps, views.CounterpartyDeleteOOB(id))
			continue
		}
		if err != nil {
			return nil, err
		}
		comps = append(comps, views.CounterpartyDeleteOOB(id), views.CounterpartyOOB(cp))
	}
	return joinComponents(comps...), nil
}

// DeleteCounterparties deletes the selected counterparties (bulkIDs) after
// the undo delay.
func (h Handler) DeleteCounterparties(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return nil, err
	}
	l := logger.FromCtx(r.Context())
	for _, id := range ids {
		if err := h.repo.DeleteCounterparty(r.Context(), id); err != nil {
			l.Error("deleting counterparty", zap.Error(err), zap.String("id", id))
			return nil, err
		}
	}
	l.Info("deleted counterparties", zap.Int("count", len(ids)))
	oob, err := h.cpCardsOOB(r.Context(), nil, ids)
	if err != nil {
		return nil, err
	}
	return bulkDeleted(w, hxEvents{views.CounterpartiesChangedEvent: map[string]any{}}, nil, "", oob)
}

// CounterpartiesBulkPicker is the selection bar's picker of the selected
// counterparties' default category, a label to add, or the one to merge
// them into (views.CounterpartiesBulkPicker).
func (h Handler) CounterpartiesBulkPicker(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	field := r.PathValue("field")
	if !slices.Contains([]string{views.CpPickCategory, views.CpPickLabel, views.CpPickMerge}, field) {
		return nil, resperr.New(http.StatusNotFound, "Unknown field.")
	}
	ids, err := bulkIDs(r)
	if err != nil {
		return bulkNotice(w, respMsg(err))
	}
	switch field {
	case views.CpPickCategory:
		cats, err := h.repo.GetCategories(r.Context())
		if err != nil {
			return nil, err
		}
		cats = slices.DeleteFunc(cats, func(c models.Category) bool {
			return !slices.Contains(c.Kinds, models.ExpenseTxKind.CategoryKind())
		})
		return views.CounterpartiesBulkPicker(field, cats, nil, nil), nil
	case views.CpPickLabel:
		labels, err := h.counterpartyLabels(r)
		if err != nil {
			return nil, err
		}
		return views.CounterpartiesBulkPicker(field, nil, labels, nil), nil
	}
	cps, err := h.repo.GetCounterparties(r.Context())
	if err != nil {
		return nil, err
	}
	cps = slices.DeleteFunc(cps, func(c models.Counterparty) bool { return slices.Contains(ids, c.ID) || c.IsArchived })
	return views.CounterpartiesBulkPicker(field, nil, nil, cps), nil
}

// CounterpartyBulkLabelOption answers the bulk label picker's create
// (form.Combobox's CreateURL): the label typed, checked once saved.
func (h Handler) CounterpartyBulkLabelOption(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" || strings.Contains(name, ",") {
		return nil, resperr.New(http.StatusUnprocessableEntity, "Type one label.")
	}
	return form.ComboOptionItem(form.ComboOption{Value: name, Label: name}, false), nil
}

// BulkEditCounterparties archives (archived=1) or unarchives (0) the
// selected counterparties, sets the merchants' default category
// (default_category_id, an expense one; none = remove it), adds a label
// (add_label), merges them into one (into_id) or detects the merchants'
// logos again (redetect_icon); the cards move to their lists out of band.
func (h Handler) BulkEditCounterparties(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return bulkNotice(w, respMsg(err))
	}
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	f := r.PostForm
	updated, skipped := 0, 0
	var changed, gone []string
	ev := hxEvents{views.CounterpartiesChangedEvent: map[string]any{}}

	switch {
	case f.Has("into_id"):
		into := f.Get("into_id")
		if _, err := h.repo.GetCounterparty(ctx, into); err != nil {
			return bulkNotice(w, "Counterparty not found.")
		}
		for _, id := range ids {
			if id == into {
				continue
			}
			if _, err := h.repo.MergeCounterparties(ctx, id, into); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					skipped++
					continue
				}
				l.Error("merging counterparties", zap.Error(err), zap.String("from", id))
				return nil, err
			}
			gone = append(gone, id)
			updated++
		}
		changed = []string{into}
		l.Info("merged counterparties", zap.Int("count", updated), zap.String("into", into))
	case f.Has("archived"):
		archived := f.Get("archived") == "1"
		for _, id := range ids {
			if err := h.repo.SetCounterpartyArchived(ctx, id, archived); err != nil {
				l.Error("archiving counterparty", zap.Error(err), zap.String("id", id))
				return nil, err
			}
			changed = append(changed, id)
		}
		l.Info("archived counterparties", zap.Int("count", len(ids)), zap.Bool("archived", archived))
		ev.doneMsg(bulkArchivedMsg(len(ids), archived, "counterparty", "counterparties"))
	case f.Has("default_category_id"):
		catID := f.Get("default_category_id")
		if catID == models.TxFilterNone {
			catID = ""
		}
		cat, ok, err := h.pickedCategory(ctx, catID, models.ExpenseTxKind)
		if err != nil {
			return nil, err
		}
		if !ok {
			return bulkNotice(w, "A default category is an expense one.")
		}
		catID = ""
		if cat != nil {
			catID = cat.ID
		}
		for _, id := range ids {
			cp, err := h.repo.GetCounterparty(ctx, id)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			// Only merchants have a default category.
			if !cp.IsMerchant {
				skipped++
				continue
			}
			if err := h.repo.SetCounterpartyDefaultCategory(ctx, id, catID); err != nil {
				l.Error("setting counterparty default category", zap.Error(err), zap.String("id", id))
				return nil, err
			}
			changed = append(changed, id)
			updated++
		}
		l.Info("set counterparties default category", zap.Int("count", updated), zap.Int("skipped", skipped))
	case f.Has("add_label"):
		add := strings.TrimSpace(f.Get("add_label"))
		if add == "" {
			return bulkNotice(w, "Type a label.")
		}
		inUse, err := h.counterpartyLabels(r)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			cp, err := h.repo.GetCounterparty(ctx, id)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			cp.Labels = models.MatchLabelCasing(append(slices.Clone(cp.Labels), add), inUse)
			if valerr := h.valid.Validate(cp); valerr != nil && labelsError(valerr) != "" {
				skipped++
				continue
			}
			if err := h.repo.SetCounterpartyLabels(ctx, id, cp.Labels); err != nil {
				l.Error("setting counterparty labels", zap.Error(err), zap.String("id", id))
				return nil, err
			}
			changed = append(changed, id)
			updated++
		}
		l.Info("added counterparties label", zap.Int("count", updated), zap.Int("skipped", skipped))
	case f.Has("redetect_icon"):
		// Detected icons change no list: the cards are replaced in place.
		var cards []templ.Component
		for _, id := range ids {
			cp, err := h.repo.GetCounterparty(ctx, id)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			// Only merchants get a brand icon.
			if !cp.IsMerchant {
				skipped++
				continue
			}
			found, err := h.redetectCounterpartyIcon(ctx, cp)
			if err != nil {
				l.Error("redetecting counterparty icon", zap.Error(err), zap.String("id", id))
				return nil, err
			}
			if !found {
				skipped++
				continue
			}
			cards = append(cards, views.CounterpartyReplaceOOB(cp))
			updated++
		}
		l.Info("redetected counterparties icons", zap.Int("count", updated), zap.Int("skipped", skipped))
		ev.doneMsg(bulkRedetectedMsg(updated, skipped))
		return bulkAnswer(w, ev, joinComponents(cards...))
	default:
		return bulkNotice(w, errBulkNoChange.Message)
	}
	if _, ok := ev[bulkDoneEvent]; !ok {
		ev.done(updated, skipped)
	}
	oob, err := h.cpCardsOOB(ctx, changed, gone)
	if err != nil {
		return nil, err
	}
	return bulkAnswer(w, ev, oob)
}

// bulkRedetectedMsg tells how many of the selected merchants got a logo
// detected, and how many matched none (or aren't merchants).
func bulkRedetectedMsg(found, none int) string {
	msg := "No logo found"
	switch found {
	case 0:
	case 1:
		msg = "Found 1 logo"
	default:
		msg = "Found " + strconv.Itoa(found) + " logos"
	}
	if found > 0 && none > 0 {
		msg += ", " + strconv.Itoa(none) + " without one"
	}
	return msg
}
