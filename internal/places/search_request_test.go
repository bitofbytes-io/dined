package places

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// googleRequestFields lists the request-body fields Places API (New) documents
// for each endpoint. Google answers 400 INVALID_ARGUMENT to any other field.
var googleRequestFields = map[string][]string{
	"/v1/places:searchText": {
		"textQuery", "languageCode", "regionCode", "rankPreference", "includedType", "openNow",
		"minRating", "maxResultCount", "pageSize", "pageToken", "priceLevels", "strictTypeFiltering",
		"locationBias", "locationRestriction", "evOptions", "routingParameters", "searchAlongRouteParameters",
		"includePureServiceAreaBusinesses", "includeFutureOpeningBusinesses",
	},
	"/v1/places:searchNearby": {
		"languageCode", "regionCode", "includedTypes", "excludedTypes", "includedPrimaryTypes",
		"excludedPrimaryTypes", "maxResultCount", "rankPreference", "locationRestriction", "routingParameters",
		"includeFutureOpeningBusinesses",
	},
}

const kinyaRamenResponse = `{"places":[{
	"id":"ChIJkinya",
	"types":["ramen_restaurant","restaurant","food","point_of_interest","establishment"],
	"nationalPhoneNumber":"(919) 555-0142",
	"formattedAddress":"326 Blackwell St, Durham, NC 27701, USA",
	"rating":4.6,
	"websiteUri":"https://kinyaramen.example/",
	"priceLevel":"PRICE_LEVEL_MODERATE",
	"displayName":{"text":"Kinya Ramen","languageCode":"en"},
	"location":{"latitude":35.99,"longitude":-78.9}
}]}`

// fakeGooglePlaces answers like Places API (New): a 400 for a request field it
// does not document, else a realistic search response.
func fakeGooglePlaces(t *testing.T) *http.Client {
	t.Helper()
	return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		reply := func(status int, body string) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
		}
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		for name := range body {
			if !slices.Contains(googleRequestFields[req.URL.Path], name) {
				message, _ := json.Marshal("Invalid JSON payload received. Unknown name \"" + name + "\": Cannot find field.")
				return reply(http.StatusBadRequest, `{"error":{"code":400,"message":`+string(message)+`,"status":"INVALID_ARGUMENT"}}`)
			}
		}
		return reply(http.StatusOK, kinyaRamenResponse)
	})}
}

func TestFakeGooglePlacesSearchFields(t *testing.T) {
	client := fakeGooglePlaces(t)
	for _, tt := range []struct {
		endpoint string
		field    string
		want     int
	}{
		{"searchText", "includePureServiceAreaBusinesses", http.StatusOK},
		{"searchText", "includeFutureOpeningBusinesses", http.StatusOK},
		{"searchText", "strictTypeFilter", http.StatusBadRequest},
		{"searchNearby", "includePureServiceAreaBusinesses", http.StatusBadRequest},
		{"searchNearby", "includeFutureOpeningBusinesses", http.StatusOK},
	} {
		t.Run(tt.endpoint+"/"+tt.field, func(t *testing.T) {
			body := strings.NewReader(`{"` + tt.field + `":true}`)
			resp, err := client.Post("https://places.googleapis.com/v1/places:"+tt.endpoint, "application/json", body)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != tt.want {
				t.Fatalf("got status %d, want %d", resp.StatusCode, tt.want)
			}
		})
	}
}

func TestSearchRequestsUseOnlyFieldsGoogleDocuments(t *testing.T) {
	client := &Client{apiKey: "test-key", http: fakeGooglePlaces(t)}
	ctx := context.Background()

	searches := map[string]func() ([]Place, error){
		"TextSearch":     func() ([]Place, error) { return client.TextSearch(ctx, "Kinya Ramen near Durham") },
		"TextSearchNear": func() ([]Place, error) { return client.TextSearchNear(ctx, "Kinya Ramen", 35.99, -78.9) },
		"Nearby":         func() ([]Place, error) { return client.Nearby(ctx, 35.99, -78.9) },
	}
	for name, search := range searches {
		t.Run(name, func(t *testing.T) {
			found, err := search()
			if err != nil {
				t.Fatalf("search failed: %v", err)
			}
			if len(found) != 1 || found[0].ID != "ChIJkinya" || found[0].DisplayName.Text != "Kinya Ramen" || found[0].PriceLevel != "PRICE_LEVEL_MODERATE" {
				t.Fatalf("unexpected places: %#v", found)
			}
		})
	}
}
