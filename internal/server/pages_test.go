package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
)

// A missing field in a shared template can truncate a response after the
// handler has already written a 200. Exercise each page through its handler.
func TestPagesRenderCompleteLayout(t *testing.T) {
	store := repository.NewMemoryStore()
	visit := createVisit(t, store, model.VisitInput{RestaurantName: "Layout Diner"})
	restaurantID := visit.Restaurant.ID.String()
	router, token := newAuthenticatedTestRouter(t, store)

	for _, tc := range []struct{ path, title string }{
		{"/", "Dined"},
		{"/login", "Login - Dined"},
		{"/dines", "All Dines - Dined"},
		{"/log", "Log a Dine - Dined"},
		{"/visits/" + visit.ID.String() + "/edit", "Edit Dine - Dined"},
		{"/restaurants/" + restaurantID, "Layout Diner - Dined"},
		{"/restaurants/" + restaurantID + "/edit", "Edit Layout Diner - Dined"},
		{"/search", "Search - Dined"},
		{"/nearby", "Nearby - Dined"},
		{"/want-to-try", "Want to Try - Dined"},
		{"/want-to-try/new?restaurant_id=" + restaurantID, "Add Layout Diner to Want to Try - Dined"},
		{"/where-to-eat", "Where should we eat? - Dined"},
		{"/trophy-case", "Trophy Case - Dined"},
		{"/year/2025", "2025 in Review - Dined"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := getWithSession(router, token, tc.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			body := rec.Body.String()
			for _, fragment := range []string{"<title>" + tc.title + "</title>", `action="/logout"`, "</html>"} {
				if !strings.Contains(body, fragment) {
					t.Errorf("missing %q", fragment)
				}
			}
		})
	}
}
