package handler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/parceltrack"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"github.com/omareloui/tyche/web/views/components"
	"github.com/omareloui/tyche/web/views/form"
	"go.uber.org/zap"
)

const (
	// shipmentTxCandidates is how many expenses the transaction picker offers.
	shipmentTxCandidates = 30
	// checkTimeout bounds a check the user waits for: the carrier's turn
	// (parceltrack.DefaultGap) and its answer.
	checkTimeout = 40 * time.Second
)

var errShipmentsOff = resperr.New(http.StatusNotFound, "Package tracking is off")

// shipmentsOn is a 404 when tracking is off.
func (h Handler) shipmentsOn() error {
	if h.parcels == nil {
		return errShipmentsOff
	}
	return nil
}

func (h Handler) carriers() []parceltrack.Carrier {
	return h.parcels.Tracker.Carriers()
}

func (h Handler) shipmentsData(ctx context.Context) (*views.ShipmentsData, error) {
	ss, err := h.repo.GetShipments(ctx, repository.ShipmentFilter{})
	if err != nil {
		return nil, err
	}
	d := &views.ShipmentsData{}
	for _, s := range ss {
		switch {
		case s.IsArchived():
			d.Archived = append(d.Archived, s)
		case s.Status().Final():
			d.Done = append(d.Done, s)
		default:
			d.Active = append(d.Active, s)
		}
	}
	return d, nil
}

// watch keeps the parcels of the shipments on their way checked: the user
// still looks at them.
func (h Handler) watch(ctx context.Context, ss ...models.Shipment) {
	var refs []parceltrack.Ref
	for i := range ss {
		if ss[i].InTransit() {
			refs = append(refs, ss[i].Ref())
		}
	}
	if err := h.parcels.Watch(ctx, refs...); err != nil {
		logger.FromCtx(ctx).Error("watching parcels", zap.Error(err))
	}
}

// Shipments is the shipments page: the parcels tracked, on their way first.
func (h Handler) Shipments(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	ctx := r.Context()
	b, err := h.repo.GetBalances(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.shipmentsData(ctx)
	if err != nil {
		return nil, err
	}
	h.watch(ctx, d.Active...)
	openID := r.URL.Query().Get(views.ShipmentDetailsParam)
	return views.Shipments(getClaims(ctx), b, h.newShipmentFD(), h.carriers(), d, openID), nil
}

// ShipmentsList is the shipments' cards alone (views.ShipmentsChangedEvent).
func (h Handler) ShipmentsList(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	d, err := h.shipmentsData(r.Context())
	if err != nil {
		return nil, err
	}
	return views.ShipmentsList(d), nil
}

// shipmentOf is the path's shipment, 404 when gone.
func (h Handler) shipmentOf(r *http.Request) (*models.Shipment, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}
	s, err := h.repo.GetShipment(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, resperr.New(http.StatusNotFound, "Shipment not found")
	}
	return s, err
}

// ShipmentDetails is the shipment in full, in a drawer.
func (h Handler) ShipmentDetails(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	s, err := h.shipmentOf(r)
	if err != nil {
		return nil, err
	}
	h.watch(r.Context(), *s)
	return views.ShipmentDetails(s), nil
}

// shipmentAnswer answers a shipment's action from its details with them
// again, in the drawer, its card out of band, with ev's events (nil: none).
func (h Handler) shipmentAnswer(w http.ResponseWriter, r *http.Request, id string, ev hxEvents) (templ.Component, error) {
	w.Header().Set("HX-Retarget", "#"+components.DrawerSlot)
	w.Header().Set("HX-Reswap", "innerHTML")
	if len(ev) > 0 {
		ev.set(w)
	}
	s, err := h.repo.GetShipment(r.Context(), id)
	if err != nil {
		return nil, err
	}
	oob, err := h.shipmentChangedOOB(r, id, true)
	if err != nil {
		return nil, err
	}
	return joinComponents(views.ShipmentDetails(s), oob), nil
}

// shipmentChangedOOB moves the shipment's card to its place out of band
// (removing it first when existed; only removing it when deleted), with the
// sections' counts, when on the shipments page.
func (h Handler) shipmentChangedOOB(r *http.Request, id string, existed bool) (templ.Component, error) {
	if !onPage(r, "/shipments") {
		return templ.NopComponent, nil
	}
	d, err := h.shipmentsData(r.Context())
	if err != nil {
		return nil, err
	}
	return views.ShipmentChangedOOB(d, id, existed), nil
}

func (h Handler) newShipmentFD() *views.ShipmentFD {
	fd := &views.ShipmentFD{}
	if cs := h.carriers(); len(cs) > 0 {
		fd.Carrier.Value = cs[0].Key
	}
	return fd
}

