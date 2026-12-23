package ui

import (
	"net/url"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
)

// LayoutData supplies the top bar, flash messages and optional dialogs in bottom.
type LayoutData struct {
	Path           string
	Title          string
	Authenticated  bool
	Error          string
	Notice         string
	TrophyMapReady bool
}

type TrophyData struct {
	LayoutData
	Stats             model.Stats
	TrophyMapPoints   []model.RestaurantMapPoint
	TrophyMapLabels   []TrophyMapLabel
	TrophyMapFallback string
	// ReviewYears are the years the trophy case links to, newest first.
	ReviewYears []int
}

type YearData struct {
	LayoutData
	YearReview *model.YearInReview
	// Neighboring years, or 0 at either end.
	YearPrev int
	YearNext int
}

type SpinnerData struct {
	LayoutData
	Spin *Spin
}

type LoginData struct {
	LayoutData
	GoogleLoginPath string
}

type HomeData struct {
	LayoutData
	Turn           *model.Person
	Visits         []model.Visit
	ReadOnlyVisits bool
}

type DinesData struct {
	LayoutData
	Visits         []model.Visit
	ReadOnlyVisits bool
	DinesFilter    *DinesFilter
}

type RestaurantData struct {
	LayoutData
	Restaurant     *model.Restaurant
	Visits         []model.Visit
	ReadOnlyVisits bool
}

// PlaceLookup holds the "Find on Google" fields and results.
type PlaceLookup struct {
	PlaceQuery       string
	PlaceNear        string
	MapsLink         string
	PlacesConfigured bool
	PlaceStatus      string
	Places           []places.Place
}

type RestaurantEditData struct {
	LayoutData
	PlaceLookup
	Restaurant      *model.Restaurant
	RestaurantDraft url.Values
	ReturnVisitID   string
}

// VisitFields supplies the shared visit-fields template. Visit is nil for a new dine.
type VisitFields struct {
	Visit  *model.Visit
	People []model.Person
	Tags   []model.Tag
	Draft  VisitForm
}

type LogData struct {
	LayoutData
	PlaceLookup
	VisitFields
	Restaurants []model.Restaurant
}

type VisitEditData struct {
	LayoutData
	VisitFields
	DinesURL string
}

// PlaceResults supplies nearby restaurants with their visit
// history and a location to measure distances from.
type PlaceResults struct {
	LayoutData
	Places          []places.Place
	DinedPlaces     map[string]*RestaurantResult // visit history by Google place ID
	HasLocation     bool
	OriginLatitude  float64
	OriginLongitude float64
}

type NearbyData struct {
	PlaceResults
	Query          string
	LocationQuery  string
	LocationStatus string
}
