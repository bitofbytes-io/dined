package places

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	apiKey string
	http   *http.Client
}

type StaticMapMarker struct {
	Latitude  float64
	Longitude float64
}

type StaticMapViewport struct {
	Latitude  float64
	Longitude float64
	Zoom      int
}

type StaticMapRequest struct {
	Markers  []StaticMapMarker
	Viewport *StaticMapViewport
}

type StaticMapImage struct {
	Data        []byte
	ContentType string
}

type searchResponse struct {
	Places []Place `json:"places"`
}

const searchFieldMask = "places.id,places.displayName,places.formattedAddress,places.addressComponents,places.location,places.nationalPhoneNumber,places.websiteUri,places.rating,places.priceLevel,places.types"
const detailsFieldMask = "id,displayName,formattedAddress,addressComponents,location,nationalPhoneNumber,websiteUri,rating,priceLevel,types,businessStatus"
const staticMapEndpoint = "https://maps.googleapis.com/maps/api/staticmap"
const staticMapMaxBytes = 4 << 20
const (
	StaticMapMaxMarkers = 100
	StaticMapWidth      = 640
	StaticMapHeight     = 360
)

func NewClient(apiKey string) *Client {
	return &Client{
		apiKey: apiKey,
		http: &http.Client{
			Timeout: 8 * time.Second,
		},
	}
}

func (c *Client) Configured() bool {
	return c != nil && strings.TrimSpace(c.apiKey) != ""
}

func (c *Client) TextSearch(ctx context.Context, query string) ([]Place, error) {
	return c.postSearch(ctx, "https://places.googleapis.com/v1/places:searchText", textSearchBody(query))
}

func (c *Client) TextSearchNear(ctx context.Context, query string, lat, lng float64) ([]Place, error) {
	return c.postSearch(ctx, "https://places.googleapis.com/v1/places:searchText", textSearchNearBody(query, lat, lng))
}

func textSearchNearBody(query string, lat, lng float64) map[string]any {
	body := textSearchBody(query)
	body["locationBias"] = map[string]any{
		"circle": map[string]any{
			"center": map[string]float64{
				"latitude":  lat,
				"longitude": lng,
			},
			"radius": 8047.0,
		},
	}
	return body
}

func textSearchBody(query string) map[string]any {
	return map[string]any{
		"textQuery":      query,
		"includedType":   "restaurant",
		"maxResultCount": 10,
		"rankPreference": "RELEVANCE",
		"languageCode":   "en",
		"regionCode":     "US",
	}
}

func (c *Client) Nearby(ctx context.Context, lat, lng float64) ([]Place, error) {
	body := map[string]any{
		"includedTypes":  []string{"restaurant"},
		"maxResultCount": 10,
		"rankPreference": "DISTANCE",
		"locationRestriction": map[string]any{
			"circle": map[string]any{
				"center": map[string]float64{
					"latitude":  lat,
					"longitude": lng,
				},
				"radius": 1609.0,
			},
		},
	}
	return c.postSearch(ctx, "https://places.googleapis.com/v1/places:searchNearby", body)
}

// detailsStatusError is a non-success answer from the Place Details endpoint.
type detailsStatusError struct {
	status int
	body   string
}

func (e *detailsStatusError) Error() string {
	return fmt.Sprintf("google places details status %d: %s", e.status, e.body)
}

