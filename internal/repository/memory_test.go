package repository

import (
	"context"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/google/uuid"
)

var testVisitPhotoDataURI = testutil.PhotoURI(1)

// emptyMemoryStore is the memory store with its seeded people but no visits.
func emptyMemoryStore() *MemoryStore {
	store := NewMemoryStore()
	store.visits = nil
	store.restaurants = nil
	return store
}

func photosFromTestInput(t *testing.T, visitID uuid.UUID, inputs []model.VisitPhotoInput, startOrder int) []model.VisitPhoto {
	t.Helper()
	_, photos, err := prepareVisitInput(context.Background(), model.VisitInput{RestaurantName: "fixture", VisitedAt: time.Now(), PriceLevel: 2, Ratings: map[uuid.UUID]float64{uuid.New(): 8}, Photos: inputs})
	if err != nil {
		t.Fatal(err)
	}
	return photosFromPrepared(visitID, photos, startOrder)
}
