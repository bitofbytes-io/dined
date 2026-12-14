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

	// lookupParam names which "Find on Google" button of the log form was
	// pressed, so a leftover field of the other lookup is not searched.
	lookupParam       = "lookup"
	lookupSearchValue = "search"
	lookupLinkValue   = "link"

	placeSearchTooLongMessage = "That Google search is too long. Shorten the name or area and try again."
	placeSearchFailedMessage  = "Google search failed. Try again in a moment."
	placeSearchEmptyMessage   = "No Google places found. Try a different name or area."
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

// forLookup keeps only what the pressed button of the log form searches by.
// A search with nothing to search for falls back to a pasted link, which is
// what Enter in the link field submits.
func (s placeSearch) forLookup(lookup string) placeSearch {
	switch {
	case lookup == lookupLinkValue:
		return placeSearch{Link: s.Link}
	case s.Query == "" && s.Near == "":
		return placeSearch{Link: s.Link}
	default:
		return placeSearch{Query: s.Query, Near: s.Near}
	}
}

// readPlaceSearch reads the "Find on Google" fields of the query string. It
// answers 400 and returns false when a field is too long.
func readPlaceSearch(w http.ResponseWriter, r *http.Request) (placeSearch, bool) {
	return readPlaceSearchValues(w, r.URL.Query())
}

// readPlaceSearchValues reads the "Find on Google" fields from submitted values.
func readPlaceSearchValues(w http.ResponseWriter, query url.Values) (placeSearch, bool) {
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

// readLookupSearch reads the "Find on Google" fields of the log form. typed is
// everything entered, so the fields can be shown again; active is what the
// pressed button searches by. Only active is length-checked, so a leftover
// field of the other lookup, or of choosing a place, never blocks the button.
func readLookupSearch(values url.Values) (typed, active placeSearch, withinLimit bool) {
	typed = placeSearch{
		Query: strings.TrimSpace(values.Get(placeQueryParam)),
		Near:  strings.TrimSpace(values.Get(placeNearParam)),
		Link:  strings.TrimSpace(values.Get(mapsLinkParam)),
	}
	active = typed.forLookup(values.Get(lookupParam))
	return typed, active, len(active.Query) <= maxPlacesQueryLength && len(active.Near) <= maxPlacesQueryLength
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
// results, or the reason there are none, on the page.
func (h *Handler) addPlaceSearch(data *ui.PageData, r *http.Request, search placeSearch) {
	if !search.Submitted() {
		return
	}
	data.PlaceQuery, data.PlaceNear, data.MapsLink = search.Query, search.Near, search.Link
	if !data.PlacesConfigured {
		return
	}
	data.Places, _, data.PlaceStatus = h.findGooglePlaces(r.Context(), search)
}