// createShipment tracks the form's parcel, checking it once right away;
// fd tells what's wrong with the form, nil when created.
func (h Handler) createShipment(r *http.Request, txID string) (*models.Shipment, *views.ShipmentFD, error) {
	ctx := r.Context()
	s := &models.Shipment{
		Number:        r.FormValue("number"),
		Carrier:       r.FormValue("carrier"),
		Label:         r.FormValue("label"),
		TransactionID: cmpOr(txID, r.FormValue("transaction_id")),
	}
	fd := h.newShipmentFD()
	fd.Number.Value, fd.Label.Value, fd.TransactionID.Value = s.Number, s.Label, s.TransactionID
	if s.Carrier != "" {
		fd.Carrier.Value = s.Carrier
	}
	s.Carrier = fd.Carrier.Value
	if !h.parcels.Tracker.Has(s.Carrier) {
		fd.Carrier.Error = "Pick a carrier."
		return nil, fd, nil
	}
	if err := s.SanitizeAndValidate(h.sani, h.valid); err != nil {
		var valerr errs.ValidationError
		switch {
		case errors.Is(err, models.ErrShipmentNumber):
			fd.Number.Error = "A tracking number is 5 to 50 letters, digits or dashes."
			return nil, fd, nil
		case errors.As(err, &valerr):
			fd.Label.Error = valerr.Errors.MsgFor("Label")
			return nil, fd, nil
		}
		return nil, nil, err
	}
	if s.TransactionID != "" {
		if _, err := h.shipmentTx(r, s.TransactionID); err != nil {
			return nil, nil, err
		}
	}
	err := h.repo.CreateShipment(ctx, s)
	if errors.Is(err, repository.ErrShipmentTaken) {
		fd.Number.Error = "You track this number already."
		return nil, fd, nil
	}
	if err != nil {
		return nil, nil, err
	}
	l := logger.FromCtx(ctx).With(zap.String("shipment_id", s.ID), zap.String("carrier", s.Carrier))
	l.Info("created shipment")
	if err := h.parcels.Watch(ctx, s.Ref()); err != nil {
		l.Error("watching the parcel", zap.Error(err))
		return s, nil, nil
	}
	// Checked once so the user sees where it is; the job takes it from there.
	cctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	if p, err := h.parcels.Check(cctx, s.Ref()); err != nil {
		l.Warn("first check of the parcel failed", zap.Error(err))
	} else if p != nil {
		l.Info("checked the parcel", zap.String("status", string(p.Status)))
	}
	return s, nil, nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// CreateShipment tracks a new parcel from the page's create form, answering
// the fresh form (its card out of band).
func (h Handler) CreateShipment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	s, fd, err := h.createShipment(r, "")
	if err != nil {
		return nil, err
	}
	if fd != nil {
		return views.CreateShipmentForm(fd, h.carriers()), nil
	}
	oob, err := h.shipmentChangedOOB(r, s.ID, false)
	if err != nil {
		return nil, err
	}
	drawerCreated(w)
	return joinComponents(views.CreateShipmentForm(h.newShipmentFD(), h.carriers()), oob), nil
}

// GetEditShipment is the shipment's edit form, in a drawer.
func (h Handler) GetEditShipment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	s, err := h.shipmentOf(r)
	if err != nil {
		return nil, err
	}
	fd := h.newShipmentFD()
	fd.Label.Value = s.Label
	return views.EditShipment(s.ID, fd, h.carriers()), nil
}

// EditShipment saves the shipment's label, answering its details.
func (h Handler) EditShipment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	s, err := h.shipmentOf(r)
	if err != nil {
		return nil, err
	}
	s.Label = r.FormValue("label")
	if err := s.SanitizeAndValidate(h.sani, h.valid); err != nil {
		var valerr errs.ValidationError
		if errors.As(err, &valerr) {
			fd := h.newShipmentFD()
			fd.Label = form.FDInput{Value: s.Label, Error: valerr.Errors.MsgFor("Label")}
			return views.EditShipmentForm(s.ID, fd, h.carriers()), nil
		}
		return nil, err
	}
	if err := h.repo.UpdateShipment(r.Context(), s); err != nil {
		return nil, err
	}
	logger.FromCtx(r.Context()).Info("edited shipment", zap.String("shipment_id", s.ID))
	return h.shipmentAnswer(w, r, s.ID, nil)
}

