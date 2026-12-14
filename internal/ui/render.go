package ui

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bitofbytes-io/dined/internal/apptime"
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/google/uuid"
)

//go:embed templates/*.html
var templates embed.FS

// pageTemplates is parsed once; html/template is safe for concurrent use.
var pageTemplates = template.Must(template.New("dined").Funcs(funcs()).Funcs(wantToTryFuncs()).ParseFS(templates, "templates/*.html"))

// assetVersions maps each /static/ URL to its cache-busted form. It is set
// once at startup by LoadAssetVersions.
var assetVersions atomic.Pointer[map[string]string]

type PageData struct {
	Title             string
	Authenticated     bool
	Error             string
	MapsLink          string
	Notice            string
	Visits            []model.Visit
	ReadOnlyVisits    bool
	DinesFilter       *DinesFilter
	DinesURL          string
	Visit             *model.Visit
	People            []model.Person
	Tags              []model.Tag
	Restaurants       []model.Restaurant
	SearchResults     []RestaurantResult
	Restaurant        *model.Restaurant
	Stats             model.Stats
	TrophyMapPoints   []model.RestaurantMapPoint
	TrophyMapLabels   []TrophyMapLabel
	TrophyMapReady    bool
	TrophyMapFallback string
	// ReviewYears are the years the trophy case links to, newest first.
	ReviewYears []int
	// YearReview is the year in review page; YearPrev and YearNext are
	// the neighboring years, or 0 at either end.
	YearReview    *model.YearInReview
	YearPrev      int
	YearNext      int
	Places        []places.Place
	DinedPlaces   map[string]*RestaurantResult // visit history of Places we have dined at, by place ID
	Query         string
	LocationQuery string
	// Find on Google (Log page and restaurant edit page): the typed query and
	// area, whether Places is configured, and the line to show instead of results.
	PlaceQuery              string
	PlaceNear               string
	PlacesConfigured        bool
	PlaceStatus             string
	LocationStatus          string
	HasLocation             bool
	OriginLatitude          float64
	OriginLongitude         float64
	NowLocal                string
	PrefillName             string
	PrefillAddress          string
	PrefillCity             string
	PrefillLatitude         string
	PrefillLongitude        string
	PrefillPhone            string
	PrefillWebsite          string
	PrefillPlaceID          string
	PrefillGoogleRating     string
	PrefillGooglePriceLevel string
	PrefillCategory         string
	PrefillPriceLevel       int
	PrefillPickerID         string
	PrefillRestaurantID     string
	PrefillNotes            string
	PrefillNewTag           string
	PrefillIsChain          bool
	PrefillRatings          map[string]string
	PrefillTagIDs           map[string]bool
	PrefillPhotoDataURIs    []string
	PrefillFromPost         bool
	ReturnVisitID           string
	// RequestURI is the page's own path and query.
	RequestURI string
	// Want to Try: the open items, how many there are, the item a log form
	// was opened for, and the restaurant IDs and Google place IDs on the list.
	WantToTryItems []model.WantToTryItem
	WantToTryCount int
	WantToTryItem  *model.WantToTryItem
	WantToTryKeys  map[string]bool
	// WantToTrySheet adds the save sheet, which lists People, to the page.
	WantToTrySheet bool
	// WantToTryForm is the restaurant a save form page names, as form values,
	// and WantToTryCancelURL is where its Cancel link goes.
	WantToTryForm      url.Values
	WantToTryCancelURL string
	// Spin is the "Where should we eat?" page.
	Spin *Spin
}

type RestaurantResult struct {
	Restaurant    model.Restaurant
	LatestVisit   *model.Visit
	VisitCount    int
	AverageRating float64
	// HasAverage is false when no visit has enough ratings to count in AverageRating.
	HasAverage bool
	Tags       []model.Tag
}

