package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bitofbytes-io/dined/internal/metrics"
	"github.com/bitofbytes-io/dined/internal/metrics/metricstest"
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/google/uuid"
)

func TestRouterDoesNotServeMetrics(t *testing.T) {
	router, token := newAuthenticatedTestRouter(t, repository.NewMemoryStore())

	for _, rec := range []*httptest.ResponseRecorder{
		getPublic(router, "/metrics"),
		getWithSession(router, token, "/metrics"),
	} {
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET /metrics on the public router = %d, want 404", rec.Code)
		}
	}
}

func TestRouterRecordsREDMetricsByRoutePattern(t *testing.T) {
	store := repository.NewMemoryStore()
	router, token := newAuthenticatedTestRouter(t, store)
	restaurantID := uuid.NewString()
	restaurantSeries := map[string]string{"method": "GET", "route": "/restaurants/{id}", "code": "404"}
	before := metricstest.Value(t, "http_requests_total", restaurantSeries)

	for _, path := range []string{"/restaurants/" + restaurantID, "/restaurants/" + uuid.NewString(), "/health", "/ready"} {
		getWithSession(router, token, path)
	}

	if got := metricstest.Value(t, "http_requests_total", restaurantSeries) - before; got != 2 {
		t.Fatalf("GET /restaurants/{id} 404 count rose by %v, want 2", got)
	}
	body := scrapeMetrics(t)
	if strings.Contains(body, restaurantID) {
		t.Fatal("metrics output contains a raw restaurant ID; routes must be labelled by pattern")
	}
	for _, probe := range []string{`route="/health"`, `route="/ready"`} {
		if strings.Contains(body, probe) {
			t.Fatalf("metrics output records probe %s", probe)
		}
	}
}

func TestRouterCountsPhotoUploads(t *testing.T) {
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	router, token := newAuthenticatedTestRouter(t, store)
	saved := createVisit(t, store, model.VisitInput{RestaurantName: "Upload Counter Diner"})
	success := map[string]string{"result": metrics.ResultSuccess}
	failure := map[string]string{"result": metrics.ResultFailure}

	for _, target := range []string{"/visits", "/visits/" + saved.ID.String()} {
		beforeSuccess := metricstest.Value(t, "dined_uploads_total", success)
		beforeFailure := metricstest.Value(t, "dined_uploads_total", failure)
		form := pickForm(people, saved.Restaurant.Name, people[0].ID.String())
		form.Set("restaurant_id", saved.Restaurant.ID.String())
		form["photo_data_uri"] = []string{testutil.PhotoURI(1), testutil.PhotoURI(2)}

		// A malformed query fails ParseForm before any uploads are counted.
		if rec := postForm(router, token, target+"?bad=%", form); rec.Code != http.StatusBadRequest || rec.Body.String() != "Invalid form\n" {
			t.Fatalf("%s malformed form = %d: %s", target, rec.Code, rec.Body.String())
		}
		if rec := postForm(router, token, target, form); rec.Code != http.StatusSeeOther {
			t.Fatalf("%s = %d, want 303: %s", target, rec.Code, rec.Body.String())
		}

		// A photo is a failed upload even when a different field rejects the form.
		form.Set("photo_data_uri", testutil.PhotoURI(1))
		reject := func(field, value string, want int) {
			t.Helper()
			invalid := form.Clone()
			invalid.Set(field, value)
			if rec := postForm(router, token, target, invalid); rec.Code != want {
				t.Fatalf("%s invalid %s = %d, want %d", target, field, rec.Code, want)
			}
		}
		reject("photo_data_uri", "data:image/png;base64,aGVsbG8=", http.StatusOK)
		reject("visited_at", "not-a-date", http.StatusOK)
		reject("picker_id", "invalid", http.StatusBadRequest)
		reject("picker_id", uuid.NewString(), http.StatusBadRequest)
		if got := metricstest.Value(t, "dined_uploads_total", success) - beforeSuccess; got != 2 {
			t.Fatalf("%s successful uploads rose by %v, want 2", target, got)
		}
		if got := metricstest.Value(t, "dined_uploads_total", failure) - beforeFailure; got != 4 {
			t.Fatalf("%s failed uploads rose by %v, want 4", target, got)
		}
	}
}

func scrapeMetrics(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(metrics.Handler(metrics.NewRegistry()))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