// RefreshShipment asks the carrier now, at most every
// parceltrack.RefreshAfter, answering the details.
func (h Handler) RefreshShipment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	s, err := h.shipmentOf(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	ev := hxEvents{}
	if ok, next := s.Parcel.CanRefresh(time.Now()); !ok {
		ev.toast(fmt.Sprintf("Checked %s ago, try again in %s.",
			roundAgo(time.Since(*s.Parcel.CheckedAt)), roundAgo(time.Until(next))))
	} else if paused := h.parcels.Tracker.PausedUntil(s.Carrier); !paused.IsZero() {
		ev.toast(fmt.Sprintf("%s asked us to slow down, trying again in %s.", s.CarrierName(), roundAgo(time.Until(paused))))
	} else {
		if err := h.parcels.Watch(ctx, s.Ref()); err != nil {
			return nil, err
		}
		cctx, cancel := context.WithTimeout(ctx, checkTimeout)
		_, err := h.parcels.Check(cctx, s.Ref())
		cancel()
		if err != nil {
			logger.FromCtx(ctx).Warn("checking a parcel failed", zap.String("shipment_id", s.ID), zap.Error(err))
			ev.toast("Couldn't reach " + s.CarrierName() + ", it's checked again on its own.")
		}
	}
	return h.shipmentAnswer(w, r, s.ID, ev)
}

// roundAgo is a duration for people: minutes, else hours.
func roundAgo(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%d min", max(int(d.Minutes()+0.5), 1))
	}
	return fmt.Sprintf("%d h", int(d.Hours()+0.5))
}

// ArchiveShipment archives the shipment (?archived=true) or brings it back.
func (h Handler) ArchiveShipment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	s, err := h.shipmentOf(r)
	if err != nil {
		return nil, err
	}
	if err := h.repo.SetShipmentArchived(r.Context(), s.ID, r.URL.Query().Get("archived") == "true"); err != nil {
		return nil, err
	}
	if r.URL.Query().Get("from") == "card" {
		// From the card's menu: only the card moved to its section.
		w.Header().Set("HX-Reswap", "none")
		return h.shipmentChangedOOB(r, s.ID, true)
	}
	return h.shipmentAnswer(w, r, s.ID, nil)
}

// DeleteShipment stops tracking the parcel, closing its details.
func (h Handler) DeleteShipment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	s, err := h.shipmentOf(r)
	if err != nil {
		return nil, err
	}
	if err := h.repo.DeleteShipment(r.Context(), s.ID); err != nil {
		return nil, err
	}
	logger.FromCtx(r.Context()).Info("deleted shipment", zap.String("shipment_id", s.ID))
	addHXTrigger(w, drawerSavedEvent)
	return h.shipmentChangedOOB(r, s.ID, true)
}

// DeleteShipments deletes the selected shipments (bulkIDs) after the undo
// delay.
func (h Handler) DeleteShipments(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	ids, err := bulkIDs(r)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := h.repo.DeleteShipment(r.Context(), id); err != nil {
			return nil, err
		}
	}
	logger.FromCtx(r.Context()).Info("deleted shipments", zap.Int("count", len(ids)))
	return bulkDeleted(w, hxEvents{views.ShipmentsChangedEvent: map[string]any{}}, nil, "", nil)
}

// BulkEditShipments archives (archived=1) or unarchives (0) the selected
// shipments.
func (h Handler) BulkEditShipments(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	ids, err := bulkIDs(r)
	if err != nil {
		return bulkNotice(w, respMsg(err))
	}
	if !r.PostForm.Has("archived") {
		return bulkNotice(w, errBulkNoChange.Message)
	}
	archived := r.PostForm.Get("archived") == "1"
	for _, id := range ids {
		if err := h.repo.SetShipmentArchived(r.Context(), id, archived); err != nil {
			return nil, err
		}
	}
	logger.FromCtx(r.Context()).Info("archived shipments", zap.Int("count", len(ids)), zap.Bool("archived", archived))
	return bulkAnswer(w, hxEvents{views.ShipmentsChangedEvent: map[string]any{}}.doneMsg(bulkArchivedMsg(len(ids), archived, "shipment", "shipments")), nil)
}

// shipmentTx is a transaction shipments can be bought in (an expense of the
// user's), a 422 when it can't.
func (h Handler) shipmentTx(r *http.Request, id string) (*models.Transaction, error) {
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
	if !tx.CanHoldWishes() {
		return nil, resperr.New(http.StatusUnprocessableEntity, "Only an expense of yours can hold shipments.")
	}
	return tx, nil
}