// DinesFilter is the /dines count line, Filter dialog, and pager.
type DinesFilter struct {
	// Fields are the dialog's dropdowns in order.
	Fields []DinesFilterField
	// Active counts the filters that are set, and Summary names them.
	Active  int
	Summary string
	// Count is "30 dines", or "5 of 30 dines" when filters are set.
	Count   string
	Page    int
	Pages   int
	PrevURL string
	NextURL string
}

// DinesFilterField is one dropdown; its first choice is always Any.
type DinesFilterField struct {
	Name    string
	Label   string
	Options []DinesFilterOption
}

type DinesFilterOption struct {
	Value    string
	Label    string
	Selected bool
}

// EverybodyPickerValue is the picker form value for a visit that Everybody picked.
const EverybodyPickerValue = "everybody"

// PickerField is the data for the "picker-field" template: the people to
// choose from and the picker form value that starts checked.
type PickerField struct {
	People   []model.Person
	Selected string
}

// Everybody is the form value of the Everybody choice.
func (PickerField) Everybody() string {
	return EverybodyPickerValue
}

type TrophyMapLabel struct {
	Name string
	Left string
	Top  string
}

func Render(w io.Writer, name string, data PageData) error {
	data.Title = title(data.Title)
	if data.NowLocal == "" {
		data.NowLocal = apptime.FormatDatetimeLocal(time.Now())
	}
	return pageTemplates.ExecuteTemplate(w, name, data)
}

func funcs() template.FuncMap {
	return template.FuncMap{
		"date": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return t.In(apptime.EasternLocation()).Format("Jan 2, 2006")
		},
		// calendarDate formats a DATE value, which carries no time zone and so
		// must not be shifted into Eastern time like a timestamp.
		"calendarDate": func(t time.Time) string {
			return t.Format("Jan 2, 2006")
		},
		"monthYear": func(t time.Time) string {
			return t.In(apptime.EasternLocation()).Format("Jan 2006")
		},
		"avg": func(v model.Visit) string {
			if len(v.Ratings) == 0 {
				return "-"
			}
			var sum float64
			for _, rating := range v.Ratings {
				sum += rating.Score
			}
			return fmt.Sprintf("%.1f", sum/float64(len(v.Ratings)))
		},
		"dollars": func(n int) string {
			if n < 1 {
				return "-"
			}
			if n > 4 {
				n = 4
			}
			return strings.Repeat("$", n)
		},
		"score": func(n float64) string {
			if math.Mod(n, 1) == 0 {
				return fmt.Sprintf("%.0f", n)
			}
			return fmt.Sprintf("%.1f", n)
		},
		"str": func(value *string) string {
			if value == nil {
				return ""
			}
			return *value
		},
		"floatInput": func(value *float64) string {
			if value == nil {
				return ""
			}
			return strconv.FormatFloat(*value, 'f', -1, 64)
		},
		"intValue": func(value *int) int {
			if value == nil {
				return 0
			}
			return *value
		},
		"datetime": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return apptime.FormatDatetimeLocal(t)
		},
		"ratingValue": func(visit *model.Visit, person model.Person) string {
			if visit == nil {
				return ""
			}
			for _, rating := range visit.Ratings {
				if rating.Person.ID == person.ID {
					return strconv.FormatFloat(rating.Score, 'f', -1, 64)
				}
			}
			return ""
		},
		"hasVisitTag": func(visit *model.Visit, tag model.Tag) bool {
			if visit == nil {
				return false
			}
			for _, existing := range visit.Tags {
				if existing.ID == tag.ID {
					return true
				}
			}
			return false
		},
		"default": func(value, fallback string) string {
			if strings.TrimSpace(value) == "" {
				return fallback
			}
			return value
		},
		"query": func(value string) template.URL {
			return template.URL(strings.ReplaceAll(url.QueryEscape(value), "+", "%20")) //nolint:gosec // G203: value is percent-escaped by url.QueryEscape
		},
		"imageSrc": func(value string) template.URL {
			trimmed := strings.TrimSpace(value)
			if !strings.HasPrefix(strings.ToLower(trimmed), "data:image/jpeg;base64,") {
				return ""
			}
			return template.URL(trimmed) //nolint:gosec // G203: fixed JPEG data-URL prefix is checked above; html/template still escapes attribute values
		},
		"asset": asset,
		"price": places.PriceLevelNumber,
		"distance": func(lat, lng float64, place places.Place) string {
			miles := places.DistanceMiles(lat, lng, place)
			if miles < 0.05 {
				return "<0.1 mi"
			}
			if miles < 10 {
				return fmt.Sprintf("%.1f mi", miles)
			}
			return fmt.Sprintf("%.0f mi", miles)
		},
		"avatar":      avatar,
		"pickerName":  pickerName,
		"pickerValue": pickerValue,
		"pickerField": func(people []model.Person, selected string) PickerField {
			return PickerField{People: people, Selected: selected}
		},
		"logPlaceLink":       LogPlaceURL,
		"logUsePlacePath":    LogUsePlacePath,
		"placeCategory":      places.Category,
		"placeCity":          places.City,
		"prefillRatingValue": prefillRatingValue,
		"prefillTagChecked":  prefillTagChecked,
		"prefillHasRating":   prefillHasRating,
		"monthBars":          monthBars,
		"add1": func(value int) int {
			return value + 1
		},
		"maxVisitPhotos": func() int {
			return model.MaxVisitPhotos
		},
		"maxVisitPhotoBytes": func() int {
			return model.MaxVisitPhotoBytes
		},
	}
}