// unknownPlace reports whether Google said the place ID does not exist or is
// malformed (HTTP 404, or a NOT_FOUND, INVALID_REQUEST or INVALID_ARGUMENT
// status), as opposed to the request itself failing. INVALID_ARGUMENT also
// carries credential errors, told apart by a detail reason, so those stay
// lookup failures.
func (e *detailsStatusError) unknownPlace() bool {
	var payload struct {
		Error struct {
			Status  string `json:"status"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	// An unparsable body (say, one cut off at the read limit) leaves only the HTTP status to go on.
	_ = json.Unmarshal([]byte(e.body), &payload)
	for _, detail := range payload.Error.Details {
		if requestFailureReason(detail.Reason) {
			return false
		}
	}
	if e.status == http.StatusNotFound {
		return true
	}
	switch payload.Error.Status {
	case "NOT_FOUND", "INVALID_REQUEST", "INVALID_ARGUMENT":
		return true
	}
	return false
}

// requestFailureReason reports whether an error detail reason blames the
// credentials, the API's availability or the quota rather than the place ID.
func requestFailureReason(reason string) bool {
	switch reason {
	case "SERVICE_DISABLED", "RATE_LIMIT_EXCEEDED", "RESOURCE_EXHAUSTED", "ACCESS_TOKEN_EXPIRED", "CONSUMER_INVALID", "BILLING_DISABLED":
		return true
	}
	return strings.HasPrefix(reason, "API_KEY_")
}

func (c *Client) Details(ctx context.Context, placeID string) (*Place, error) {
	endpoint := "https://places.googleapis.com/v1/places/" + url.PathEscape(placeID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	c.addHeaders(req, detailsFieldMask)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		return nil, &detailsStatusError{status: res.StatusCode, body: string(data)}
	}
	var place Place
	if err := json.NewDecoder(res.Body).Decode(&place); err != nil {
		return nil, err
	}
	return &place, nil
}

func (c *Client) StaticMap(ctx context.Context, request StaticMapRequest) (*StaticMapImage, error) {
	if c == nil {
		return nil, fmt.Errorf("google places client is not configured")
	}
	mapURL, err := staticMapURL(c.apiKey, request)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mapURL, nil)
	if err != nil {
		return nil, err
	}
	httpClient := c.http
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	res, err := httpClient.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("google static map request failed: %w", ctxErr)
		}
		return nil, fmt.Errorf("google static map request failed")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		return nil, fmt.Errorf("google static map status %d: %s", res.StatusCode, string(data))
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, staticMapMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > staticMapMaxBytes {
		return nil, fmt.Errorf("google static map response too large")
	}
	contentType := res.Header.Get("Content-Type")
	if strings.TrimSpace(contentType) == "" {
		contentType = "image/png"
	}
	return &StaticMapImage{Data: data, ContentType: contentType}, nil
}

func staticMapURL(apiKey string, request StaticMapRequest) (string, error) {
	if strings.TrimSpace(apiKey) == "" {
		return "", fmt.Errorf("google places api key is not configured")
	}
	markers := request.Markers
	if len(markers) == 0 {
		return "", fmt.Errorf("static map requires at least one marker")
	}
	if len(markers) > StaticMapMaxMarkers {
		markers = markers[:StaticMapMaxMarkers]
	}

	values := url.Values{}
	values.Set("size", fmt.Sprintf("%dx%d", StaticMapWidth, StaticMapHeight))
	values.Set("scale", "2")
	values.Set("maptype", "roadmap")
	values.Set("key", apiKey)

	markerValues := []string{"color:red"}
	for _, marker := range markers {
		coordinate, err := staticMapCoordinate(marker)
		if err != nil {
			return "", err
		}
		markerValues = append(markerValues, coordinate)
	}
	values.Add("markers", strings.Join(markerValues, "|"))

	if request.Viewport != nil {
		coordinate, err := staticMapCoordinate(StaticMapMarker{
			Latitude:  request.Viewport.Latitude,
			Longitude: request.Viewport.Longitude,
		})
		if err != nil {
			return "", err
		}
		values.Set("center", coordinate)
		values.Set("zoom", strconv.Itoa(request.Viewport.Zoom))
	} else if len(markers) == 1 {
		coordinate, err := staticMapCoordinate(markers[0])
		if err != nil {
			return "", err
		}
		values.Set("center", coordinate)
		values.Set("zoom", "13")
	}

	return staticMapEndpoint + "?" + values.Encode(), nil
}

func staticMapCoordinate(marker StaticMapMarker) (string, error) {
	if math.IsNaN(marker.Latitude) || math.IsInf(marker.Latitude, 0) || math.IsNaN(marker.Longitude) || math.IsInf(marker.Longitude, 0) {
		return "", fmt.Errorf("invalid marker coordinate")
	}
	return fmt.Sprintf("%.6f,%.6f", marker.Latitude, marker.Longitude), nil
}

func (c *Client) postSearch(ctx context.Context, endpoint string, body any) ([]Place, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.addHeaders(req, searchFieldMask)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		return nil, fmt.Errorf("google places search status %d: %s", res.StatusCode, string(data))
	}
	var parsed searchResponse
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	return parsed.Places, nil
}

func (c *Client) addHeaders(req *http.Request, fieldMask string) {
	req.Header.Set("X-Goog-Api-Key", c.apiKey)
	req.Header.Set("X-Goog-FieldMask", fieldMask)
}
