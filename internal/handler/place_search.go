package handler

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/bitofbytes-io/dined/internal/ui"
)

const (
	// maxFoundPlaces caps the Google results a "Find on Google" section lists.
	maxFoundPlaces = 10

	placeQueryParam = "place_q"
	placeNearParam  = "place_near"

	placeSearchFailedMessage = "Google search failed. Try again in a moment."
	placeSearchEmptyMessage  = "No Google places found. Try a different name or area."
)

// placeSearch is a submitted "Find on Google" form: a place name and area to
// search for, or a pasted Google Maps link.
type placeSearch struct {
	Query string
	Near  string
	Link  string
}

// Submitted reports whether the form was filled in at all.
func (s placeSearch) Submitted() bool {
	return s.Query != "" || s.Near != "" || s.Link != ""
}

// readPlaceSearch reads the "Find on Google" fields of the query string. It
// answers 400 and returns false when a field is too long.
func readPlaceSearch(w http.ResponseWriter, r *http.Request) (placeSearch, bool) {
	query := r.URL.Query()
	q, ok := boundedSearchParam(w, query.Get(placeQueryParam), "query")
	if !ok {
		return placeSearch{}, false
	}
	near, ok := boundedSearchParam(w, query.Get(placeNearParam), "near")
	if !ok {
		return placeSearch{}, false
	}
	return placeSearch{Query: q, Near: near, Link: strings.TrimSpace(query.Get(mapsLinkParam))}, true
}

// findGooglePlaces runs a submitted search: the place a pasted link names, else
// a text search near the area. It returns at most maxFoundPlaces places, or a
// message to show in their place.
func (h *Handler) findGooglePlaces(ctx context.Context, search placeSearch) (found []places.Place, fromLink bool, message string) {
	if search.Link != "" {
		place, _, message := h.resolveMapsLink(ctx, search.Link)
		if place == nil {
			return nil, true, message
		}
		return []places.Place{*place}, true, ""
	}
	found, err := h.places.TextSearch(ctx, nearbyTextQuery(search.Query, search.Near))
	if err != nil {
		slog.Warn("google place search failed", "error", err)
		return nil, false, placeSearchFailedMessage
	}
	if len(found) == 0 {
		return nil, false, placeSearchEmptyMessage
	}
	return found[:min(len(found), maxFoundPlaces)], false, ""
}

// addPlaceSearch runs a submitted search and puts the form values and the
// results, or the reason there are none, on the page. A pasted link that
// resolves is returned as redirectTo target instead when the page opens a
// place by itself; pass nil to list it like any other result.
func (h *Handler) addPlaceSearch(data *ui.PageData, r *http.Request, search placeSearch, openLink func(places.Place) string) (redirectTo string) {
	if !search.Submitted() {
		return ""
	}
	data.PlaceQuery, data.PlaceNear, data.MapsLink = search.Query, search.Near, search.Link
	if !data.PlacesConfigured {
		return ""
	}
	found, fromLink, message := h.findGooglePlaces(r.Context(), search)
	if fromLink && len(found) == 1 && openLink != nil {
		return openLink(found[0])
	}
	data.Places, data.PlaceStatus = found, message
	return ""
}

// logPlaceRedirect is the /log link that opens the dine form for a place,
// keeping the Want to Try item the form was opened for.
func logPlaceRedirect(wantToTry string) func(places.Place) string {
	return func(place places.Place) string {
		target := ui.LogPlaceURL(place)
		if wantToTry != "" {
			target += "&" + url.Values{"want_to_try": {wantToTry}}.Encode()
		}
		return target
	}
}