func prefillRatingValue(ratings map[string]string, id uuid.UUID) string {
	if ratings == nil {
		return ""
	}
	return ratings[id.String()]
}

func prefillTagChecked(tags map[string]bool, id uuid.UUID) bool {
	return tags != nil && tags[id.String()]
}

func prefillHasRating(ratings map[string]string) bool {
	for _, value := range ratings {
		rating, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err == nil && rating >= 0 && rating <= 10 && rating*2 == float64(int(rating*2)) {
			return true
		}
	}
	return false
}

// LoadAssetVersions records a ?v=<modification time> version for each file
// directly in dir, which is served at /static/. Call it once at startup so
// asset() can version URLs without touching the filesystem per request.
func LoadAssetVersions(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	versions := make(map[string]string, len(entries))
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		path := "/static/" + entry.Name()
		versions[path] = fmt.Sprintf("%s?v=%d", path, info.ModTime().Unix())
	}
	assetVersions.Store(&versions)
	return nil
}

// asset returns the versioned URL for a static file, or the path unchanged
// when it has no recorded version.
func asset(assetPath string) template.URL {
	if versions := assetVersions.Load(); versions != nil {
		if versioned, ok := (*versions)[assetPath]; ok {
			return template.URL(versioned) //nolint:gosec // G203: versioned is a /static/ file name from the startup directory scan plus a numeric ?v= suffix
		}
	}
	return template.URL(assetPath) //nolint:gosec // G203: assetPath is a fixed template-literal /static/ path, not user input
}

func avatar(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "daniel":
		return "/static/assets/dined-avatar-daniel.png"
	case "jen":
		return "/static/assets/dined-avatar-jennifer.png"
	case "caleb":
		return "/static/assets/dined-avatar-caleb.png"
	case "aiden":
		return "/static/assets/dined-avatar-aiden.png"
	default:
		return ""
	}
}

// pickerName labels a visit's picker; a nil picker means Everybody picked.
func pickerName(picker *model.Person) string {
	if picker == nil {
		return "Everybody"
	}
	return picker.Name
}

// pickerValue is the picker form value for a visit's picker.
func pickerValue(picker *model.Person) string {
	if picker == nil {
		return EverybodyPickerValue
	}
	return picker.ID.String()
}

func title(value string) string {
	if value == "" {
		return "Dined"
	}
	return value + " - Dined"
}
