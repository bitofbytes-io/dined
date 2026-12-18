package places

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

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

// Compare the complete body so a missing query, an extra strictTypeFilter
// or a location restriction sent as a bias cannot silently pass.
func TestSearchRequests(t *testing.T) {
	ctx := context.Background()
	const textFields = `"includedType":"restaurant","maxResultCount":10,"rankPreference":"RELEVANCE","languageCode":"en","regionCode":"US"`
	for _, tc := range []struct {
		name, path, body string
		search           func(*Client) ([]Place, error)
	}{
		{"text", "searchText", `{"textQuery":"Kinya Ramen near Durham",` + textFields + `}`,
			func(c *Client) ([]Place, error) { return c.TextSearch(ctx, "Kinya Ramen near Durham") }},
		{"biased text", "searchText", `{"textQuery":"Kinya Ramen",` + textFields + `,
			"locationBias":{"circle":{"center":{"latitude":35.99,"longitude":-78.9},"radius":8047}}}`,
			func(c *Client) ([]Place, error) { return c.TextSearchNear(ctx, "Kinya Ramen", 35.99, -78.9) }},
		{"nearby", "searchNearby", `{"includedTypes":["restaurant"],"maxResultCount":10,"rankPreference":"DISTANCE",
			"locationRestriction":{"circle":{"center":{"latitude":35.99,"longitude":-78.9},"radius":1609}}}`,
			func(c *Client) ([]Place, error) { return c.Nearby(ctx, 35.99, -78.9) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := NewClient("test-key")
			client.http.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || req.URL.String() != "https://places.googleapis.com/v1/places:"+tc.path {
					t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
				}
				if req.Header.Get("X-Goog-Api-Key") != "test-key" || req.Header.Get("X-Goog-FieldMask") != searchFieldMask {
					t.Fatal("missing search headers")
				}
				var got, want map[string]any
				if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("request = %v, want %v", got, want)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(kinyaRamenResponse))}, nil
			})
			found, err := tc.search(client)
			if err != nil {
				t.Fatal(err)
			}
			if len(found) != 1 || found[0].ID != "ChIJkinya" || found[0].DisplayName.Text != "Kinya Ramen" || found[0].PriceLevel != "PRICE_LEVEL_MODERATE" {
				t.Fatalf("unexpected places: %#v", found)
			}
		})
	}
}
