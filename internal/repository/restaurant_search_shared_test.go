package repository

import (
	"context"
	"testing"

	"github.com/bitofbytes-io/dined/internal/model"
)

// assertRestaurantSearchMatchesDetailsAndTags expects a store with the seeded
// people and no restaurants. Saved restaurants match a search on their name,
// address, city, category or a tag on any visit, each restaurant once.
func assertRestaurantSearchMatchesDetailsAndTags(t *testing.T, store DinerStore) {
	t.Helper()
	ctx := context.Background()
	wings := placeTestInput(t, store, "Wing Shack")
	wings.Address = "5 Cedar Road"
	wings.City = "Durham"
	wings.Category = "Southern"
	wings.NewTag = "Spicy Wings"
	createPlaceTestRestaurant(t, store, wings)
	// A second visit with the same tag must not repeat the restaurant.
	again := placeTestInput(t, store, "Wing Shack")
	again.Address = "5 Cedar Road"
	again.NewTag = "Spicy Wings"
	if _, err := store.CreateVisit(ctx, again); err != nil {
		t.Fatal(err)
	}
	noodles := placeTestInput(t, store, "Corner Noodles")
	noodles.City = "Raleigh"
	noodles.Category = "Japanese"
	createPlaceTestRestaurant(t, store, noodles)

	for _, test := range []struct{ q, want string }{
		{"wing", "Wing Shack"},
		{"CEDAR", "Wing Shack"},
		{"durham", "Wing Shack"},
		{"southern", "Wing Shack"},
		{"spicy", "Wing Shack"},
		{"raleigh", "Corner Noodles"},
		{"japan", "Corner Noodles"},
	} {
		found, err := store.Restaurants(ctx, test.q)
		if err != nil {
			t.Fatalf("Restaurants(%q): %v", test.q, err)
		}
		if len(found) != 1 || found[0].Name != test.want {
			t.Fatalf("Restaurants(%q) = %v, want just %s", test.q, restaurantNames(found), test.want)
		}
	}
	if found, err := store.Restaurants(ctx, "tacos"); err != nil || len(found) != 0 {
		t.Fatalf("Restaurants(tacos) = %v, %v, want none", restaurantNames(found), err)
	}
	if found, err := store.Restaurants(ctx, ""); err != nil || len(found) != 2 || found[0].Name != "Corner Noodles" {
		t.Fatalf("Restaurants() = %v, %v, want both by name", restaurantNames(found), err)
	}

	// % and _ are plain characters, not wildcards.
	for _, q := range []string{"%", "_", "w_ng", "w%g", `\`} {
		if found, err := store.Restaurants(ctx, q); err != nil || len(found) != 0 {
			t.Fatalf("Restaurants(%q) = %v, %v, want none", q, restaurantNames(found), err)
		}
	}
	literal := placeTestInput(t, store, "100%_Pho")
	createPlaceTestRestaurant(t, store, literal)
	for _, q := range []string{"%", "_", "0%_p", "100%"} {
		found, err := store.Restaurants(ctx, q)
		if err != nil || len(found) != 1 || found[0].Name != "100%_Pho" {
			t.Fatalf("Restaurants(%q) = %v, %v, want just 100%%_Pho", q, restaurantNames(found), err)
		}
	}
}

func restaurantNames(restaurants []model.Restaurant) []string {
	names := make([]string, len(restaurants))
	for i, restaurant := range restaurants {
		names[i] = restaurant.Name
	}
	return names
}
