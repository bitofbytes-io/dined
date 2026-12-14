package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/auth"
	"github.com/bitofbytes-io/dined/internal/config"
	"github.com/bitofbytes-io/dined/internal/middleware"
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/google/uuid"
)

func newAuthenticatedTestRouter(t *testing.T, store repository.DinerStore) (http.Handler, string) {
	t.Helper()
	return newAuthenticatedTestRouterWithPlaces(t, store, places.NewClient(""))
}

func newAuthenticatedTestRouterWithPlaces(t *testing.T, store repository.DinerStore, placesClient *places.Client) (http.Handler, string) {
	t.Helper()
	authService := auth.NewService(auth.NewMemoryRepository(), time.Hour, nil)
	user, err := authService.CreateOrUpdateUser(context.Background(), &auth.GoogleClaims{
		Sub:           "test-google-user",
		Email:         "family@example.com",
		EmailVerified: true,
		Name:          "Family",
	})
	if err != nil {
		t.Fatal(err)
	}
	token, err := authService.CreateSession(context.Background(), user.ID, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{SecureCookies: false, AuthSessionTTL: time.Hour}
	return New(cfg, store, placesClient, authService, nil).Router(), token
}

func setSameOrigin(req *http.Request) {
	req.Header.Set("Origin", "http://example.com")
}

// getPublic requests target as a logged-out visitor.
func getPublic(router http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// getWithSession requests target signed in with token.
func getWithSession(router http.Handler, token, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.AddCookie(&http.Cookie{Name: middleware.CookieName, Value: token})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func newFormRequest(target string, form url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

// postForm submits a signed-in, same-origin form.
func postForm(router http.Handler, token, target string, form url.Values) *httptest.ResponseRecorder {
	req := newFormRequest(target, form)
	setSameOrigin(req)
	req.AddCookie(&http.Cookie{Name: middleware.CookieName, Value: token})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func storePeople(t *testing.T, store repository.DinerStore) []model.Person {
	t.Helper()
	people, err := store.People(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(people) == 0 {
		t.Fatal("expected at least one person in the test store")
	}
	return people
}

// createVisit defaults to a visit now at price level 2, rated 8 by the first person.
func createVisit(t *testing.T, store repository.DinerStore, input model.VisitInput) *model.Visit {
	t.Helper()
	ctx := t.Context()
	if input.VisitedAt.IsZero() {
		input.VisitedAt = time.Now()
	}
	if input.PriceLevel == 0 {
		input.PriceLevel = 2
	}
	if input.Ratings == nil {
		input.Ratings = map[uuid.UUID]float64{storePeople(t, store)[0].ID: 8}
	}
	id, err := store.CreateVisit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	visit, err := store.Visit(ctx, *id)
	if err != nil || visit == nil || len(visit.Photos) != len(input.Photos) {
		t.Fatalf("expected a visit with %d photos, got %#v, err = %v", len(input.Photos), visit, err)
	}
	return visit
}

func findRestaurant(t *testing.T, store repository.DinerStore, query string) model.Restaurant {
	t.Helper()
	restaurants, err := store.Restaurants(t.Context(), query)
	if err != nil || len(restaurants) != 1 {
		t.Fatalf("restaurants %q = %#v, err = %v", query, restaurants, err)
	}
	return restaurants[0]
}
