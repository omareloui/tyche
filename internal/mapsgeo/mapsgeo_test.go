package mapsgeo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name     string
		link     string
		lat, lng float64
		ok       bool
	}{
		{"place data", "https://www.google.com/maps/place/Cafe/@30.0444,31.2357,17z/data=!3m1!4b1!4m6!3m5!1s0x0:0x0!8m2!3d30.0561!4d31.2243", 30.0561, 31.2243, true},
		{"center only", "https://www.google.com/maps/@30.0444,31.2357,15z", 30.0444, 31.2357, true},
		{"query pair", "https://www.google.com/maps/search/?api=1&query=30.1,31.2", 30.1, 31.2, true},
		{"q pair", "https://maps.google.com/?q=-33.86,151.2", -33.86, 151.2, true},
		{"consent", "https://consent.google.com/m?continue=" + url.QueryEscape("https://www.google.com/maps/place/X/data=!3d1.5!4d2.5") + "&gl=DE", 1.5, 2.5, true},
		{"short link", "https://maps.app.goo.gl/abc", 0, 0, false},
		{"name search", "https://www.google.com/maps/search/?api=1&query=Zamalek", 0, 0, false},
		{"out of range", "https://www.google.com/maps/@95.1,31.2,15z", 0, 0, false},
		{"zero", "https://www.google.com/maps/@0,0,15z", 0, 0, false},
		{"junk", "::nope", 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lat, lng, ok := Parse(tt.link)
			if ok != tt.ok || lat != tt.lat || lng != tt.lng {
				t.Errorf("Parse = %v,%v,%v, want %v,%v,%v", lat, lng, ok, tt.lat, tt.lng, tt.ok)
			}
		})
	}
}

func TestAllowedHost(t *testing.T) {
	for link, want := range map[string]bool{
		"https://maps.app.goo.gl/x":             true,
		"https://goo.gl/maps/x":                 true,
		"https://www.google.com/maps":           true,
		"https://maps.google.com.eg/maps":       true,
		"https://www.google.de/maps":            true,
		"https://consent.google.com/m":          true,
		"http://www.google.com/maps":            false,
		"https://google.com.evil.io/maps":       false,
		"https://evil.com/maps":                 false,
		"https://127.0.0.1/maps":                false,
		"https://www.google.com:8443/maps":      false,
		"https://user@www.google.com/maps":      false,
		"https://metadata.google.internal/maps": false,
	} {
		u, _ := url.Parse(link)
		if got := allowedHost(u); got != want {
			t.Errorf("allowedHost(%q) = %v, want %v", link, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	mux.HandleFunc("/short", func(w http.ResponseWriter, r *http.Request) {
		// The consent page is never fetched: its continue url is read.
		http.Redirect(w, r, "https://consent.google.com/m?continue="+url.QueryEscape(srv.URL+"/full"), http.StatusFound)
	})
	mux.HandleFunc("/full", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/maps/place/X/data=!3d30.5!4d31.5", http.StatusFound)
	})
	mux.HandleFunc("/nocoords", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/page", http.StatusFound)
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		// The page's map centers on the requester, not the place.
		_, _ = w.Write([]byte(`<meta content="https://maps.google.com/maps/api/staticmap?center=29.9%2C31.1&amp;zoom=15">`))
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/elsewhere", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/x", http.StatusFound)
	})

	oldClient, oldAllow := client, allow
	t.Cleanup(func() { client, allow = oldClient, oldAllow })
	client = srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	host := mustURL(t, srv.URL).Host
	allow = func(u *url.URL) bool { return u.Host == host }

	tests := []struct {
		name     string
		path     string
		lat, lng float64
		ok       bool
	}{
		{"short link through consent", "/short", 30.5, 31.5, true},
		{"page center ignored", "/nocoords", 0, 0, false},
		{"redirect loop", "/loop", 0, 0, false},
		{"other host", "/elsewhere", 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lat, lng, ok := Resolve(context.Background(), srv.URL+tt.path)
			if ok != tt.ok || lat != tt.lat || lng != tt.lng {
				t.Errorf("Resolve = %v,%v,%v, want %v,%v,%v", lat, lng, ok, tt.lat, tt.lng, tt.ok)
			}
		})
	}
}

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestPlaceText(t *testing.T) {
	for link, want := range map[string]string{
		"https://www.google.com/maps/place/Junkie+Burgers,+Zamalek,+Cairo/data=!4m2!3m1!1s0x1:0x2": "Junkie Burgers, Zamalek, Cairo",
		"https://www.google.com/maps/search/Caf%C3%A9+Riche/@30,31,15z":                            "Café Riche",
		"https://www.google.com/maps/search/?api=1&query=Zamalek":                                  "Zamalek",
		"https://www.google.com/maps/search/?api=1&query=30.1,31.2":                                "",
		"https://www.google.com/maps/place/data=!4m2!3m1!1s0x1:0x2":                                "",
		"": "",
	} {
		if got := placeText(link); got != want {
			t.Errorf("placeText(%q) = %q, want %q", link, got, want)
		}
	}
}

