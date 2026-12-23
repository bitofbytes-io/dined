package repository

import (
	"context"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
)

// These checks run against both stores so the memory preview keeps the
// Postgres rules for permanently closed restaurants. Each expects a store
// with the four seeded people and no restaurants or visits.

// setRestaurantClosed saves the restaurant unchanged except for its closed flag.
func setRestaurantClosed(t *testing.T, store DinerStore, id uuid.UUID, closed bool) model.Restaurant {
	t.Helper()
	ctx := context.Background()
	restaurant, err := store.Restaurant(ctx, id)
	if err != nil || restaurant == nil {
		t.Fatalf("restaurant = %#v, err = %v", restaurant, err)
	}
	input := model.RestaurantInput{
		ExpectedUpdatedAt: &restaurant.UpdatedAt,
		Name:              restaurant.Name,
		Address:           model.ValueOrEmpty(restaurant.Address),
		City:              model.ValueOrEmpty(restaurant.City),
		Phone:             model.ValueOrEmpty(restaurant.Phone),
		Website:           model.ValueOrEmpty(restaurant.Website),
		GoogleRating:      restaurant.GoogleRating,
		GooglePriceLevel:  restaurant.GooglePriceLevel,
		Category:          model.ValueOrEmpty(restaurant.Category),
		IsChain:           restaurant.IsChain,
		Closed:            closed,
	}
	if err := store.UpdateRestaurant(ctx, id, input); err != nil {
		t.Fatalf("update restaurant closed=%v: %v", closed, err)
	}
	updated, err := store.Restaurant(ctx, id)
	if err != nil || updated == nil {
		t.Fatalf("restaurant after update = %#v, err = %v", updated, err)
	}
	return *updated
}

// seedClosedAt sets a closed restaurant's closing date directly in the store,
// bypassing UpdateRestaurant, which only ever stamps today's date.
func seedClosedAt(t *testing.T, store DinerStore, id uuid.UUID, closedAt time.Time) {
	t.Helper()
	switch s := store.(type) {
	case *Store:
		tag, err := s.pool.Exec(context.Background(), `UPDATE restaurants SET closed_at = $2::date WHERE id = $1`, id, closedAt)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("seed closed_at: rows = %d, err = %v", tag.RowsAffected(), err)
		}
	case *MemoryStore:
		s.mu.Lock()
		defer s.mu.Unlock()
		for i := range s.restaurants {
			if s.restaurants[i].ID == id {
				s.restaurants[i].ClosedAt = &closedAt
				s.syncRestaurant(s.restaurants[i])
				return
			}
		}
		t.Fatalf("seed closed_at: restaurant %s not found", id)
	default:
		t.Fatalf("seed closed_at: unsupported store %T", store)
	}
}

func spinChoiceNames(t *testing.T, store DinerStore) []string {
	t.Helper()
	favorites, err := store.SpinChoices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, favorite := range favorites {
		names = append(names, favorite.Restaurant.Name)
	}
	return names
}

func assertSameNames(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", what, got, want)
		}
	}
}

func assertClosedRestaurantsLeaveSpinner(t *testing.T, store DinerStore) {
	t.Helper()
	daniel, jen, _, _ := storePeople(t, store)
	ratings := map[uuid.UUID]float64{daniel.ID: 9, jen.ID: 9}
	createSpinTestVisit(t, store, "Closed Favorite", 60, &daniel, ratings)
	createSpinTestVisit(t, store, "Open Favorite", 60, &jen, ratings)

	assertSameNames(t, "before closing", spinChoiceNames(t, store), "Closed Favorite", "Open Favorite")
	id := mustRestaurantID(t, store, "Closed Favorite")
	// The save and the assertion can straddle Eastern midnight.
	before := closingDate(time.Now())
	closed := setRestaurantClosed(t, store, id, true)
	after := closingDate(time.Now())
	if !closed.IsClosed() || (!closed.ClosedAt.Equal(before) && !closed.ClosedAt.Equal(after)) {
		t.Fatalf("closed at %v, want %v or %v", closed.ClosedAt, before, after)
	}
	assertSameNames(t, "after closing", spinChoiceNames(t, store), "Open Favorite")
	if reopened := setRestaurantClosed(t, store, id, false); reopened.IsClosed() {
		t.Fatalf("still closed at %v after reopening", reopened.ClosedAt)
	}
	assertSameNames(t, "after reopening", spinChoiceNames(t, store), "Closed Favorite", "Open Favorite")
}

