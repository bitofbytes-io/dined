package places

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	hanksPlaceURL   = "https://www.google.com/maps/place/Hank's+Downtown+Diner/@35.7796,-78.6382,17z/data=!3m1!4b1!4m6!3m5!1s0x89ac:0x1!8m2!3d35.7797!4d-78.6383!16s%2Fg%2F1"
	hanksPlaceID    = "ChIJhanks0000000000"
	hanksDetailsURL = "https://www.google.com/maps/search/?api=1&query=Hanks&query_place_id=" + hanksPlaceID
)

// linkTransport answers by host and path, and records every request so tests
// can show which hosts were contacted.
type linkTransport struct {
	mu       sync.Mutex
	requests []string
	handle   func(req *http.Request) *http.Response
}

func (l *linkTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	l.mu.Lock()
	l.requests = append(l.requests, req.URL.String())
	l.mu.Unlock()
	res := l.handle(req)
	if res == nil {
		res = respond(http.StatusNotFound, "", nil)
	}
	res.Request = req
	return res, nil
}

func (l *linkTransport) hosts() map[string]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	hosts := map[string]bool{}
	for _, raw := range l.requests {
		hosts[strings.SplitN(strings.TrimPrefix(raw, "https://"), "/", 2)[0]] = true
	}
	return hosts
}

func respond(status int, body string, header map[string]string) *http.Response {
	res := &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
	for key, value := range header {
		res.Header.Set(key, value)
	}
	return res
}

func redirect(to string) *http.Response {
	return respond(http.StatusFound, "", map[string]string{"Location": to})
}

func TestResolveMapsLinkShortLinkFollowsRedirectAndSearchesByNameAndCoordinates(t *testing.T) {
	var searchBody string
	transport := &linkTransport{handle: func(req *http.Request) *http.Response {
		switch req.URL.Host {
		case "maps.app.goo.gl":
			return redirect(hanksPlaceURL)
		case "places.googleapis.com":
			data, _ := io.ReadAll(req.Body)
			searchBody = string(data)
			return respond(http.StatusOK, `{"places":[
				{"id":"far","displayName":{"text":"Hank's"},"location":{"latitude":36.5,"longitude":-79.5}},
				{"id":"`+hanksPlaceID+`","displayName":{"text":"Hank's Downtown Diner"},"formattedAddress":"1 Main St","location":{"latitude":35.7797,"longitude":-78.6383}}]}`, nil)
		}
		return nil
	}}

	place, err := testClient(transport).ResolveMapsLink(t.Context(), "https://maps.app.goo.gl/abc123")
	if err != nil {
		t.Fatal(err)
	}
	if place.ID != hanksPlaceID || place.DisplayName.Text != "Hank's Downtown Diner" || place.Address != "1 Main St" {
		t.Fatalf("place = %#v", place)
	}
	var search struct {
		TextQuery    string `json:"textQuery"`
		LocationBias struct {
			Circle struct {
				Center Location `json:"center"`
			} `json:"circle"`
		} `json:"locationBias"`
	}
	if err := json.Unmarshal([]byte(searchBody), &search); err != nil {
		t.Fatalf("search body %q: %v", searchBody, err)
	}
	if center := search.LocationBias.Circle.Center; search.TextQuery != "Hank's Downtown Diner" || center.Latitude != 35.7797 || center.Longitude != -78.6383 {
		t.Fatalf("search body = %s, want the name biased around the pin 35.7797,-78.6383", searchBody)
	}
}

func TestResolveMapsLinkPlaceURLNeedsNoRedirect(t *testing.T) {
	transport := &linkTransport{handle: func(req *http.Request) *http.Response {
		if req.URL.Host == "places.googleapis.com" {
			return respond(http.StatusOK, `{"places":[{"id":"`+hanksPlaceID+`","displayName":{"text":"Hank's Downtown Diner"},"location":{"latitude":35.7797,"longitude":-78.6383}}]}`, nil)
		}
		return nil
	}}

	place, err := testClient(transport).ResolveMapsLink(t.Context(), hanksPlaceURL)
	if err != nil {
		t.Fatal(err)
	}
	if place.ID != hanksPlaceID {
		t.Fatalf("place = %#v", place)
	}
	if hosts := transport.hosts(); len(hosts) != 1 || !hosts["places.googleapis.com"] {
		t.Fatalf("requested hosts = %v, want only the Places API", hosts)
	}
}

