package repository

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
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
		Phone:            model.ValueOrEmpty(r.Phone),
		Website:          model.ValueOrEmpty(r.Website),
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
	if matched.ID != original.ID || matched.Name != first.RestaurantName || model.ValueOrEmpty(matched.Category) != first.Category {
		t.Fatalf("place ID should reuse the restaurant and preserve its name and category: %#v", matched)
	}
	if model.ValueOrEmpty(matched.Address) != second.Address || model.ValueOrEmpty(matched.City) != second.City {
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
	if model.ValueOrEmpty(matched.GooglePlaceID) != second.GooglePlaceID || model.ValueOrEmpty(matched.City) != second.City ||
		model.ValueOrEmpty(matched.Category) != second.Category {
		t.Fatalf("matched restaurant should gain the place ID, city and category: %#v", matched)
	}
	assertRestaurantGoogleMetadata(t, matched, second.GoogleMetadata)

	second.GooglePlaceID = "place-other"
	otherPlace := createPlaceTestRestaurant(t, store, second)
	if otherPlace.ID == manual.ID {
		t.Fatal("two Google places were combined")
	}
	if _, err := store.CreateVisit(t.Context(), first); !errors.Is(err, model.ErrAmbiguousRestaurant) {
		t.Fatalf("ambiguous manual choice: %v", err)
	}
	if got := createPlaceTestRestaurant(t, store, second); got.ID != otherPlace.ID {
		t.Fatal("place ID should disambiguate")
	}
	other := first
	other.Address = "9 Pine Street"
	if got := createPlaceTestRestaurant(t, store, other); got.ID == manual.ID || model.ValueOrEmpty(got.Address) != other.Address {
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
		Phone: "919-555-0100", GoogleRating: new(4.8), Category: "Southern",
	}
	if err := store.UpdateRestaurant(t.Context(), original.ID, override); err != nil {
		t.Fatal(err)
	}

	got := createPlaceTestRestaurant(t, store, input)
	if got.ID != original.ID || got.Name != override.Name || model.ValueOrEmpty(got.Address) != override.Address ||
		model.ValueOrEmpty(got.City) != override.City || model.ValueOrEmpty(got.Phone) != override.Phone ||
		model.ValueOrEmpty(got.Category) != override.Category || got.GoogleRating == nil || *got.GoogleRating != *override.GoogleRating {
		t.Fatalf("restaurant override was overwritten: %#v", got)
	}
}

func assertVisitReferences(t *testing.T, store DinerStore) {
	ctx := t.Context()
	in := placeTestInput(t, store, "Garden")
	in.NewTag = "Patio"
	v := createTestVisit(t, store, in)
	if len(v.Tags) != 1 {
		t.Fatalf("created tags = %v", v.Tags)
	}
	tag := v.Tags[0]
	in.RestaurantID = &v.Restaurant.ID
	in.TagIDs = []uuid.UUID{tag.ID, tag.ID}
	in.NewTag = " Patio "
	other := createTestVisit(t, store, in)
	if len(other.Tags) != 1 || other.Tags[0] != tag {
		t.Fatalf("duplicate on create: %v", other.Tags)
	}
	if err := store.UpdateVisit(ctx, v.ID, in); err != nil {
		t.Fatal(err)
	}
	if got := visitByID(t, store, v.ID).Tags; len(got) != 1 || got[0] != tag {
		t.Fatalf("duplicate on update: %v", got)
	}
	in.NewTag = "patio"
	if err := store.UpdateVisit(ctx, v.ID, in); err != nil {
		t.Fatal(err)
	}
	if got := visitByID(t, store, v.ID).Tags; len(got) != 2 || got[0].Name == got[1].Name {
		t.Fatalf("case lost: %v", got)
	}
	tags, err := store.Tags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"restaurant", "rater", "tag"} {
		bad := placeTestInput(t, store, "Garden")
		bad.RestaurantID = &v.Restaurant.ID
		bad.Address = "must not persist"
		bad.NewTag = "new tag"
		unknown := uuid.New()
		switch kind {
		case "restaurant":
			bad.RestaurantID = &unknown
		case "rater":
			bad.Ratings[unknown] = 7
		case "tag":
			bad.TagIDs = []uuid.UUID{unknown}
		}
		if _, err := store.CreateVisit(ctx, bad); err == nil {
			t.Errorf("accepted unknown %s on create", kind)
		} else if kind == "restaurant" && !errors.Is(err, model.ErrRestaurantNotFound) {
			t.Errorf("unknown restaurant on create: %v", err)
		}
		if err := store.UpdateVisit(ctx, v.ID, bad); err == nil {
			t.Errorf("accepted unknown %s on edit", kind)
		}
	}
	after, err := store.Tags(ctx)
	if err != nil || len(after) != len(tags) {
		t.Fatalf("tags after rejected saves: %v, err = %v", after, err)
	}
	if got := storeVisitCount(t, store); got != 2 {
		t.Fatalf("visit count after rejected saves: %d", got)
	}
	if storeRestaurantByID(t, store, v.Restaurant.ID).Address != nil {
		t.Error("failed save filled address")
	}
	if got := visitByID(t, store, v.ID); len(got.Tags) != 2 || len(got.Ratings) != 1 {
		t.Fatalf("failed edit changed visit: %+v", got)
	}
}

func assertDeleteVisitAndRestaurant(t *testing.T, store DinerStore) {
	ctx := t.Context()
	visit := createTestVisit(t, store, placeTestInput(t, store, "Amigos"))
	visitID, restaurantID := visit.ID, visit.Restaurant.ID
	for _, id := range []uuid.UUID{restaurantID, uuid.New()} {
		if ok, err := store.VisitBelongsToRestaurant(ctx, visitID, id); err != nil || ok != (id == restaurantID) {
			t.Fatalf("ownership: %t %v", ok, err)
		}
	}
	deleted, err := store.DeleteRestaurantIfUnvisited(ctx, restaurantID)
	if err != nil {
		t.Fatal(err)
	}
	if deleted {
		t.Fatal("restaurant with a visit should not be deleted")
	}

	storeRestaurantByID(t, store, restaurantID)
	if err := store.DeleteVisit(ctx, visitID); err != nil {
		t.Fatal(err)
	}
	if visit, err := store.Visit(ctx, visitID); err != nil || visit != nil {
		t.Fatalf("deleted visit = %#v, err = %v", visit, err)
	}
	if ok, err := store.VisitBelongsToRestaurant(ctx, visitID, restaurantID); err != nil || ok {
		t.Fatalf("ownership after delete: %t %v", ok, err)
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