func TestGeocodeQueries(t *testing.T) {
	got := geocodeQueries("Junkie Burgers, July St ( Terry Opticans corner, 8 Sayed El-Bakry, Mohammed Mazhar, Zamalek, Cairo Governorate 4271050")
	want := []string{
		"Junkie Burgers, July St, 8 Sayed El-Bakry, Mohammed Mazhar, Zamalek, Cairo Governorate",
		"Junkie Burgers, Zamalek, Cairo Governorate",
		"Sayed El-Bakry, Mohammed Mazhar, Zamalek, Cairo Governorate",
		"Sayed El-Bakri, Mohamed Mazhar, Zamalek, Cairo Governorate",
		"Mohammed Mazhar, Zamalek, Cairo Governorate",
		"Mohamed Mazhar, Zamalek, Cairo Governorate",
		"Zamalek, Cairo Governorate",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("geocodeQueries =\n%q\nwant\n%q", got, want)
	}
	// No numbered street: the address without the name.
	got = geocodeQueries("El Ashry Studios, Mahmoud Sedky, Mohammed Mazhar, Zamalek, Cairo Governorate 11561")
	want = []string{
		"El Ashry Studios, Mahmoud Sedky, Mohammed Mazhar, Zamalek, Cairo Governorate",
		"El Ashry Studios, Zamalek, Cairo Governorate",
		"Mahmoud Sedky, Mohammed Mazhar, Zamalek, Cairo Governorate",
		"Mahmoud Sedki, Mohamed Mazhar, Zamalek, Cairo Governorate",
		"Mohammed Mazhar, Zamalek, Cairo Governorate",
		"Mohamed Mazhar, Zamalek, Cairo Governorate",
		"Zamalek, Cairo Governorate",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("geocodeQueries(no street) =\n%q\nwant\n%q", got, want)
	}
	// A share link's dashed place name.
	got = geocodeQueries("JUSGRILL RESTAURANT - 32 Al Rigga Rd - Al Muraqqabat - Deira - Dubai - Emiratos Árabes Unidos")
	want = []string{
		"JUSGRILL RESTAURANT, 32 Al Rigga Rd, Al Muraqqabat, Deira, Dubai, Emiratos Árabes Unidos",
		"JUSGRILL RESTAURANT, Dubai, Emiratos Árabes Unidos",
		"Al Rigga Rd, Al Muraqqabat, Deira, Dubai, Emiratos Árabes Unidos",
		"Deira, Dubai, Emiratos Árabes Unidos",
		"Dubai, Emiratos Árabes Unidos",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("geocodeQueries(dashed) =\n%q\nwant\n%q", got, want)
	}
	// A hyphenated name isn't split, an address starting with its street.
	got = geocodeQueries("12 El-Nil St, Agouza, Giza")
	want = []string{"12 El-Nil St, Agouza, Giza", "El-Nil St, Agouza, Giza", "Agouza, Giza"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("geocodeQueries(street first) =\n%q\nwant\n%q", got, want)
	}
	if got := geocodeQueries("26 July St"); len(got) != 1 || got[0] != "26 July St" {
		t.Errorf("geocodeQueries(short) = %q", got)
	}
}

