package repository

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
)

func createTestVisit(t *testing.T, store DinerStore, input model.VisitInput) model.Visit {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	id, err := store.CreateVisit(ctx, input)
	if err != nil {
		t.Fatalf("create %s: %v", input.RestaurantName, err)
	}
	return visitByID(t, store, *id)
}

func assertRestaurantGoogleMetadata(t *testing.T, r model.Restaurant, want model.GoogleRestaurantMetadata) {
	t.Helper()
	got := model.GoogleRestaurantMetadata{
		Latitude:         r.Latitude,
		Longitude:        r.Longitude,
		Phone:            valueOrEmpty(r.Phone),
		Website:          valueOrEmpty(r.Website),
		GoogleRating:     r.GoogleRating,
		GooglePriceLevel: r.GooglePriceLevel,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s Google metadata = %+v, want %+v", r.Name, got, want)
	}
}

func assertCreateVisitMatchesRestaurantByPlaceID(t *testing.T, store DinerStore) {
	t.Helper()
	first := placeTestInput(t, store, "Place Diner")
	first.GooglePlaceID = "place-diner"
	first.Category = "American"
	first.GoogleMetadata = googleOwnedMetadata()
	original := createPlaceTestRestaurant(t, store, first)
	assertRestaurantGoogleMetadata(t, original, first.GoogleMetadata)

	second := placeTestInput(t, store, "Place Diner Renamed")
	second.GooglePlaceID = first.GooglePlaceID
	second.Address = "12 Oak Street"
	second.City = "Raleigh"
	second.Category = "Diner"
	matched := createPlaceTestRestaurant(t, store, second)
	if matched.ID != original.ID || matched.Name != first.RestaurantName || valueOrEmpty(matched.Category) != first.Category {
		t.Fatalf("place ID should reuse the restaurant and preserve its name and category: %#v", matched)
	}
	if valueOrEmpty(matched.Address) != second.Address || valueOrEmpty(matched.City) != second.City {
		t.Fatalf("missing restaurant values should be filled: %#v", matched)
	}
	if got, err := store.Restaurants(t.Context(), ""); err != nil || len(got) != 1 {
		t.Fatalf("restaurants = %v, err = %v, want one", restaurantNames(got), err)
	}
}

func assertCreateVisitMatchesRestaurantByNameAndAddress(t *testing.T, store DinerStore) {
	t.Helper()
	first := placeTestInput(t, store, "Corner Cafe")
	first.Address = "5 Elm Street"
	manual := createPlaceTestRestaurant(t, store, first)

	second := placeTestInput(t, store, "  corner cafe ")
	second.Address = "5 ELM STREET"
	second.GooglePlaceID = "place-corner"
	second.City = "Apex"
	second.Category = "Cafe"
	second.GoogleMetadata = googleOwnedMetadata()
	matched := createPlaceTestRestaurant(t, store, second)
	if matched.ID != manual.ID || matched.Name != first.RestaurantName {
		t.Fatalf("case-insensitive name and address should reuse %s: %#v", manual.ID, matched)
	}
	if valueOrEmpty(matched.GooglePlaceID) != second.GooglePlaceID || valueOrEmpty(matched.City) != second.City ||
		valueOrEmpty(matched.Category) != second.Category {
		t.Fatalf("matched restaurant should gain the place ID, city and category: %#v", matched)
	}
	assertRestaurantGoogleMetadata(t, matched, second.GoogleMetadata)

	other := first
	other.Address = "9 Pine Street"
	if got := createPlaceTestRestaurant(t, store, other); got.ID == manual.ID || valueOrEmpty(got.Address) != other.Address {
		t.Fatalf("a different address should create a separate restaurant: %#v", got)
	}
}

func assertCreateVisitPreservesRestaurantOverrides(t *testing.T, store DinerStore) {
	t.Helper()
	input := placeTestInput(t, store, "Google Diner")
	input.GooglePlaceID = "place-diner"
	input.Address = "101 Google Way"
	input.City = "Raleigh"
	input.Category = "American"
	input.GoogleMetadata = googleOwnedMetadata()
	original := createPlaceTestRestaurant(t, store, input)
	override := model.RestaurantInput{
		Name: "Corrected Diner", Address: "202 Corrected Way", City: "Garner",
		Phone: "919-555-0100", GoogleRating: floatPtr(4.8), Category: "Southern",
	}
	if err := store.UpdateRestaurant(t.Context(), original.ID, override); err != nil {
		t.Fatal(err)
	}

	got := createPlaceTestRestaurant(t, store, input)
	if got.ID != original.ID || got.Name != override.Name || valueOrEmpty(got.Address) != override.Address ||
		valueOrEmpty(got.City) != override.City || valueOrEmpty(got.Phone) != override.Phone ||
		valueOrEmpty(got.Category) != override.Category || got.GoogleRating == nil || *got.GoogleRating != *override.GoogleRating {
		t.Fatalf("restaurant override was overwritten: %#v", got)
	}
}
