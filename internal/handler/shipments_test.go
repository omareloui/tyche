package handler

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/parceltrack"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/shareddb"
	"github.com/omareloui/tyche/web/views"
)

// fakeCarrier answers every number with info, counting the calls.
type fakeCarrier struct {
	mu    sync.Mutex
	info  *parceltrack.Info
	calls int
}

func (*fakeCarrier) Key() string  { return "fake" }
func (*fakeCarrier) Name() string { return "Fake Post" }
func (f *fakeCarrier) Track(context.Context, string) (*parceltrack.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.info, nil
}

func (f *fakeCarrier) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// withParcels turns tracking on with the fake carrier.
func (e *pickEnv) withParcels(t *testing.T) *fakeCarrier {
	t.Helper()
	db, q, err := shareddb.Open("data/shared.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := &fakeCarrier{info: &parceltrack.Info{Status: parceltrack.StatusInTransit, Events: []parceltrack.Event{
		{At: time.Now().Add(-time.Hour), Description: "Processed at LEIPZIG - GERMANY"},
	}}}
	tr := parceltrack.NewTracker(f)
	tr.Gap = 0
	e.h.SetParcels(parceltrack.NewService(q, tr))
	return f
}

func (e *pickEnv) shipments(t *testing.T) []models.Shipment {
	t.Helper()
	ss, err := e.repo.GetShipments(e.ctx, repository.ShipmentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return ss
}

func TestShipments(t *testing.T) {
	e := newPickEnv(t)
	f := e.withParcels(t)

	// a new number: normalized, checked once right away, its card answered
	// out of band (not the list re-rendered)
	onPage := func(r *http.Request) *http.Request {
		r.Header.Set("HX-Current-URL", "http://localhost/shipments")
		return r
	}
	w, r := e.put("/shipments", url.Values{"number": {" lx 804102378de "}, "label": {"Headphones"}}, nil)
	c, err := e.h.CreateShipment(w, onPage(r))
	if err != nil {
		t.Fatal(err)
	}
	if html := renderComp(t, e, c); !strings.Contains(html, `hx-swap-oob="beforeend:#shipments-active"`) ||
		!strings.Contains(html, `<span id="shipments-active-count" hx-swap-oob="true">1</span>`) {
		t.Errorf("create answer misses the card out of band: %s", html)
	}
	ss := e.shipments(t)
	if len(ss) != 1 {
		t.Fatalf("shipments = %d", len(ss))
	}
	s := ss[0]
	if s.Number != "LX804102378DE" || s.Carrier != "fake" || s.Label != "Headphones" {
		t.Fatalf("shipment = %+v", s)
	}
	if f.count() != 1 || s.Status() != parceltrack.StatusInTransit || s.Parcel.Latest() == nil {
		t.Fatalf("checked %d times, parcel %+v", f.count(), s.Parcel)
	}
	if strings.Contains(w.Header().Get("HX-Trigger"), views.ShipmentsChangedEvent) {
		t.Errorf("trigger = %q, want no list re-render", w.Header().Get("HX-Trigger"))
	}

	// tracked already, or not a tracking number: the form says so
	for _, n := range []string{"LX804102378DE", "ab"} {
		w, r = e.put("/shipments", url.Values{"number": {n}}, nil)
		c, err := e.h.CreateShipment(w, r)
		if err != nil {
			t.Fatal(err)
		}
		if html := renderComp(t, e, c); !strings.Contains(html, "You track this number already") && !strings.Contains(html, "5 to 50 letters") {
			t.Errorf("form for %q has no error", n)
		}
	}
	if len(e.shipments(t)) != 1 || f.count() != 1 {
		t.Fatalf("a refused form created or checked: %d shipments, %d checks", len(e.shipments(t)), f.count())
	}

	// looking doesn't ask the carrier
	id := map[string]string{"id": s.ID}
	w, r = e.put("/shipments/list", nil, nil)
	if _, err := e.h.ShipmentsList(w, r); err != nil {
		t.Fatal(err)
	}
	w, r = e.put("/shipments/x/details", nil, id)
	if _, err := e.h.ShipmentDetails(w, r); err != nil {
		t.Fatal(err)
	}
	w, r = e.put("/dashboard/shipments", nil, nil)
	c, err = e.h.DashboardShipments(w, r)
	if err != nil {
		t.Fatal(err)
	}
	if html := renderComp(t, e, c); !strings.Contains(html, "Headphones") || !strings.Contains(html, "In transit") {
		t.Errorf("dashboard tile misses the shipment: %s", html)
	}
	if f.count() != 1 {
		t.Fatalf("checks after looking = %d, want 1", f.count())
	}

	// checking again right after: refused, the carrier left alone
	w, r = e.put("/shipments/x/refresh", nil, id)
	c, err = e.h.RefreshShipment(w, onPage(r))
	if err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 || !strings.Contains(w.Header().Get("HX-Trigger"), "try again in") ||
		strings.Contains(w.Header().Get("HX-Trigger"), views.ShipmentsChangedEvent) {
		t.Errorf("refresh right after: %d checks, trigger %q", f.count(), w.Header().Get("HX-Trigger"))
	}
	// its card alone, in place
	if html := renderComp(t, e, c); !strings.Contains(html, `id="shipment-`+s.ID+`" hx-swap-oob="delete"`) ||
		!strings.Contains(html, `hx-swap-oob="beforeend:#shipments-active"`) {
		t.Errorf("refresh answer misses its card out of band: %s", html)
	}

	// bought in an expense, then not
	tx := e.expense(t, e.category(t, models.ExpenseTxKind, ""))
	w, r = e.put("/shipments/x/transaction", url.Values{"tx_id": {tx.ID}}, id)
	if _, err := e.h.SetShipmentTx(w, r); err != nil {
		t.Fatal(err)
	}
	got := e.tx(t, tx.ID)
	if len(got.Shipments) != 1 || got.Shipments[0].ID != s.ID || got.Shipments[0].Status() != parceltrack.StatusInTransit {
		t.Fatalf("transaction's shipments = %+v", got.Shipments)
	}
	w, r = e.put("/transactions/x/shipments/y", nil, map[string]string{"id": tx.ID, "shipmentID": s.ID})
	if _, err := e.h.DeleteTxShipment(w, r); err != nil {
		t.Fatal(err)
	}
	if got := e.tx(t, tx.ID); len(got.Shipments) != 0 {
		t.Fatalf("shipments after unlinking = %d", len(got.Shipments))
	}

	// a new number from the transaction's details: linked to it
	w, r = e.put("/transactions/x/shipments", url.Values{"number": {"RR123456785EG"}}, map[string]string{"id": tx.ID})
	if _, err := e.h.CreateTxShipment(w, r); err != nil {
		t.Fatal(err)
	}
	if got := e.tx(t, tx.ID); len(got.Shipments) != 1 || got.Shipments[0].Number != "RR123456785EG" {
		t.Fatalf("transaction's shipments = %+v", got.Shipments)
	}

	// delivered: off the dashboard
	f.mu.Lock()
	f.info = &parceltrack.Info{Status: parceltrack.StatusDelivered, Events: []parceltrack.Event{{At: time.Now(), Description: "Delivered"}}}
	f.mu.Unlock()
	if _, err := e.h.parcels.Check(e.ctx, s.Ref()); err != nil {
		t.Fatal(err)
	}
	w, r = e.put("/dashboard/shipments", nil, nil)
	c, _ = e.h.DashboardShipments(w, r)
	if html := renderComp(t, e, c); strings.Contains(html, "Headphones") || !strings.Contains(html, "RR123456785EG") {
		t.Errorf("dashboard tile after delivery: %s", html)
	}

	// archived then deleted, the carrier never asked
	calls := f.count()
	w, r = e.put("/shipments/x/archive?archived=true&from=card", nil, id)
	c, err = e.h.ArchiveShipment(w, onPage(r))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := e.repo.GetShipment(e.ctx, s.ID); !got.IsArchived() {
		t.Fatal("not archived")
	}
	// moved to the archived ones
	if html := renderComp(t, e, c); strings.Contains(w.Header().Get("HX-Trigger"), views.ShipmentsChangedEvent) ||
		!strings.Contains(html, `hx-swap-oob="beforeend:#shipments-archived"`) {
		t.Errorf("archive answer: trigger %q, %s", w.Header().Get("HX-Trigger"), html)
	}
	w, r = e.put("/shipments/x", nil, id)
	c, err = e.h.DeleteShipment(w, onPage(r))
	if err != nil {
		t.Fatal(err)
	}
	if html := renderComp(t, e, c); strings.Contains(w.Header().Get("HX-Trigger"), views.ShipmentsChangedEvent) ||
		!strings.Contains(html, `id="shipment-`+s.ID+`" hx-swap-oob="delete"`) || strings.Contains(html, "beforeend:") {
		t.Errorf("delete answer: trigger %q, %s", w.Header().Get("HX-Trigger"), html)
	}
	if len(e.shipments(t)) != 1 || f.count() != calls {
		t.Errorf("after delete: %d shipments, %d new checks", len(e.shipments(t)), f.count()-calls)
	}
}

func TestShipmentsOff(t *testing.T) {
	e := newPickEnv(t)
	w, r := e.put("/shipments", nil, nil)
	if _, err := e.h.Shipments(w, r); statusOf(err) != http.StatusNotFound {
		t.Errorf("page err = %v, want 404", err)
	}
	w, r = e.put("/dashboard/shipments", nil, nil)
	c, err := e.h.DashboardShipments(w, r)
	if err != nil {
		t.Fatal(err)
	}
	if html := renderComp(t, e, c); html != "" {
		t.Errorf("tile = %q, want nothing", html)
	}
}
