package model

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/google/uuid"
)

func TestVisitInputValidate(t *testing.T) {
	person, photo := uuid.New(), uuid.New()
	jpeg := VisitPhotoInput{DataURI: testutil.PhotoURI(1)}
	for _, tt := range []struct {
		name     string
		override func(*VisitInput)
		wantErr  string
	}{
		{"half point", func(in *VisitInput) { in.Ratings[person] = 8.5 }, ""},
		{"zero rating", func(in *VisitInput) { in.Ratings[person] = 0 }, ""},
		{"quarter point", func(in *VisitInput) { in.Ratings[person] = 8.25 }, "ratings must use 0.5 increments between 0 and 10"},
		{"low", func(in *VisitInput) { in.Ratings[person] = -0.5 }, "ratings must use 0.5 increments between 0 and 10"},
		{"high", func(in *VisitInput) { in.Ratings[person] = 10.5 }, "ratings must use 0.5 increments between 0 and 10"},
		{"NaN", func(in *VisitInput) { in.Ratings[person] = math.NaN() }, "ratings must use 0.5 increments between 0 and 10"},
		{"no ratings", func(in *VisitInput) { clear(in.Ratings) }, "at least one rating is required"},
		{"five dollar price", func(in *VisitInput) { in.PriceLevel = 5 }, "price level must be between 1 and 4"},
		{"Google metadata", func(in *VisitInput) {
			in.GoogleMetadata = GoogleRestaurantMetadata{GoogleRating: new(4.5), GooglePriceLevel: new(2)}
		}, ""},
		{"NaN Google rating", func(in *VisitInput) {
			in.GoogleMetadata.GoogleRating = new(math.NaN())
		}, "rating from Google must be between 0 and 5"},
		{"high Google rating", func(in *VisitInput) {
			in.GoogleMetadata.GoogleRating = new(5.5)
		}, "rating from Google must be between 0 and 5"},
		{"high Google price", func(in *VisitInput) {
			in.GoogleMetadata.GooglePriceLevel = new(9)
		}, "price level from Google must be between 1 and 4"},
		{"JPEG", func(in *VisitInput) { in.Photos = []VisitPhotoInput{jpeg} }, ""},
		{"invalid base64", func(in *VisitInput) {
			in.Photos = []VisitPhotoInput{{DataURI: visitPhotoPrefix + "%%%"}}
		}, "dine photos must contain valid base64 image data"},
		{"wrong MIME type", func(in *VisitInput) {
			in.Photos = []VisitPhotoInput{{DataURI: "data:image/png;base64,cG5n"}}
		}, "dine photos must be JPEG images"},
		{"oversized photo", func(in *VisitInput) {
			in.Photos = []VisitPhotoInput{{DataURI: testutil.URI(make([]byte, MaxVisitPhotoBytes+1))}}
		}, "dine photos must be smaller than 500KB"},
		{"too many photos", func(in *VisitInput) {
			in.Photos = slices.Repeat([]VisitPhotoInput{jpeg}, MaxVisitPhotos+1)
		}, "dine photos must be 4 or fewer"},
		{"duplicate kept photos", func(in *VisitInput) {
			in.KeepPhotoIDs = []uuid.UUID{photo, photo}
		}, "photo ids must be unique"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := VisitInput{
				RestaurantName: "Hank's",
				VisitedAt:      time.Now(),
				PriceLevel:     2,
				Ratings:        map[uuid.UUID]float64{person: 8},
			}
			tt.override(&in)
			var got string
			if err := in.Validate(); err != nil {
				got = err.Error()
			}
			if got != tt.wantErr {
				t.Fatalf("Validate() error = %q, want %q", got, tt.wantErr)
			}
		})
	}
}

func TestRestaurantInputValidate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		rating *float64
		valid  bool
	}{
		{"", nil, false}, {"Hank's", new(5.5), false}, {"Hank's", new(math.NaN()), false},
		{"Hank's", new(0.0), true}, {"Hank's", new(5.0), true},
	} {
		err := (RestaurantInput{Name: tc.name, GoogleRating: tc.rating}).Validate()
		if (err == nil) != tc.valid {
			t.Errorf("Validate(%q,%v) = %v, want valid=%t", tc.name, tc.rating, err, tc.valid)
		}
	}
}