// GetShipmentTx opens the picker of the transaction the shipment was bought
// in; its search answers the list alone.
func (h Handler) GetShipmentTx(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	s, err := h.shipmentOf(r)
	if err != nil {
		return nil, err
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	txs, err := h.repo.GetWishTxCandidates(r.Context(), q, shipmentTxCandidates)
	if err != nil {
		return nil, err
	}
	if r.Header.Get("HX-Target") == views.ShipmentTxListID {
		return views.ShipmentTxCandidates(s, txs), nil
	}
	return views.ShipmentTxDrawer(s, txs, q), nil
}

// SetShipmentTx links the shipment to the picked transaction, answering its
// details.
func (h Handler) SetShipmentTx(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	s, err := h.shipmentOf(r)
	if err != nil {
		return nil, err
	}
	tx, err := h.shipmentTx(r, r.FormValue("tx_id"))
	if err != nil {
		return nil, err
	}
	if err := h.repo.LinkShipmentToTx(r.Context(), tx.ID, s.ID); err != nil {
		return nil, err
	}
	logger.FromCtx(r.Context()).Info("shipment linked to a transaction", zap.String("shipment_id", s.ID), zap.String("transaction_id", tx.ID))
	return h.shipmentAnswer(w, r, s.ID, nil)
}

// DeleteShipmentTx unlinks the shipment from its transaction, answering its
// details.
func (h Handler) DeleteShipmentTx(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	s, err := h.shipmentOf(r)
	if err != nil {
		return nil, err
	}
	if s.TransactionID != "" {
		if err := h.repo.UnlinkShipmentFromTx(r.Context(), s.TransactionID, s.ID); err != nil && !errors.Is(err, repository.ErrShipmentTxNotFound) {
			return nil, err
		}
	}
	logger.FromCtx(r.Context()).Info("shipment unlinked from its transaction", zap.String("shipment_id", s.ID))
	return h.shipmentAnswer(w, r, s.ID, nil)
}

// GetTxShipments is the picker tracking a package bought in the transaction,
// from its details.
func (h Handler) GetTxShipments(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	tx, err := h.shipmentTx(r, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	return h.txShipmentPicker(r.Context(), tx, h.newShipmentFD())
}

func (h Handler) txShipmentPicker(ctx context.Context, tx *models.Transaction, fd *views.ShipmentFD) (templ.Component, error) {
	live := false
	ss, err := h.repo.GetShipments(ctx, repository.ShipmentFilter{Archived: &live})
	if err != nil {
		return nil, err
	}
	unlinked := slices.DeleteFunc(ss, func(s models.Shipment) bool { return s.TransactionID != "" })
	return views.TxShipmentPicker(tx, unlinked, h.carriers(), fd), nil
}

// CreateTxShipment tracks a new parcel bought in the transaction, answering
// the details' items (the picker again with what's wrong).
func (h Handler) CreateTxShipment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	tx, err := h.shipmentTx(r, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	_, fd, err := h.createShipment(r, tx.ID)
	if err != nil {
		return nil, err
	}
	if fd != nil {
		w.Header().Set("HX-Retarget", "#"+views.TxShipmentPickerID(tx.ID))
		w.Header().Set("HX-Reswap", "innerHTML")
		return h.txShipmentPicker(r.Context(), tx, fd)
	}
	return h.txItemsAnswer(w, r, tx.ID, nil, nil)
}

// AddTxShipment links a tracked shipment to the transaction, answering the
// details' items.
func (h Handler) AddTxShipment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	tx, err := h.shipmentTx(r, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	id := r.FormValue("shipment_id")
	if id == "" {
		return nil, errs.ErrInvalidID
	}
	err = h.repo.LinkShipmentToTx(r.Context(), tx.ID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, resperr.New(http.StatusNotFound, "Shipment not found")
	}
	if err != nil {
		return nil, err
	}
	logger.FromCtx(r.Context()).Info("shipment linked to a transaction", zap.String("shipment_id", id), zap.String("transaction_id", tx.ID))
	return h.txItemsAnswer(w, r, tx.ID, nil, nil)
}

// DeleteTxShipment unlinks the shipment from the transaction, answering the
// details' items.
func (h Handler) DeleteTxShipment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := h.shipmentsOn(); err != nil {
		return nil, err
	}
	tx, err := h.shipmentTx(r, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	err = h.repo.UnlinkShipmentFromTx(r.Context(), tx.ID, r.PathValue("shipmentID"))
	if errors.Is(err, repository.ErrShipmentTxNotFound) {
		return nil, resperr.New(http.StatusNotFound, "Shipment not found")
	}
	if err != nil {
		return nil, err
	}
	logger.FromCtx(r.Context()).Info("shipment unlinked from a transaction", zap.String("shipment_id", r.PathValue("shipmentID")), zap.String("transaction_id", tx.ID))
	return h.txItemsAnswer(w, r, tx.ID, nil, nil)
}

// DashboardShipments are the parcels on their way, nothing when none (or
// tracking is off).
func (h *Handler) DashboardShipments(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if h.parcels == nil {
		return templ.NopComponent, nil
	}
	live := false
	ss, err := h.repo.GetShipments(r.Context(), repository.ShipmentFilter{Archived: &live})
	if err != nil {
		return nil, err
	}
	ss = slices.DeleteFunc(ss, func(s models.Shipment) bool { return !s.InTransit() })
	return views.DashShipments(ss), nil
}
