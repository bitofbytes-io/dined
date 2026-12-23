package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	MaxVisitPhotos     = 4
	MaxVisitPhotoBytes = 500 * 1024
	visitPhotoPrefix   = "data:image/jpeg;base64,"
)

func (in VisitInput) Validate() error {
	_, err := in.Prepare(context.Background())
	return err
}

func ValidRating(rating float64) bool {
	return rating >= 0 && rating <= 10 && rating*2 == float64(int(rating*2))
}

func (in VisitInput) validateFields() error {
	if in.RestaurantID == nil && strings.TrimSpace(in.RestaurantName) == "" {
		return errors.New("restaurant is required")
	}
	if in.VisitedAt.IsZero() {
		return errors.New("visit date is required")
	}
	if in.VisitedAt.After(time.Now().Add(24 * time.Hour)) {
		return errors.New("visit date is too far in the future")
	}
	if in.PriceLevel < 1 || in.PriceLevel > 4 {
		return errors.New("price level must be between 1 and 4")
	}
	if len(in.Ratings) == 0 {
		return errors.New("at least one rating is required")
	}
	for _, rating := range in.Ratings {
		if !ValidRating(rating) {
			return errors.New("ratings must use 0.5 increments between 0 and 10")
		}
	}
	if err := validateGoogleRatingAndPriceLevel(in.GoogleMetadata.GoogleRating, in.GoogleMetadata.GooglePriceLevel); err != nil {
		return err
	}
	if len(in.KeepPhotoIDs)+len(in.Photos) > MaxVisitPhotos {
		return fmt.Errorf("dine photos must be %d or fewer", MaxVisitPhotos)
	}
	seenPhotoIDs := map[uuid.UUID]bool{}
	for _, id := range in.KeepPhotoIDs {
		if id == uuid.Nil {
			return errors.New("photo id is required")
		}
		if seenPhotoIDs[id] {
			return errors.New("photo ids must be unique")
		}
		seenPhotoIDs[id] = true
	}
	return nil
}

func (in RestaurantInput) Validate() error {
	if strings.TrimSpace(in.Name) == "" {
		return errors.New("restaurant name is required")
	}
	return validateGoogleRatingAndPriceLevel(in.GoogleRating, in.GooglePriceLevel)
}

func validateGoogleRatingAndPriceLevel(rating *float64, priceLevel *int) error {
	// Written so that NaN, which fails every comparison, is rejected too.
	if rating != nil && !(*rating >= 0 && *rating <= 5) {
		return errors.New("rating from Google must be between 0 and 5")
	}
	if priceLevel != nil && (*priceLevel < 1 || *priceLevel > 4) {
		return errors.New("price level from Google must be between 1 and 4")
	}
	return nil
}
