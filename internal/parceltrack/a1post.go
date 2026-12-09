package parceltrack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	a1Endpoint = "https://a1post.bg/en/track"
	// UserAgent says who's asking, the carriers can tell us apart.
	UserAgent    = "Tyche (personal parcel tracking)"
	fetchTimeout = 20 * time.Second
	// maxPage caps the page read: A1's is about 45 KB.
	maxPage = 2 << 20
)

// a1Zone is the time zone of A1 Post's event times.
var a1Zone = mustZone("Europe/Sofia")

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// A1Post tracks with A1 Post (Bulgaria), whose page lists the events of
// international shipments too: GET {Endpoint}/{number}, a table#ritm of
// "DD.MM.YYYY HH:MM" | description rows, newest first.
type A1Post struct {
	Endpoint string
	HTTP     *http.Client
}

func NewA1Post() *A1Post {
	return &A1Post{Endpoint: a1Endpoint, HTTP: &http.Client{Timeout: fetchTimeout}}
}

func (*A1Post) Key() string  { return "a1post" }
func (a *A1Post) Name() string { return CarrierName(a.Key()) }

func (a *A1Post) Track(ctx context.Context, number string) (*Info, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Endpoint+"/"+url.PathEscape(number), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "text/html")
	res, err := a.HTTP.Do(req)
	if err != nil {
		// the URL holds the number, kept out of logs
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("a1post request: %w", err)
	}
	defer res.Body.Close()
	if err := statusErr(res.StatusCode); err != nil {
		return nil, err
	}

	doc, err := html.Parse(io.LimitReader(res.Body, maxPage))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrLayout, err)
	}
	return parseA1(doc)
}

// statusErr is the error of a carrier's HTTP status: refusals and outages
// pause the carrier.
func statusErr(code int) error {
	switch {
	case code == http.StatusOK:
		return nil
	case code == http.StatusForbidden, code == http.StatusTooManyRequests, code >= 500:
		return fmt.Errorf("%w: http %d", ErrBlocked, code)
	default:
		return fmt.Errorf("carrier answered http %d", code)
	}
}

const a1NotFound = "package not found"

func parseA1(doc *html.Node) (*Info, error) {
	table := findByID(doc, "ritm")
	if table == nil {
		return nil, fmt.Errorf("%w: no events table", ErrLayout)
	}

	var events []Event
	for tr := range table.Descendants() {
		if tr.Type != html.ElementNode || tr.DataAtom != atom.Tr {
			continue
		}
		var cells []string
		for td := range tr.ChildNodes() {
			if td.Type == html.ElementNode && td.DataAtom == atom.Td {
				cells = append(cells, text(td))
			}
		}
		if len(cells) < 2 {
			continue
		}
		if strings.EqualFold(cells[1], a1NotFound) {
			return nil, ErrNotFound
		}
		at, err := time.ParseInLocation("02.01.2006 15:04", cells[0], a1Zone)
		if err != nil {
			return nil, fmt.Errorf("%w: event time: %w", ErrLayout, err)
		}
		events = append(events, Event{At: at, Description: cells[1]})
	}
	if len(events) == 0 {
		return nil, ErrNotFound
	}
	return &Info{Status: classify(events), Events: events}, nil
}

func findByID(n *html.Node, id string) *html.Node {
	for d := range n.Descendants() {
		if d.Type != html.ElementNode {
			continue
		}
		for _, a := range d.Attr {
			if a.Key == "id" && a.Val == id {
				return d
			}
		}
	}
	return nil
}

// text is the node's text, spaces collapsed.
func text(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// statusRules map words of an event to a status, the first matching wins:
// failures before deliveries ("not delivered"), the recipient before the
// carriers handing it over to each other.
var statusRules = []struct {
	status Status
	words  []string
}{
	{StatusReturned, []string{"returned to sender", "return to sender", "returned", "returning"}},
	{StatusDeliveryFailure, []string{"not delivered", "undelivered", "unsuccessful delivery", "delivery attempt", "failed delivery", "delivery failed", "refused"}},
	{StatusDelivered, []string{"delivered", "handed over to the recipient", "handed to the recipient", "received by the recipient", "received by recipient", "collected by"}},
	{StatusOutForDelivery, []string{"out for delivery", "with courier for delivery", "on its way to the recipient"}},
	{StatusPickup, []string{"available for pick", "ready for pick", "awaiting collection", "awaiting pick", "at the post office", "pickup point", "parcel locker"}},
	{StatusException, []string{"customs hold", "held by customs", "damaged", "lost", "incorrect address", "address unknown"}},
}

// infoWords are the words of a parcel only announced: the label is made, the
// carrier doesn't have it yet.
var infoWords = []string{"information uploaded", "information received", "electronic information", "pre-advice", "label created"}

// classify is the status told by the newest event (events newest first).
func classify(events []Event) Status {
	if len(events) == 0 {
		return StatusNotFound
	}
	latest := strings.ToLower(events[0].Description)
	for _, r := range statusRules {
		for _, w := range r.words {
			if strings.Contains(latest, w) {
				return r.status
			}
		}
	}
	if len(events) == 1 {
		for _, w := range infoWords {
			if strings.Contains(latest, w) {
				return StatusInfoReceived
			}
		}
	}
	return StatusInTransit
}
