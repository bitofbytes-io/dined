package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func TestSearchRemoveCancelDoesNotDeleteRestaurant(t *testing.T) {
	store := repository.NewMemoryStore()
	visit := createVisit(t, store, model.VisitInput{RestaurantName: "Amigos"})
	restaurantID := visit.Restaurant.ID
	if err := store.DeleteVisit(t.Context(), visit.ID); err != nil {
		t.Fatal(err)
	}

	router, token := newAuthenticatedTestRouter(t, store)
	var deletePosts atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/restaurants/"+restaurantID.String()+"/delete" {
			deletePosts.Add(1)
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	// app.js handles the delete dialog.
	browserCtx := newBrowser(t, 20*time.Second)

	err := chromedp.Do(browserCtx,
		openSignedIn(server.URL, token, "/search?q=Amigos"),
		chromedp.WaitVisible(css(`.history-remove-button`)),
		chromedp.Click(css(`.history-remove-button`)),
		chromedp.WaitVisible(css(`#delete-dine-modal[open]`)),
		chromedp.Click(css(`#delete-dine-cancel-button`)),
		chromedp.Poll[chromedp.Void](`!document.getElementById("delete-dine-modal").open`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := deletePosts.Load(); got != 0 {
		t.Fatalf("cancel posted to delete endpoint %d time(s), want 0", got)
	}
	remaining, err := store.Restaurants(t.Context(), "Amigos")
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 {
		t.Fatalf("cancel deleted search restaurant, remaining restaurants = %#v", remaining)
	}
}

func TestDinesFilterDialogAppliesChosenFilters(t *testing.T) {
	router, _ := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	// app.js opens the dialog and submits the filters.
	browserCtx := newBrowser(t, 20*time.Second)

	var closedAfterClose bool
	var search, status string
	var cards int
	err := chromedp.Do(browserCtx,
		chromedp.Navigate(server.URL+"/dines"),
		chromedp.WaitVisible(css(`[data-dines-filter-open]`)),
		chromedp.Click(css(`[data-dines-filter-open]`)),
		chromedp.WaitVisible(css(`#dines-filter-dialog[open]`)),
		chromedp.Click(css(`[data-dines-filter-close]`)),
		evalInto(`!document.getElementById("dines-filter-dialog").open`, &closedAfterClose),
		chromedp.Click(css(`[data-dines-filter-open]`)),
		chromedp.WaitVisible(css(`#dines-filter-dialog[open]`)),
		chromedp.SetValue(css(`select[name="cuisine"]`), "Mexican"),
		chromedp.SetValue(css(`select[name="picker"]`), "Jen"),
		chromedp.Click(css(`.dines-filter-actions button`)),
		chromedp.WaitVisible(css(`.dines-filter-summary`)),
		evalInto(`window.location.search`, &search),
		evalInto(`document.querySelector(".dines-filter-status").textContent`, &status),
		evalInto(`document.querySelectorAll(".visit-card").length`, &cards),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !closedAfterClose {
		t.Fatal("filter dialog stayed open after Close")
	}
	// Filters left at Any stay out of the URL.
	if search != "?cuisine=Mexican&picker=Jen" {
		t.Fatalf("filtered URL search = %q, want only the chosen filters", search)
	}
	if cards != 1 || !strings.Contains(status, "Mexican · Jen's picks") || !strings.Contains(status, "1 of 3 dines") {
		t.Fatalf("filtered page shows %d cards and status %q", cards, status)
	}
}

// Picking an existing restaurant on a log form opened from another
// restaurant's Google result must not carry that place's ID, details or
// category along.
func TestLogFormPickingRestaurantReplacesOtherGooglePlace(t *testing.T) {
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	corner := createVisit(t, store, model.VisitInput{RestaurantName: "Corner Noodles", VisitedAt: time.Now().Add(-48 * time.Hour)}).Restaurant
	patioID := findRestaurant(t, store, "El Patio Verde").ID.String()

	router, token := newAuthenticatedTestRouter(t, store)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	browserCtx := newBrowser(t, 20*time.Second)

	// The "Log this dine" link for Hank's Downtown Diner's Google result.
	logPath := "/log?restaurant_name=Hank%27s+Downtown+Diner&address=101+Main+Street&city=Raleigh" +
		"&google_place_id=demo-hanks&phone=919-555-0100&website=https%3A%2F%2Fhanks.example&google_rating=4.3" +
		"&google_price_level=2&latitude=35.779600&longitude=-78.638200&category=American&price_level=2"
	// dinedType sets a field as a datalist pick does: the whole value, then an input event.
	const helpers = `window.dinedType = (name, value) => {
		const field = document.querySelector("[name='" + name + "']");
		field.value = value;
		field.dispatchEvent(new Event("input", { bubbles: true }));
	};
	window.dinedFields = () => Object.fromEntries(["restaurant_id", "city", "google_place_id", "phone", "website", "latitude", "longitude", "google_rating", "google_price_level", "category"]
		.map((name) => [name, document.querySelector("[name='" + name + "']").value]));`
	type fields struct {
		RestaurantID     string `json:"restaurant_id"`
		City             string `json:"city"`
		GooglePlaceID    string `json:"google_place_id"`
		Phone            string `json:"phone"`
		Website          string `json:"website"`
		Latitude         string `json:"latitude"`
		Longitude        string `json:"longitude"`
		GoogleRating     string `json:"google_rating"`
		GooglePriceLevel string `json:"google_price_level"`
		Category         string `json:"category"`
	}
	hanks := fields{GooglePlaceID: "demo-hanks", Phone: "919-555-0100", Website: "https://hanks.example", Latitude: "35.779600", Longitude: "-78.638200", GoogleRating: "4.3", GooglePriceLevel: "2", Category: "American"}
	var unmatchedCity string
	var picked, unpicked, patio, backToCorner fields
	err := chromedp.Do(browserCtx,
		openSignedIn(server.URL, token, logPath),
		chromedp.WaitVisible(css(`[data-log-form]`)),
		chromedp.Evaluate[chromedp.Void](helpers),
		// The name alone doesn't match while Google's address is still filled in.
		evalInto(`dinedType("restaurant_name", "Corner Noodles"); dinedFields().city`, &unmatchedCity),
		evalInto(`dinedType("address", ""); dinedFields()`, &picked),
		// Typing a name that is not listed un-picks it and restores Hank's place.
		evalInto(`dinedType("restaurant_name", "Corner Noodles Annex"); dinedFields()`, &unpicked),
		// Pick a restaurant with its own place, then switch to Corner Noodles.
		evalInto(`dinedType("restaurant_name", "El Patio Verde"); dinedFields()`, &patio),
		evalInto(`dinedType("restaurant_name", "Corner Noodles"); dinedType("address", ""); dinedFields()`, &backToCorner),
		chromedp.Evaluate[chromedp.Void](`dinedType("rating_`+people[0].ID.String()+`", "7")`),
		chromedp.Click(css(`[data-log-submit]`)),
		chromedp.Poll[chromedp.Void](`location.pathname === "/dines"`),
	)
	if err != nil {
		t.Fatal(err)
	}

	if unmatchedCity != "Raleigh" {
		t.Fatalf("city before matching a restaurant = %q, want Raleigh", unmatchedCity)
	}
	if want := (fields{RestaurantID: corner.ID.String()}); picked != want {
		t.Fatalf("after picking Corner Noodles: %#v, want %#v", picked, want)
	}
	if unpicked != hanks {
		t.Fatalf("after un-picking: %#v, want Hank's Google place restored %#v", unpicked, hanks)
	}
	if want := (fields{RestaurantID: patioID, City: "Apex", GooglePlaceID: "demo-patio", Category: "Mexican"}); patio != want {
		t.Fatalf("after picking El Patio Verde: %#v, want %#v", patio, want)
	}
	if want := (fields{RestaurantID: corner.ID.String()}); backToCorner != want {
		t.Fatalf("after switching to Corner Noodles: %#v, want %#v", backToCorner, want)
	}

	visits, err := store.Visits(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(visits) != 1 || visits[0].Restaurant.Name != "Corner Noodles" {
		t.Fatalf("newest visit = %#v, want one at Corner Noodles", visits)
	}
	if corner := visits[0].Restaurant; corner.GooglePlaceID != nil || corner.Phone != nil || corner.Latitude != nil {
		t.Fatalf("Corner Noodles gained Google details: %#v", corner)
	}
}

func TestLogRestoredAddressKeepsSelectedPlace(t *testing.T) {
	store := repository.NewMemoryStore()
	for _, place := range []string{"first", "second"} {
		createVisit(t, store, model.VisitInput{RestaurantName: "Twins", Address: "1 Main", GooglePlaceID: place, VisitedAt: time.Now().Add(-24 * time.Hour)})
	}
	options, err := store.Restaurants(t.Context(), "Twins")
	if err != nil || len(options) != 2 {
		t.Fatalf("suggestions: %v, %v", options, err)
	}
	want := options[1]
	router, token := newAuthenticatedTestRouter(t, store)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	browser := newBrowser(t, 20*time.Second)
	var id, place, unlistedID, unlistedPlace string
	if err := chromedp.Do(browser,
		openSignedIn(server.URL, token, "/log?restaurant_name=Twins&address=1+Main&google_place_id="+*want.GooglePlaceID+"&price_level=2"),
		chromedp.WaitVisible(css("[data-log-form]")),
		// Simulate the selected place falling outside the suggestion limit.
		chromedp.Evaluate[chromedp.Void](`window.savedOption = document.querySelector('#restaurant-options [data-google-place-id="`+*want.GooglePlaceID+`"]'); savedOption.remove()`),
		chromedp.SendKeys(css("input[name=address]"), "x"+kb.Backspace),
		evalInto("document.querySelector('input[name=restaurant_id]').value", &unlistedID),
		evalInto("document.querySelector('input[name=google_place_id]').value", &unlistedPlace),
		chromedp.Evaluate[chromedp.Void]("document.getElementById('restaurant-options').append(savedOption)"),
		chromedp.SendKeys(css("input[name=address]"), "x"+kb.Backspace),
		evalInto("document.querySelector('input[name=restaurant_id]').value", &id),
		evalInto("document.querySelector('input[name=google_place_id]').value", &place),
		chromedp.SendKeys(css("[data-half-step-rating]"), "8"),
		chromedp.Click(css("[data-log-submit]")),
		chromedp.Poll[chromedp.Void]("location.pathname === '/dines'"),
	); err != nil {
		t.Fatal(err)
	}
	if unlistedID != "" || unlistedPlace != *want.GooglePlaceID {
		t.Fatalf("unlisted place replaced: %q, %q", unlistedID, unlistedPlace)
	}
	if id != want.ID.String() || place != *want.GooglePlaceID {
		t.Fatalf("form chose %s / %s, want %s / %s", id, place, want.ID, *want.GooglePlaceID)
	}
	visits, err := store.Visits(t.Context(), 1)
	if err != nil || len(visits) != 1 || visits[0].Restaurant.ID != want.ID || visits[0].VisitedAt.Before(time.Now().Add(-time.Hour)) {
		t.Fatalf("wrong saved visit: %v, %v", visits, err)
	}
}

func TestDeleteWaitsForConfirmationHandler(t *testing.T) {
	router, token := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	var missingModule atomic.Bool
	missingModule.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/static/js/navigation.js" && missingModule.Load() {
			http.NotFound(w, r)
			return
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	browser := newBrowser(t, 20*time.Second)
	var disabled bool
	if err := chromedp.Do(browser,
		openSignedIn(server.URL, token, "/dines"),
		chromedp.WaitVisible(css("[data-delete-form] button")),
		evalInto("document.querySelector('[data-delete-form] button').disabled", &disabled),
	); err != nil {
		t.Fatal(err)
	}
	if !disabled {
		t.Fatal("delete can submit without the confirmation handler")
	}

	// A coherent page load followed by a boosted navigation restores confirmation.
	missingModule.Store(false)
	if err := chromedp.Do(browser,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(server.URL+"/"),
		chromedp.Click(css(`.primary-nav a[href="/dines"]`)),
		chromedp.Click(css("[data-delete-form] button:enabled")),
		chromedp.WaitVisible(css("#delete-dine-modal[open]")),
		chromedp.Click(css("#delete-dine-cancel-button")),
	); err != nil {
		t.Fatal(err)
	}
}

func TestQuickSearchFromHomeAndDines(t *testing.T) {
	router, token := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	browser := newBrowser(t, 25*time.Second)
	const input = `.quick-search input[name="q"]`
	searchPatio := chromedp.Steps(
		chromedp.WaitVisible(css(input)),
		chromedp.SetValue(css(input), "pATio"),
		chromedp.Click(css(".quick-search button")),
		chromedp.WaitVisible(css(`.visit-card:only-child`)),
		chromedp.Poll[chromedp.Void](`location.pathname === "/dines" && location.search === "?q=pATio" &&
			document.querySelector(".visit-card h3").textContent.includes("El Patio Verde") &&
			document.querySelector('.quick-search input[name="q"]').value === "pATio"`),
	)
	err := chromedp.Do(browser,
		openSignedIn(server.URL, token, "/"),
		searchPatio,

		// Changing the dialog keeps the search and changing the search keeps the picker.
		chromedp.Click(css("[data-dines-filter-open]")),
		chromedp.WaitVisible(css("#dines-filter-dialog[open]")),
		chromedp.SetValue(css(`select[name="picker"]`), "Jen"),
		chromedp.Click(css(".dines-filter-actions button")),
		chromedp.WaitVisible(css(`.quick-search:has(input[name="picker"][value="Jen"]) input[name="q"][value="pATio"]`)),
		chromedp.SetValue(css(input), "Hank"),
		chromedp.Click(css(".quick-search button")),
		chromedp.WaitVisible(css(".dines-no-match")),
		chromedp.Poll[chromedp.Void](`location.search.includes("picker=Jen") &&
			document.querySelector('.quick-search input[name="q"]').value === "Hank"`),
		chromedp.Click(css(".dines-filter-status a")),
		chromedp.WaitVisible(css(".visit-card:nth-child(3)")),
		chromedp.Poll[chromedp.Void](`location.search === "" && document.querySelector('.quick-search input[name="q"]').value === ""`),
		searchPatio,
	)
	if err != nil {
		t.Fatal(err)
	}
}
