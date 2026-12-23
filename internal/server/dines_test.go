package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/apptime"
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/google/uuid"
)

// seedVisits adds count visits on top of the memory store's three demo visits.
func seedVisits(t *testing.T, store *repository.MemoryStore, count int) {
	t.Helper()
	people := storePeople(t, store)
	for i := range count {
		createVisit(t, store, model.VisitInput{
			RestaurantName: fmt.Sprintf("Seed Diner %02d", i),
			VisitedAt:      time.Now().Add(-time.Duration(i) * time.Minute),
			PickerID:       &people[0].ID,
			Ratings:        map[uuid.UUID]float64{people[0].ID: 7},
		})
	}
}

func TestRouterDinesPaginatesTwentyPerPage(t *testing.T) {
	store := repository.NewMemoryStore()
	seedVisits(t, store, 22) // 25 visits in total.
	router, _ := newAuthenticatedTestRouter(t, store)

	first := getPublic(router, "/dines")
	if first.Code != http.StatusOK {
		t.Fatalf("page 1 status = %d", first.Code)
	}
	if got := strings.Count(first.Body.String(), `class="visit-card"`); got != 20 {
		t.Fatalf("page 1 visits = %d, want 20", got)
	}
	if !strings.Contains(first.Body.String(), `href="/dines?page=2" rel="next"`) || strings.Contains(first.Body.String(), `rel="prev"`) {
		t.Fatalf("page 1 pager links incorrect:\n%s", first.Body.String())
	}

	second := getPublic(router, "/dines?page=2")
	if second.Code != http.StatusOK {
		t.Fatalf("page 2 status = %d", second.Code)
	}
	if got := strings.Count(second.Body.String(), `class="visit-card"`); got != 5 {
		t.Fatalf("page 2 visits = %d, want 5", got)
	}
	if !strings.Contains(second.Body.String(), `href="/dines" rel="prev"`) || strings.Contains(second.Body.String(), `rel="next"`) {
		t.Fatalf("page 2 pager links incorrect:\n%s", second.Body.String())
	}

	if rec := getPublic(router, "/dines?page=3"); rec.Code != http.StatusNotFound {
		t.Fatalf("page past the end status = %d, want 404", rec.Code)
	}
	for _, page := range []string{"0", "-1", "abc", "1.5", "100001", "99999999999999999999"} {
		if rec := getPublic(router, "/dines?page="+page); rec.Code != http.StatusBadRequest {
			t.Errorf("page=%s status = %d, want 400", page, rec.Code)
		}
	}
}

func TestRouterDinesSinglePageHasNoPager(t *testing.T) {
	store := repository.NewMemoryStore()
	router, _ := newAuthenticatedTestRouter(t, store)

	rec := getPublic(router, "/dines")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `class="pager"`) {
		t.Fatalf("single page should not render a pager:\n%s", rec.Body.String())
	}
	if rec := getPublic(router, "/dines?page=1"); rec.Code != http.StatusOK {
		t.Fatalf("explicit page 1 status = %d", rec.Code)
	}
}

