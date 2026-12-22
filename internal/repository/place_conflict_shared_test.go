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

// These checks run against both stores. A visit that chooses an existing
// restaurant must never move another restaurant's Google place ID or Places
// metadata onto it. Each expects a store with the seeded people and no visits.

// placeTestInput is a visit at name with one rating.
func placeTestInput(t *testing.T, store DinerStore, name string) model.VisitInput {
	t.Helper()
	daniel, _, _, _ := storePeople(t, store)
	return model.VisitInput{
		RestaurantName: name,
		VisitedAt:      time.Date(2026, 9, 20, 18, 0, 0, 0, time.UTC),
		PickerID:       &daniel.ID,
		PriceLevel:     2,
		Ratings:        map[uuid.UUID]float64{daniel.ID: 8},
	}
}

// googleOwnedMetadata is Places metadata for the place a restaurant owns.
func googleOwnedMetadata() model.GoogleRestaurantMetadata {
	latitude, longitude, rating, priceLevel := 35.91, -79.05, 4.7, 3
	return model.GoogleRestaurantMetadata{
		Latitude: &latitude, Longitude: &longitude, Phone: "919-555-0199",
		Website: "https://owner.example", GoogleRating: &rating, GooglePriceLevel: &priceLevel,
	}
}

// createPlaceTestRestaurant returns the restaurant resolved for the new visit.
func createPlaceTestRestaurant(t *testing.T, store DinerStore, input model.VisitInput) model.Restaurant {
	t.Helper()
	return createTestVisit(t, store, input).Restaurant
}

