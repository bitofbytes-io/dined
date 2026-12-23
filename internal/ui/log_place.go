package ui

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/bitofbytes-io/dined/internal/places"
)

// LogPlaceValues are the dine form values that name a Google place.
func LogPlaceValues(place places.Place) url.Values {
	values := url.Values{}
	values.Set("restaurant_name", place.DisplayName.Text)
	values.Set("address", place.Address)
	values.Set("city", places.City(place))
	values.Set("google_place_id", place.ID)
	if place.Phone != "" {
		values.Set("phone", place.Phone)
	}
	if place.Website != "" {
		values.Set("website", place.Website)
	}
	if place.Rating > 0 {
		values.Set("google_rating", fmt.Sprintf("%.1f", place.Rating))
	}
	if priceLevel := places.PriceLevelNumber(place.PriceLevel); priceLevel > 0 {
		values.Set("google_price_level", strconv.Itoa(priceLevel))
	}
	if place.Location.Latitude != 0 || place.Location.Longitude != 0 {
		values.Set("latitude", fmt.Sprintf("%.6f", place.Location.Latitude))
		values.Set("longitude", fmt.Sprintf("%.6f", place.Location.Longitude))
	}
	values.Set("category", places.Category(place))
	values.Set("price_level", strconv.Itoa(places.PriceLevelNumber(place.PriceLevel)))
	return values
}

// LogPlaceURL is the /log link that opens the dine form filled in with a Google place.
func LogPlaceURL(place places.Place) string {
	return "/log?" + LogPlaceValues(place).Encode()
}

// LogUsePlacePath is where a dine form in progress is posted to take a Google
// place in its restaurant fields, keeping the rest of the form.
func LogUsePlacePath(place places.Place) string {
	return "/log/lookup?" + LogPlaceValues(place).Encode()
}
