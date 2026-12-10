package parceltrack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const fourPXEndpoint = "https://track.4px.com/track/v2/front/listTrackV3"

// FourPX tracks with 4PX (China), the forwarder of many shops shipping from
// China. Its tracking page is an app reading a JSON API: POST {Endpoint} with
// the numbers, a status code per number and its events.
type FourPX struct {
	Endpoint string
	HTTP     *http.Client
}

func NewFourPX() *FourPX {
	return &FourPX{Endpoint: fourPXEndpoint, HTTP: &http.Client{Timeout: fetchTimeout}}
}

func (*FourPX) Key() string    { return "4px" }
func (f *FourPX) Name() string { return CarrierName(f.Key()) }

type fourPXResponse struct {
	Result int `json:"result"`
	Data   []struct {
		QueryCode string `json:"queryCode"`
		Status    *int   `json:"status"`
		Tracks    []struct {
			Desc     string `json:"tkDesc"`
			Location string `json:"tkLocation"`
			Date     string `json:"tkDate"`
		} `json:"tracks"`
	} `json:"data"`
}

func (f *FourPX) Track(ctx context.Context, number string) (*Info, error) {
	body, err := json.Marshal(map[string]any{
		"queryCodes":        []string{number},
		"language":          "en-us",
		"translateLanguage": "en-us",
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	res, err := f.HTTP.Do(req)
	if err != nil {
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("4px request: %w", err)
	}
	defer res.Body.Close()
	if err := statusErr(res.StatusCode); err != nil {
		return nil, err
	}

	var r fourPXResponse
	if err := json.NewDecoder(io.LimitReader(res.Body, maxPage)).Decode(&r); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrLayout, err)
	}
	return parseFourPX(&r)
}

// fourPXNoData is 4PX's status of a number it doesn't know.
const fourPXNoData = 7

// fourPXStatuses are 4PX's own statuses (its page's legend): 0 exception, 1
// in transit, 2 delivered, 3 forecast (label made), 4 arrived for pickup, 5
// suspected return, 6 stalled.
var fourPXStatuses = map[int]Status{
	0: StatusException,
	1: StatusInTransit,
	2: StatusDelivered,
	3: StatusInfoReceived,
	4: StatusPickup,
	5: StatusException,
	6: StatusInTransit,
}

func parseFourPX(r *fourPXResponse) (*Info, error) {
	if r.Result != 1 || len(r.Data) == 0 || r.Data[0].Status == nil {
		return nil, fmt.Errorf("%w: unexpected answer", ErrLayout)
	}
	d := r.Data[0]
	if *d.Status == fourPXNoData || len(d.Tracks) == 0 {
		return nil, ErrNotFound
	}

	events := make([]Event, 0, len(d.Tracks))
	for _, t := range d.Tracks {
		at, err := time.Parse("2006-01-02T15:04:05.000-0700", t.Date)
		if err != nil {
			return nil, fmt.Errorf("%w: event time: %w", ErrLayout, err)
		}
		desc := strings.Join(strings.Fields(t.Desc), " ")
		if loc := strings.Join(strings.Fields(t.Location), " "); loc != "" {
			desc += " — " + loc
		}
		events = append(events, Event{At: at, Description: desc})
	}
	slices.SortStableFunc(events, func(a, b Event) int { return b.At.Compare(a.At) })

	// the events' words when they tell more than "in transit" (a failed
	// delivery, out for delivery), 4PX's own status otherwise
	status := classify(events)
	if s, ok := fourPXStatuses[*d.Status]; ok && status == StatusInTransit {
		status = s
	}
	return &Info{Status: status, Events: events}, nil
}