func TestRouterDinesFiltersByQuery(t *testing.T) {
	store := repository.NewMemoryStore()
	router, _ := newAuthenticatedTestRouter(t, store)
	hanksYear := ""
	visits, err := store.Visits(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, visit := range visits {
		if visit.Restaurant.Name == "Hank's Downtown Diner" {
			hanksYear = strconv.Itoa(visit.VisitedAt.In(apptime.EasternLocation()).Year())
		}
	}

	rec := getPublic(router, "/dines?cuisine=mexican")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if got := strings.Count(body, `class="visit-card"`); got != 1 || !strings.Contains(body, "El Patio Verde") {
		t.Fatalf("cuisine filter should list only El Patio Verde:\n%s", body)
	}
	for _, want := range []string{
		`<span class="dines-filter-summary">Mexican</span><span>1 of 3 dines · <a href="/dines">Clear</a></span>`,
		`>Filter · 1</button>`,
		`<option value="Mexican" selected>Mexican</option>`,
		`<a class="dines-filter-clear" href="/dines">Clear</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("filtered page missing %q:\n%s", want, body)
		}
	}

	rec = getPublic(router, "/dines?picker=caleb&tag=kid+approved")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || strings.Count(body, `class="visit-card"`) != 1 || !strings.Contains(body, "Saffron Counter") {
		t.Fatalf("picker and tag filters should list only Saffron Counter (%d):\n%s", rec.Code, body)
	}
	if !strings.Contains(body, `<span class="dines-filter-summary">Caleb&#39;s picks · Kid Approved</span>`) || !strings.Contains(body, `>Filter · 2</button>`) {
		t.Fatalf("summary should name both filters:\n%s", body)
	}

	// A zero-padded year is the same year, and its choice shows selected.
	rec = getPublic(router, "/dines?rater=Aiden&city=raleigh&year=0"+hanksYear)
	body = rec.Body.String()
	if strings.Count(body, `class="visit-card"`) != 1 || !strings.Contains(body, "Hank&#39;s Downtown Diner") || !strings.Contains(body, "Rated by Aiden · Raleigh · "+hanksYear+"<") {
		t.Fatalf("rater, city and year filters should list only Hank's:\n%s", body)
	}
	if !strings.Contains(body, `<option value="`+hanksYear+`" selected>`) || strings.Contains(body, `value="0`+hanksYear+`"`) {
		t.Fatalf("the year choice should be selected:\n%s", body)
	}

	// Empty values are Any, as the form submits them without JavaScript.
	rec = getPublic(router, "/dines?cuisine=&picker=&rater=&tag=&city=&year=")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || strings.Count(body, `class="visit-card"`) != 3 || !strings.Contains(body, `<span>3 dines</span>`) || !strings.Contains(body, `>Filter</button>`) {
		t.Fatalf("empty filters should list every dine (%d):\n%s", rec.Code, body)
	}
	if strings.Contains(body, "dines-filter-summary") || strings.Contains(body, "dines-filter-clear") || strings.Contains(body, " selected>") {
		t.Fatalf("unfiltered page should not show a summary, Clear, or a selected choice:\n%s", body)
	}

	if rec := getPublic(router, "/dines?year=soon"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid year status = %d, want 400", rec.Code)
	}
}

func TestRouterDinesFilterWithNoMatches(t *testing.T) {
	router, _ := newAuthenticatedTestRouter(t, repository.NewMemoryStore())

	// Everybody picked none of the demo dines, and no one is named Zed.
	for _, target := range []string{"/dines?picker=Everybody", "/dines?rater=Zed", "/dines?tag=Nope&cuisine=Mexican"} {
		rec := getPublic(router, target)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", target, rec.Code)
		}
		if strings.Contains(body, `class="visit-card"`) || !strings.Contains(body, "<h2>No dines match</h2>") || !strings.Contains(body, `<a class="secondary-button" href="/dines">Clear filters</a>`) {
			t.Fatalf("%s should show the no-match card:\n%s", target, body)
		}
		if !strings.Contains(body, "0 of 3 dines") || strings.Contains(body, "No dines logged yet") {
			t.Fatalf("%s should count zero of three dines:\n%s", target, body)
		}
	}
	if body := getPublic(router, "/dines?picker=Everybody").Body.String(); !strings.Contains(body, "Everybody&#39;s picks") || !strings.Contains(body, `<option value="everybody" selected>Everybody</option>`) {
		t.Fatalf("Everybody filter should be named and selected:\n%s", body)
	}
	// A value that is not a choice stays selected so resubmitting the dialog keeps it.
	if body := getPublic(router, "/dines?rater=Zed").Body.String(); !strings.Contains(body, `<option value="Zed" selected>Zed</option></select>`) {
		t.Fatalf("an unknown rater should stay selected:\n%s", body)
	}
	if rec := getPublic(router, "/dines?picker=Everybody&page=2"); rec.Code != http.StatusNotFound {
		t.Fatalf("page past a filtered end status = %d, want 404", rec.Code)
	}
}

