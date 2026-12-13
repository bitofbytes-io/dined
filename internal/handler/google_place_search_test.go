package handler

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/bitofbytes-io/dined/internal/ui"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func ramenPlace(id, name string) places.Place {
	return places.Place{
		ID:                id,
		DisplayName:       places.Name{Text: name},
		Address:           "12 Bull St, Durham, NC",
		AddressComponents: []places.AddressComponent{{LongText: "Durham", Types: []string{"locality"}}},
		Location:          places.Location{Latitude: 35.99, Longitude: -78.9},
		Phone:             "919-555-0123",
		Website:           "https://ramen.example",
		Rating:            4.6,
		PriceLevel:        "PRICE_LEVEL_MODERATE",
		Types:             []string{"japanese_restaurant"},
	}
}

func getPage(handle http.HandlerFunc, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handle(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil))
	return rec
}

func TestSearchNearNarrowsGoogleResults(t *testing.T) {
	fake := &fakeGooglePlacesClient{configured: true, textPlaces: []places.Place{ramenPlace("ramen-1", "Bull City Ramen")}}
	h := New(nil, repository.NewMemoryStore(), fake, nil, nil)

	rec := getPage(h.Search, "/search?q=ramen&near=Durham")

	if len(fake.textQueries) != 1 || fake.textQueries[0] != "ramen near Durham" {
		t.Fatalf("text queries = %v, want the area added to the query", fake.textQueries)
	}
	body := rec.Body.String()
	for _, want := range []string{"Bull City Ramen", `name="near" type="search" value="Durham"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("search page missing %q:\n%s", want, body)
		}
	}
	if rec := getPage(h.Search, "/search?q=ramen&near="+strings.Repeat("a", maxPlacesQueryLength+1)); rec.Code != http.StatusBadRequest {
		t.Fatalf("overlong near status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestSearchRedirectKeepsNear(t *testing.T) {
	for _, tt := range []struct{ q, near, want string }{
		{"", "", "/search"},
		{"Amigos", "", "/search?q=Amigos"},
		{"ramen bar", "Durham, NC", "/search?near=Durham%2C+NC&q=ramen+bar"},
	} {
		if got := searchRedirect(tt.q, tt.near); got != tt.want {
			t.Fatalf("searchRedirect(%q, %q) = %q, want %q", tt.q, tt.near, got, tt.want)
		}
	}
}

func TestLogPageFindsGooglePlacesByNameAndArea(t *testing.T) {
	var found []places.Place
	for i := range 12 {
		found = append(found, ramenPlace("ramen-"+strconv.Itoa(i), "Ramen "+strconv.Itoa(i)))
	}
	fake := &fakeGooglePlacesClient{configured: true, textPlaces: found}
	h := New(nil, repository.NewMemoryStore(), fake, nil, nil)

	body := getPage(h.LogPage, "/log?place_q=ramen&place_near=Durham").Body.String()

	if len(fake.textQueries) != 1 || fake.textQueries[0] != "ramen near Durham" {
		t.Fatalf("text queries = %v", fake.textQueries)
	}
	if got := strings.Count(body, ">Use this place</a>"); got != maxFoundPlaces {
		t.Fatalf("Use this place links = %d, want %d", got, maxFoundPlaces)
	}
	// The link prefills the form exactly as the Search and Nearby "Log this dine" links do.
	want := `href="` + ui.LogPlaceURL(found[0]) + `"`
	if !strings.Contains(html.UnescapeString(body), want) {
		t.Fatalf("body missing %s", want)
	}
	for _, field := range []string{"restaurant_name=Ramen+0", "google_place_id=ramen-0", "city=Durham", "phone=", "website=", "google_rating=4.6", "google_price_level=2", "latitude=35.990000", "longitude=-78.900000", "category=Japanese", "price_level=2"} {
		if !strings.Contains(ui.LogPlaceURL(found[0]), field) {
			t.Fatalf("log link missing %q: %s", field, ui.LogPlaceURL(found[0]))
		}
	}
	if !strings.Contains(body, `name="place_near" type="search" value="Durham"`) {
		t.Fatalf("area not kept in the form:\n%s", body)
	}
}

func TestLogPageKeepsWantToTryItemThroughGoogleSearch(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	hanks, err := store.Restaurants(ctx, "Hank")
	if err != nil || len(hanks) != 1 {
		t.Fatalf("restaurants = %v, err = %v", hanks, err)
	}
	itemID, err := store.SaveWantToTry(ctx, model.WantToTryInput{RestaurantID: &hanks[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeGooglePlacesClient{configured: true, textPlaces: []places.Place{ramenPlace("ramen-1", "Bull City Ramen")}}
	h := New(nil, store, fake, nil, nil)

	body := getPage(h.LogPage, "/log?want_to_try="+itemID.String()+"&place_q=ramen").Body.String()

	if got := strings.Count(body, `name="want_to_try" value="`+itemID.String()+`"`); got != 3 {
		t.Fatalf("want_to_try fields = %d, want 3 (log form and both Google forms)", got)
	}
	if !strings.Contains(html.UnescapeString(body), "&want_to_try="+itemID.String()+`">Use this place`) {
		t.Fatalf("Use this place link dropped the Want to Try item:\n%s", body)
	}

	// Opened from that link, the form shows the chosen place, not the item's restaurant.
	body = getPage(h.LogPage, "/log?want_to_try="+itemID.String()+"&restaurant_name=Bull+City+Ramen&google_place_id=ramen-1").Body.String()
	for _, want := range []string{`name="restaurant_name" list="restaurant-options" placeholder="Search or add restaurant" value="Bull City Ramen"`, `name="google_place_id" placeholder="Optional" value="ramen-1"`, `name="want_to_try" value="` + itemID.String() + `"`, `name="restaurant_id" value=""`} {
		if !strings.Contains(body, want) {
			t.Fatalf("log form missing %q:\n%s", want, body)
		}
	}
}

