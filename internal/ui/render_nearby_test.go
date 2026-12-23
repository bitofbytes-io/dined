package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/apptime"
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/google/uuid"
)

func nearbyTestPlaces() []places.Place {
	return []places.Place{
		{ID: "place-deli", DisplayName: places.Name{Text: "Third Street Deli"}, Address: "62 N 3rd St, Dublin, OH", Rating: 4.5, PriceLevel: "PRICE_LEVEL_INEXPENSIVE", Location: places.Location{Latitude: 40.1, Longitude: -83.1}, Types: []string{"sandwich_shop"}},
		{ID: "place-noodle", DisplayName: places.Name{Text: "Lucky Noodle Bar"}, Address: "1 Noodle Way"},
	}
}

func TestRenderDinedStampOnNearby(t *testing.T) {
	restaurantID := uuid.New()
	dined := map[string]*RestaurantResult{"place-deli": {
		Restaurant:    model.Restaurant{ID: restaurantID, Name: "Third Street Deli"},
		LatestVisit:   &model.Visit{VisitedAt: time.Date(2026, 6, 12, 18, 0, 0, 0, apptime.EasternLocation())},
		VisitCount:    3,
		AverageRating: 7.5,
		HasAverage:    true,
	}}
	want := `<a class="dined-stamp" href="/restaurants/` + restaurantID.String() + `">Dined 3x · Avg 7.5 · Last Jun 2026</a>`
	layout := LayoutData{Authenticated: true}
	nearby := renderPage(t, "nearby", NearbyData{PlaceResults: PlaceResults{
		LayoutData: layout, Places: nearbyTestPlaces(), DinedPlaces: dined,
		HasLocation: true, OriginLatitude: 40.1, OriginLongitude: -83.1,
	}})
	requireFragments(t, nearby, want, "&lt;0.1 mi")
	if stamps := strings.Count(nearby, `class="dined-stamp"`); stamps != 1 {
		t.Fatalf("nearby page has %d stamps, want one", stamps)
	}
}