func TestResolveMapsLinkUsesPlaceIDWhenLinkHasOne(t *testing.T) {
	var detailsPath string
	transport := &linkTransport{handle: func(req *http.Request) *http.Response {
		detailsPath = req.URL.Path
		return respond(http.StatusOK, `{"id":"`+hanksPlaceID+`","displayName":{"text":"Hank's Downtown Diner"}}`, nil)
	}}

	place, err := testClient(transport).ResolveMapsLink(t.Context(), hanksDetailsURL)
	if err != nil {
		t.Fatal(err)
	}
	if place.ID != hanksPlaceID || detailsPath != "/v1/places/"+hanksPlaceID {
		t.Fatalf("place = %#v, details path = %q", place, detailsPath)
	}
}

func TestResolveMapsLinkRejectedLinks(t *testing.T) {
	for _, tt := range []struct {
		raw          string
		wantErr      error
		wantRequests int
	}{
		{"https://example.com/maps/place/Hanks", ErrNotMapsLink, 0},
		{"https://maps.app.goo.gl.evil.example/abc", ErrNotMapsLink, 0},
		{"https://evil.example/https://maps.app.goo.gl/abc", ErrNotMapsLink, 0},
		{"https://www.google.com/search?q=hanks", ErrNotMapsLink, 0},
		{"https://goo.gl/maps-other/abc", ErrNotMapsLink, 0},
		{"https://google.com.evil.example/maps/place/Hanks", ErrNotMapsLink, 0},
		{"https://user@maps.app.goo.gl/abc", ErrNotMapsLink, 0},
		{"https://maps.app.goo.gl:8443/abc", ErrNotMapsLink, 0},
		{"http://maps.app.goo.gl/abc", ErrNotMapsLink, 0},
		{"ftp://maps.app.goo.gl/abc", ErrNotMapsLink, 0},
		{"maps.app.goo.gl/abc", ErrNotMapsLink, 0},
		{"not a url", ErrNotMapsLink, 0},
		{"", ErrNotMapsLink, 0},

		// Searches and map views don't identify a single place with a pin.
		{"https://www.google.com/maps", ErrLinkUnresolved, 0},
		{"https://www.google.com/maps/search/?api=1&query=pizza", ErrLinkUnresolved, 0},
		{"https://maps.google.com/?q=pizza", ErrLinkUnresolved, 0},
		{"https://www.google.com/maps/place/35.7796,-78.6382/@35.7796,-78.6382,17z", ErrLinkUnresolved, 0},
		{"https://www.google.com/maps/place/Hank's+Downtown+Diner", ErrLinkUnresolved, 0},
		{"https://www.google.com/maps/place/Hank's+Downtown+Diner/@35.7796,-78.6382,17z", ErrLinkUnresolved, 0},
		{"https://www.google.com/maps/@35.7796,-78.6382,17z", ErrLinkUnresolved, 0},
		{"https://www.google.com/maps/place/@35.7796,-78.6382,17z", ErrLinkUnresolved, 0},

		{"https://maps.app.goo.gl/no-redirect", ErrLinkUnresolved, 1},
		{"https://maps.app.goo.gl/gone", ErrLinkUnresolved, 1},
	} {
		t.Run(tt.raw, func(t *testing.T) {
			transport := &linkTransport{handle: func(req *http.Request) *http.Response {
				if req.URL.Path == "/gone" {
					return respond(http.StatusNotFound, "", nil)
				}
				return respond(http.StatusOK, "<html>", nil)
			}}
			_, err := testClient(transport).ResolveMapsLink(t.Context(), tt.raw)
			if !errors.Is(err, tt.wantErr) || len(transport.requests) != tt.wantRequests {
				t.Fatalf("err = %v, requests = %v, want %v and %d requests", err, transport.requests, tt.wantErr, tt.wantRequests)
			}
		})
	}
}

func TestResolveMapsLinkDoesNotFollowRedirectToOtherHost(t *testing.T) {
	transport := &linkTransport{handle: func(req *http.Request) *http.Response {
		if req.URL.Host == "maps.app.goo.gl" {
			return redirect("https://evil.example/steal")
		}
		return nil
	}}

	_, err := testClient(transport).ResolveMapsLink(t.Context(), "https://maps.app.goo.gl/abc")
	if !errors.Is(err, ErrNotMapsLink) {
		t.Fatalf("err = %v, want ErrNotMapsLink", err)
	}
	if hosts := transport.hosts(); len(hosts) != 1 || !hosts["maps.app.goo.gl"] {
		t.Fatalf("requested hosts = %v, want only maps.app.goo.gl", hosts)
	}
}

