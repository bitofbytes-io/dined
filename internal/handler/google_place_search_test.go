package handler

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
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

// logDraft is a dine form in progress, as the browser would post it.
func logDraft(t *testing.T, store *repository.MemoryStore) (url.Values, string) {
	t.Helper()
	people, err := store.People(context.Background())
	if err != nil || len(people) == 0 {
		t.Fatalf("people = %v, err = %v", people, err)
	}
	return url.Values{
		"restaurant_name":                 {"Typed Name"},
		"restaurant_id":                   {""},
		"address":                         {"1 Typed St"},
		"city":                            {"Apex"},
		"google_place_id":                 {""},
		"category":                        {"Pizza"},
		"price_level":                     {"3"},
		"visited_at":                      {"2026-05-01T18:30"},
		"picker_id":                       {people[0].ID.String()},
		"rating_" + people[0].ID.String(): {"8.5"},
		"notes":                           {"Great broth, slow service"},
		"new_tag":                         {"Great fries"},
		"photo_data_uri":                  {"data:image/png;base64,AAAA"},
	}, "rating_" + people[0].ID.String()
}

func postLogLookup(h *Handler, target string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.LogLookup(rec, req)
	return rec
}

// logFormValue is the value the rendered log form gives the named field.
func logFormValue(t *testing.T, body, name string) string {
	t.Helper()
	if name == "notes" {
		match := regexp.MustCompile(`<textarea name="notes"[^>]*>([^<]*)</textarea>`).FindStringSubmatch(body)
		if match == nil {
			t.Fatalf("log form has no notes field:\n%s", body)
		}
		return html.UnescapeString(match[1])
	}
	match := regexp.MustCompile(`<input[^>]* name="` + regexp.QuoteMeta(name) + `"[^>]* value="([^"]*)"`).FindStringSubmatch(body)
	if match == nil {
		t.Fatalf("log form has no %q field:\n%s", name, body)
	}
	return html.UnescapeString(match[1])
}

func assertLogFormValues(t *testing.T, body string, want map[string]string) {
	t.Helper()
	for name, value := range want {
		if got := logFormValue(t, body, name); got != value {
			t.Errorf("log form %s = %q, want %q", name, got, value)
		}
	}
}

// useThisPlacePaths are the formaction targets of the Use this place buttons.
func useThisPlacePaths(body string) []string {
	var paths []string
	for _, match := range regexp.MustCompile(`formaction="([^"]+)"[^>]*>Use this place</button>`).FindAllStringSubmatch(body, -1) {
		paths = append(paths, html.UnescapeString(match[1]))
	}
	return paths
}

func TestLogLookupFindsGooglePlacesKeepingTheDraft(t *testing.T) {
	var found []places.Place
	for i := range 12 {
		found = append(found, ramenPlace("ramen-"+strconv.Itoa(i), "Ramen "+strconv.Itoa(i)))
	}
	store := repository.NewMemoryStore()
	fake := &fakeGooglePlacesClient{configured: true, textPlaces: found}
	h := New(nil, store, fake, nil, nil)
	draft, ratingField := logDraft(t, store)
	kept := map[string]string{ratingField: "8.5", "notes": "Great broth, slow service", "new_tag": "Great fries", "visited_at": "2026-05-01T18:30", "photo_data_uri": "data:image/png;base64,AAAA"}

	lookup := url.Values{"place_q": {"ramen"}, "place_near": {"Durham"}, "lookup": {"search"}}
	for key, values := range draft {
		lookup[key] = values
	}
	rec := postLogLookup(h, "/log/lookup", lookup)

	body := rec.Body.String()
	if len(fake.textQueries) != 1 || fake.textQueries[0] != "ramen near Durham" {
		t.Fatalf("text queries = %v", fake.textQueries)
	}
	paths := useThisPlacePaths(body)
	if len(paths) != maxFoundPlaces {
		t.Fatalf("Use this place buttons = %d, want %d", len(paths), maxFoundPlaces)
	}
	if !strings.Contains(body, `name="place_near" type="search" value="Durham"`) {
		t.Fatalf("area not kept in the form:\n%s", body)
	}
	assertLogFormValues(t, body, kept)
	assertLogFormValues(t, body, map[string]string{"restaurant_name": "Typed Name", "address": "1 Typed St"})

	// Following the first result's button posts the same draft and fills in the restaurant, as the
	// Search and Nearby "Log this dine" links do, and leaves the rest of the dine alone.
	rec = postLogLookup(h, paths[0], draft)

	body = rec.Body.String()
	assertLogFormValues(t, body, kept)
	assertLogFormValues(t, body, map[string]string{
		"restaurant_name": "Ramen 0", "address": "12 Bull St, Durham, NC", "google_place_id": "ramen-0", "city": "Durham",
		"phone": "919-555-0123", "website": "https://ramen.example", "google_rating": "4.6", "google_price_level": "2",
		"latitude": "35.990000", "longitude": "-78.900000", "restaurant_id": "",
	})
	if !strings.Contains(body, `<option selected>Japanese</option>`) || !strings.Contains(body, `<option value="2" selected>$$</option>`) {
		t.Fatalf("category and price not taken from the place:\n%s", body)
	}
	if !strings.Contains(body, "Google place loaded: Ramen 0") {
		t.Fatalf("form does not say a Google place is loaded:\n%s", body)
	}
}

