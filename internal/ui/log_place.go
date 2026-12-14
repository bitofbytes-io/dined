package ui

import (
	"net/url"
	"strconv"

	"github.com/bitofbytes-io/dined/internal/places"
)

// LogPlaceValues are the dine form values that name a Google place.
func LogPlaceValues(place places.Place) url.Values {
	values := WantToTryPlaceValues(place)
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