func storeRestaurantByID(t *testing.T, store DinerStore, id uuid.UUID) model.Restaurant {
	t.Helper()
	restaurant, err := store.Restaurant(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if restaurant == nil {
		t.Fatalf("restaurant %s not found", id)
	}
	return *restaurant
}

func storeVisitCount(t *testing.T, store DinerStore) int {
	t.Helper()
	visits, err := store.VisitsPage(context.Background(), model.VisitFilter{}, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	return len(visits)
}

// restaurantPlaceFields are the fields a visit can fill on a chosen restaurant.
func restaurantPlaceFields(r model.Restaurant) []any {
	return []any{r.Name, r.Address, r.City, r.GooglePlaceID, r.Latitude, r.Longitude, r.Phone, r.Website, r.GoogleRating, r.GooglePriceLevel, r.Category}
}

func assertRestaurantUnchanged(t *testing.T, label string, before, after model.Restaurant) {
	t.Helper()
	if !reflect.DeepEqual(restaurantPlaceFields(before), restaurantPlaceFields(after)) {
		t.Fatalf("%s changed:\nbefore %#v\nafter  %#v", label, before, after)
	}
}

// assertChosenRestaurantPlaceOwnedElsewhereRejected chooses restaurant A but
// submits the place ID (and the Places metadata) of restaurant B. The visit is
// rejected with a conflict naming B, and neither restaurant changes: A must
// not gain B's place ID or B's address, phone, website, coordinates or rating.
func assertChosenRestaurantPlaceOwnedElsewhereRejected(t *testing.T, store DinerStore) {
	t.Helper()
	ctx := context.Background()
	chosen := createPlaceTestRestaurant(t, store, placeTestInput(t, store, "Corner Noodles"))
	ownerInput := placeTestInput(t, store, "Harbor Grill")
	ownerInput.Address = "40 Wharf Street"
	ownerInput.City = "Wilmington"
	ownerInput.Category = "Seafood"
	ownerInput.GooglePlaceID = "place-harbor"
	ownerInput.GoogleMetadata = googleOwnedMetadata()
	owner := createPlaceTestRestaurant(t, store, ownerInput)
	visits := storeVisitCount(t, store)

	conflicting := placeTestInput(t, store, "Corner Noodles")
	conflicting.RestaurantID = &chosen.ID
	conflicting.Address = "40 Wharf Street"
	conflicting.City = "Wilmington"
	conflicting.Category = "Seafood"
	conflicting.GooglePlaceID = "place-harbor"
	conflicting.GoogleMetadata = googleOwnedMetadata()
	_, err := store.CreateVisit(ctx, conflicting)

	// Checked first: PR #83's reverted fix saved this visit but leaked B's metadata onto A.
	assertRestaurantUnchanged(t, "chosen restaurant", chosen, storeRestaurantByID(t, store, chosen.ID))
	assertRestaurantUnchanged(t, "owning restaurant", owner, storeRestaurantByID(t, store, owner.ID))
	var conflict *model.PlaceConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("CreateVisit error = %v, want PlaceConflictError", err)
	}
	if conflict.Restaurant != "Corner Noodles" || conflict.Owner != "Harbor Grill" {
		t.Fatalf("conflict = %#v, want Corner Noodles vs Harbor Grill", conflict)
	}
	if got := storeVisitCount(t, store); got != visits {
		t.Fatalf("visits = %d, want %d (rejected visit must not be saved)", got, visits)
	}
}

// assertChosenRestaurantDifferentPlaceRejected chooses restaurant A, already
// linked to one Google place, but submits another place's ID and metadata.
// No restaurant owns that place, but its details are not A's either.
func assertChosenRestaurantDifferentPlaceRejected(t *testing.T, store DinerStore) {
	t.Helper()
	ctx := context.Background()
	chosenInput := placeTestInput(t, store, "Linked Bistro")
	chosenInput.GooglePlaceID = "place-linked"
	chosen := createPlaceTestRestaurant(t, store, chosenInput)
	visits := storeVisitCount(t, store)

	other := placeTestInput(t, store, "Linked Bistro")
	other.RestaurantID = &chosen.ID
	other.Address = "77 Elsewhere Road"
	other.GooglePlaceID = "place-unlinked"
	other.GoogleMetadata = googleOwnedMetadata()
	_, err := store.CreateVisit(ctx, other)

	var conflict *model.PlaceConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("CreateVisit error = %v, want PlaceConflictError", err)
	}
	if conflict.Restaurant != "Linked Bistro" || conflict.Owner != "" {
		t.Fatalf("conflict = %#v, want Linked Bistro with no owner", conflict)
	}
	assertRestaurantUnchanged(t, "chosen restaurant", chosen, storeRestaurantByID(t, store, chosen.ID))
	if got := storeVisitCount(t, store); got != visits {
		t.Fatalf("visits = %d, want %d (rejected visit must not be saved)", got, visits)
	}
}

