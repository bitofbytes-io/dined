package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/google/uuid"
)

func TestRouterCreateVisitWithoutRatingPreservesPostedForm(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	tags, err := store.Tags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Visits(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}

	form := url.Values{}
	form.Set("restaurant_name", "Tupelo Honey")
	form.Set("address", "123 Main St")
	form.Set("city", "Apex")
	form.Set("google_place_id", "place-1")
	form.Set("category", "American")
	form.Set("visited_at", "2026-05-17T20:50")
	form.Set("picker_id", people[1].ID.String())
	form.Set("price_level", "3")
	form.Set("notes", "Dinner notes")
	form.Set("new_tag", "Patio")
	form.Set("is_chain", "true")
	form.Add("tag_id", tags[0].ID.String())

	router, token := newAuthenticatedTestRouter(t, store)
	rec := postForm(router, token, "/visits", form)

	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	rendered := rec.Body.String()
	if !strings.Contains(rendered, "at least one rating is required") {
		t.Fatal("missing rating error")
	}
	logForm := testutil.Form(t, rendered, "/visits")
	want := map[string]string{}
	for key := range form {
		want[key] = form.Get(key)
	}
	testutil.CheckFields(t, logForm, want)
	if !testutil.HasAttr(logForm, "data-log-form") {
		t.Fatal("missing log form hook")
	}
	var submit, ratings bool
	for node := range logForm.Descendants() {
		if testutil.HasAttr(node, "data-log-submit") {
			submit = true
		}
		if testutil.HasAttr(node, "data-half-step-rating") {
			ratings = true
			if testutil.Attr(node, "min") != "0" || testutil.Attr(node, "max") != "10" || testutil.Attr(node, "step") != "0.5" {
				t.Error("wrong rating bounds")
			}
		}
		switch testutil.Attr(node, "name") {
		case "restaurant_name", "visited_at":
			if !testutil.HasAttr(node, "required") {
				t.Errorf("%s should be required", testutil.Attr(node, "name"))
			}
		}
	}
	if !submit || !ratings {
		t.Fatal("missing log submit or rating fields")
	}

	after, err := store.Visits(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("visit count = %d, want %d", len(after), len(before))
	}
}

func TestRouterCreateVisitStoresZeroRatingAndPhotos(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	before, err := store.Visits(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}

	form := url.Values{}
	form.Set("restaurant_name", "Snapshot Diner")
	form.Set("visited_at", "2026-05-17T20:50")
	form.Set("picker_id", people[0].ID.String())
	form.Set("price_level", "2")
	form.Set("rating_"+people[0].ID.String(), "0")
	form.Add("photo_data_uri", testutil.PhotoURI(1))
	form.Add("photo_data_uri", testutil.PhotoURI(2))

	router, token := newAuthenticatedTestRouter(t, store)
	rec := postForm(router, token, "/visits", form)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("got status %d, want %d: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	after, err := store.Visits(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("visit count = %d, want %d", len(after), len(before)+1)
	}
	created := visitByRestaurantName(after, "Snapshot Diner")
	if created == nil {
		t.Fatalf("created visit not found in %#v", after)
	}
	if len(created.Ratings) != 1 || created.Ratings[0].Score != 0 {
		t.Fatalf("created ratings = %#v, want one zero rating", created.Ratings)
	}
	if len(created.Photos) != 2 {
		t.Fatalf("photo len = %d, want 2: %#v", len(created.Photos), created.Photos)
	}
	if created.Photos[0].ContentType != "image/jpeg" || created.Photos[0].ByteCount != len(testutil.JPEG(8, 6, 1)) {
		t.Fatalf("first photo = %#v", created.Photos[0])
	}
}

func visitByRestaurantName(visits []model.Visit, name string) *model.Visit {
	for i := range visits {
		if visits[i].Restaurant.Name == name {
			return &visits[i]
		}
	}
	return nil
}

