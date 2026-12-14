package handler

import (
	"errors"
	"maps"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/apptime"
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/bitofbytes-io/dined/internal/ui"
	"github.com/google/uuid"
)

func TestParseVisitForm(t *testing.T) {
	restaurant, dad, kid := uuid.New(), uuid.New(), uuid.New()
	firstTag, secondTag, kept := uuid.New(), uuid.New(), uuid.New()
	first, second := testutil.PhotoURI(1), testutil.PhotoURI(42)
	form := url.Values{
		"restaurant_id":              {restaurant.String()},
		"restaurant_name":            {"Hank's"},
		"address":                    {"1 Main St"},
		"city":                       {"Raleigh"},
		"google_place_id":            {"google-hanks"},
		"latitude":                   {"35.779600"},
		"longitude":                  {"-78.638200"},
		"phone":                      {"919-555-0100"},
		"website":                    {"https://example.com"},
		"google_rating":              {"4.7"},
		"google_price_level":         {" 3 "},
		"category":                   {"Diner"},
		"is_chain":                   {"true"},
		"visited_at":                 {"2026-03-05T19:30"},
		"picker_id":                  {" " + dad.String() + " "},
		"price_level":                {"2"},
		"notes":                      {"Great pie"},
		"new_tag":                    {"pie"},
		"rating_" + dad.String():     {"8"},
		"rating_" + kid.String():     {"6.5"},
		"rating_" + uuid.NewString(): {""},
		"rating":                     {"9"},
		"rate_" + dad.String():       {"9"},
		"tag_id":                     {firstTag.String(), secondTag.String()},
		"keep_photo_id":              {kept.String()},
		"photo_data_uri":             {first, "  ", "", second},
	}
	got, err := parseVisitForm(form, form)
	if err != nil {
		t.Fatal(err)
	}
	checkPointer(t, "restaurant", got.RestaurantID, restaurant)
	checkPointer(t, "picker", got.PickerID, dad)
	if got.RestaurantName != "Hank's" || got.Address != "1 Main St" || got.City != "Raleigh" ||
		got.GooglePlaceID != "google-hanks" || got.Category != "Diner" || !got.IsChain {
		t.Errorf("restaurant = %q, %q, %q, %q, %q, chain=%t", got.RestaurantName, got.Address, got.City, got.GooglePlaceID, got.Category, got.IsChain)
	}
	meta := got.GoogleMetadata
	checkPointer(t, "latitude", meta.Latitude, 35.7796)
	checkPointer(t, "longitude", meta.Longitude, -78.6382)
	checkPointer(t, "Google rating", meta.GoogleRating, 4.7)
	checkPointer(t, "Google price", meta.GooglePriceLevel, 3)
	if meta.Phone != "919-555-0100" || meta.Website != "https://example.com" {
		t.Errorf("contact = %q, %q", meta.Phone, meta.Website)
	}
	if got.VisitedAt != time.Date(2026, 3, 5, 19, 30, 0, 0, apptime.EasternLocation()) {
		t.Errorf("VisitedAt = %v", got.VisitedAt)
	}
	if got.PriceLevel != 2 || got.Notes != "Great pie" || got.NewTag != "pie" {
		t.Errorf("price = %d, notes = %q, new tag = %q", got.PriceLevel, got.Notes, got.NewTag)
	}
	if !maps.Equal(got.Ratings, map[uuid.UUID]float64{dad: 8, kid: 6.5}) {
		t.Errorf("ratings = %v", got.Ratings)
	}
	if !slices.Equal(got.TagIDs, []uuid.UUID{firstTag, secondTag}) {
		t.Errorf("tags = %v", got.TagIDs)
	}
	if !slices.Equal(got.KeepPhotoIDs, []uuid.UUID{kept}) {
		t.Errorf("kept photos = %v", got.KeepPhotoIDs)
	}
	if len(got.Photos) != 2 || got.Photos[0].DataURI != first || got.Photos[1].DataURI != second {
		t.Error("expected both nonblank uploads in submission order")
	}
}

func checkPointer[T comparable](t *testing.T, field string, got *T, want T) {
	t.Helper()
	if got == nil {
		t.Errorf("%s is nil, want %v", field, want)
	} else if *got != want {
		t.Errorf("%s = %v, want %v", field, *got, want)
	}
}

