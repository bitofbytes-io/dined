package places

import (
	"math"
	"strings"
)

type Place struct {
	ID                string             `json:"id"`
	DisplayName       Name               `json:"displayName"`
	Address           string             `json:"formattedAddress"`
	AddressComponents []AddressComponent `json:"addressComponents"`
	Location          Location           `json:"location"`
	Phone             string             `json:"nationalPhoneNumber"`
	Website           string             `json:"websiteUri"`
	Rating            float64            `json:"rating"`
	PriceLevel        string             `json:"priceLevel"`
	Types             []string           `json:"types"`
	BusinessStatus    string             `json:"businessStatus"`
}

type Name struct {
	Text string `json:"text"`
}

type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type AddressComponent struct {
	LongText  string   `json:"longText"`
	ShortText string   `json:"shortText"`
	Types     []string `json:"types"`
}

func PriceLevelNumber(priceLevel string) int {
	switch priceLevel {
	case "PRICE_LEVEL_INEXPENSIVE":
		return 1
	case "PRICE_LEVEL_MODERATE":
		return 2
	case "PRICE_LEVEL_EXPENSIVE":
		return 3
	case "PRICE_LEVEL_VERY_EXPENSIVE":
		return 4
	default:
		return 0
	}
}

// BusinessStatusClosedPermanently is the businessStatus Google reports for a
// place that has shut down for good.
const BusinessStatusClosedPermanently = "CLOSED_PERMANENTLY"

func Category(place Place) string {
	for _, typ := range place.Types {
		switch typ {
		case "soul_food_restaurant":
			return "Southern"
		case "american_restaurant":
			return "American"
		case "mexican_restaurant":
			return "Mexican"
		case "italian_restaurant":
			return "Italian"
		case "pizza_restaurant":
			return "Pizza"
		case "hamburger_restaurant":
			return "Burgers"
		case "breakfast_restaurant":
			return "Breakfast"
		case "chinese_restaurant":
			return "Chinese"
		case "cuban_restaurant":
			return "Cuban"
		case "japanese_restaurant":
			return "Japanese"
		case "korean_restaurant":
			return "Korean"
		case "thai_restaurant":
			return "Thai"
		case "indian_restaurant":
			return "Indian"
		case "barbecue_restaurant":
			return "BBQ"
		case "seafood_restaurant":
			return "Seafood"
		case "dessert_restaurant", "ice_cream_shop", "bakery":
			return "Dessert"
		case "cafe", "coffee_shop":
			return "Coffee"
		}
	}
	return ""
}

func City(place Place) string {
	for _, component := range place.AddressComponents {
		if !hasAddressComponentType(component, "locality") {
			continue
		}
		if city := strings.TrimSpace(component.LongText); city != "" {
			return city
		}
		if city := strings.TrimSpace(component.ShortText); city != "" {
			return city
		}
	}
	return ""
}

func hasAddressComponentType(component AddressComponent, typ string) bool {
	for _, value := range component.Types {
		if value == typ {
			return true
		}
	}
	return false
}

func DistanceMiles(lat, lng float64, place Place) float64 {
	const earthRadiusMiles = 3958.8
	lat1 := degreesToRadians(lat)
	lat2 := degreesToRadians(place.Location.Latitude)
	dLat := degreesToRadians(place.Location.Latitude - lat)
	dLng := degreesToRadians(place.Location.Longitude - lng)

	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return earthRadiusMiles * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func degreesToRadians(value float64) float64 {
	return value * math.Pi / 180
}