func TestRouterDinesFilterTellsTagsApartByCase(t *testing.T) {
	store := repository.NewMemoryStore()
	// Tag names are unique only case-sensitively, so a second "kid approved" can exist.
	createVisit(t, store, model.VisitInput{RestaurantName: "Lowercase Tag Diner", NewTag: "kid approved"})
	router, _ := newAuthenticatedTestRouter(t, store)

	for target, want := range map[string]string{"/dines?tag=kid+approved": "Lowercase Tag Diner", "/dines?tag=Kid+Approved": "Saffron Counter"} {
		body := getPublic(router, target).Body.String()
		if strings.Count(body, `class="visit-card"`) != 1 || !strings.Contains(body, want) {
			t.Fatalf("%s should list only %s:\n%s", target, want, body)
		}
		if got := strings.Count(body, " selected>"); got != 1 {
			t.Fatalf("%s selects %d tag choices, want 1:\n%s", target, got, body)
		}
	}
}

func TestRouterDinesFilterDialogOrder(t *testing.T) {
	router, _ := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	body := getPublic(router, "/dines").Body.String()

	form := testutil.Form(t, body, "/dines")
	if testutil.Attr(form, "method") != "get" || testutil.Attr(form, "hx-boost") != "false" || !testutil.HasAttr(form, "data-dines-filter-form") || !strings.Contains(testutil.Text(form), "Show dines") {
		t.Fatal("missing plain GET filter controls")
	}
	var fields []string
	options := map[string][]string{}
	for node := range form.Descendants() {
		if node.Data != "select" {
			continue
		}
		name := testutil.Attr(node, "name")
		for child := range node.Parent.ChildNodes() {
			if child.Data == "span" {
				fields = append(fields, name+"="+testutil.Text(child))
			}
		}
		for option := range node.Descendants() {
			if option.Data == "option" {
				options[name] = append(options[name], testutil.Attr(option, "value")+"="+testutil.Text(option))
			}
		}
	}
	if !slices.Equal(fields, []string{"cuisine=Cuisine", "picker=Picked by", "rater=Rated by", "tag=Tag", "city=City", "year=Year"}) {
		t.Fatalf("filter order or labels: %v", fields)
	}
	if !slices.Equal(options["cuisine"], []string{"=Any", "American=American", "Indian=Indian", "Mexican=Mexican"}) {
		t.Fatalf("cuisines: %v", options["cuisine"])
	}
	if got := options["picker"]; len(got) < 3 || !slices.Equal(got[:3], []string{"=Any", "everybody=Everybody", "Daniel=Daniel"}) {
		t.Fatalf("pickers: %v", got)
	}
}

func TestRouterDinesFilterKeepsFiltersAcrossPages(t *testing.T) {
	store := repository.NewMemoryStore()
	seedVisits(t, store, 22) // Daniel picked the 22 seeded dines and Hank's: 23 of 25.
	router, _ := newAuthenticatedTestRouter(t, store)

	first := getPublic(router, "/dines?picker=Daniel").Body.String()
	if got := strings.Count(first, `class="visit-card"`); got != 20 {
		t.Fatalf("page 1 visits = %d, want 20", got)
	}
	if !strings.Contains(first, "23 of 25 dines · Page 1 of 2") || !strings.Contains(first, `href="/dines?page=2&amp;picker=Daniel" rel="next"`) || strings.Contains(first, `rel="prev"`) {
		t.Fatalf("page 1 should count matches and link to page 2 with the filter:\n%s", first)
	}

	second := getPublic(router, "/dines?page=2&picker=Daniel").Body.String()
	if got := strings.Count(second, `class="visit-card"`); got != 3 {
		t.Fatalf("page 2 visits = %d, want 3", got)
	}
	if !strings.Contains(second, "Page 2 of 2") || !strings.Contains(second, `href="/dines?picker=Daniel" rel="prev"`) || strings.Contains(second, `rel="next"`) {
		t.Fatalf("page 2 should link back to page 1 with the filter:\n%s", second)
	}
	if rec := getPublic(router, "/dines?page=3&picker=Daniel"); rec.Code != http.StatusNotFound {
		t.Fatalf("page past the filtered end status = %d, want 404", rec.Code)
	}
}