func TestResolveMapsLinkMalformedRedirectLocationIsUnresolved(t *testing.T) {
	for _, location := range []string{"http://[::1", "https://maps.app.goo.gl/%zz"} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header()["Location"] = []string{location}
			w.WriteHeader(http.StatusFound)
		}))
		target := mustParse(t, server.URL)
		client := testClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
			clone := req.Clone(req.Context())
			clone.URL.Scheme, clone.URL.Host = target.Scheme, target.Host
			return server.Client().Transport.RoundTrip(clone)
		}))

		_, err := client.ResolveMapsLink(t.Context(), "https://maps.app.goo.gl/abc")
		server.Close()
		if !errors.Is(err, ErrLinkUnresolved) {
			t.Fatalf("location %q: err = %v, want ErrLinkUnresolved", location, err)
		}
	}
}

func TestResolveMapsLinkStopsOnRedirectLoop(t *testing.T) {
	transport := &linkTransport{handle: func(req *http.Request) *http.Response {
		if req.URL.Path == "/a" {
			return redirect("https://maps.app.goo.gl/b")
		}
		return redirect("https://maps.app.goo.gl/a")
	}}

	_, err := testClient(transport).ResolveMapsLink(t.Context(), "https://maps.app.goo.gl/a")
	if !errors.Is(err, ErrLinkUnresolved) || !strings.Contains(err.Error(), "loop") {
		t.Fatalf("err = %v, want redirect loop", err)
	}
	if len(transport.requests) != 2 {
		t.Fatalf("requests = %v, want 2 before the loop is caught", transport.requests)
	}
}

func TestResolveMapsLinkCapsLongRedirectChains(t *testing.T) {
	count := 0
	transport := &linkTransport{handle: func(req *http.Request) *http.Response {
		count++
		return redirect("https://maps.app.goo.gl/hop" + strings.Repeat("x", count))
	}}

	_, err := testClient(transport).ResolveMapsLink(t.Context(), "https://maps.app.goo.gl/start")
	if !errors.Is(err, ErrLinkUnresolved) {
		t.Fatalf("err = %v, want ErrLinkUnresolved", err)
	}
	if len(transport.requests) != mapsLinkMaxRedirects {
		t.Fatalf("requests = %d, want %d", len(transport.requests), mapsLinkMaxRedirects)
	}
}

func TestResolveMapsLinkShortLinkHostFailureIsNotUnresolved(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			transport := &linkTransport{handle: func(*http.Request) *http.Response { return respond(status, "", nil) }}

			_, err := testClient(transport).ResolveMapsLink(t.Context(), "https://maps.app.goo.gl/abc")

			if err == nil || errors.Is(err, ErrLinkUnresolved) || errors.Is(err, ErrNotMapsLink) {
				t.Fatalf("err = %v, want a lookup failure", err)
			}
		})
	}
}

