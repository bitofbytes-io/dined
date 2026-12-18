package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"golang.org/x/net/html"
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

func restaurantSaveEnabled(t *testing.T, form *html.Node) bool {
	t.Helper()
	for n := range form.Descendants() {
		if n.Data == "button" && testutil.Text(n) == "Save Restaurant" {
			return !testutil.HasAttr(n, "disabled")
		}
	}
	t.Fatal("missing Save Restaurant button")
	return false
}

func TestRestaurantEditKeepsRejectedDraft(t *testing.T) {
	for _, mode := range []string{"versioned", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			store := repository.NewMemoryStore()
			router, token := newAuthenticatedTestRouter(t, store)
			r := findRestaurant(t, store, "Hank")
			path := "/restaurants/" + r.ID.String()
			form := url.Values{
				"restaurant_name": {"Edited Diner"}, "address": {"New address"},
				"google_rating": {"6"}, "closed": {"true"}, "google_place_id": {"forged"},
			}
			if mode == "versioned" {
				edit := getWithSession(router, token, path+"/edit")
				testutil.CheckFields(t, testutil.Form(t, edit.Body.String(), path), map[string]string{"updated_at": r.EditVersion()})
				form.Set("updated_at", r.EditVersion())
			}
			body := postForm(router, token, path, form).Body.String()
			rendered := testutil.Form(t, body, path)
			testutil.CheckFields(t, rendered, map[string]string{
				"updated_at":      r.EditVersion(),
				"restaurant_name": "Edited Diner", "address": "New address", "google_rating": "6", "closed": "true", "city": "",
			})
			if !strings.Contains(body, "rating from Google must be between 0 and 5") || !strings.Contains(body, "demo-hanks") {
				t.Error("missing error or saved Google identity")
			}
			if strings.Contains(body, "older form") != (mode == "legacy") {
				t.Error("expected the version warning only for older forms")
			}
			if strings.Contains(body, "forged") {
				t.Error("draft replaced place ID")
			}
			got, err := store.Restaurant(t.Context(), r.ID)
			if err != nil || got == nil || got.Name != r.Name || got.IsClosed() || got.Address == nil || *got.Address != *r.Address {
				t.Fatalf("stored restaurant changed: %v %v", got, err)
			}
			if !restaurantSaveEnabled(t, rendered) {
				t.Fatal("unchanged restaurant should allow a retry")
			}
			form.Set("updated_at", r.EditVersion())
			form.Set("google_rating", "4")
			if rec := postForm(router, token, path, form); rec.Code != http.StatusSeeOther {
				t.Fatalf("corrected draft status = %d", rec.Code)
			}
		})
	}
}

func TestRestaurantRetryCannotUndoConcurrentClosure(t *testing.T) {
	store := repository.NewMemoryStore()
	router, token := newAuthenticatedTestRouter(t, store)
	r := findRestaurant(t, store, "Hank")
	path := "/restaurants/" + r.ID.String()
	draft := url.Values{"updated_at": {r.EditVersion()}, "restaurant_name": {"My draft"}}
	postRestaurantForm(t, router, token, r, true)

	// Validation reloads the current restaurant. It must not give the old
	// draft the newer version, even if the user fixes the rejected rating.
	for _, rating := range []string{"6", "4"} {
		draft.Set("google_rating", rating)
		body := postForm(router, token, path, draft).Body.String()
		form := testutil.Form(t, body, path)
		testutil.CheckFields(t, form, map[string]string{
			"updated_at": r.EditVersion(), "restaurant_name": "My draft", "google_rating": rating,
		})
		if restaurantSaveEnabled(t, form) {
			t.Error("stale draft allows submission")
		}
		if !strings.Contains(body, "Open the latest version") {
			t.Fatal("stale draft should direct the editor to the current restaurant")
		}
	}
	got, err := store.Restaurant(t.Context(), r.ID)
	if err != nil || got == nil || !got.IsClosed() || got.Name != r.Name {
		t.Fatalf("retry replaced the closed restaurant: %v %v", got, err)
	}
}
