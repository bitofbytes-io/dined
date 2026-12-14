package server

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
)

func TestRouterDeletesUnvisitedRestaurantAndPreservesSearch(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	visit := createVisit(t, store, model.VisitInput{RestaurantName: "Amigos"})
	if err := store.DeleteVisit(ctx, visit.ID); err != nil {
		t.Fatal(err)
	}

	router, token := newAuthenticatedTestRouter(t, store)
	rec := postForm(router, token, "/restaurants/"+visit.Restaurant.ID.String()+"/delete", url.Values{"q": {"Amigos"}})

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("got status %d, want %d: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if location := rec.Header().Get("Location"); location != "/search?q=Amigos" {
		t.Fatalf("redirect location = %q, want /search?q=Amigos", location)
	}
	remaining, err := store.Restaurants(ctx, "Amigos")
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected Amigos to be deleted, got %#v", remaining)
	}
}

func TestRouterRefusesVisitedRestaurantDelete(t *testing.T) {
	store := repository.NewMemoryStore()
	hank := findRestaurant(t, store, "Hank")

	router, token := newAuthenticatedTestRouter(t, store)
	rec := postForm(router, token, "/restaurants/"+hank.ID.String()+"/delete", url.Values{"q": {"Hank"}})

	if rec.Code != http.StatusConflict {
		t.Fatalf("got status %d, want %d", rec.Code, http.StatusConflict)
	}
	if remaining, err := store.Restaurants(t.Context(), "Hank"); err != nil || len(remaining) != 1 {
		t.Fatalf("expected visited restaurant to remain, got %#v, err = %v", remaining, err)
	}
}

func TestRouterRestaurantEditReturnNavigation(t *testing.T) {
	for _, tc := range []struct {
		name            string
		placeID         string
		otherRestaurant bool
		suffix          string
	}{
		{name: "update returns to the dine being edited"},
		{name: "update ignores a dine at another restaurant", otherRestaurant: true},
		{name: "unconfigured Google refresh keeps the return visit", placeID: "place-1", suffix: "/google-refresh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := repository.NewMemoryStore()
			visit := createVisit(t, store, model.VisitInput{RestaurantName: "Return Flow Diner", GooglePlaceID: tc.placeID})
			router, token := newAuthenticatedTestRouter(t, store)
			path := "/restaurants/" + visit.Restaurant.ID.String()
			form := url.Values{"return_visit_id": {visit.ID.String()}}
			wantLocation := "/visits/" + visit.ID.String() + "/edit"
			if tc.suffix == "/google-refresh" {
				wantLocation = path + "/edit?google_refresh=unconfigured&return_visit_id=" + visit.ID.String()
			} else {
				form.Set("restaurant_name", "Return Flow Diner Updated")
			}
			if tc.otherRestaurant {
				other := createVisit(t, store, model.VisitInput{RestaurantName: "Second Diner"})
				form.Set("return_visit_id", other.ID.String())
				wantLocation = path
			}

			rec := postForm(router, token, path+tc.suffix, form)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("got status %d, want %d: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
			}
			if location := rec.Header().Get("Location"); location != wantLocation {
				t.Fatalf("redirect location = %q, want %q", location, wantLocation)
			}
			if tc.suffix == "" {
				updated, err := store.Restaurant(t.Context(), visit.Restaurant.ID)
				if err != nil || updated == nil || updated.Name != form.Get("restaurant_name") {
					t.Fatalf("updated restaurant = %#v, err = %v", updated, err)
				}
			}
		})
	}
}