func TestLogLookupKeepsWantToTryItem(t *testing.T) {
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
	draft, ratingField := logDraft(t, store)
	draft.Set("want_to_try", itemID.String())
	draft.Set("restaurant_name", hanks[0].Name)
	draft.Set("restaurant_id", hanks[0].ID.String())
	lookup := url.Values{"place_q": {"ramen"}, "lookup": {"search"}}
	for key, values := range draft {
		lookup[key] = values
	}

	body := postLogLookup(h, "/log/lookup", lookup).Body.String()

	if got := strings.Count(body, `name="want_to_try" value="`+itemID.String()+`"`); got != 1 {
		t.Fatalf("want_to_try fields = %d, want 1 on the dine form", got)
	}
	assertLogFormValues(t, body, map[string]string{ratingField: "8.5", "restaurant_name": hanks[0].Name, "restaurant_id": hanks[0].ID.String()})

	// Choosing a place swaps the restaurant, and the Want to Try item stays.
	paths := useThisPlacePaths(body)
	if len(paths) != 1 {
		t.Fatalf("Use this place buttons = %v", paths)
	}
	body = postLogLookup(h, paths[0], draft).Body.String()
	assertLogFormValues(t, body, map[string]string{ratingField: "8.5", "restaurant_name": "Bull City Ramen", "google_place_id": "ramen-1", "restaurant_id": "", "want_to_try": itemID.String()})
}

func TestLogLookupMapsLinkFillsRestaurantKeepingTheDraft(t *testing.T) {
	place := ramenPlace("ramen-1", "Bull City Ramen")
	store := repository.NewMemoryStore()
	fake := &fakeGooglePlacesClient{configured: true, linkPlace: &place}
	h := New(nil, store, fake, nil, nil)
	draft, ratingField := logDraft(t, store)
	draft.Set("maps_url", "https://maps.app.goo.gl/abc")
	draft.Set("lookup", "link")

	rec := postLogLookup(h, "/log/lookup", draft)

	if len(fake.linkRequests) != 1 || fake.linkRequests[0] != "https://maps.app.goo.gl/abc" {
		t.Fatalf("link requests = %v", fake.linkRequests)
	}
	assertLogFormValues(t, rec.Body.String(), map[string]string{
		ratingField: "8.5", "notes": "Great broth, slow service", "restaurant_name": "Bull City Ramen", "google_place_id": "ramen-1", "restaurant_id": "",
	})
}

