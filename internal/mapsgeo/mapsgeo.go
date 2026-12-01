// Package mapsgeo places a merchant's branch on a map: from its Google Maps
// link, following short links (maps.app.goo.gl) to the full URL holding the
// coordinates, else by geocoding its address or the link's place name with
// OpenStreetMap's Nominatim (approximate).
//
// Only Google's own hosts are ever fetched for a link: a link elsewhere is
// only parsed.
package mapsgeo

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Place is where a location is.
type Place struct {
	Lat, Lng float64
	// Approx is a geocoded place: the address or place name looked up, not
	// the link's exact point.
	Approx bool
}

// Resolver places a location from its maps link and address (either may be
// empty); ok is false when it can't be placed.
type Resolver func(ctx context.Context, link, address string) (p Place, ok bool)

// Locate is the Resolver: the link's coordinates (Resolve), else the address,
// else the link's place name, geocoded.
func Locate(ctx context.Context, link, address string) (Place, bool) {
	var final string
	if link != "" {
		lat, lng, ok, f := follow(ctx, link)
		if ok {
			return Place{Lat: lat, Lng: lng}, true
		}
		final = f
	}
	var texts []string
	if address != "" {
		texts = append(texts, address)
	}
	if name := placeText(final); name != "" {
		texts = append(texts, name)
	}
	if lat, lng, ok := geocode(ctx, texts); ok {
		return Place{Lat: lat, Lng: lng, Approx: true}, true
	}
	return Place{}, false
}

const (
	maxHops  = 6
	timeout  = 5 * time.Second
	agentStr = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
)

var client = &http.Client{
	Timeout: timeout,
	// Redirects are followed by hand, each hop checked against allowedHost.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var errStatus = errors.New("unexpected status")

// allow checks each fetched URL (a seam for tests' local servers).
var allow = allowedHost

var (
	// !3d<lat>!4d<lng>: the place itself, in a full URL's data.
	placeRe = regexp.MustCompile(`!3d(-?\d{1,3}(?:\.\d+)?)!4d(-?\d{1,3}(?:\.\d+)?)`)
	// @<lat>,<lng>: the map's center.
	centerRe = regexp.MustCompile(`@(-?\d{1,3}(?:\.\d+)?),(-?\d{1,3}(?:\.\d+)?)`)
	// lat,lng as a query value.
	pairRe = regexp.MustCompile(`^\s*(-?\d{1,3}(?:\.\d+)?)\s*,\s*(-?\d{1,3}(?:\.\d+)?)\s*$`)
)

// Parse reads the coordinates written in a maps URL, without fetching it.
func Parse(link string) (lat, lng float64, ok bool) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return 0, 0, false
	}
	if isConsent(u) {
		if next := u.Query().Get("continue"); next != "" {
			return Parse(next)
		}
	}
	path, _ := url.PathUnescape(u.EscapedPath())
	if lat, lng, ok := match(placeRe, path+"?"+u.RawQuery, false); ok {
		return lat, lng, true
	}
	q := u.Query()
	for _, k := range []string{"q", "query", "ll", "destination", "center"} {
		if lat, lng, ok := match(pairRe, q.Get(k), false); ok {
			return lat, lng, true
		}
	}
	return match(centerRe, path, false)
}

// Resolve is Parse, else follows the link's redirects (a short link's) to a
// URL holding the coordinates. A page is never read for them: its map is
// centered on where the request comes from, not on the place.
func Resolve(ctx context.Context, link string) (lat, lng float64, ok bool) {
	lat, lng, ok, _ = follow(ctx, link)
	return lat, lng, ok
}

// follow is Resolve, also answering the last URL reached.
func follow(ctx context.Context, link string) (lat, lng float64, ok bool, final string) {
	if lat, lng, ok := Parse(link); ok {
		return lat, lng, true, link
	}
	ctx, cancel := context.WithTimeout(ctx, 2*timeout)
	defer cancel()

	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return 0, 0, false, ""
	}
	for range maxHops {
		if !allow(u) {
			break
		}
		next, err := redirectOf(ctx, u)
		if err != nil || next == nil {
			break
		}
		u = u.ResolveReference(next)
		if isConsent(u) {
			c, err := url.Parse(u.Query().Get("continue"))
			if err != nil || c.String() == "" {
				break
			}
			u = c
		}
		if lat, lng, ok := Parse(u.String()); ok {
			return lat, lng, true, u.String()
		}
	}
	return 0, 0, false, u.String()
}

// redirectOf GETs u (its body unread): its redirect's location, nil when it
// doesn't redirect.
func redirectOf(ctx context.Context, u *url.URL) (*url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agentStr)
	req.Header.Set("Accept-Language", "en")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return res.Location()
	}
	return nil, nil
}

// match reads the first lat,lng pair re captures (lng,lat when swapped),
// checking they're in range and not 0,0.
func match(re *regexp.Regexp, s string, swapped bool) (lat, lng float64, ok bool) {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	a, err1 := strconv.ParseFloat(m[1], 64)
	b, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	if swapped {
		a, b = b, a
	}
	if a < -90 || a > 90 || b < -180 || b > 180 || (a == 0 && b == 0) {
		return 0, 0, false
	}
	return a, b, true
}

// allowedHost reports whether u is one of Google's maps hosts over https.
func allowedHost(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	h := strings.ToLower(u.Hostname())
	switch h {
	case "maps.app.goo.gl", "goo.gl", "consent.google.com":
		return true
	}
	h = strings.TrimPrefix(strings.TrimPrefix(h, "www."), "maps.")
	return isGoogleDomain(h)
}

// isGoogleDomain reports whether h is google.<tld> or google.co(m).<cc>.
func isGoogleDomain(h string) bool {
	rest, ok := strings.CutPrefix(h, "google.")
	if !ok {
		return false
	}
	parts := strings.Split(rest, ".")
	switch len(parts) {
	case 1:
		return isTLD(parts[0])
	case 2:
		return (parts[0] == "co" || parts[0] == "com") && isTLD(parts[1]) && len(parts[1]) == 2
	}
	return false
}

func isTLD(s string) bool {
	if len(s) < 2 || len(s) > 3 {
		return false
	}
	for _, r := range s {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

func isConsent(u *url.URL) bool {
	return strings.EqualFold(u.Hostname(), "consent.google.com")
}
