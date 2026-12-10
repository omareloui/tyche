package parceltrack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/shareddb"
	_ "github.com/omareloui/tyche/internal/sqlite"
)

func a1Server(t *testing.T, status int, page string) (*A1Post, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	body := []byte{}
	if page != "" {
		var err error
		if body, err = os.ReadFile(filepath.Join("testdata", page)); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("User-Agent") != UserAgent {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		w.WriteHeader(status)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	a := NewA1Post()
	a.Endpoint = srv.URL + "/en/track"
	return a, &calls
}

func TestA1PostTrack(t *testing.T) {
	a, _ := a1Server(t, http.StatusOK, "a1_found.html")
	info, err := a.Track(t.Context(), "LX804102378DE")
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Events) != 21 {
		t.Fatalf("events = %d, want 21", len(info.Events))
	}
	first := info.Events[0]
	want := time.Date(2026, 12, 8, 0, 21, 0, 0, a1Zone)
	if !first.At.Equal(want) {
		t.Errorf("newest event at %v, want %v", first.At, want)
	}
	if first.Description != "The shipment will be transported to the destination country/destination area and, from there, handed over to the delivery organization." {
		t.Errorf("newest event = %q", first.Description)
	}
	// spaces collapsed
	if got := info.Events[3].Description; got != "Arrived at Sort Facility FRANKFURT - GERMANY" {
		t.Errorf("event 3 = %q", got)
	}
	if info.Status != StatusInTransit {
		t.Errorf("status = %s, want in transit", info.Status)
	}
	if last := info.Events[len(info.Events)-1]; last.Description != "Shipment information uploaded to A1 POST" {
		t.Errorf("oldest event = %q", last.Description)
	}
}

func TestA1PostErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		page   string
		want   error
	}{
		{"not found", http.StatusOK, "a1_not_found.html", ErrNotFound},
		{"forbidden", http.StatusForbidden, "", ErrBlocked},
		{"too many", http.StatusTooManyRequests, "", ErrBlocked},
		{"down", http.StatusBadGateway, "", ErrBlocked},
		{"other page", http.StatusOK, "", ErrLayout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _ := a1Server(t, tt.status, tt.page)
			_, err := a.Track(t.Context(), "LX804102378DE")
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestClassify(t *testing.T) {
	ev := func(ds ...string) []Event {
		var es []Event
		for _, d := range ds {
			es = append(es, Event{Description: d})
		}
		return es
	}
	tests := []struct {
		events []Event
		want   Status
	}{
		{nil, StatusNotFound},
		{ev("Shipment information uploaded to A1 POST"), StatusInfoReceived},
		{ev("Shipment information uploaded to A1 POST", "older"), StatusInTransit},
		{ev("Processed at LEIPZIG - GERMANY"), StatusInTransit},
		{ev("The shipment will be transported to the destination country/destination area and, from there, handed over to the delivery organization."), StatusInTransit},
		{ev("Out for delivery"), StatusOutForDelivery},
		{ev("Delivered to the recipient"), StatusDelivered},
		{ev("Handed over to the recipient"), StatusDelivered},
		{ev("Not delivered, recipient absent"), StatusDeliveryFailure},
		{ev("Unsuccessful delivery attempt"), StatusDeliveryFailure},
		{ev("Available for pick-up at the post office"), StatusPickup},
		{ev("Returned to sender"), StatusReturned},
		{ev("Held by customs"), StatusException},
	}
	for _, tt := range tests {
		if got := classify(tt.events); got != tt.want {
			t.Errorf("classify(%v) = %s, want %s", tt.events, got, tt.want)
		}
	}
}

// fakeScraper answers with its info or err, counting the calls.
type fakeScraper struct {
	mu    sync.Mutex
	info  *Info
	err   error
	calls int
	delay time.Duration
	// errs answer some numbers with an error instead
	errs map[string]error
}

func (*fakeScraper) Key() string  { return "fake" }
func (*fakeScraper) Name() string { return "Fake Post" }
func (f *fakeScraper) Track(ctx context.Context, number string) (*Info, error) {
	time.Sleep(f.delay)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if err := f.errs[number]; err != nil {
		return nil, err
	}
	return f.info, f.err
}

func (f *fakeScraper) set(info *Info, err error) {
	f.mu.Lock()
	f.info, f.err = info, err
	f.mu.Unlock()
}

func TestTrackerSpacesRequests(t *testing.T) {
	f := &fakeScraper{info: &Info{Status: StatusInTransit}}
	tr := NewTracker(f)
	tr.Gap = 50 * time.Millisecond

	start := time.Now()
	for _, n := range []string{"A", "B", "C"} {
		if _, err := tr.Track(t.Context(), "fake", n); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); took < 100*time.Millisecond {
		t.Errorf("3 requests took %v, want ≥ 2 gaps", took)
	}
	if _, err := tr.Track(t.Context(), "nope", "A"); !errors.Is(err, ErrUnknownCarrier) {
		t.Errorf("unknown carrier err = %v", err)
	}
}

func TestTrackerMergesSameNumber(t *testing.T) {
	f := &fakeScraper{info: &Info{Status: StatusInTransit}, delay: 30 * time.Millisecond}
	tr := NewTracker(f)
	tr.Gap = 0
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, err := tr.Track(t.Context(), "fake", "SAME"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if f.calls != 1 {
		t.Errorf("calls = %d, want 1", f.calls)
	}
}

func TestTrackerPausesWhenBlocked(t *testing.T) {
	f := &fakeScraper{err: ErrBlocked}
	tr := NewTracker(f)
	tr.Gap = 0
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	tr.now = func() time.Time { return now }

	if _, err := tr.Track(t.Context(), "fake", "A"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("err = %v", err)
	}
	if got := tr.PausedUntil("fake"); !got.Equal(now.Add(time.Hour)) {
		t.Fatalf("paused until %v, want an hour", got)
	}
	if _, err := tr.Track(t.Context(), "fake", "B"); !errors.Is(err, ErrPaused) {
		t.Fatalf("paused err = %v", err)
	}
	if f.calls != 1 {
		t.Fatalf("calls while paused = %d, want 1", f.calls)
	}

	// refused again: twice as long
	now = now.Add(time.Hour)
	tr.Track(t.Context(), "fake", "C")
	if got := tr.PausedUntil("fake"); !got.Equal(now.Add(2 * time.Hour)) {
		t.Errorf("paused until %v, want 2 hours", got)
	}

	// answering again resets it
	now = now.Add(2 * time.Hour)
	f.set(&Info{Status: StatusInTransit}, nil)
	if _, err := tr.Track(t.Context(), "fake", "D"); err != nil {
		t.Fatal(err)
	}
	f.set(nil, ErrBlocked)
	tr.Track(t.Context(), "fake", "E")
	if got := tr.PausedUntil("fake"); !got.Equal(now.Add(time.Hour)) {
		t.Errorf("paused until %v after a success, want an hour", got)
	}
}

func newTestService(t *testing.T, f *fakeScraper) (*Service, *time.Time) {
	t.Helper()
	dir := t.TempDir()
	// The migrations are read from the repo's root.
	t.Chdir("../..")
	db, q, err := shareddb.Open(filepath.Join(dir, "shared.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tr := NewTracker(f)
	tr.Gap = 0
	s := NewService(q, tr)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	tr.now = s.now
	return s, &now
}

func TestServiceCheck(t *testing.T) {
	at := time.Date(2026, 12, 8, 0, 21, 0, 0, a1Zone)
	f := &fakeScraper{info: &Info{Status: StatusInTransit, Events: []Event{{At: at, Description: "Processed"}}}}
	s, now := newTestService(t, f)
	ctx := t.Context()
	r := Ref{Carrier: "fake", Number: "LX804102378DE"}

	if p, err := s.Parcel(ctx, r); err != nil || p != nil {
		t.Fatalf("unwatched parcel = %v, %v", p, err)
	}
	if err := s.Watch(ctx, r); err != nil {
		t.Fatal(err)
	}
	p, err := s.Check(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != StatusInTransit || len(p.Events) != 1 || !p.Events[0].At.Equal(at) || p.Latest().Description != "Processed" {
		t.Fatalf("parcel = %+v", p)
	}
	if p.CheckedAt == nil || !p.CheckedAt.Equal(*now) || p.FoundAt == nil {
		t.Errorf("checked at %v found at %v", p.CheckedAt, p.FoundAt)
	}
	if ok, next := p.CanRefresh(*now); ok || !next.Equal(now.Add(RefreshAfter)) {
		t.Errorf("can refresh right after a check: %v %v", ok, next)
	}

	// a failure keeps the tracking
	f.set(nil, ErrLayout)
	*now = now.Add(time.Hour)
	if _, err := s.Check(ctx, r); !errors.Is(err, ErrLayout) {
		t.Fatalf("err = %v", err)
	}
	p, _ = s.Parcel(ctx, r)
	if p.Status != StatusInTransit || len(p.Events) != 1 || p.Error == "" {
		t.Errorf("parcel after a failure = %+v", p)
	}

	ps, err := s.Parcels(ctx, []Ref{r, {Carrier: "other", Number: r.Number}, {Carrier: "fake", Number: "NOPE"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[r] == nil {
		t.Errorf("parcels = %v", ps)
	}
}

func TestServiceRunOnce(t *testing.T) {
	f := &fakeScraper{info: &Info{Status: StatusInTransit, Events: []Event{{At: time.Now(), Description: "x"}}}}
	s, now := newTestService(t, f)
	ctx := t.Context()
	fresh := Ref{"fake", "FRESH0001"}
	done := Ref{"fake", "DONE00001"}
	lost := Ref{"fake", "LOST00001"}
	gone := Ref{"fake", "GONE00001"}
	s.Watch(ctx, fresh, done, lost, gone)

	// one is delivered, one never found
	f.set(&Info{Status: StatusDelivered, Events: []Event{{At: time.Now(), Description: "Delivered"}}}, nil)
	s.Check(ctx, done)
	f.errs = map[string]error{lost.Number: ErrNotFound}
	s.Check(ctx, lost)
	f.set(&Info{Status: StatusInTransit, Events: []Event{{At: time.Now(), Description: "x"}}}, nil)

	// the never checked ones first
	if n, err := s.RunOnce(ctx); err != nil || n != 2 {
		t.Fatalf("first run = %d, %v", n, err)
	}
	// nothing is due right after
	if n, _ := s.RunOnce(ctx); n != 0 {
		t.Errorf("run right after = %d, want 0", n)
	}
	// after 4h: the in transit ones only (not found waits 12h, delivered never)
	*now = now.Add(RecheckAfter)
	if n, _ := s.RunOnce(ctx); n != 2 {
		t.Errorf("run after 4h = %d, want 2", n)
	}
	*now = now.Add(RecheckNotFoundAfter)
	if n, _ := s.RunOnce(ctx); n != 3 {
		t.Errorf("run after 16h = %d, want 3", n)
	}
	// never found for 3 weeks: given up
	*now = now.Add(GiveUpAfter)
	if n, _ := s.RunOnce(ctx); n != 2 {
		t.Errorf("run after 3 weeks = %d, want 2", n)
	}
	// not watched anymore: left alone
	*now = now.Add(WatchFor)
	if n, _ := s.RunOnce(ctx); n != 0 {
		t.Errorf("run once unwatched = %d, want 0", n)
	}

	// a paused carrier isn't asked
	*now = now.Add(-WatchFor)
	s.Watch(ctx, fresh)
	f.set(nil, ErrBlocked)
	*now = now.Add(RecheckAfter)
	calls := f.calls
	s.RunOnce(ctx)
	if f.calls != calls+1 {
		t.Errorf("calls while blocked = %d, want 1 then paused", f.calls-calls)
	}
}

func TestCarrierURL(t *testing.T) {
	if got := CarrierOf("a1post").URL("LX804102378DE"); got != "https://a1post.bg/en/track/LX804102378DE" {
		t.Errorf("a1post url = %q", got)
	}
	if got := CarrierOf("a1post").URL("A/B C"); got != "https://a1post.bg/en/track/A%2FB%20C" {
		t.Errorf("escaped url = %q", got)
	}
	if got := CarrierOf("4px").URL("4PX3003513234358CN"); got != "https://track.4px.com/#/result/0/4PX3003513234358CN" {
		t.Errorf("4px url = %q", got)
	}
	if got := CarrierOf("nope").URL("X"); got != "" {
		t.Errorf("unknown carrier url = %q", got)
	}
}

func fourPXServer(t *testing.T, status int, page string) *FourPX {
	t.Helper()
	body := []byte("<html>not json</html>")
	if page != "" {
		var err error
		if body, err = os.ReadFile(filepath.Join("testdata", page)); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.Header.Get("User-Agent") != UserAgent {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		var req struct {
			QueryCodes []string `json:"queryCodes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.QueryCodes) != 1 || req.QueryCodes[0] != "4PX3003513234358CN" {
			t.Errorf("query codes = %v (%v)", req.QueryCodes, err)
		}
		w.WriteHeader(status)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	f := NewFourPX()
	f.Endpoint = srv.URL
	return f
}

func TestFourPXTrack(t *testing.T) {
	f := fourPXServer(t, http.StatusOK, "4px_found.json")
	info, err := f.Track(t.Context(), "4PX3003513234358CN")
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(info.Events))
	}
	if want := time.Date(2026, 12, 9, 6, 58, 56, 0, time.UTC); !info.Events[0].At.Equal(want) {
		t.Errorf("event at %v, want %v", info.Events[0].At, want)
	}
	if info.Events[0].Description != "Parcel information received" {
		t.Errorf("event = %q", info.Events[0].Description)
	}
	if info.Status != StatusInfoReceived {
		t.Errorf("status = %s, want info received", info.Status)
	}
}

func TestFourPXErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		page   string
		want   error
	}{
		{"not found", http.StatusOK, "4px_not_found.json", ErrNotFound},
		{"forbidden", http.StatusForbidden, "", ErrBlocked},
		{"too many", http.StatusTooManyRequests, "", ErrBlocked},
		{"down", http.StatusBadGateway, "", ErrBlocked},
		{"other page", http.StatusOK, "", ErrLayout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := fourPXServer(t, tt.status, tt.page)
			if _, err := f.Track(t.Context(), "4PX3003513234358CN"); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestParseFourPX(t *testing.T) {
	parse := func(t *testing.T, status int, tracks string) *Info {
		t.Helper()
		var r fourPXResponse
		raw := fmt.Sprintf(`{"result":1,"data":[{"status":%d,"tracks":%s}]}`, status, tracks)
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			t.Fatal(err)
		}
		info, err := parseFourPX(&r)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}

	// oldest first in, newest first out, the location kept
	info := parse(t, 1, `[
		{"tkDesc":"Parcel information received","tkLocation":"","tkDate":"2026-12-09T06:58:56.000+0000"},
		{"tkDesc":"Departed  facility","tkLocation":" SHENZHEN ","tkDate":"2026-12-10T01:00:00.000+0000"}]`)
	if got := info.Events[0].Description; got != "Departed facility — SHENZHEN" {
		t.Errorf("newest event = %q", got)
	}
	if info.Status != StatusInTransit {
		t.Errorf("status = %s, want in transit", info.Status)
	}

	one := `[{"tkDesc":"Arrived at destination","tkLocation":"","tkDate":"2026-12-12T01:00:00.000+0000"},{"tkDesc":"Parcel information received","tkLocation":"","tkDate":"2026-12-09T06:58:56.000+0000"}]`
	for code, want := range map[int]Status{0: StatusException, 1: StatusInTransit, 2: StatusDelivered, 4: StatusPickup, 5: StatusException, 6: StatusInTransit, 99: StatusInTransit} {
		if got := parse(t, code, one).Status; got != want {
			t.Errorf("4px status %d = %s, want %s", code, got, want)
		}
	}

	// the events' words win over 4PX's in transit
	failed := `[{"tkDesc":"Delivery attempt failed","tkLocation":"CAIRO","tkDate":"2026-12-12T01:00:00.000+0000"}]`
	if got := parse(t, 1, failed).Status; got != StatusDeliveryFailure {
		t.Errorf("failed delivery = %s", got)
	}
}