func TestLogLookupFailuresStillRenderTheDraft(t *testing.T) {
	tests := []struct {
		name    string
		fake    *fakeGooglePlacesClient
		form    url.Values
		message string
		calls   int
	}{
		{"not a maps link", &fakeGooglePlacesClient{configured: true}, url.Values{"maps_url": {"https://example.com/maps/place/x"}, "lookup": {"link"}}, notMapsLinkMessage, 0},
		{"unresolved link", &fakeGooglePlacesClient{configured: true, linkErr: places.ErrLinkUnresolved}, url.Values{"maps_url": {"https://maps.app.goo.gl/abc"}, "lookup": {"link"}}, unresolvedMapsLinkMessage, 1},
		{"link lookup fails", &fakeGooglePlacesClient{configured: true, linkErr: errors.New("boom")}, url.Values{"maps_url": {"https://maps.app.goo.gl/abc"}, "lookup": {"link"}}, mapsLinkLookupFailMessage, 1},
		{"search fails", &fakeGooglePlacesClient{configured: true, textErr: errors.New("boom")}, url.Values{"place_q": {"ramen"}, "lookup": {"search"}}, placeSearchFailedMessage, 0},
		{"no results", &fakeGooglePlacesClient{configured: true}, url.Values{"place_q": {"ramen"}, "lookup": {"search"}}, placeSearchEmptyMessage, 0},
		{"not configured", &fakeGooglePlacesClient{}, url.Values{"place_q": {"ramen"}, "lookup": {"search"}}, "Google Places is not configured", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := repository.NewMemoryStore()
			draft, ratingField := logDraft(t, store)
			for key, values := range tt.form {
				draft[key] = values
			}

			rec := postLogLookup(New(nil, store, tt.fake, nil, nil), "/log/lookup", draft)

			body := rec.Body.String()
			if rec.Code != http.StatusOK || !strings.Contains(body, strings.ReplaceAll(tt.message, "'", "&#39;")) || !strings.Contains(body, "Save Dine") {
				t.Fatalf("status = %d, want the log page with %q:\n%s", rec.Code, tt.message, body)
			}
			assertLogFormValues(t, body, map[string]string{ratingField: "8.5", "notes": "Great broth, slow service", "restaurant_name": "Typed Name", "photo_data_uri": "data:image/png;base64,AAAA"})
			if len(tt.fake.linkRequests) != tt.calls || (!tt.fake.configured && len(tt.fake.textQueries) != 0) {
				t.Fatalf("resolver calls = %v, text queries = %v", tt.fake.linkRequests, tt.fake.textQueries)
			}
		})
	}
}

func TestLogLookupOverlongSearchRendersTheDraftWithTheError(t *testing.T) {
	long := strings.Repeat("a", maxPlacesQueryLength+1)
	for _, field := range []string{"place_q", "place_near"} {
		t.Run(field, func(t *testing.T) {
			store := repository.NewMemoryStore()
			draft, ratingField := logDraft(t, store)
			draft.Set(field, long)
			draft.Set("lookup", lookupSearchValue)
			fake := &fakeGooglePlacesClient{configured: true}

			rec := postLogLookup(New(nil, store, fake, nil, nil), "/log/lookup", draft)

			body := rec.Body.String()
			if rec.Code != http.StatusOK || !strings.Contains(body, placeSearchTooLongMessage) || !strings.Contains(body, "Save Dine") {
				t.Fatalf("status = %d, want the log page with %q:\n%s", rec.Code, placeSearchTooLongMessage, body)
			}
			assertLogFormValues(t, body, map[string]string{ratingField: "8.5", "notes": "Great broth, slow service", "restaurant_name": "Typed Name", field: long})
			if len(fake.textQueries) != 0 {
				t.Fatalf("text queries = %v, want none", fake.textQueries)
			}
		})
	}
}

