package repository

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/google/uuid"
)

func assertUpdateVisitReplacesRatingsTagsAndNotes(t *testing.T, store DinerStore) {
	t.Helper()
	daniel, jen, caleb, aiden := storePeople(t, store)
	input := placeTestInput(t, store, "Tag Diner")
	input.Ratings = map[uuid.UUID]float64{daniel.ID: 8, caleb.ID: 6.5, aiden.ID: 7}
	input.TagIDs = []uuid.UUID{storeTag(t, store, "Would Return").ID}
	input.NewTag = "Patio"
	input.Notes = "Original notes"
	created := createTestVisit(t, store, input)
	if len(created.Ratings) != 3 || len(created.Tags) != 2 {
		t.Fatalf("created ratings = %#v, tags = %#v", created.Ratings, created.Tags)
	}

	update := model.VisitInput{
		RestaurantID: &created.Restaurant.ID,
		VisitedAt:    time.Date(2026, 9, 21, 19, 30, 0, 0, time.UTC),
		PickerID:     &caleb.ID,
		PriceLevel:   4,
		Notes:        "Updated after the table talked it through.",
		Ratings:      map[uuid.UUID]float64{daniel.ID: 9, jen.ID: 7.5},
		TagIDs:       []uuid.UUID{storeTag(t, store, "Great Service").ID},
		NewTag:       "Late Night",
	}
	if err := store.UpdateVisit(t.Context(), created.ID, update); err != nil {
		t.Fatal(err)
	}

	updated := visitByID(t, store, created.ID)
	if !updated.VisitedAt.Equal(update.VisitedAt) || updated.Picker == nil || updated.Picker.ID != caleb.ID ||
		updated.PriceLevel != update.PriceLevel || model.ValueOrEmpty(updated.Notes) != update.Notes {
		t.Fatalf("visit fields were not updated: %#v", updated)
	}
	if len(updated.Ratings) != 2 || updated.Ratings[0].Person.ID != daniel.ID || updated.Ratings[0].Score != 9 ||
		updated.Ratings[1].Person.ID != jen.ID || updated.Ratings[1].Score != 7.5 {
		t.Fatalf("updated ratings = %#v, want Daniel 9 and Jen 7.5 in family order", updated.Ratings)
	}
	var names []string
	for _, tag := range updated.Tags {
		names = append(names, tag.Name)
	}
	slices.Sort(names)
	assertSameNames(t, "updated tags", names, "Great Service", "Late Night")
}

func assertVisitPhoto(t *testing.T, store DinerStore, photo model.VisitPhoto, order int, seed byte) {
	t.Helper()
	want := testutil.JPEG(8, 6, seed)
	if photo.SortOrder != order || photo.ContentType != "image/jpeg" || photo.ByteCount != len(want) ||
		photo.DataURI != "" || len(photo.Bytes) != 0 || len(photo.ThumbnailBytes) != 0 {
		t.Fatalf("photo %d metadata = %#v", order, photo)
	}
	got, err := store.VisitPhoto(t.Context(), photo.ID, "")
	if err != nil || got == nil || !bytes.Equal(got.Bytes, want) {
		t.Fatalf("photo %d (%s) did not return the original JPEG: %v", order, photo.ID, err)
	}
}

func assertUpdateVisitReconcilesPhotos(t *testing.T, store DinerStore) {
	t.Helper()
	input := placeTestInput(t, store, "Photo Diner")
	input.Photos = []model.VisitPhotoInput{
		{DataURI: testutil.PhotoURI(1)},
		{DataURI: testutil.PhotoURI(40)},
		{DataURI: testutil.PhotoURI(80)},
	}
	created := createTestVisit(t, store, input)
	if len(created.Photos) != 3 {
		t.Fatalf("created photos = %d, want 3", len(created.Photos))
	}
	one, two, three := created.Photos[0], created.Photos[1], created.Photos[2]
	assertVisitPhoto(t, store, one, 0, 1)
	assertVisitPhoto(t, store, two, 1, 40)
	assertVisitPhoto(t, store, three, 2, 80)

	update := placeTestInput(t, store, "")
	update.RestaurantID = &created.Restaurant.ID
	update.KeepPhotoIDs = []uuid.UUID{three.ID, one.ID}
	update.Photos = []model.VisitPhotoInput{{DataURI: testutil.PhotoURI(120)}}
	if err := store.UpdateVisit(t.Context(), created.ID, update); err != nil {
		t.Fatal(err)
	}

	updated := visitByID(t, store, created.ID)
	if len(updated.Photos) != 3 {
		t.Fatalf("updated photos = %#v", updated.Photos)
	}
	for i, want := range []model.VisitPhoto{three, one} {
		got := updated.Photos[i]
		if got.ID != want.ID || !got.CreatedAt.Equal(want.CreatedAt) {
			t.Fatalf("kept photo %d = %#v, want %#v", i, got, want)
		}
	}
	added := updated.Photos[2]
	if added.ID == one.ID || added.ID == two.ID || added.ID == three.ID {
		t.Fatalf("new photo reused ID %s", added.ID)
	}
	assertVisitPhoto(t, store, updated.Photos[0], 0, 80)
	assertVisitPhoto(t, store, updated.Photos[1], 1, 1)
	assertVisitPhoto(t, store, added, 2, 120)
	if removed, err := store.VisitPhoto(t.Context(), two.ID, ""); err != nil || removed != nil {
		t.Fatalf("removed photo = %#v, err = %v", removed, err)
	}

	update.KeepPhotoIDs = []uuid.UUID{two.ID}
	update.Photos = nil
	if err := store.UpdateVisit(t.Context(), created.ID, update); err == nil || !strings.Contains(err.Error(), "photo not found") {
		t.Fatalf("keeping a removed photo error = %v", err)
	}
	unchanged := visitByID(t, store, created.ID)
	if !reflect.DeepEqual(unchanged.Photos, updated.Photos) {
		t.Fatalf("failed update should roll back photos: %#v", unchanged.Photos)
	}
}
