package places

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestFieldMasksAreScopedToEndpointShape(t *testing.T) {
	if strings.Contains(searchFieldMask, ",id") || strings.Contains(searchFieldMask, ",displayName") {
		t.Fatalf("search field mask must only use places.* paths: %s", searchFieldMask)
	}
	if strings.Contains(detailsFieldMask, "places.") {
		t.Fatalf("details field mask must use unprefixed Place fields: %s", detailsFieldMask)
	}
	if !strings.Contains(detailsFieldMask, "businessStatus") {
		t.Fatalf("details field mask must ask for businessStatus: %s", detailsFieldMask)
	}
}

func TestClientLimitsStatusErrorBodies(t *testing.T) {
	prefix := strings.Repeat("x", 2048)
	client := testClient(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return respond(http.StatusMultipleChoices, prefix+"extra", nil), nil
	}))

	_, err := client.Details(t.Context(), "place-id")
	var detailsErr *detailsStatusError
	if !errors.As(err, &detailsErr) || err.Error() != "google places details status 300: "+prefix {
		t.Errorf("Details error = %T %v", err, err)
	}

	_, err = client.StaticMap(t.Context(), StaticMapRequest{Markers: []StaticMapMarker{{}}})
	if err == nil || err.Error() != "google static map status 300: "+prefix {
		t.Errorf("StaticMap error = %v", err)
	}

	_, err = client.TextSearch(t.Context(), "pizza")
	if err == nil || err.Error() != "google places search status 300: "+prefix {
		t.Errorf("TextSearch error = %v", err)
	}
}

func TestStaticMapURLRequiresMarkers(t *testing.T) {
	if _, err := staticMapURL("api-key", StaticMapRequest{}); err == nil {
		t.Fatal("expected marker validation error")
	}
}

func TestStaticMapURLCentersSingleMarker(t *testing.T) {
	mapURL, err := staticMapURL("api-key", StaticMapRequest{Markers: []StaticMapMarker{{Latitude: 35.7796, Longitude: -78.6382}}})
	if err != nil {
		t.Fatal(err)
	}
	values := staticMapQuery(t, mapURL)

	if values.Get("size") != "640x360" || values.Get("scale") != "2" || values.Get("maptype") != "roadmap" {
		t.Fatalf("unexpected static map basics: %s", values.Encode())
	}
	if values.Get("key") != "api-key" {
		t.Fatalf("key = %q", values.Get("key"))
	}
	if values.Get("center") != "35.779600,-78.638200" || values.Get("zoom") != "13" {
		t.Fatalf("single marker center/zoom = %q/%q", values.Get("center"), values.Get("zoom"))
	}
	if got := values.Get("markers"); got != "color:red|35.779600,-78.638200" {
		t.Fatalf("markers = %q", got)
	}
}

func TestStaticMapURLOmitsCenterAndZoomForMultipleMarkers(t *testing.T) {
	mapURL, err := staticMapURL("api-key", StaticMapRequest{Markers: []StaticMapMarker{
		{Latitude: 35.7796, Longitude: -78.6382},
		{Latitude: 35.7327, Longitude: -78.8503},
	}})
	if err != nil {
		t.Fatal(err)
	}
	values := staticMapQuery(t, mapURL)

	if values.Has("center") || values.Has("zoom") {
		t.Fatalf("multiple markers should rely on implicit positioning, got %s", values.Encode())
	}
	if got := values.Get("markers"); got != "color:red|35.779600,-78.638200|35.732700,-78.850300" {
		t.Fatalf("markers = %q", got)
	}
}

func TestStaticMapURLUsesDeterministicViewport(t *testing.T) {
	mapURL, err := staticMapURL("api-key", StaticMapRequest{
		Markers: []StaticMapMarker{
			{Latitude: 35.7796, Longitude: -78.6382},
			{Latitude: 35.7327, Longitude: -78.8503},
		},
		Viewport: &StaticMapViewport{Latitude: 35.756172, Longitude: -78.744450, Zoom: 11},
	})
	if err != nil {
		t.Fatal(err)
	}
	values := staticMapQuery(t, mapURL)

	if values.Get("center") != "35.756172,-78.744450" || values.Get("zoom") != "11" {
		t.Fatalf("viewport center/zoom = %q/%q", values.Get("center"), values.Get("zoom"))
	}
}

func TestStaticMapURLCapsMarkers(t *testing.T) {
	markers := make([]StaticMapMarker, StaticMapMaxMarkers+25)
	for i := range markers {
		markers[i] = StaticMapMarker{Latitude: 35 + float64(i)*0.001, Longitude: -78 - float64(i)*0.001}
	}

	mapURL, err := staticMapURL("api-key", StaticMapRequest{Markers: markers})
	if err != nil {
		t.Fatal(err)
	}
	values := staticMapQuery(t, mapURL)
	parts := strings.Split(values.Get("markers"), "|")
	if len(parts) != StaticMapMaxMarkers+1 {
		t.Fatalf("markers parts len = %d, want color plus %d markers", len(parts), StaticMapMaxMarkers)
	}
	if len(mapURL) >= 16384 {
		t.Fatalf("map URL length = %d, want under Google Static Maps limit", len(mapURL))
	}
}

func TestStaticMapRedactsRequestErrors(t *testing.T) {
	client := testClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "Get", URL: req.URL.String(), Err: errors.New("network down")}
	}))

	_, err := client.StaticMap(t.Context(), StaticMapRequest{Markers: []StaticMapMarker{{Latitude: 35.7796, Longitude: -78.6382}}})
	if err == nil {
		t.Fatal("expected request error")
	}
	message := err.Error()
	for _, leaked := range []string{client.apiKey, "key=", "maps.googleapis.com"} {
		if strings.Contains(message, leaked) {
			t.Fatalf("static map error leaked %q: %q", leaked, message)
		}
	}
	if !strings.Contains(message, "google static map request failed") {
		t.Fatalf("static map error = %q", message)
	}
}

func staticMapQuery(t *testing.T, mapURL string) url.Values {
	t.Helper()
	parsed, err := url.Parse(mapURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "https" || parsed.Host != "maps.googleapis.com" || parsed.Path != "/maps/api/staticmap" {
		t.Fatalf("unexpected static map endpoint: %s", mapURL)
	}
	return parsed.Query()
}

func testClient(transport http.RoundTripper) *Client {
	return &Client{apiKey: "test-key", http: &http.Client{Transport: transport}}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