func TestLogLookupOnlyChecksTheFieldsOfTheButtonPressed(t *testing.T) {
	long := strings.Repeat("a", maxPlacesQueryLength+1)
	store := repository.NewMemoryStore()
	draft, ratingField := logDraft(t, store)
	draft.Set("place_q", long)
	draft.Set("maps_url", "https://example.com/maps/place/x")
	draft.Set("lookup", lookupLinkValue)

	rec := postLogLookup(New(nil, store, &fakeGooglePlacesClient{configured: true}, nil, nil), "/log/lookup", draft)

	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(body, placeSearchTooLongMessage) || !strings.Contains(body, strings.ReplaceAll(notMapsLinkMessage, "'", "&#39;")) {
		t.Fatalf("status = %d, want the link lookup to answer %q:\n%s", rec.Code, notMapsLinkMessage, body)
	}
	assertLogFormValues(t, body, map[string]string{ratingField: "8.5", "restaurant_name": "Typed Name"})

	// Choosing a place is not a search, so a leftover overlong field does not block it either.
	chosen := ramenPlace("ramen-1", "Bull City Ramen")
	pick := draft
	pick.Set("lookup", "")
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, ui.LogUsePlacePath(chosen), strings.NewReader(pick.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	New(nil, store, &fakeGooglePlacesClient{configured: true}, nil, nil).LogLookup(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), placeSearchTooLongMessage) {
		t.Fatalf("status = %d, want the chosen place to load:\n%s", rec.Code, rec.Body.String())
	}
	assertLogFormValues(t, rec.Body.String(), map[string]string{"restaurant_name": "Bull City Ramen", "google_place_id": "ramen-1", ratingField: "8.5"})
}

func TestPlaceSearchForLookupFollowsTheButtonPressed(t *testing.T) {
	both := placeSearch{Query: "ramen", Near: "Durham", Link: "https://maps.app.goo.gl/abc"}
	for _, tt := range []struct {
		name   string
		search placeSearch
		lookup string
		want   placeSearch
	}{
		{"search ignores a leftover link", both, lookupSearchValue, placeSearch{Query: "ramen", Near: "Durham"}},
		{"link ignores a leftover search", both, lookupLinkValue, placeSearch{Link: "https://maps.app.goo.gl/abc"}},
		{"Enter in the link field searches nothing", placeSearch{Link: "https://maps.app.goo.gl/abc"}, lookupSearchValue, placeSearch{Link: "https://maps.app.goo.gl/abc"}},
	} {
		if got := tt.search.forLookup(tt.lookup); got != tt.want {
			t.Errorf("%s: forLookup(%q) = %#v, want %#v", tt.name, tt.lookup, got, tt.want)
		}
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

func TestLinkRestaurantGoogleChecksTheIDGoogleReturns(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	restaurant, _ := manualRestaurant(t, store)
	// Asked for a stale ID, Google answers with the ID Hank's Downtown Diner already owns.
	place := ramenPlace("demo-hanks", "Bull City Ramen")
	h := New(nil, store, &fakeGooglePlacesClient{configured: true, detailsPlace: &place}, nil, nil)
	rec := httptest.NewRecorder()

	h.LinkRestaurantGoogle(rec, restaurantRequest(http.MethodPost, "/", restaurant.ID, url.Values{"google_place_id": {"stale-id"}}))

	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, "That Google place is already saved as Hank&#39;s Downtown Diner.") {
		t.Fatalf("status = %d, body:\n%s", rec.Code, body)
	}
	if after, _ := store.Restaurant(ctx, restaurant.ID); after.Name != "Manual Ramen" || after.GooglePlaceID != nil {
		t.Fatalf("restaurant after conflict = %#v, want it unchanged", after)
	}

	// Free of conflict, the restaurant takes the returned ID, not the one asked for.
	place = ramenPlace("ramen-new", "Bull City Ramen")
	rec = httptest.NewRecorder()
	h.LinkRestaurantGoogle(rec, restaurantRequest(http.MethodPost, "/", restaurant.ID, url.Values{"google_place_id": {"stale-id"}}))
	if got := rec.Header().Get("Location"); !strings.Contains(got, "google_refresh=linked") {
		t.Fatalf("location = %q, want linked", got)
	}
	if after, _ := store.Restaurant(ctx, restaurant.ID); after.GooglePlaceID == nil || *after.GooglePlaceID != "ramen-new" {
		t.Fatalf("google place id = %v, want ramen-new", after.GooglePlaceID)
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
