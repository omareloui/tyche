package parceltrack

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/sharedqueries"
	"go.uber.org/zap"
)

const (
	// WatchFor is how long a parcel is checked after a user last looked at it.
	WatchFor = 60 * 24 * time.Hour
	// RecheckAfter is how old an in transit parcel's check gets before the
	// job checks it again; RecheckNotFoundAfter the same for one the carrier
	// doesn't know yet (numbers can take days to show up).
	RecheckAfter         = 4 * time.Hour
	RecheckNotFoundAfter = 12 * time.Hour
	// GiveUpAfter is how long a number never found is checked.
	GiveUpAfter = 21 * 24 * time.Hour
	// RefreshAfter is how old a check gets before a user can ask again.
	RefreshAfter = 15 * time.Minute

	jobInterval = 15 * time.Minute
	// jobBatch is how many parcels a job run checks, one at a time.
	jobBatch = 10
)

// Parcel is a parcel's tracking as last checked.
type Parcel struct {
	Carrier     string
	Number      string
	Status      Status
	Events      []Event
	LastEventAt *time.Time
	// CheckedAt is the last check, nil before the first one.
	CheckedAt *time.Time
	FoundAt   *time.Time
	// Error is why the last check failed, empty when it worked.
	Error     string
	CreatedAt time.Time
}

// Latest is the newest event, nil when none.
func (p *Parcel) Latest() *Event {
	if p == nil || len(p.Events) == 0 {
		return nil
	}
	return &p.Events[0]
}

// GaveUp tells a number never found after GiveUpAfter: it's no longer
// checked.
func (p *Parcel) GaveUp(now time.Time) bool {
	return p.Status == StatusNotFound && p.FoundAt == nil && now.Sub(p.CreatedAt) > GiveUpAfter
}

// due tells whether the job checks the parcel now.
func (p *Parcel) due(now time.Time) bool {
	if p.Status.Final() || p.GaveUp(now) {
		return false
	}
	if p.CheckedAt == nil {
		return true
	}
	after := RecheckAfter
	if p.Status == StatusNotFound {
		after = RecheckNotFoundAfter
	}
	return now.Sub(*p.CheckedAt) >= after
}

// CanRefresh tells whether a user may check the parcel now, and when they
// can otherwise.
func (p *Parcel) CanRefresh(now time.Time) (bool, time.Time) {
	if p == nil || p.CheckedAt == nil {
		return true, time.Time{}
	}
	next := p.CheckedAt.Add(RefreshAfter)
	return !now.Before(next), next
}

// Ref is a parcel's carrier and number.
type Ref struct {
	Carrier string
	Number  string
}

// Service keeps the parcels' tracking in the shared database.
type Service struct {
	q       *sharedqueries.Queries
	Tracker *Tracker
	now     func() time.Time
}

func NewService(q *sharedqueries.Queries, t *Tracker) *Service {
	return &Service{q: q, Tracker: t, now: time.Now}
}

// Watch keeps checking the parcels for WatchFor from now.
func (s *Service) Watch(ctx context.Context, refs ...Ref) error {
	now := s.now().UTC()
	for _, r := range refs {
		if err := s.q.WatchParcel(ctx, sharedqueries.WatchParcelParams{
			Carrier: r.Carrier, Number: r.Number, WatchUntil: now.Add(WatchFor), CreatedAt: now,
		}); err != nil {
			return err
		}
	}
	return nil
}

// Parcels are the parcels stored for the refs, the ones never watched left
// out.
func (s *Service) Parcels(ctx context.Context, refs []Ref) (map[Ref]*Parcel, error) {
	return LoadParcels(ctx, s.q, refs)
}

// LoadParcels are the parcels stored in the shared database for the refs, the
// ones never watched left out.
func LoadParcels(ctx context.Context, q *sharedqueries.Queries, refs []Ref) (map[Ref]*Parcel, error) {
	out := map[Ref]*Parcel{}
	if len(refs) == 0 {
		return out, nil
	}
	want := map[Ref]bool{}
	numbers := make([]string, 0, len(refs))
	for _, r := range refs {
		if !want[r] {
			numbers = append(numbers, r.Number)
		}
		want[r] = true
	}
	rows, err := q.GetParcelsOfNumbers(ctx, numbers)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		r := Ref{Carrier: row.Carrier, Number: row.Number}
		if want[r] {
			out[r] = fromRow(row)
		}
	}
	return out, nil
}