func TestLogPageMapsLinkReloadsPrefilledForm(t *testing.T) {
	place := ramenPlace("ramen-1", "Bull City Ramen")
	fake := &fakeGooglePlacesClient{configured: true, linkPlace: &place}
	h := New(nil, repository.NewMemoryStore(), fake, nil, nil)

	rec := getPage(h.LogPage, "/log?maps_url="+url.QueryEscape("https://maps.app.goo.gl/abc"))

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != ui.LogPlaceURL(place) {
		t.Fatalf("status = %d, location = %q, want a redirect to %q", rec.Code, rec.Header().Get("Location"), ui.LogPlaceURL(place))
	}
	if len(fake.linkRequests) != 1 || fake.linkRequests[0] != "https://maps.app.goo.gl/abc" {
		t.Fatalf("link requests = %v", fake.linkRequests)
	}
}

func TestLogPageGoogleSearchFailuresStillRenderThePage(t *testing.T) {
	tests := []struct {
		name    string
		fake    *fakeGooglePlacesClient
		target  string
		message string
		calls   int
	}{
		{"not a maps link", &fakeGooglePlacesClient{configured: true}, "/log?maps_url=" + url.QueryEscape("https://example.com/maps/place/x"), notMapsLinkMessage, 0},
		{"unresolved link", &fakeGooglePlacesClient{configured: true, linkErr: places.ErrLinkUnresolved}, "/log?maps_url=" + url.QueryEscape("https://maps.app.goo.gl/abc"), unresolvedMapsLinkMessage, 1},
		{"link lookup fails", &fakeGooglePlacesClient{configured: true, linkErr: errors.New("boom")}, "/log?maps_url=" + url.QueryEscape("https://maps.app.goo.gl/abc"), mapsLinkLookupFailMessage, 1},
		{"search fails", &fakeGooglePlacesClient{configured: true, textErr: errors.New("boom")}, "/log?place_q=ramen", placeSearchFailedMessage, 0},
		{"no results", &fakeGooglePlacesClient{configured: true}, "/log?place_q=ramen", placeSearchEmptyMessage, 0},
		{"not configured", &fakeGooglePlacesClient{}, "/log?place_q=ramen", "Google Places is not configured", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getPage(New(nil, repository.NewMemoryStore(), tt.fake, nil, nil).LogPage, tt.target)

			body := rec.Body.String()
			if rec.Code != http.StatusOK || !strings.Contains(body, strings.ReplaceAll(tt.message, "'", "&#39;")) || !strings.Contains(body, "Save Dine") {
				t.Fatalf("status = %d, want the log page with %q:\n%s", rec.Code, tt.message, body)
			}
			if len(tt.fake.linkRequests) != tt.calls || (!tt.fake.configured && len(tt.fake.textQueries) != 0) {
				t.Fatalf("resolver calls = %v, text queries = %v", tt.fake.linkRequests, tt.fake.textQueries)
			}
		})
	}
}

