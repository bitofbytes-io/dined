package server

import (
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/google/uuid"
)

func spinnerTestStore(t *testing.T) *repository.MemoryStore {
	t.Helper()
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	createVisit(t, store, model.VisitInput{
		RestaurantName: "Old Haunt",
		Address:        "9 Oven Road",
		City:           "Durham",
		Category:       "Pizza",
		VisitedAt:      time.Now().Add(-60 * 24 * time.Hour),
		Ratings:        map[uuid.UUID]float64{people[0].ID: 8, people[1].ID: 9},
	})
	return store
}

func TestRouterSpinnerBeforeFirstSpin(t *testing.T) {
	router, _ := newAuthenticatedTestRouter(t, spinnerTestStore(t))

	rec := getPublic(router, "/where-to-eat")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Where should we eat?") || !strings.Contains(body, "4 places we’ve eaten before") || !strings.Contains(body, ">Spin</button>") {
		t.Fatalf("spinner = %d:\n%s", rec.Code, body)
	}
	for _, removed := range []string{"<select", "Pick from", "data-spin-result", "Haven't been in a while"} {
		if strings.Contains(body, removed) {
			t.Fatalf("unexpected %q before spin", removed)
		}
	}
}

func TestRouterSpinnerIgnoresOldFilters(t *testing.T) {
	store := spinnerTestStore(t)
	createVisit(t, store, model.VisitInput{RestaurantName: "Solo", Ratings: map[uuid.UUID]float64{storePeople(t, store)[0].ID: 1}})
	router, token := newAuthenticatedTestRouter(t, store)
	// The pick and its reel together include every restaurant.
	body := getWithSession(router, token, "/where-to-eat?spin=1&from=city:Apex").Body.String()
	for _, want := range []string{"data-spin-result", "El Patio Verde", "Old Haunt", "Saffron Counter", "Downtown Diner", "Solo",
		"It's <b>Aiden's</b> turn to pick", ">Spin again</button>", `name="last"`, "Last here"} {
		if !strings.Contains(body, want) {
			t.Fatalf("spin missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<select") || strings.Contains(body, `name="from"`) {
		t.Fatal("spin should not offer filters")
	}
}

func TestRouterSpinnerListsPastFavoritesForReadOnlyVisitors(t *testing.T) {
	store := spinnerTestStore(t)
	people := storePeople(t, store)
	// Old Haunt (60 days) is too recent for the list; Long Gone is not.
	createVisit(t, store, model.VisitInput{
		RestaurantName: "Long Gone",
		Address:        "3 Faraway Lane",
		City:           "Cary",
		Category:       "Thai",
		VisitedAt:      time.Now().AddDate(0, -8, 0),
		Ratings:        map[uuid.UUID]float64{people[0].ID: 9, people[1].ID: 8},
	})
	router, _ := newAuthenticatedTestRouter(t, store)

	body := getPublic(router, "/where-to-eat").Body.String()
	for _, want := range []string{"Haven't been in a while", "Long Gone", "Thai · Cary", "Last here", "data-past-favorites", `aria-label="Average rating 8.5"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("where to eat should list %q:\n%s", want, body)
		}
	}
	list := body[strings.Index(body, "data-past-favorites"):]
	list = list[:strings.Index(list, "</ul>")]
	if strings.Contains(list, "Old Haunt") || strings.Contains(list, "<form") || strings.Contains(list, "<button") {
		t.Fatalf("past favorites should leave out recent places and edit controls:\n%s", list)
	}
}

func TestRouterSpinnerWithoutVisits(t *testing.T) {
	store := repository.NewMemoryStore()
	visits, err := store.Visits(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range visits {
		if err := store.DeleteVisit(t.Context(), v.ID); err != nil {
			t.Fatal(err)
		}
	}
	router, token := newAuthenticatedTestRouter(t, store)
	body := getWithSession(router, token, "/where-to-eat?spin=1").Body.String()
	if !strings.Contains(body, "No places to pick from yet") || !strings.Contains(body, `href="/log">Log a Dine`) || strings.Contains(body, "data-spin-result") {
		t.Fatalf("empty spinner:\n%s", body)
	}
}
