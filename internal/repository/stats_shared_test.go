package repository

import (
	"testing"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
)

// Equal averages rank by rating count, then restaurant name.
func assertTopRestaurantTies(t *testing.T, store DinerStore) {
	t.Helper()
	daniel, jen, caleb, _ := storePeople(t, store)
	add := func(name, city, category string, ratings map[uuid.UUID]float64) {
		t.Helper()
		input := placeTestInput(t, store, name)
		if name == "Bravo" {
			input.PickerID = &jen.ID
		}
		input.City = city
		input.Category = category
		input.Ratings = ratings
		if _, err := store.CreateVisit(t.Context(), input); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	add("Alpha", "Apex", "Italian", map[uuid.UUID]float64{daniel.ID: 9, jen.ID: 8})
	add("Bravo", "Cary", "Mexican", map[uuid.UUID]float64{daniel.ID: 8.5, jen.ID: 8.5, caleb.ID: 8.5})
	add("Abacus", "Apex", "Italian", map[uuid.UUID]float64{daniel.ID: 8.5, jen.ID: 8.5})
	add("Solo", "Raleigh", "Indian", map[uuid.UUID]float64{daniel.ID: 10})

	stats, err := store.Stats(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Daniel and Jen both average 8.5. Both extrema break ties by name.
	if stats.BestPicker != daniel.Name || stats.WorstPicker != daniel.Name || stats.BestPickerAverage != 8.5 || stats.WorstPickerAverage != 8.5 {
		t.Fatalf("tied picker averages: %s %v, %s %v", stats.BestPicker, stats.BestPickerAverage, stats.WorstPicker, stats.WorstPickerAverage)
	}
	if stats.MostLoyalRestaurant != "" {
		t.Fatalf("most loyal = %q, want none without repeat visits", stats.MostLoyalRestaurant)
	}
	want := []string{"Bravo", "Abacus", "Alpha"}
	if len(stats.TopRestaurants) != len(want) {
		t.Fatalf("got %d top restaurants, want %d: %#v", len(stats.TopRestaurants), len(want), stats.TopRestaurants)
	}
	for i, name := range want {
		if stats.TopRestaurants[i].Name != name {
			t.Fatalf("top restaurant %d = %q, want %q", i, stats.TopRestaurants[i].Name, name)
		}
	}
	if stats.CitiesExplored != 3 {
		t.Fatalf("CitiesExplored = %d, want 3", stats.CitiesExplored)
	}
	wantCuisine := []model.CuisineRestaurantStat{
		{Cuisine: "Italian", Name: "Abacus"},
		{Cuisine: "Mexican", Name: "Bravo"},
	}
	if len(stats.TopRestaurantsByCuisine) != len(wantCuisine) {
		t.Fatalf("got %d cuisine winners, want %d: %#v", len(stats.TopRestaurantsByCuisine), len(wantCuisine), stats.TopRestaurantsByCuisine)
	}
	for i, want := range wantCuisine {
		got := stats.TopRestaurantsByCuisine[i]
		if got.Cuisine != want.Cuisine || got.Name != want.Name {
			t.Fatalf("cuisine winner %d = %s/%s, want %s/%s", i, got.Cuisine, got.Name, want.Cuisine, want.Name)
		}
	}
}