// manualRestaurant logs a dine at a restaurant with no Google place and returns it with that visit's ID.
func manualRestaurant(t *testing.T, store *repository.MemoryStore) (model.Restaurant, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	people, err := store.People(ctx)
	if err != nil {
		t.Fatal(err)
	}
	visitID, err := store.CreateVisit(ctx, model.VisitInput{
		RestaurantName: "Manual Ramen", Address: "1 Old Road", City: "Apex", Category: "American",
		VisitedAt: time.Now(), PickerID: &people[0].ID, PriceLevel: 2, Ratings: map[uuid.UUID]float64{people[0].ID: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	visit, err := store.Visit(ctx, *visitID)
	if err != nil || visit == nil {
		t.Fatalf("visit = %v, err = %v", visit, err)
	}
	return visit.Restaurant, *visitID
}

func restaurantRequest(method, target string, id uuid.UUID, form url.Values) *http.Request {
	var req *http.Request
	if form == nil {
		req = httptest.NewRequestWithContext(context.Background(), method, target, nil)
	} else {
		req = httptest.NewRequestWithContext(context.Background(), method, target, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("id", id.String())
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeContext))
}

func TestLinkRestaurantGoogleOverwritesFromGooglePlace(t *testing.T) {
	store := repository.NewMemoryStore()
	restaurant, visitID := manualRestaurant(t, store)
	place := ramenPlace("ramen-1", "Bull City Ramen")
	h := New(nil, store, &fakeGooglePlacesClient{configured: true, detailsPlace: &place}, nil, nil)
	rec := httptest.NewRecorder()

	h.LinkRestaurantGoogle(rec, restaurantRequest(http.MethodPost, "/restaurants/"+restaurant.ID.String()+"/google-link", restaurant.ID,
		url.Values{"google_place_id": {"ramen-1"}, "return_visit_id": {visitID.String()}}))

	want := "/restaurants/" + restaurant.ID.String() + "/edit?google_refresh=linked&return_visit_id=" + visitID.String()
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != want {
		t.Fatalf("status = %d, location = %q, want %q", rec.Code, rec.Header().Get("Location"), want)
	}
	linked, err := store.Restaurant(context.Background(), restaurant.ID)
	if err != nil || linked == nil {
		t.Fatalf("restaurant = %v, err = %v", linked, err)
	}
	if linked.Name != "Bull City Ramen" || *linked.Address != "12 Bull St, Durham, NC" || *linked.City != "Durham" || *linked.GooglePlaceID != "ramen-1" ||
		*linked.Phone != "919-555-0123" || *linked.Website != "https://ramen.example" || *linked.GoogleRating != 4.6 || *linked.GooglePriceLevel != 2 ||
		*linked.Category != "Japanese" || *linked.Latitude != 35.99 || *linked.Longitude != -78.9 {
		t.Fatalf("linked restaurant = %#v, want Google's values", linked)
	}
	if got := googleRefreshNotice("linked"); got != "Linked to Google place" {
		t.Fatalf("notice = %q", got)
	}
}

func TestLinkRestaurantGoogleSuggestsClosure(t *testing.T) {
	store := repository.NewMemoryStore()
	restaurant, _ := manualRestaurant(t, store)
	place := ramenPlace("ramen-1", "Bull City Ramen")
	place.BusinessStatus = places.BusinessStatusClosedPermanently
	h := New(nil, store, &fakeGooglePlacesClient{configured: true, detailsPlace: &place}, nil, nil)
	rec := httptest.NewRecorder()

	h.LinkRestaurantGoogle(rec, restaurantRequest(http.MethodPost, "/", restaurant.ID, url.Values{"google_place_id": {"ramen-1"}}))

	if got := rec.Header().Get("Location"); !strings.Contains(got, "google_refresh=closed") {
		t.Fatalf("location = %q, want the permanently closed notice", got)
	}
}

func TestLinkRestaurantGoogleRefusals(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	restaurant, visitID := manualRestaurant(t, store)
	owner, err := store.Restaurants(ctx, "Hank")
	if err != nil || len(owner) != 1 {
		t.Fatalf("restaurants = %v, err = %v", owner, err)
	}
	place := ramenPlace("demo-hanks", "Bull City Ramen")
	post := func(h *Handler, id uuid.UUID, placeID string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.LinkRestaurantGoogle(rec, restaurantRequest(http.MethodPost, "/", id, url.Values{"google_place_id": {placeID}, "return_visit_id": {visitID.String()}}))
		return rec
	}

	// A place another restaurant owns is named in the message, and nothing changes.
	rec := post(New(nil, store, &fakeGooglePlacesClient{configured: true, detailsPlace: &place}, nil, nil), restaurant.ID, "demo-hanks")
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, "That Google place is already saved as Hank&#39;s Downtown Diner.") {
		t.Fatalf("conflict status = %d, body:\n%s", rec.Code, body)
	}
	if after, _ := store.Restaurant(ctx, restaurant.ID); after.Name != "Manual Ramen" || after.GooglePlaceID != nil {
		t.Fatalf("restaurant after conflict = %#v, want it unchanged", after)
	}

	// Places not configured: back to the edit page with a notice, keeping the visit.
	rec = post(New(nil, store, &fakeGooglePlacesClient{}, nil, nil), restaurant.ID, "ramen-1")
	if got, want := rec.Header().Get("Location"), "/restaurants/"+restaurant.ID.String()+"/edit?google_refresh=unconfigured&return_visit_id="+visitID.String(); got != want {
		t.Fatalf("unconfigured location = %q, want %q", got, want)
	}

	// Google can't give the place's details.
	rec = post(New(nil, store, &fakeGooglePlacesClient{configured: true}, nil, nil), restaurant.ID, "ramen-1")
	if got := rec.Header().Get("Location"); !strings.Contains(got, "google_refresh=link-failed") {
		t.Fatalf("details failure location = %q", got)
	}

	// A restaurant already linked to a different place is not relinked.
	rec = post(New(nil, store, &fakeGooglePlacesClient{configured: true, detailsPlace: &place}, nil, nil), owner[0].ID, "ramen-1")
	if got := rec.Header().Get("Location"); !strings.Contains(got, "google_refresh=already-linked") {
		t.Fatalf("relink location = %q", got)
	}
	if after, _ := store.Restaurant(ctx, owner[0].ID); after.Name != "Hank's Downtown Diner" || *after.GooglePlaceID != "demo-hanks" {
		t.Fatalf("linked restaurant after refused relink = %#v, want it unchanged", after)
	}
}

func TestRestaurantEditPageOffersGoogleLinkOnlyWhenUnlinked(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	restaurant, visitID := manualRestaurant(t, store)
	fake := &fakeGooglePlacesClient{configured: true, textPlaces: []places.Place{ramenPlace("ramen-1", "Bull City Ramen")}}
	h := New(nil, store, fake, nil, nil)
	edit := func(id uuid.UUID, query string) string {
		rec := httptest.NewRecorder()
		h.EditRestaurantPage(rec, restaurantRequest(http.MethodGet, "/restaurants/"+id.String()+"/edit?"+query, id, nil))
		return rec.Body.String()
	}

	// Before a search the form starts from the restaurant's name and city.
	body := edit(restaurant.ID, "return_visit_id="+visitID.String())
	for _, want := range []string{"Link to Google place", `name="place_q" type="search" value="Manual Ramen"`, `name="place_near" type="search" value="Apex"`, `name="maps_url"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("edit page missing %q:\n%s", want, body)
		}
	}
	if len(fake.textQueries) != 0 {
		t.Fatalf("text queries = %v, want none until a search is submitted", fake.textQueries)
	}

	// Each result has a Link button for its own POST form, which keeps the return visit.
	body = edit(restaurant.ID, url.Values{"place_q": {"Manual Ramen"}, "place_near": {"Apex"}, "return_visit_id": {visitID.String()}}.Encode())
	if len(fake.textQueries) != 1 || fake.textQueries[0] != "Manual Ramen near Apex" {
		t.Fatalf("text queries = %v", fake.textQueries)
	}
	for _, want := range []string{
		`action="/restaurants/` + restaurant.ID.String() + `/google-link"`,
		`name="google_place_id" value="ramen-1"`,
		`name="return_visit_id" value="` + visitID.String() + `"`,
		`form="link-place-ramen-1"`,
		"Bull City Ramen",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("search results missing %q:\n%s", want, body)
		}
	}

	// A linked restaurant has the Refresh button instead.
	hanks, err := store.Restaurants(ctx, "Hank")
	if err != nil || len(hanks) != 1 {
		t.Fatalf("restaurants = %v, err = %v", hanks, err)
	}
	if body := edit(hanks[0].ID, ""); strings.Contains(body, "Link to Google place") || !strings.Contains(body, "Refresh Google Info") {
		t.Fatalf("linked restaurant edit page:\n%s", body)
	}
}
