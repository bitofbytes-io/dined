package ui

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bitofbytes-io/dined/internal/apptime"
	"github.com/bitofbytes-io/dined/internal/model"
)

// VisitForm holds editable values. On a rejected POST, blanks, zero ratings
// and removed photos must not fall back to the stored visit.
type VisitForm struct {
	Place         url.Values
	IsChain       bool
	VisitedAt     string
	PriceLevel    int
	PickerID      string
	Notes         string
	NewTag        string
	Ratings       map[string]string
	TagIDs        map[string]bool
	Photos        []model.VisitPhoto
	PhotoDataURIs []string
}

func NewVisitForm() VisitForm {
	return VisitForm{PickerID: EverybodyPickerValue, VisitedAt: apptime.FormatDatetimeLocal(time.Now())}
}

func EditVisitForm(v *model.Visit) VisitForm {
	d := VisitForm{
		VisitedAt:  apptime.FormatDatetimeLocal(v.VisitedAt),
		PickerID:   pickerValue(v.Picker),
		PriceLevel: v.PriceLevel,
		Notes:      model.ValueOrEmpty(v.Notes),
		Photos:     v.Photos,
		Ratings:    map[string]string{},
		TagIDs:     map[string]bool{},
	}
	for _, rating := range v.Ratings {
		d.Ratings[rating.Person.ID.String()] = strconv.FormatFloat(rating.Score, 'f', -1, 64)
	}
	for _, tag := range v.Tags {
		d.TagIDs[tag.ID.String()] = true
	}
	return d
}

// PlaceFieldNames is the ordered allowlist shared by both place forms.
func PlaceFieldNames() []string {
	return []string{"restaurant_id", "restaurant_name", "address", "city", "google_place_id",
		"latitude", "longitude", "phone", "website", "google_rating", "google_price_level", "category"}
}

func PlaceFields(values url.Values, trim bool) url.Values {
	form := url.Values{}
	for _, key := range PlaceFieldNames() {
		value := values.Get(key)
		if trim {
			value = strings.TrimSpace(value)
		}
		if value != "" {
			form.Set(key, value)
		}
	}
	return form
}

// RestaurantFields keeps submitted blanks and unparsed values on an error.
// Identity, Google linkage and the original closing date stay on Restaurant.
func (p RestaurantEditData) RestaurantFields() url.Values {
	if p.RestaurantDraft != nil {
		return p.RestaurantDraft
	}
	r := p.Restaurant
	values := url.Values{
		"updated_at":      {r.EditVersion()},
		"restaurant_name": {r.Name}, "address": {model.ValueOrEmpty(r.Address)},
		"city": {model.ValueOrEmpty(r.City)}, "category": {model.ValueOrEmpty(r.Category)},
		"phone": {model.ValueOrEmpty(r.Phone)}, "website": {model.ValueOrEmpty(r.Website)},
		"is_chain": {strconv.FormatBool(r.IsChain)}, "closed": {strconv.FormatBool(r.IsClosed())},
	}
	if r.GoogleRating != nil {
		values.Set("google_rating", strconv.FormatFloat(*r.GoogleRating, 'f', -1, 64))
	}
	if r.GooglePriceLevel != nil {
		values.Set("google_price_level", strconv.Itoa(*r.GooglePriceLevel))
	}
	return values
}
