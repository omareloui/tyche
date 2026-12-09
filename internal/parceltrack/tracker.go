package parceltrack

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// DefaultGap is the least time between two requests to a carrier.
	DefaultGap = 10 * time.Second
	// The pause after a carrier refuses, doubling while it keeps refusing.
	firstPause = time.Hour
	maxPause   = 24 * time.Hour
)

// Tracker runs the scrapers politely: one request per carrier at a time, Gap
// apart, the same number asked twice at once checked once, and a carrier
// refusing (ErrBlocked) left alone for an hour, then 2, 4… up to a day.
type Tracker struct {
	Gap time.Duration
	now func() time.Time

	scrapers map[string]Scraper
	order    []string

	mu    sync.Mutex
	gates map[string]*gate
	sf    singleflight.Group
}

type gate struct {
	mu   sync.Mutex // held while waiting for and making a request
	last time.Time
	// guarded by Tracker.mu, read without waiting for a request
	pausedUntil time.Time
	pause       time.Duration
}

func NewTracker(scrapers ...Scraper) *Tracker {
	t := &Tracker{Gap: DefaultGap, now: time.Now, scrapers: map[string]Scraper{}, gates: map[string]*gate{}}
	for _, s := range scrapers {
		t.scrapers[s.Key()] = s
		t.order = append(t.order, s.Key())
	}
	return t
}

// Carriers are the carriers with a scraper, in the order given.
func (t *Tracker) Carriers() []Carrier {
	cs := make([]Carrier, 0, len(t.order))
	for _, k := range t.order {
		c := CarrierOf(k)
		c.Name = t.scrapers[k].Name()
		cs = append(cs, c)
	}
	return cs
}

// Has tells whether parcels can be tracked with the carrier.
func (t *Tracker) Has(carrier string) bool {
	return slices.Contains(t.order, carrier)
}

// Name is the carrier's name, its key when unknown.
func (t *Tracker) Name(carrier string) string {
	if s, ok := t.scrapers[carrier]; ok {
		return s.Name()
	}
	return carrier
}

// PausedUntil is when the carrier is asked again after refusing, zero when
// it isn't paused.
func (t *Tracker) PausedUntil(carrier string) time.Time {
	g := t.gate(carrier)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.now().Before(g.pausedUntil) {
		return g.pausedUntil
	}
	return time.Time{}
}

func (t *Tracker) gate(carrier string) *gate {
	t.mu.Lock()
	defer t.mu.Unlock()
	g := t.gates[carrier]
	if g == nil {
		g = &gate{}
		t.gates[carrier] = g
	}
	return g
}

// Track checks the number with the carrier, waiting for its turn.
func (t *Tracker) Track(ctx context.Context, carrier, number string) (*Info, error) {
	s, ok := t.scrapers[carrier]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownCarrier, carrier)
	}
	v, err, _ := t.sf.Do(carrier+":"+number, func() (any, error) {
		return t.track(ctx, s, number)
	})
	if err != nil {
		return nil, err
	}
	return v.(*Info), nil
}

func (t *Tracker) track(ctx context.Context, s Scraper, number string) (*Info, error) {
	g := t.gate(s.Key())
	g.mu.Lock()
	defer g.mu.Unlock()

	if !t.PausedUntil(s.Key()).IsZero() {
		return nil, ErrPaused
	}
	if wait := g.last.Add(t.Gap).Sub(t.now()); wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	info, err := s.Track(ctx, number)
	g.last = t.now()
	t.mu.Lock()
	switch {
	case errors.Is(err, ErrBlocked):
		g.pause = min(max(g.pause*2, firstPause), maxPause)
		g.pausedUntil = g.last.Add(g.pause)
	case err == nil, errors.Is(err, ErrNotFound):
		g.pause = 0
	}
	t.mu.Unlock()
	return info, err
}