func mustRestaurantID(t *testing.T, store DinerStore, name string) uuid.UUID {
	t.Helper()
	found, err := store.Restaurants(context.Background(), name)
	if err != nil || len(found) != 1 {
		t.Fatalf("restaurants %q = %#v, err = %v", name, found, err)
	}
	return found[0].ID
}

func assertClosedRestaurantsKeepHistory(t *testing.T, store DinerStore) {
	t.Helper()
	ctx := context.Background()
	daniel, jen, _, _ := storePeople(t, store)
	ratings := map[uuid.UUID]float64{daniel.ID: 9, jen.ID: 8}
	createSpinTestVisit(t, store, "Closed Diner", 60, &daniel, ratings)
	createSpinTestVisit(t, store, "Closed Diner", 90, &jen, ratings)
	createSpinTestVisit(t, store, "Open Diner", 60, &jen, ratings)
	closedID := mustRestaurantID(t, store, "Closed Diner")

	before, err := store.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	setRestaurantClosed(t, store, closedID, true)

	// Closing again keeps the original date. Move it into the past first, so
	// overwriting it with today would be caught.
	earlier := closingDate(time.Now()).AddDate(0, 0, -30)
	seedClosedAt(t, store, closedID, earlier)
	again := setRestaurantClosed(t, store, closedID, true)
	if again.ClosedAt == nil || !again.ClosedAt.Equal(earlier) {
		t.Fatalf("closed again at %v, want original %v", again.ClosedAt, earlier)
	}

	visits, err := store.Visits(ctx, 10)
	if err != nil || len(visits) != 3 {
		t.Fatalf("visits = %d, err = %v, want all 3 kept", len(visits), err)
	}
	closedVisits := 0
	for _, visit := range visits {
		if visit.Restaurant.ID == closedID {
			closedVisits++
			if !visit.Restaurant.IsClosed() {
				t.Fatalf("visit at the closed restaurant has no closed date: %#v", visit.Restaurant)
			}
		}
	}
	if closedVisits != 2 {
		t.Fatalf("visits at the closed restaurant = %d, want 2", closedVisits)
	}
	if count, err := store.CountVisits(ctx, model.VisitFilter{}); err != nil || count != 3 {
		t.Fatalf("count visits = %d, err = %v, want 3", count, err)
	}
	history, err := store.RestaurantVisits(ctx, closedID)
	if err != nil || len(history) != 2 {
		t.Fatalf("restaurant visits = %d, err = %v, want 2", len(history), err)
	}
	if found, err := store.Restaurants(ctx, "Closed Diner"); err != nil || len(found) != 1 || !found[0].IsClosed() {
		t.Fatalf("search = %#v, err = %v, want the closed restaurant with its date", found, err)
	}

	after, err := store.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.TotalDines != before.TotalDines || after.NewPlaces != before.NewPlaces || len(after.TopRestaurants) != len(before.TopRestaurants) {
		t.Fatalf("stats after closing = %#v, want trophies unchanged from %#v", after, before)
	}
	if after.TotalDines != 3 {
		t.Fatalf("total dines = %d, want 3", after.TotalDines)
	}
	foundClosed := false
	for _, top := range after.TopRestaurants {
		foundClosed = foundClosed || top.Name == "Closed Diner"
	}
	if !foundClosed {
		t.Fatalf("top restaurants = %#v, want Closed Diner still counted", after.TopRestaurants)
	}
}
