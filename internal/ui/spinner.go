package ui

import (
	"encoding/json"
	"strings"

	"github.com/bitofbytes-io/dined/internal/model"
)

// Spin holds the random pick and the optional list of older favorites.
type Spin struct {
	Total                  int
	Pick                   *model.SpinChoice
	Turn                   *model.Person
	TurnDays               int
	PastFavorites          []model.SpinChoice
	PastFavoriteMonths     int
	PastFavoriteMinAverage float64
	// Reel is a few other names the result card flashes through.
	Reel []string
}

// ReelJSON is Reel as a JSON array for the result card's data attribute.
func (s Spin) ReelJSON() string {
	if len(s.Reel) == 0 {
		return "[]"
	}
	encoded, err := json.Marshal(s.Reel)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

// placeLine describes where a listed restaurant is: its category and
// city, or its address when it has neither.
func placeLine(restaurant model.Restaurant) string {
	var parts []string
	for _, value := range []*string{restaurant.Category, restaurant.City} {
		if text := strings.TrimSpace(model.ValueOrEmpty(value)); text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		return strings.TrimSpace(model.ValueOrEmpty(restaurant.Address))
	}
	return strings.Join(parts, " · ")
}
