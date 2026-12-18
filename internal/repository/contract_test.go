package repository

import (
	"context"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
)

// Each case starts with the seeded people and tags but no restaurants or visits.
func TestDinerStoreContract(t *testing.T) {
	for _, test := range []struct {
		name  string
		check func(*testing.T, DinerStore)
	}{
		{"RestaurantsByPlaceIDs", assertRestaurantsByPlaceIDs},
		{"RestaurantSearchMatchesDetailsAndTags", assertRestaurantSearchMatchesDetailsAndTags},
		{"LinkRestaurantGooglePlace", assertLinkRestaurantGooglePlace},
		{"CreateVisitMatchesRestaurantByPlaceID", assertCreateVisitMatchesRestaurantByPlaceID},
		{"CreateVisitMatchesRestaurantByNameAndAddress", assertCreateVisitMatchesRestaurantByNameAndAddress},
		{"CreateVisitPreservesRestaurantOverrides", assertCreateVisitPreservesRestaurantOverrides},
		{"RejectsPlaceIDOwnedByAnotherRestaurant", assertChosenRestaurantPlaceOwnedElsewhereRejected},
		{"RejectsDifferentPlaceForLinkedRestaurant", assertChosenRestaurantDifferentPlaceRejected},
		{"AcceptsMatchingPlaceForChosenRestaurant", assertChosenRestaurantMatchingPlaceAccepted},
		{"IgnoresPlaceDetailsWithoutPlaceID", assertChosenRestaurantIgnoresDetailsWithoutPlaceID},
		{"EditVisitIgnoresPlaceID", assertEditVisitIgnoresPlaceID},
		{"UpdateVisitReplacesRatingsTagsAndNotes", assertUpdateVisitReplacesRatingsTagsAndNotes},
		{"UpdateVisitReconcilesPhotos", assertUpdateVisitReconcilesPhotos},
		{"VisitFilters", assertVisitFilters},
		{"NoVisitFilterOptionsWithoutVisits", assertNoVisitFilterOptionsWithoutVisits},

		{"AllowsBackToBackPicks", assertBackToBackPicks},
		{"EverybodyPicks", assertEverybodyPicks},
		{"DeleteVisitAndRestaurant", assertDeleteVisitAndRestaurant},
		{"VisitReferences", assertVisitReferences},
		{"RejectsUnknownPicker", assertUnknownPickerRejected},
		{"AggregatesNeedTwoRaters", assertAggregatesNeedTwoRaters},
		{"NoAggregatesWithoutTwoRaters", assertNoAggregatesWithoutTwoRaters},
		{"TopRestaurantTies", assertTopRestaurantTies},
		{"TrophyRecords", assertTrophyRecords},
		{"YearInReview", assertYearInReview},
		{"YearInReviewTiesBreakByRestaurantID", assertYearInReviewTiesBreakByRestaurantID},
		{"YearInReviewWithoutVisits", assertYearInReviewWithoutVisits},

		{"RestedFavorites", assertRestedFavorites},
		{"PastFavorites", assertPastFavorites},
		{"PickCounts", assertPickCounts},
		{"ClosedRestaurantsLeaveSpinnerAndWantToTry", assertClosedRestaurantsLeaveSpinnerAndWantToTry},
		{"ClosedRestaurantsKeepHistory", assertClosedRestaurantsKeepHistory},
		{"WantToTrySaveListAndDelete", assertWantToTrySaveListAndDelete},
		{"WantToTryClearsWhenDineLogged", assertWantToTryClearsWhenDineLogged},
		{"WantToTryClearsWhenDineMovedThere", assertWantToTryClearsWhenDineMovedThere},
		{"WantToTryRejectsBadInput", assertWantToTryRejectsBadInput},
		{"WantToTryGoesWithDeletedRestaurant", assertWantToTryGoesWithDeletedRestaurant},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Run("memory", func(t *testing.T) { test.check(t, emptyMemoryStore()) })
			t.Run("postgres", func(t *testing.T) { test.check(t, postgresStore(t)) })
		})
	}
}

func visitByID(t *testing.T, store DinerStore, id uuid.UUID) model.Visit {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	visit, err := store.Visit(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if visit == nil {
		t.Fatalf("visit %s not found", id)
	}
	return *visit
}