func TestResolveMapsLinkPinComesOnlyFromTheDataSegment(t *testing.T) {
	const onPin = `{"places":[{"id":"onpin","displayName":{"text":"Hank's Downtown Diner"},"location":{"latitude":35.7797,"longitude":-78.6383}}]}`
	tests := []struct {
		name   string
		raw    string
		wantID string
	}{
		{"percent-encoded markers in the data segment", "https://www.google.com/maps/place/Hank's+Downtown+Diner/@35.7796,-78.6382,17z/data=!4m6!3m5%213d35.7797%214d-78.6383!16s%2Fg%2F1", "onpin"},
		{"markers in the place name segment", "https://www.google.com/maps/place/Hank's+!3d35.7797!4d-78.6383/@35.7796,-78.6382,17z", ""},
		{"encoded markers in the place name segment", "https://www.google.com/maps/place/Hank's+%213d35.7797%214d-78.6383/@35.7796,-78.6382,17z", ""},
		{"longitude with trailing junk", "https://www.google.com/maps/place/Hank's+Downtown+Diner/@35.7796,-78.6382,17z/data=!4m6!3m5!8m2!3d35.7797!4d-78.6383junk!16s%2Fg%2F1", ""},
		{"latitude with trailing junk", "https://www.google.com/maps/place/Hank's+Downtown+Diner/@35.7796,-78.6382,17z/data=!4m6!3m5!8m2!3d35.7797junk!4d-78.6383!16s%2Fg%2F1", ""},
		{"pin ending the data segment", "https://www.google.com/maps/place/Hank's+Downtown+Diner/@35.7796,-78.6382,17z/data=!4m6!3m5!8m2!3d35.7797!4d-78.6383", "onpin"},
		{"markers in the view segment", "https://www.google.com/maps/place/Hank's+Downtown+Diner/@!3d35.7797!4d-78.6383,17z", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &linkTransport{handle: func(*http.Request) *http.Response { return respond(http.StatusOK, onPin, nil) }}

			place, err := testClient(transport).ResolveMapsLink(t.Context(), tt.raw)

			if tt.wantID == "" {
				if !errors.Is(err, ErrLinkUnresolved) || len(transport.requests) != 0 {
					t.Fatalf("place = %#v, err = %v, requests = %v, want ErrLinkUnresolved with no search", place, err, transport.requests)
				}
				return
			}
			if err != nil || place.ID != tt.wantID {
				t.Fatalf("place = %#v, err = %v, want %q", place, err, tt.wantID)
			}
		})
	}
}

func TestResolveMapsLinkChoosesAmongNearbyBranchesByPin(t *testing.T) {
	const diner = "Hank's Downtown Diner"
	candidate := func(id, name string, latitude float64) Place {
		return Place{ID: id, DisplayName: Name{Text: name}, Location: Location{Latitude: latitude, Longitude: -78.6383}}
	}
	onPin := candidate("onpin", diner, 35.7797)
	nearby := candidate("nearby", diner, 35.7840) // About 0.3 miles north, inside the search radius.
	farther := candidate("farther", diner, 35.7740)
	north := candidate("north", diner, 35.7804)
	south := candidate("south", diner, 35.7790)
	beside := candidate("beside", diner, 35.7801)

	for _, tt := range []struct {
		name       string
		candidates []Place
		wantID     string // Empty for an unresolved link.
	}{
		{"outside the search radius", []Place{candidate("far", diner, 40)}, ""},
		{"only branch off the pin", []Place{nearby}, ""},
		{"only branch on the pin", []Place{onPin}, "onpin"},
		{"best match listed second", []Place{nearby, onPin}, "onpin"},
		{"best match listed first", []Place{onPin, nearby}, "onpin"},
		{"best match listed third", []Place{nearby, farther, onPin}, "onpin"},
		{"equally close branches", []Place{north, south}, ""},
		{"no branch on the pin", []Place{nearby, farther}, ""},
		{"second branch too close to call", []Place{onPin, beside}, ""},
		{"unrelated neighbor", []Place{onPin, candidate("pizza", "Joe's Pizza", 35.7800)}, "onpin"},
		{"unrelated neighbors on both sides", []Place{candidate("pizza", "Joe's Pizza", 35.7798), onPin, candidate("cafe", "", 35.7796)}, "onpin"},

		{"different restaurant", []Place{candidate("other", "Joe's Pizza", 35.7797)}, ""},
		{"missing name", []Place{candidate("other", "", 35.7797)}, ""},
		{"one shared word", []Place{candidate("other", "Downtown Pizza", 35.7797)}, ""},
		{"reordered words", []Place{candidate("other", "Diner Downtown Hank's", 35.7797)}, ""},
		{"case and punctuation", []Place{candidate("same", "HANKS downtown diner", 35.7797)}, "same"},
		{"longer name", []Place{candidate("longer", "Hank's Downtown Diner & Bar", 35.7797)}, "longer"},
		{"added word", []Place{candidate("famous", "Hank's Famous Downtown Diner", 35.7797)}, "famous"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body, err := json.Marshal(searchResponse{Places: tt.candidates})
			if err != nil {
				t.Fatal(err)
			}
			transport := &linkTransport{handle: func(*http.Request) *http.Response {
				return respond(http.StatusOK, string(body), nil)
			}}
			place, err := testClient(transport).ResolveMapsLink(t.Context(), hanksPlaceURL)
			if tt.wantID == "" {
				if !errors.Is(err, ErrLinkUnresolved) {
					t.Fatalf("place = %#v, err = %v, want ErrLinkUnresolved", place, err)
				}
			} else if err != nil || place == nil || place.ID != tt.wantID {
				t.Fatalf("place = %#v, err = %v, want %q", place, err, tt.wantID)
			}
		})
	}
}