func TestRouterDinesFiltersArePublicAndReadOnly(t *testing.T) {
	router, token := newAuthenticatedTestRouter(t, repository.NewMemoryStore())

	public := getPublic(router, "/dines?picker=Jen").Body.String()
	if !strings.Contains(public, "El Patio Verde") || !strings.Contains(public, `>Filter · 1</button>`) || !strings.Contains(public, `id="dines-filter-dialog"`) {
		t.Fatalf("logged-out visitors should get the same filters:\n%s", public)
	}
	for _, hidden := range []string{"Log a Dine", "/edit\"", "data-delete-dine-form"} {
		if strings.Contains(public, hidden) {
			t.Fatalf("logged-out page should not include %q:\n%s", hidden, public)
		}
	}

	body := getWithSession(router, token, "/dines?picker=Jen").Body.String()
	if !strings.Contains(body, "Log a Dine") || !strings.Contains(body, "data-delete-dine-form") || strings.Count(body, `class="visit-card"`) != 1 {
		t.Fatalf("logged-in filtered page should keep Log/Edit/Delete:\n%s", body)
	}
}

func TestRouterSavedVisitRedirectsToItsDinesPage(t *testing.T) {
	store := repository.NewMemoryStore()
	seedVisits(t, store, 22) // 25 visits; the demo visits are the oldest and land on page 2.
	people := storePeople(t, store)
	router, token := newAuthenticatedTestRouter(t, store)

	form := url.Values{}
	form.Set("restaurant_name", "Old Times Diner")
	form.Set("visited_at", "2020-01-02T18:00")
	form.Set("picker_id", people[0].ID.String())
	form.Set("price_level", "2")
	form.Set("rating_"+people[0].ID.String(), "8")
	rec := postForm(router, token, "/visits", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create status = %d: %s", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("Location")
	oldID, ok := strings.CutPrefix(location, "/dines?page=2#")
	if !ok {
		t.Fatalf("create redirect = %q, want page 2 anchor", location)
	}
	if page := getPublic(router, "/dines?page=2"); !strings.Contains(page.Body.String(), `id="`+oldID+`"`) {
		t.Fatalf("page 2 does not contain the created visit %s", oldID)
	}

	visit, err := store.Visit(t.Context(), uuid.MustParse(oldID))
	if err != nil || visit == nil {
		t.Fatalf("visit = %#v, err = %v", visit, err)
	}
	form.Set("restaurant_id", visit.Restaurant.ID.String())
	form.Set("notes", "Edited")
	rec = postForm(router, token, "/visits/"+oldID, form)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/dines?page=2#"+oldID {
		t.Fatalf("edit redirect = %d %q, want page 2 anchor", rec.Code, rec.Header().Get("Location"))
	}

	if edit := getWithSession(router, token, "/visits/"+oldID+"/edit").Body.String(); !strings.Contains(edit, `href="/dines?page=2#`+oldID+`">Cancel</a>`) {
		t.Fatalf("edit cancel link should return to page 2:\n%s", edit)
	}

	form.Set("restaurant_name", "Fresh Diner")
	form.Del("restaurant_id")
	form.Set("visited_at", time.Now().Format("2006-01-02T15:04"))
	rec = postForm(router, token, "/visits", form)
	if location := rec.Header().Get("Location"); !strings.HasPrefix(location, "/dines#") {
		t.Fatalf("newest visit redirect = %q, want page 1 anchor", location)
	}
}

func TestDinesQuickSearchPaginatesAllMatches(t *testing.T) {
	store := repository.NewMemoryStore()
	seedVisits(t, store, 52) // More than the 50 suggestions on the log form.
	router, token := newAuthenticatedTestRouter(t, store)
	rec := getWithSession(router, token, "/dines?picker=Daniel&q=Seed+Diner&page=2")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Count(body, `class="visit-card"`) != 20 {
		t.Fatalf("unexpected second page of results (%d):\n%s", rec.Code, body)
	}
	for _, want := range []string{
		`52 of 55 dines · Page 2 of 3`,
		`name="q" type="search" value="Seed Diner"`,
		`href="/dines?picker=Daniel&amp;q=Seed&#43;Diner" rel="prev"`,
		`href="/dines?page=3&amp;picker=Daniel&amp;q=Seed&#43;Diner" rel="next"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}
