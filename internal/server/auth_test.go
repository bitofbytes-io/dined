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
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/bitofbytes-io/dined/internal/testutil"
)

func TestRouterAnonymousAccess(t *testing.T) {
	store := repository.NewMemoryStore()
	visit := createVisit(t, store, model.VisitInput{
		RestaurantName: "Diner",
		Photos:         []model.VisitPhotoInput{{DataURI: testutil.PhotoURI(1)}},
	})
	router, _ := newAuthenticatedTestRouter(t, store)
	restaurant := "/restaurants/" + visit.Restaurant.ID.String()
	dine := "/visits/" + visit.ID.String()
	photo := "/photos/" + visit.Photos[0].ID.String()

	for _, tc := range []struct {
		method string
		status int
		paths  []string
	}{
		{"GET", http.StatusOK, []string{
			"/", "/dines", photo, restaurant, "/trophy-case", "/year/2025", "/where-to-eat?spin=1",
		}},
		{"HEAD", http.StatusOK, []string{photo}},
		// The map handler is public even when the test server has no Places key.
		{"GET", http.StatusServiceUnavailable, []string{"/trophy-case/map.png"}},
		{"GET", http.StatusSeeOther, []string{
			restaurant + "/edit", "/log", dine + "/edit", "/nearby",
		}},
		{"POST", http.StatusUnauthorized, []string{
			restaurant, restaurant + "/delete", restaurant + "/chain", restaurant + "/google-refresh", restaurant + "/google-link",
			"/log/lookup", "/visits", dine, dine + "/delete",
		}},
		{"POST", http.StatusNotFound, []string{"/want-to-try", "/want-to-try/link", "/want-to-try/1/delete"}},
		{"GET", http.StatusNotFound, []string{
			"/search", "/want-to-try", "/want-to-try/new",
			"/restaurants/", restaurant + "/", "/year/", "/year/2025/", "/year/2025/new", "/years", photo + "/edit",
		}},
		{"POST", http.StatusMethodNotAllowed, []string{"/dines", photo}},
	} {
		for _, path := range tc.paths {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tc.method, path, nil))
			if rec.Code != tc.status {
				t.Errorf("%s %s = %d, want %d", tc.method, path, rec.Code, tc.status)
			}
			if tc.status == http.StatusSeeOther && rec.Header().Get("Location") != "/login?redirect="+url.QueryEscape(path) {
				t.Errorf("%s redirected to %q, want login with return path", path, rec.Header().Get("Location"))
			}
		}
	}
}

type countingAuthRepository struct {
	*auth.MemoryRepository
	sessionLookups int
}

func (c *countingAuthRepository) FindSessionByTokenHash(ctx context.Context, tokenHash string) (*auth.Session, *auth.User, error) {
	c.sessionLookups++
	return c.MemoryRepository.FindSessionByTokenHash(ctx, tokenHash)
}

func TestRouterLooksUpSessionOncePerPage(t *testing.T) {
	repo := &countingAuthRepository{MemoryRepository: auth.NewMemoryRepository()}
	authService := auth.NewService(repo, time.Hour, nil)
	user, err := authService.CreateOrUpdateUser(context.Background(), &auth.GoogleClaims{Sub: "google-user", Email: "family@example.com", EmailVerified: true})
	if err != nil {
		t.Fatal(err)
	}
	token, err := authService.CreateSession(context.Background(), user.ID, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	router := New(&config.Config{AuthSessionTTL: time.Hour}, repository.NewMemoryStore(), places.NewClient(""), authService, nil).Router()

	for _, path := range []string{"/log", "/dines"} {
		repo.sessionLookups = 0
		rec := getWithSession(router, token, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "LOGOUT") {
			t.Fatalf("%s did not render the signed-in navigation", path)
		}
		if repo.sessionLookups != 1 {
			t.Fatalf("%s looked up the session %d times, want 1", path, repo.sessionLookups)
		}
	}
}
