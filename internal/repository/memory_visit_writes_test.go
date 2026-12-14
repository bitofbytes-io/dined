package repository

import "testing"

func TestMemoryStoreCreateVisitFillsMissingRestaurantAddress(t *testing.T) {
	store := emptyMemoryStore()
	input := placeTestInput(t, store, "Manual Cafe")
	input.GooglePlaceID = "manual-cafe-place"
	chosen := createPlaceTestRestaurant(t, store, input)

	input.RestaurantID = &chosen.ID
	input.Address = " 1 Test Way "
	filled := createPlaceTestRestaurant(t, store, input)
	if filled.ID != chosen.ID || valueOrEmpty(filled.Address) != "1 Test Way" {
		t.Fatalf("chosen restaurant should gain the trimmed address: %#v", filled)
	}
}
