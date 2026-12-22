package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
)

// googleLinkFor is a Google place with a value for every field.
func googleLinkFor(placeID string) model.GooglePlaceLink {
	return model.GooglePlaceLink{
		PlaceID:  placeID,
		Name:     "Google Name Kitchen",
		Address:  "9 Google Way",
		City:     "Cary",
		Metadata: googleOwnedMetadata(),
	}
}

// assertLinkRestaurantGooglePlace expects a store with the seeded people and
// no restaurants. Linking sets the place ID and overwrites every Google-sourced
// field Google has a value for, keeps the ones it has none for, and rejects a
// place another restaurant owns or a restaurant already linked elsewhere.
func assertLinkRestaurantGooglePlace(t *testing.T, store DinerStore) {
	t.Helper()
	ctx := context.Background()
	manualInput := placeTestInput(t, store, "My Kitchen")
	manualInput.Address = "1 Old Street"
	manualInput.City = "Apex"
	manualInput.Category = "American"
	created := createTestVisit(t, store, manualInput)
	manual := created.Restaurant

	link := googleLinkFor("place-google-kitchen")
	if err := store.LinkRestaurantGooglePlace(ctx, manual.ID, link); err != nil {
		t.Fatalf("link: %v", err)
	}
	// Retrying an edit opened before the link cannot erase the new details.
	stale := model.RestaurantInput{Name: manual.Name, Address: manualInput.Address, ExpectedUpdatedAt: &manual.UpdatedAt}
	if err := store.UpdateRestaurant(ctx, manual.ID, stale); !errors.Is(err, model.ErrRestaurantChanged) {
		t.Fatalf("edit opened before link: %v", err)
	}
	got := storeRestaurantByID(t, store, manual.ID)
	if got.Name != "Google Name Kitchen" || model.ValueOrEmpty(got.Address) != "9 Google Way" || model.ValueOrEmpty(got.City) != "Cary" ||
		model.ValueOrEmpty(got.GooglePlaceID) != "place-google-kitchen" {
		t.Fatalf("linked restaurant = %#v, want Google's values", got)
	}
	assertRestaurantGoogleMetadata(t, got, link.Metadata)
	if visit := visitByID(t, store, created.ID); visit.Restaurant.Name != "Google Name Kitchen" {
		t.Fatalf("visit restaurant = %q, want the linked name", visit.Restaurant.Name)
	}

	// The same place again refreshes; empty Google values leave fields alone.
	same := model.GooglePlaceLink{PlaceID: "place-google-kitchen", Name: "Google Name Kitchen Too"}
	if err := store.LinkRestaurantGooglePlace(ctx, manual.ID, same); err != nil {
		t.Fatalf("relink same place: %v", err)
	}
	got = storeRestaurantByID(t, store, manual.ID)
	if got.Name != "Google Name Kitchen Too" || model.ValueOrEmpty(got.Address) != "9 Google Way" || model.ValueOrEmpty(got.Category) != "American" {
		t.Fatalf("relinked restaurant = %#v, want the new name and the other fields kept", got)
	}

	var conflict *model.PlaceConflictError
	other := createPlaceTestRestaurant(t, store, placeTestInput(t, store, "Other Kitchen"))
	err := store.LinkRestaurantGooglePlace(ctx, other.ID, googleLinkFor("place-google-kitchen"))
	if !errors.As(err, &conflict) || conflict.Restaurant != "Other Kitchen" || conflict.Owner != "Google Name Kitchen Too" {
		t.Fatalf("link taken place err = %v, want a conflict naming the owner", err)
	}
	assertRestaurantUnchanged(t, "restaurant refused a taken place", other, storeRestaurantByID(t, store, other.ID))

	err = store.LinkRestaurantGooglePlace(ctx, manual.ID, googleLinkFor("place-elsewhere"))
	if !errors.As(err, &conflict) || conflict.Owner != "" {
		t.Fatalf("relink to another place err = %v, want a conflict without an owner", err)
	}
	if got := storeRestaurantByID(t, store, manual.ID); model.ValueOrEmpty(got.GooglePlaceID) != "place-google-kitchen" {
		t.Fatalf("place ID = %q, want it kept", model.ValueOrEmpty(got.GooglePlaceID))
	}
	if err := store.LinkRestaurantGooglePlace(ctx, uuid.New(), googleLinkFor("place-x")); !errors.Is(err, model.ErrRestaurantNotFound) {
		t.Fatalf("link unknown restaurant err = %v, want ErrRestaurantNotFound", err)
	}
}