func TestParseVisitFormMinimal(t *testing.T) {
	// Only scalars can come from the query string.
	form := url.Values{
		"restaurant_name":            {"From Query"},
		"visited_at":                 {"2026-12-31T00:00"},
		"rating_" + uuid.NewString(): {"7"},
		"tag_id":                     {uuid.NewString()},
		"keep_photo_id":              {uuid.NewString()},
		"photo_data_uri":             {testutil.PhotoURI(1)},
	}
	got, err := parseVisitForm(form, url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if got.RestaurantName != "From Query" || got.VisitedAt != time.Date(2026, 12, 31, 0, 0, 0, 0, apptime.EasternLocation()) ||
		got.PickerID != nil || got.IsChain || got.PriceLevel != 0 || got.GoogleMetadata != (model.GoogleRestaurantMetadata{}) {
		t.Errorf("minimal visit = %+v", got)
	}
	if len(got.Ratings)+len(got.TagIDs)+len(got.KeepPhotoIDs)+len(got.Photos) != 0 {
		t.Error("read ratings, tags or photos from the query string")
	}
}

func TestParseVisitFormOptionalFields(t *testing.T) {
	parse := func(field, value string) model.VisitInput {
		t.Helper()
		form := url.Values{"visited_at": {"2026-03-05T19:30"}, field: {value}}
		got, err := parseVisitForm(form, form)
		if err != nil {
			t.Fatalf("%s=%q: %v", field, value, err)
		}
		return got
	}
	for _, picker := range []string{"", "   ", ui.EverybodyPickerValue} {
		if got := parse("picker_id", picker).PickerID; got != nil {
			t.Errorf("picker_id=%q gave %v, want Everybody", picker, got)
		}
	}
	for _, value := range []string{"false", "on"} {
		if parse("is_chain", value).IsChain {
			t.Errorf("is_chain=%q treated as true", value)
		}
	}
	// Unreadable prices become zero. Range checks on dine prices belong to the model.
	for value, want := range map[string]int{"1": 1, "4": 4, "$$": 0, "2.5": 0, "9": 9} {
		if got := parse("price_level", value).PriceLevel; got != want {
			t.Errorf("price_level=%q gave %d, want %d", value, got, want)
		}
	}
	if parse("google_price_level", "  ").GoogleMetadata.GooglePriceLevel != nil {
		t.Error("expected blank Google price to be omitted")
	}
	lat := parse("latitude", "-90").GoogleMetadata
	lon := parse("longitude", "180").GoogleMetadata
	checkPointer(t, "latitude", lat.Latitude, -90)
	checkPointer(t, "longitude", lon.Longitude, 180)
	if lat.Longitude != nil || lon.Latitude != nil {
		t.Error("expected omitted coordinates to stay nil")
	}
}

func TestParseVisitFormInvalidFields(t *testing.T) {
	for _, tt := range []struct{ field, value, message string }{
		{"visited_at", "", ""},
		{"visited_at", "yesterday", ""},
		{"visited_at", "2026-03-05", ""},
		{"visited_at", "2026-03-05T19:30:15", ""},
		{"visited_at", "2026-02-30T10:00", ""},
		{"visited_at", "2026-03-05T25:00", ""},
		{"picker_id", "dad", ""},
		{"picker_id", "Everybody", ""},
		{"restaurant_id", "hanks", ""},
		{"rating_dad", "8", ""},
		{"rating_", "8", ""},
		{"rating_" + uuid.NewString(), "great", ""},
		{"tag_id", "spicy", ""},
		{"tag_id", "", ""},
		{"keep_photo_id", "photo-1", ""},
		{"latitude", "north", "latitude must be a number"},
		{"latitude", "Inf", "latitude must be a finite number"},
		{"latitude", "90.5", "latitude must be between -90 and 90"},
		{"longitude", "-181", "longitude must be between -180 and 180"},
		{"longitude", "181", "longitude must be between -180 and 180"},
		{"google_rating", "great", "Google rating must be a number"},
		{"google_rating", "NaN", "Google rating must be a finite number"},
		{"google_price_level", "expensive", "Google price level must be a number"},
		{"google_price_level", "1.5", "Google price level must be a number"},
	} {
		t.Run(tt.field+"="+tt.value, func(t *testing.T) {
			form := url.Values{"visited_at": {"2026-03-05T19:30"}}
			form.Set(tt.field, tt.value)
			_, err := parseVisitForm(form, form)
			if err == nil {
				t.Fatal("expected a parse error")
			}
			if tt.field == "picker_id" && !errors.Is(err, errInvalidPicker) {
				t.Errorf("error = %v, want %v", err, errInvalidPicker)
			}
			if tt.message != "" && err.Error() != tt.message {
				t.Errorf("error = %v, want %q", err, tt.message)
			}
		})
	}
}

func TestPickerLogValue(t *testing.T) {
	personID := uuid.New()
	if got := pickerLogValue(nil); got != ui.EverybodyPickerValue {
		t.Fatalf("pickerLogValue(nil) = %q, want %q", got, ui.EverybodyPickerValue)
	}
	if got := pickerLogValue(&personID); got != personID.String() {
		t.Fatalf("pickerLogValue(id) = %q, want %q", got, personID.String())
	}
}
