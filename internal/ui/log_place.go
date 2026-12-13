package ui

import (
	"strconv"

	"github.com/bitofbytes-io/dined/internal/places"
)

// LogPlaceURL is the /log link that opens the dine form filled in with a Google place.
func LogPlaceURL(place places.Place) string {
	values := WantToTryPlaceValues(place)
	values.Set("price_level", strconv.Itoa(places.PriceLevelNumber(place.PriceLevel)))
	return "/log?" + values.Encode()
}
