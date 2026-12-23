package ui

import (
	"strings"

	"github.com/bitofbytes-io/dined/internal/model"
)

// Both maps contain only local artwork names. Never build a path from a
// restaurant's (possibly user-entered) category or name.
var categoryArt = map[string]string{
	"american": "fries", "southern": "chicken", "mexican": "tacos", "italian": "pasta",
	"pizza": "pizza", "burgers": "burger", "breakfast": "pancakes", "chinese": "chinese",
	"cuban": "sandwich", "japanese": "sushi", "korean": "bibimbap", "thai": "padthai",
	"indian": "curry", "bbq": "ribs", "seafood": "shrimp", "dessert": "sundae",
	"coffee": "coffee", "other": "cloche",
}

var specialtyArt = map[string]string{
	"pizza": "pizza", "pizzeria": "pizza", "ramen": "ramen", "sushi": "sushi",
	"burgers": "burger", "burger": "burger", "diner": "burger", "bbq": "ribs", "barbecue": "ribs",
	"pancakes": "pancakes", "pancake": "pancakes", "sandwich": "sandwich", "subs": "sandwich",
	"coffee": "coffee", "café": "coffee", "cafe": "coffee", "taco": "tacos", "tacos": "tacos",
	"pasta": "pasta", "spaghetti": "pasta", "curry": "curry", "chicken": "chicken",
	"bakery": "pie", "pie": "pie", "gelato": "sundae", "milkshakes": "shake", "fries": "fries",
}

func dishArt(name, category string) string {
	for word := range strings.FieldsSeq(strings.ToLower(name)) {
		if art := specialtyArt[strings.Trim(word, ".,!()")]; art != "" {
			return art
		}
	}
	key := strings.ToLower(strings.TrimSpace(category))
	if art := categoryArt[key]; art != "" {
		return art
	}
	if art := specialtyArt[key]; art != "" {
		return art
	}
	return "cloche"
}

func restaurantArt(r model.Restaurant) string {
	return dishArt(r.Name, model.ValueOrEmpty(r.Category))
}
