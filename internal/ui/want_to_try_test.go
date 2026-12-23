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

func wantToTryTestPlaces() []places.Place {
	return []places.Place{
		{ID: "place-deli", DisplayName: places.Name{Text: "Third Street Deli"}, Address: "62 N 3rd St, Dublin, OH", Rating: 4.5, PriceLevel: "PRICE_LEVEL_INEXPENSIVE", Location: places.Location{Latitude: 40.1, Longitude: -83.1}, Types: []string{"sandwich_shop"}},
		{ID: "place-noodle", DisplayName: places.Name{Text: "Lucky Noodle Bar"}, Address: "1 Noodle Way"},
	}
}

func TestRenderPlaceRowsOfferWantToTry(t *testing.T) {
	for _, page := range []string{"nearby", "search"} {
		t.Run(page, func(t *testing.T) {
			layout := LayoutData{Authenticated: true, WantToTrySheet: &WantToTrySheetData{
				RequestURI:      "/" + page + "?q=deli",
				WantToTryKeys:   map[string]bool{"place-noodle": true},
				WantToTryFields: WantToTryFields{People: []model.Person{{ID: uuid.New(), Name: "Caleb"}}},
			}}
			var rendered string
			if page == "nearby" {
				rendered = renderPage(t, page, NearbyData{PlaceResults: PlaceResults{LayoutData: layout, Places: wantToTryTestPlaces()}})
			} else {
				rendered = renderPage(t, page, SearchData{LayoutData: layout, Places: wantToTryTestPlaces()})
			}
			requireFragments(t, rendered,
				`<a class="want-link" href="/want-to-try/new?address=62&#43;N&#43;3rd&#43;St%2C&#43;Dublin%2C&#43;OH&amp;category=`,
				`google_place_id=place-deli`,
				`google_price_level=1`,
				`google_rating=4.5`,
				`latitude=40.100000`,
				`return_to=%2F`+page+`%3Fq%3Ddeli`,
				`hx-boost="false" data-want-to-try-open data-want-to-try-name="Third Street Deli" data-want-to-try-address="62 N 3rd St, Dublin, OH"`,
				`<span class="want-on">✓ On Want to Try</span>`,
				`<dialog class="want-sheet" id="want-to-try-sheet"`,
				`<option value="everybody">Everybody</option><option value="`,
			)
			if strings.Count(rendered, "data-want-to-try-open") != 1 {
				t.Fatalf("only the unlisted place should offer + Want to Try:\n%s", rendered)
			}
		})
	}
}

func TestRenderPlaceRowsHideWantToTryWhenLoggedOut(t *testing.T) {
	rendered := renderPage(t, "nearby", NearbyData{PlaceResults: PlaceResults{
		LayoutData: LayoutData{WantToTrySheet: &WantToTrySheetData{}},
		Places:     wantToTryTestPlaces(),
	}})
	if strings.Contains(rendered, "+ Want to Try") || strings.Contains(rendered, "data-want-to-try-open") || strings.Contains(rendered, "want-to-try-sheet") {
		t.Fatalf("logged-out nearby should not offer + Want to Try:\n%s", rendered)
	}
}

func TestRenderWantToTryListPickLinkStartsHidden(t *testing.T) {
	note := "Brisket sells out by 7."
	category, city := "BBQ", "Westerville"
	rendered := renderPage(t, "want-to-try", WantToTryData{WantToTryItems: []model.WantToTryItem{{
		ID:         uuid.New(),
		Restaurant: model.Restaurant{ID: uuid.New(), Name: "Smoke & Pine BBQ", Category: &category, City: &city},
		Note:       &note,
		CreatedAt:  time.Now().Add(-22 * 24 * time.Hour),
	}}})
	requireFragments(t, rendered,
		`1 place we want to try`,
		`data-want-to-try-name="Smoke &amp; Pine BBQ"`,
		`<span class="want-meta">BBQ · Westerville</span>`,
		`<p class="want-note">Brisket sells out by 7.</p>`,
		`Everybody&#39;s idea · 3 weeks ago`,
		`<p class="want-pick" data-want-to-try-pick-area hidden>`,
	)
}

func TestWantToTryAge(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		ago  time.Duration
		want string
	}{
		{time.Hour, "today"},
		{30 * time.Hour, "yesterday"},
		{5 * 24 * time.Hour, "5 days ago"},
		{8 * 24 * time.Hour, "1 week ago"},
		{15 * 24 * time.Hour, "2 weeks ago"},
		{45 * 24 * time.Hour, "1 month ago"},
		{70 * 24 * time.Hour, "2 months ago"},
		{400 * 24 * time.Hour, "1 year ago"},
		{800 * 24 * time.Hour, "2 years ago"},
	} {
		if got := wantToTryAge(now.Add(-test.ago), now); got != test.want {
			t.Fatalf("age %v = %q, want %q", test.ago, got, test.want)
		}
	}
}

func TestWantToTryPlaceLine(t *testing.T) {
	category, city, address := "Japanese", "Dublin", "1 Noodle Way"
	for _, test := range []struct {
		restaurant model.Restaurant
		want       string
	}{
		{model.Restaurant{Category: &category, City: &city, Address: &address}, "Japanese · Dublin"},
		{model.Restaurant{City: &city, Address: &address}, "Dublin"},
		{model.Restaurant{Address: &address}, "1 Noodle Way"},
		{model.Restaurant{}, ""},
	} {
		if got := wantToTryPlaceLine(test.restaurant); got != test.want {
			t.Fatalf("place line = %q, want %q", got, test.want)
		}
	}
	if got := wantToTryIdea(&model.Person{Name: "Caleb"}); got != "Caleb's idea" {
		t.Fatalf("idea = %q", got)
	}
	if got := wantToTryIdea(nil); got != "Everybody's idea" {
		t.Fatalf("idea = %q", got)
	}
}

func TestRenderDinedStampOnlyOnNearby(t *testing.T) {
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
		LayoutData: layout, Places: wantToTryTestPlaces(), DinedPlaces: dined,
		HasLocation: true, OriginLatitude: 40.1, OriginLongitude: -83.1,
	}})
	requireFragments(t, nearby, want, "&lt;0.1 mi")
	if stamps := strings.Count(nearby, `class="dined-stamp"`); stamps != 1 {
		t.Fatalf("nearby page has %d stamps, want one", stamps)
	}
	search := renderPage(t, "search", SearchData{LayoutData: layout, Places: wantToTryTestPlaces()})
	if strings.Contains(search, `class="dined-stamp"`) || strings.Contains(search, " mi · ") {
		t.Fatalf("search page shows visit history or distance:\n%s", search)
	}
}