func TestRespell(t *testing.T) {
	for in, want := range map[string]string{
		"Mahmoud Sedky, Mohammed Mazhar, Zamalek":   "Mahmoud Sedki, Mohamed Mazhar, Zamalek",
		"Muhammad Ali, Mohammad Farid, MOHAMMED":    "Mohamed Ali, Mohamed Farid, Mohamed",
		"Sayed El-Bakry St, Helmy, Fahmy":           "Sayed El-Bakri St, Helmi, Fahmi",
		"Nasr City, Al Galaa Bakery, Cairo Gallery": "Nasr City, Al Galaa Bakery, Cairo Gallery",
		"Abbasiya, Dokki, Way, Rd":                  "Abbasiya, Dokki, Way, Rd",
	} {
		if got := respell(in); got != want {
			t.Errorf("respell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLocate(t *testing.T) {
	var searched []string
	geo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != geocodeAgent {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		q := r.URL.Query().Get("q")
		searched = append(searched, q)
		if q == "Mahmoud Sedki, Mohamed Mazhar, Zamalek, Cairo" {
			_, _ = w.Write([]byte(`[{"lat":"30.068418","lon":"31.2214447"}]`))
			return
		}
		if q == "Zamalek, Cairo" || q == "Helmi, Fahmi" {
			_, _ = w.Write([]byte(`[{"lat":"30.0629925","lon":"31.2196336"}]`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer geo.Close()
	oldNom, oldGap := nominatim, geocodeGap
	t.Cleanup(func() { nominatim, geocodeGap = oldNom, oldGap })
	nominatim, geocodeGap = geo.URL, 0

	tests := []struct {
		name, link, address string
		want                Place
		ok                  bool
		searches            int
	}{
		{"link coords, no search", "https://www.google.com/maps/@30.1,31.2,15z", "Zamalek, Cairo", Place{Lat: 30.1, Lng: 31.2}, true, 0},
		{"address", "", "Zamalek, Cairo", Place{Lat: 30.0629925, Lng: 31.2196336, Approx: true}, true, 1},
		{"place name falls back to its area", "https://www.google.com/maps/place/Some+Cafe,+Nowhere+St,+Zamalek,+Cairo/data=!4m2", "", Place{Lat: 30.0629925, Lng: 31.2196336, Approx: true}, true, 4},
		{"respelled street", "https://www.google.com/maps/place/El+Ashry+Studios,+Mahmoud+Sedky,+Mohammed+Mazhar,+Zamalek,+Cairo/data=!4m2", "", Place{Lat: 30.068418, Lng: 31.2214447, Approx: true}, true, 4},
		{"not found, capped", "", "a, 1 b, c, d, e, f", Place{}, false, 5},
		{"capped, the broadest kept", "", "a, 1 Sedky, b, Shoukry, Helmy, Fahmy", Place{Lat: 30.0629925, Lng: 31.2196336, Approx: true}, true, maxGeocodes},
		{"nothing to search", "", "", Place{}, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			searched = nil
			got, ok := Locate(context.Background(), tt.link, tt.address)
			if ok != tt.ok || got != tt.want {
				t.Errorf("Locate = %+v,%v, want %+v,%v", got, ok, tt.want, tt.ok)
			}
			if len(searched) != tt.searches {
				t.Errorf("searched %q, want %d searches", searched, tt.searches)
			}
			if tt.name == "capped, the broadest kept" && slices.Contains(searched, "Helmy, Fahmy") {
				t.Errorf("searched %q: the query before the broadest isn't capped", searched)
			}
		})
	}
}
