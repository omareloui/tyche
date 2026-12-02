package mapsgeo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// maxGeocodes caps the Nominatim searches of a Locate.
	maxGeocodes = 5
	// geocodeAgent identifies the app, as Nominatim's usage policy asks.
	geocodeAgent = "Tyche/1.0 (self-hosted personal finance app)"
)

var (
	// nominatim is the search endpoint (a seam for tests' local servers).
	nominatim = "https://nominatim.openstreetmap.org/search"
	// geocodeGap is Nominatim's usage policy: at most a search a second.
	geocodeGap = 1100 * time.Millisecond
)

var (
	geocodeMu   sync.Mutex
	geocodeLast time.Time
)

var (
	// A parenthesized aside, closed or not (Google's place names leave some
	// open up to the next comma).
	asideRe = regexp.MustCompile(`\([^),]*\)?`)
	// A postal code.
	postalRe = regexp.MustCompile(`\b\d{4,}\b`)
	// A segment separator: a comma, or a spaced dash (Google's share links
	// name a place "Name - 32 Some Rd - Area - City").
	segSepRe = regexp.MustCompile(`,|\s[-–]\s`)
	// A street with its house number ("32 Al Rigga Rd", "12B Some St"),
	// capturing the street.
	streetRe = regexp.MustCompile(`^\d{1,3}[A-Za-z]?(?:[-/]\d{1,3}[A-Za-z]?)?\s+(\S.*)$`)
	spacesRe = regexp.MustCompile(`\s+`)
)

// placeText is the place name a Google Maps URL names (/maps/place/<name>/,
// /maps/search/<name>, ?q=<name>), "" when none.
func placeText(link string) string {
	u, err := url.Parse(link)
	if err != nil || link == "" {
		return ""
	}
	parts := strings.Split(u.EscapedPath(), "/")
	for i, p := range parts {
		if (p == "place" || p == "search") && i+1 < len(parts) && i > 0 && parts[i-1] == "maps" {
			name := parts[i+1]
			if name == "" || strings.HasPrefix(name, "data=") || strings.HasPrefix(name, "@") {
				break
			}
			if s, err := url.PathUnescape(strings.ReplaceAll(name, "+", " ")); err == nil {
				return strings.TrimSpace(s)
			}
			return ""
		}
	}
	q := u.Query()
	for _, k := range []string{"q", "query"} {
		if v := strings.TrimSpace(q.Get(k)); v != "" && !pairRe.MatchString(v) {
			return v
		}
	}
	return ""
}

// geocodeQueries are the searches tried for a place's text, most precise
// first: all of it, its name with its area, its street (no house number,
// which OpenStreetMap rarely has) with what follows it, then less and less of
// its address (Google's addresses are often spelled otherwise in
// OpenStreetMap, its areas match).
func geocodeQueries(text string) []string {
	text = postalRe.ReplaceAllString(asideRe.ReplaceAllString(text, ""), "")
	var segs []string
	for _, s := range segSepRe.Split(text, -1) {
		if s = strings.TrimSpace(spacesRe.ReplaceAllString(s, " ")); s != "" {
			segs = append(segs, s)
		}
	}
	n := len(segs)
	if n == 0 {
		return nil
	}
	qs := []string{strings.Join(segs, ", ")}
	if n >= 4 {
		qs = append(qs, strings.Join(append([]string{segs[0]}, segs[n-2:]...), ", "))
	}
	if q := streetQuery(segs); q != "" {
		qs = append(qs, q)
	}
	if n >= 4 {
		qs = append(qs, strings.Join(segs[n-3:], ", "))
	}
	if n >= 3 {
		qs = append(qs, strings.Join(segs[n-2:], ", "))
	}
	return qs
}

// streetQuery is the first numbered street of segs, without its number,
// with the segments after it; "" when none, or nothing follows it.
func streetQuery(segs []string) string {
	for i, s := range segs[:len(segs)-1] {
		if m := streetRe.FindStringSubmatch(s); m != nil {
			return strings.Join(append([]string{m[1]}, segs[i+1:]...), ", ")
		}
	}
	return ""
}

// geocode searches the texts' queries in order, the first found's
// coordinates.
func geocode(ctx context.Context, texts []string) (lat, lng float64, ok bool) {
	seen := map[string]bool{}
	tries := 0
	for _, t := range texts {
		for _, q := range geocodeQueries(t) {
			key := strings.ToLower(q)
			if seen[key] {
				continue
			}
			seen[key] = true
			if tries >= maxGeocodes {
				return 0, 0, false
			}
			tries++
			lat, lng, found, err := search(ctx, q)
			if err != nil {
				return 0, 0, false
			}
			if found {
				return lat, lng, true
			}
		}
	}
	return 0, 0, false
}

// search asks Nominatim for q's first match, waiting its turn (geocodeGap).
func search(ctx context.Context, q string) (lat, lng float64, found bool, err error) {
	if err := waitTurn(ctx); err != nil {
		return 0, 0, false, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	v := url.Values{"q": {q}, "format": {"jsonv2"}, "limit": {"1"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nominatim+"?"+v.Encode(), nil)
	if err != nil {
		return 0, 0, false, err
	}
	req.Header.Set("User-Agent", geocodeAgent)
	req.Header.Set("Accept-Language", "en")
	res, err := client.Do(req)
	if err != nil {
		return 0, 0, false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, 0, false, errStatus
	}
	var out []struct {
		Lat string `json:"lat"`
		Lon string `json:"lon"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); err != nil {
		return 0, 0, false, err
	}
	if len(out) == 0 {
		return 0, 0, false, nil
	}
	a, err1 := strconv.ParseFloat(out[0].Lat, 64)
	b, err2 := strconv.ParseFloat(out[0].Lon, 64)
	if err1 != nil || err2 != nil || a < -90 || a > 90 || b < -180 || b > 180 {
		return 0, 0, false, nil
	}
	return a, b, true, nil
}

// waitTurn waits until geocodeGap passed since the last search (any
// tenant's).
func waitTurn(ctx context.Context) error {
	geocodeMu.Lock()
	defer geocodeMu.Unlock()
	if wait := time.Until(geocodeLast.Add(geocodeGap)); wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	geocodeLast = time.Now()
	return nil
}
