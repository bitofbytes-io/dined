package repository

import (
	"context"
	"testing"
	"time"
)

func TestPostgresDeleteVisitCascadesAndFreesRestaurant(t *testing.T) {
	store := postgresStore(t)
	visitID, restaurantID := createPostgresVisit(t, store)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	deleted, err := store.DeleteRestaurantIfUnvisited(ctx, restaurantID)
	if err != nil {
		t.Fatal(err)
	}
	if deleted {
		t.Fatal("restaurant with a visit should not be deleted")
	}

	if err := store.DeleteVisit(ctx, visitID); err != nil {
		t.Fatal(err)
	}
	if visit, err := store.Visit(ctx, visitID); err != nil || visit != nil {
		t.Fatalf("deleted visit = %#v, err = %v", visit, err)
	}
	for _, table := range []string{"visit_participant_ratings", "visit_tags", "visit_photos"} {
		if count := countPostgresRows(t, store, "SELECT COUNT(*) FROM "+table+" WHERE visit_id = $1", visitID); count != 0 {
			t.Fatalf("%s rows after delete = %d, want 0", table, count)
		}
	}

	deleted, err = store.DeleteRestaurantIfUnvisited(ctx, restaurantID)
	if err != nil {
		t.Fatal(err)
	}
	if !deleted {
		t.Fatal("restaurant without visits should be deleted")
	}
	if restaurant, err := store.Restaurant(ctx, restaurantID); err != nil || restaurant != nil {
		t.Fatalf("deleted restaurant = %#v, err = %v", restaurant, err)
	}
}
