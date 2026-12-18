package places

import (
	"math"
	"slices"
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

// categories keeps the log menu and Google type mapping together.
var categories = []struct {
	name  string
	types []string
}{
	{"American", []string{"american_restaurant"}},
	{"Southern", []string{"soul_food_restaurant"}},
	{"Mexican", []string{"mexican_restaurant"}},
	{"Italian", []string{"italian_restaurant"}},
	{"Pizza", []string{"pizza_restaurant"}},
	{"Burgers", []string{"hamburger_restaurant"}},
	{"Breakfast", []string{"breakfast_restaurant"}},
	{"Chinese", []string{"chinese_restaurant"}},
	{"Cuban", []string{"cuban_restaurant"}},
	{"Japanese", []string{"japanese_restaurant"}},
	{"Korean", []string{"korean_restaurant"}},
	{"Thai", []string{"thai_restaurant"}},
	{"Indian", []string{"indian_restaurant"}},
	{"BBQ", []string{"barbecue_restaurant"}},
	{"Seafood", []string{"seafood_restaurant"}},
	{"Dessert", []string{"dessert_restaurant", "ice_cream_shop", "bakery"}},
	{"Coffee", []string{"cafe", "coffee_shop"}},
	{"Other", nil},
}

func Categories() []string {
	names := make([]string, len(categories))
	for i, c := range categories {
		names[i] = c.name
	}
	return names
}

func Category(place Place) string {
	// Google lists the most relevant type first.
	for _, typ := range place.Types {
		for _, c := range categories {
			if slices.Contains(c.types, typ) {
				return c.name
			}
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