// Parcel is the parcel stored for the ref, nil when never watched.
func (s *Service) Parcel(ctx context.Context, r Ref) (*Parcel, error) {
	row, err := s.q.GetParcel(ctx, sharedqueries.GetParcelParams{Carrier: r.Carrier, Number: r.Number})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return fromRow(row), nil
}

// Check asks the carrier now (waiting for its turn) and stores the answer. A
// failed check keeps the tracking stored and gives back the error.
func (s *Service) Check(ctx context.Context, r Ref) (*Parcel, error) {
	info, err := s.Tracker.Track(ctx, r.Carrier, r.Number)
	now := s.now().UTC()
	switch {
	case errors.Is(err, ErrNotFound):
		info, err = &Info{Status: StatusNotFound}, nil
	case errors.Is(err, ErrPaused), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		// nothing was asked
		return s.Parcel(ctx, r)
	}
	if err != nil {
		if serr := s.q.SaveParcelFailure(ctx, sharedqueries.SaveParcelFailureParams{
			Carrier: r.Carrier, Number: r.Number, Error: failure(err),
			CheckedAt: sql.NullTime{Time: now, Valid: true},
		}); serr != nil {
			return nil, serr
		}
		return nil, err
	}

	events, err := json.Marshal(info.Events)
	if err != nil {
		return nil, err
	}
	p := sharedqueries.SaveParcelCheckParams{
		Carrier: r.Carrier, Number: r.Number, Status: string(info.Status), Events: string(events),
		CheckedAt: sql.NullTime{Time: now, Valid: true},
	}
	if len(info.Events) > 0 {
		p.LastEventAt = sql.NullTime{Time: info.Events[0].At.UTC(), Valid: true}
		p.FoundAt = sql.NullTime{Time: now, Valid: true}
	}
	if err := s.q.SaveParcelCheck(ctx, p); err != nil {
		return nil, err
	}
	return s.Parcel(ctx, r)
}

// failure is what's kept of a failed check: the kind of failure, for people.
func failure(err error) string {
	switch {
	case errors.Is(err, ErrBlocked):
		return "The carrier refused to answer, trying again later"
	case errors.Is(err, ErrLayout):
		return "The carrier's page changed, tracking needs an update"
	default:
		return "The carrier couldn't be reached"
	}
}

func fromRow(row sharedqueries.Parcel) *Parcel {
	p := &Parcel{
		Carrier: row.Carrier, Number: row.Number, Status: Status(row.Status),
		Error: row.Error, CreatedAt: row.CreatedAt,
		LastEventAt: nullTime(row.LastEventAt), CheckedAt: nullTime(row.CheckedAt), FoundAt: nullTime(row.FoundAt),
	}
	_ = json.Unmarshal([]byte(row.Events), &p.Events)
	return p
}

func nullTime(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

// Run checks the due parcels every 15 minutes, until ctx is done.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(jobInterval)
	defer ticker.Stop()
	for {
		if n, err := s.RunOnce(ctx); err != nil {
			logger.Get().Error("failed to check the parcels", zap.Error(err))
		} else if n > 0 {
			logger.Get().Info("checked parcels", zap.Int("count", n))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce checks up to jobBatch due parcels, one after the other, giving
// back how many were asked about.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	now := s.now().UTC()
	rows, err := s.q.ListParcelsToCheck(ctx, sharedqueries.ListParcelsToCheckParams{
		Now: now,
		CheckedBefore: sql.NullTime{Time: now.Add(-RecheckAfter), Valid: true},
		Lim:           jobBatch * 5,
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, row := range rows {
		if n == jobBatch || ctx.Err() != nil {
			break
		}
		p := fromRow(row)
		if !p.due(now) || !s.Tracker.PausedUntil(p.Carrier).IsZero() {
			continue
		}
		n++
		if _, err := s.Check(ctx, Ref{Carrier: p.Carrier, Number: p.Number}); err != nil {
			logger.Get().Warn("failed to check a parcel", zap.String("carrier", p.Carrier), zap.Error(err))
		}
	}
	return n, nil
}

// String is for logs and errors: the carrier only, a number is personal.
func (r Ref) String() string { return fmt.Sprintf("parcel@%s", r.Carrier) }
