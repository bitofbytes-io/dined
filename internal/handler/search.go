package handler

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/bitofbytes-io/dined/internal/ui"
)

const maxPlacesQueryLength = 160

func searchRedirect(q, near string) string {
	query := url.Values{}
	if q != "" {
		query.Set("q", q)
	}
	if near != "" {
		query.Set("near", near)
	}
	if len(query) == 0 {
		return "/search"
	}
	return "/search?" + query.Encode()
}

func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	q, near, ok := searchTerms(w, query.Get("q"), query.Get("near"))
	if !ok {
		return
	}
	restaurants, err := h.store.Restaurants(r.Context(), q)
	if err != nil {
		h.error(w, "search restaurants", err)
		return
	}
	results, err := h.searchResults(r, restaurants)
	if err != nil {
		h.error(w, "search visit history", err)
		return
	}
	var found []places.Place
	if q != "" && h.placesConfigured() {
		found, err = h.places.TextSearch(r.Context(), nearbyTextQuery(q, near))
		if err != nil {
			slog.Warn("places search failed", "error", err)
		}
	}
	data := ui.SearchData{
		LayoutData:    h.layout(r, "Search"),
		Query:         q,
		LocationQuery: near,
		SearchResults: results,
		Places:        found,
	}
	if data.Authenticated && len(found) > 0 {
		data.WantToTrySheet = h.wantToTrySheet(r)
	}
	h.render(w, "search", data)
}

func (h *Handler) Nearby(w http.ResponseWriter, r *http.Request) {
	var found []places.Place
	var locationStatus string
	query := r.URL.Query()
	q, near, ok := searchTerms(w, query.Get("q"), query.Get("near"))
	if !ok {
		return
	}
	lat, lng, hasCoordinates, ok := coordinatesFromQuery(w, query)
	if !ok {
		return
	}
	searched := hasCoordinates || q != "" || near != ""
	if h.placesConfigured() && hasCoordinates {
		var foundPlaces []places.Place
		var err error
		if q == "" {
			foundPlaces, err = h.places.Nearby(r.Context(), lat, lng)
		} else {
			foundPlaces, err = h.places.TextSearchNear(r.Context(), q, lat, lng)
		}
		if err != nil {
			slog.Warn("nearby places failed", "error", err)
			locationStatus = "Nearby search failed. Try again, or search by city/address."
		} else {
			found = foundPlaces
		}
	} else if h.placesConfigured() && (q != "" || near != "") {
		places, err := h.places.TextSearch(r.Context(), nearbyTextQuery(q, near))
		if err != nil {
			slog.Warn("nearby places search failed", "error", err)
			locationStatus = "Area search failed. Try again with a city, address, or neighborhood."
		} else {
			found = places
		}
	} else if searched && !h.placesConfigured() {
		locationStatus = "Google Places is not configured for this environment, so nearby restaurant results cannot load."
	}
	saved := h.savedPlaces(r, found)
	found = withoutClosedPlaces(found, saved)
	if searched && h.placesConfigured() && locationStatus == "" && len(found) == 0 {
		locationStatus = "No nearby restaurants found. Try a restaurant/cuisine search or a wider city/address search."
	}
	data := ui.NearbyData{
		PlaceResults: ui.PlaceResults{
			LayoutData:      h.layout(r, "Nearby"),
			Places:          found,
			DinedPlaces:     h.dinedPlaces(r, saved),
			HasLocation:     hasCoordinates,
			OriginLatitude:  lat,
			OriginLongitude: lng,
		},
		Query:          q,
		LocationQuery:  near,
		LocationStatus: locationStatus,
	}
	if data.Authenticated && len(found) > 0 {
		data.WantToTrySheet = h.wantToTrySheet(r)
	}
	h.render(w, "nearby", data)
}

// savedPlaces looks up the saved restaurants linked to the found places, keyed
// by Google place ID. A failed lookup only leaves out saved details, so
// nothing is hidden and no history shows.
func (h *Handler) savedPlaces(r *http.Request, found []places.Place) map[string]model.Restaurant {
	placeIDs := make([]string, 0, len(found))
	for _, place := range found {
		if place.ID != "" {
			placeIDs = append(placeIDs, place.ID)
		}
	}
	if len(placeIDs) == 0 {
		return nil
	}
	saved, err := h.store.RestaurantsByPlaceIDs(r.Context(), placeIDs)
	if err != nil {
		slog.Warn("nearby saved restaurants", "error", err)
		return nil
	}
	return saved
}

// withoutClosedPlaces drops the found places whose saved restaurant is marked
// permanently closed. A place Google alone calls closed stays: only the flag
// hides it.
func withoutClosedPlaces(found []places.Place, saved map[string]model.Restaurant) []places.Place {
	if len(saved) == 0 {
		return found
	}
	open := make([]places.Place, 0, len(found))
	for _, place := range found {
		if restaurant, ok := saved[place.ID]; ok && restaurant.IsClosed() {
			continue
		}
		open = append(open, place)
	}
	return open
}

// dinedPlaces looks up the visit history of the saved restaurants we have
// dined at, keyed by Google place ID. A failed lookup only leaves out the
// history.
func (h *Handler) dinedPlaces(r *http.Request, saved map[string]model.Restaurant) map[string]*ui.RestaurantResult {
	if len(saved) == 0 {
		return nil
	}
	restaurants := make([]model.Restaurant, 0, len(saved))
	for _, restaurant := range saved {
		restaurants = append(restaurants, restaurant)
	}
	history, err := h.searchResults(r, restaurants)
	if err != nil {
		slog.Warn("nearby visit history", "error", err)
		return nil
	}
	dined := make(map[string]*ui.RestaurantResult, len(history))
	for i := range history {
		// A place saved only to Want to Try has a restaurant but no dines.
		if history[i].VisitCount > 0 {
			dined[*history[i].Restaurant.GooglePlaceID] = &history[i]
		}
	}
	return dined
}

func nearbyTextQuery(query, near string) string {
	switch {
	case query != "" && near != "":
		return query + " near " + near
	case near != "":
		return "restaurants near " + near
	default:
		return query
	}
}

func searchTerms(w http.ResponseWriter, query, near string) (string, string, bool) {
	q, ok := boundedSearchParam(w, query, "query")
	if !ok {
		return "", "", false
	}
	area, ok := boundedSearchParam(w, near, "near")
	return q, area, ok
}

func boundedSearchParam(w http.ResponseWriter, value string, label string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) > maxPlacesQueryLength {
		http.Error(w, label+" is too long", http.StatusBadRequest)
		return "", false
	}
	return value, true
}

func coordinatesFromQuery(w http.ResponseWriter, query url.Values) (float64, float64, bool, bool) {
	latValue := strings.TrimSpace(query.Get("lat"))
	lngValue := strings.TrimSpace(query.Get("lng"))
	if latValue == "" && lngValue == "" {
		return 0, 0, false, true
	}
	if latValue == "" || lngValue == "" {
		http.Error(w, "latitude and longitude are required together", http.StatusBadRequest)
		return 0, 0, false, false
	}

	latitude, err := parseCoordinate(latValue, "latitude", -90, 90)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return 0, 0, false, false
	}
	longitude, err := parseCoordinate(lngValue, "longitude", -180, 180)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return 0, 0, false, false
	}

	return latitude, longitude, true, true
}