// assertChosenRestaurantMatchingPlaceAccepted keeps the allowed cases: the
// chosen restaurant's own place ID, no place ID, and an unowned place ID for a
// restaurant without one (which links it and fills its missing details).
func assertChosenRestaurantMatchingPlaceAccepted(t *testing.T, store DinerStore) {
	t.Helper()
	ctx := context.Background()
	linkedInput := placeTestInput(t, store, "Own Place Diner")
	linkedInput.GooglePlaceID = "place-own"
	linkedInput.Category = "Coffee"
	linked := createPlaceTestRestaurant(t, store, linkedInput)

	if linked.GoogleRating != nil {
		t.Fatalf("expected no Google rating before the second visit, got %v", *linked.GoogleRating)
	}
	same := linkedInput
	same.RestaurantID = &linked.ID
	same.Category = "Other"
	same.Address = " 1 Test Way "
	same.GoogleMetadata = googleOwnedMetadata()
	filled := createPlaceTestRestaurant(t, store, same)
	if filled.ID != linked.ID || model.ValueOrEmpty(filled.Category) != "Coffee" {
		t.Fatalf("own place ID should preserve the restaurant and category: %#v", filled)
	}
	if model.ValueOrEmpty(filled.Address) != "1 Test Way" {
		t.Fatalf("linked restaurant should gain the trimmed address: %#v", filled)
	}
	assertRestaurantGoogleMetadata(t, filled, same.GoogleMetadata)

	blank := placeTestInput(t, store, "Own Place Diner")
	blank.RestaurantID = &linked.ID
	if _, err := store.CreateVisit(ctx, blank); err != nil {
		t.Fatalf("no place ID: %v", err)
	}

	manual := placeTestInput(t, store, "Unlinked Cafe")
	manual.Category = "American"
	unlinked := createPlaceTestRestaurant(t, store, manual)
	link := placeTestInput(t, store, "Ignored Name")
	link.RestaurantID = &unlinked.ID
	link.GooglePlaceID = "place-new"
	link.Category = "Diner"
	link.City = "Cary"
	link.Address = "9 Elm Street"
	link.GoogleMetadata = googleOwnedMetadata()
	got := createPlaceTestRestaurant(t, store, link)
	if got.ID != unlinked.ID || got.Name != manual.RestaurantName || model.ValueOrEmpty(got.Category) != manual.Category ||
		model.ValueOrEmpty(got.GooglePlaceID) != link.GooglePlaceID || model.ValueOrEmpty(got.City) != link.City {
		t.Fatalf("unowned place ID should link the chosen restaurant and fill only missing details: %#v", got)
	}
	if model.ValueOrEmpty(got.Address) != link.Address {
		t.Fatalf("newly linked restaurant should gain the missing address: %#v", got)
	}
	assertRestaurantGoogleMetadata(t, got, link.GoogleMetadata)
	if restaurants, err := store.Restaurants(t.Context(), ""); err != nil || len(restaurants) != 2 {
		t.Fatalf("restaurants = %v, err = %v, want only the two chosen restaurants", restaurantNames(restaurants), err)
	}
}

// assertEditVisitIgnoresPlaceID edits a visit with another restaurant's place
// ID in the form. Editing never writes restaurant details, so it saves and
// neither restaurant changes.
func assertEditVisitIgnoresPlaceID(t *testing.T, store DinerStore) {
	t.Helper()
	ctx := context.Background()
	created := createTestVisit(t, store, placeTestInput(t, store, "Edited Tavern"))
	chosen := created.Restaurant
	ownerInput := placeTestInput(t, store, "Owner Tavern")
	ownerInput.GooglePlaceID = "place-owner-tavern"
	ownerInput.GoogleMetadata = googleOwnedMetadata()
	owner := createPlaceTestRestaurant(t, store, ownerInput)

	edit := placeTestInput(t, store, "Edited Tavern")
	edit.RestaurantID = &chosen.ID
	edit.GooglePlaceID = "place-owner-tavern"
	edit.GoogleMetadata = googleOwnedMetadata()
	edit.Notes = "edited"
	if err := store.UpdateVisit(ctx, created.ID, edit); err != nil {
		t.Fatalf("UpdateVisit: %v", err)
	}
	assertRestaurantUnchanged(t, "chosen restaurant", chosen, storeRestaurantByID(t, store, chosen.ID))
	assertRestaurantUnchanged(t, "owning restaurant", owner, storeRestaurantByID(t, store, owner.ID))
}

// assertChosenRestaurantIgnoresDetailsWithoutPlaceID retries a rejected visit
// the way the conflict message suggests: the Google Place ID is cleared, but
// the form still carries the other place's hidden details and city. They
// describe no submitted place, so the chosen restaurant must not gain them.
func assertChosenRestaurantIgnoresDetailsWithoutPlaceID(t *testing.T, store DinerStore) {
	t.Helper()
	chosen := createPlaceTestRestaurant(t, store, placeTestInput(t, store, "Retry Noodles"))

	retry := placeTestInput(t, store, "Retry Noodles")
	retry.RestaurantID = &chosen.ID
	retry.GoogleMetadata = googleOwnedMetadata()
	retry.City = "Wilmington"
	if got := createPlaceTestRestaurant(t, store, retry); got.ID != chosen.ID {
		t.Fatalf("visit restaurant = %s, want %s", got.ID, chosen.ID)
	}
	assertRestaurantUnchanged(t, "chosen restaurant", chosen, storeRestaurantByID(t, store, chosen.ID))
}