func TestNamesMatchUsesEachFoundWordOnce(t *testing.T) {
	tests := []struct {
		linked, found string
		want          bool
	}{
		{"Pizza Pizza", "Pizza Palace", false},
		{"Pizza Pizza", "Pizza Palace Pizza", true},
		{"Diner Hank's", "Hank's Diner", false},
		{"Hank's Diner", "Hanks Famous Diner", true},
	}
	for _, tt := range tests {
		if got := namesMatch(tt.linked, tt.found); got != tt.want {
			t.Errorf("namesMatch(%q, %q) = %v, want %v", tt.linked, tt.found, got, tt.want)
		}
	}
}

func TestResolveMapsLinkDetailsErrors(t *testing.T) {
	for _, tt := range []struct {
		name           string
		status         int
		body           string
		wantUnresolved bool
	}{
		{"404", http.StatusNotFound, `{"error":{"code":404,"status":"NOT_FOUND"}}`, true},
		{"404 without a body", http.StatusNotFound, "", true},
		{"not found status", http.StatusBadRequest, `{"error":{"status":"NOT_FOUND"}}`, true},
		{"invalid request", http.StatusBadRequest, `{"error":{"status":"INVALID_REQUEST"}}`, true},
		{"malformed place ID", http.StatusBadRequest, `{"error":{"code":400,"message":"Invalid place ID.","status":"INVALID_ARGUMENT"}}`, true},
		{"invalid API key", http.StatusBadRequest, `{"error":{"code":400,"message":"API key not valid.","status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"API_KEY_INVALID","domain":"googleapis.com"}]}}`, false},
		{"expired API key", http.StatusBadRequest, `{"error":{"code":400,"status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_EXPIRED"}]}}`, false},
		{"unparsable body", http.StatusBadRequest, `<html>INVALID_ARGUMENT`, false},
		{"server error", http.StatusServiceUnavailable, `{"error":{"status":"UNAVAILABLE"}}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			transport := &linkTransport{handle: func(*http.Request) *http.Response { return respond(tt.status, tt.body, nil) }}
			_, err := testClient(transport).ResolveMapsLink(t.Context(), hanksDetailsURL)
			if err == nil || errors.Is(err, ErrNotMapsLink) || errors.Is(err, ErrLinkUnresolved) != tt.wantUnresolved {
				t.Fatalf("err = %v, want details failure with unresolved = %t", err, tt.wantUnresolved)
			}
		})
	}
}

func TestResolveMapsLinkNeedsConfiguredClient(t *testing.T) {
	_, err := NewClient("").ResolveMapsLink(t.Context(), hanksPlaceURL)
	if err == nil || errors.Is(err, ErrNotMapsLink) || errors.Is(err, ErrLinkUnresolved) {
		t.Fatalf("err = %v, want a not-configured error", err)
	}
}

func mustParse(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestParseMapsReference(t *testing.T) {
	ref := parseMapsReference(mustParse(t, hanksPlaceURL))
	if ref.name != "Hank's Downtown Diner" || !ref.hasCoords || ref.latitude != 35.7797 || ref.longitude != -78.6383 {
		t.Fatalf("ref = %#v, want the name and the pin from !3d!4d", ref)
	}
	ref = parseMapsReference(mustParse(t, "https://www.google.com/maps/place/Caf%C3%A9+Luna/@35.5,-78.5,15z"))
	if ref.name != "Café Luna" || ref.hasCoords {
		t.Fatalf("ref = %#v, want the name and no pin: the view center is not one", ref)
	}
	ref = parseMapsReference(mustParse(t, "https://www.google.com/maps/place/@Pizza/@35.5,-78.5,15z"))
	if ref.name != "@Pizza" {
		t.Fatalf("ref = %#v, want a name that starts with @ kept", ref)
	}
	ref = parseMapsReference(mustParse(t, "https://www.google.com/maps?q=place_id:"+hanksPlaceID))
	if ref.placeID != hanksPlaceID || ref.name != "" {
		t.Fatalf("ref = %#v", ref)
	}
}