func TestRouterUpdateVisitErrorPreservesPostedForm(t *testing.T) {
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	tags, err := store.Tags(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	saved := createVisit(t, store, model.VisitInput{
		RestaurantName: "Edit Error Diner",
		VisitedAt:      time.Date(2026, 5, 10, 18, 0, 0, 0, time.UTC),
		PickerID:       &people[0].ID,
		PriceLevel:     1,
		Notes:          "Saved notes",
		Ratings:        map[uuid.UUID]float64{people[0].ID: 6},
		TagIDs:         []uuid.UUID{tags[0].ID},
		Photos: []model.VisitPhotoInput{
			{DataURI: testutil.PhotoURI(10)},
			{DataURI: testutil.PhotoURI(11)},
		},
	})
	keptPhoto, removedPhoto := saved.Photos[0], saved.Photos[1]
	var newPhoto = testutil.PhotoURI(8)

	form := url.Values{}
	form.Set("restaurant_id", saved.Restaurant.ID.String())
	form.Set("visited_at", "2026-05-17T20:50")
	form.Set("picker_id", people[1].ID.String())
	form.Set("price_level", "4")
	form.Set("notes", "Edited notes")
	form.Set("new_tag", "Patio")
	form.Set("rating_"+people[1].ID.String(), "") // Every rating cleared: validation fails.
	form.Add("tag_id", tags[1].ID.String())
	form.Add("keep_photo_id", keptPhoto.ID.String())
	form.Add("photo_data_uri", newPhoto)

	router, token := newAuthenticatedTestRouter(t, store)
	rec := postForm(router, token, "/visits/"+saved.ID.String(), form)

	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	rendered := rec.Body.String()
	if !strings.Contains(rendered, "at least one rating is required") {
		t.Fatal("missing rating error")
	}
	action := "/visits/" + saved.ID.String()
	checkDraft := func(body string) {
		t.Helper()
		want := map[string]string{"rating_" + people[0].ID.String(): ""}
		for key := range form {
			want[key] = form.Get(key)
		}
		testutil.CheckFields(t, testutil.Form(t, body, action), want)
		if strings.Contains(body, removedPhoto.ID.String()) {
			t.Error("removed photo was restored")
		}
	}
	checkDraft(rendered)
	// A zero rating and blank date are both deliberate edits.
	form.Set("rating_"+people[1].ID.String(), "0")
	form.Set("visited_at", "")
	form.Set("notes", "")
	checkDraft(postForm(router, token, action, form).Body.String())

	unchanged, err := store.Visit(t.Context(), saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Picker.ID != people[0].ID || len(unchanged.Photos) != 2 || unchanged.Notes == nil || *unchanged.Notes != "Saved notes" {
		t.Fatalf("failed update changed the saved visit: %#v", unchanged)
	}
}

func TestRouterCreateVisitRejectsInvalidGoogleRating(t *testing.T) {
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	router, token := newAuthenticatedTestRouter(t, store)

	for value, want := range map[string]string{
		"999": "rating from Google must be between 0 and 5",
		"NaN": "Google rating must be a finite number",
	} {
		form := url.Values{}
		form.Set("restaurant_name", "Rating Diner")
		form.Set("visited_at", "2026-05-17T20:50")
		form.Set("picker_id", people[0].ID.String())
		form.Set("price_level", "2")
		form.Set("rating_"+people[0].ID.String(), "8")
		form.Set("google_rating", value)

		rec := postForm(router, token, "/visits", form)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("google_rating=%s: status %d, want error %q in:\n%s", value, rec.Code, want, rec.Body.String())
		}
	}
	if restaurants, err := store.Restaurants(t.Context(), "Rating Diner"); err != nil || len(restaurants) != 0 {
		t.Fatalf("invalid Google rating saved a restaurant: %#v, err = %v", restaurants, err)
	}
}

func TestRouterUpdateVisitShowsGenericErrorWhenStoreFails(t *testing.T) {
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	saved := createVisit(t, store, model.VisitInput{RestaurantName: "Store Error Diner"})

	form := url.Values{}
	form.Set("restaurant_id", saved.Restaurant.ID.String())
	form.Set("visited_at", "2026-05-17T20:50")
	form.Set("picker_id", people[0].ID.String())
	form.Set("price_level", "2")
	form.Set("rating_"+people[0].ID.String(), "7")
	form.Add("keep_photo_id", uuid.NewString()) // Not one of this visit's photos: the store rejects it.

	router, token := newAuthenticatedTestRouter(t, store)
	rec := postForm(router, token, "/visits/"+saved.ID.String(), form)

	rendered := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(rendered, "Could not save this dine. Please try again.") {
		t.Fatalf("status %d, want generic save error in:\n%s", rec.Code, rendered)
	}
	if strings.Contains(rendered, "photo not found") {
		t.Fatalf("response leaked the store error:\n%s", rendered)
	}
}

// Choosing one restaurant with another restaurant's Google place ID explains
// the conflict instead of the generic save error, and saves nothing.
func TestRouterCreateVisitExplainsPlaceIDConflict(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	chosen := createVisit(t, store, model.VisitInput{RestaurantName: "Corner Noodles"})
	before, err := store.Visits(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}

	form := url.Values{}
	form.Set("restaurant_id", chosen.Restaurant.ID.String())
	form.Set("restaurant_name", "Corner Noodles")
	form.Set("google_place_id", "demo-hanks") // Hank's Downtown Diner's place.
	form.Set("phone", "919-555-0123")
	form.Set("visited_at", "2026-05-17T20:50")
	form.Set("picker_id", people[0].ID.String())
	form.Set("price_level", "2")
	form.Set("rating_"+people[0].ID.String(), "8.5")

	router, token := newAuthenticatedTestRouter(t, store)
	rec := postForm(router, token, "/visits", form)

	rendered := rec.Body.String()
	want := "That Google place is already saved as Hank&#39;s Downtown Diner. To log this dine at Corner Noodles, clear the Google Place ID"
	if rec.Code != http.StatusOK || !strings.Contains(rendered, want) {
		t.Fatalf("status %d, want place conflict message in:\n%s", rec.Code, rendered)
	}
	for _, fragment := range []string{
		`name="google_place_id" placeholder="Optional" value="demo-hanks"`,
		`value="8.5" data-half-step-rating`,
		`data-rating-message aria-live="polite" hidden`,
	} {
		if !strings.Contains(rendered, fragment) {
			t.Fatalf("conflict form missing %q:\n%s", fragment, rendered)
		}
	}
	after, err := store.Visits(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("visits = %d, want %d", len(after), len(before))
	}
	restaurant, err := store.Restaurant(ctx, chosen.Restaurant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restaurant.GooglePlaceID != nil || restaurant.Phone != nil {
		t.Fatalf("chosen restaurant gained another place's details: %#v", restaurant)
	}
}
