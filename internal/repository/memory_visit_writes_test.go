package repository

import "testing"

func TestMemoryStoreCreateVisitFillsMissingRestaurantAddress(t *testing.T) {
	store := emptyMemoryStore()
	input := placeTestInput(t, store, "Manual Cafe")
	input.GooglePlaceID = "manual-cafe-place"
	chosen := createPlaceTestRestaurant(t, store, input)

	input.RestaurantID = &chosen.ID
	input.Address = " 1 Test Way "
	visitID, err := store.CreateVisit(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	visit, err := store.Visit(t.Context(), *visitID)
	if err != nil {
		t.Fatal(err)
	}
	if visit == nil {
		t.Fatalf("visit %s not found", *visitID)
	}
	filled := visit.Restaurant
	if filled.ID != chosen.ID || valueOrEmpty(filled.Address) != "1 Test Way" {
		t.Fatalf("chosen restaurant should gain the trimmed address: %#v", filled)
	}
}
