package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/bitofbytes-io/dined/internal/ui"
)

const (
	// mapsLinkParam names the field holding a pasted Google Maps link.
	mapsLinkParam    = "maps_url"
	maxMapsLinkBytes = 2048

	notMapsLinkMessage         = "That doesn't look like a Google Maps link. Paste a maps.app.goo.gl or google.com/maps/place link."
	unresolvedMapsLinkMessage  = "Couldn't find a place for that link. Check it opens in Google Maps, or search for the place by name."
	mapsLinkLookupFailMessage  = "Could not look up that link. Please try again."
	mapsLinkNotConfiguredError = "Google Places is not configured for this environment, so links cannot be looked up."
)

// resolveMapsLink looks up the place a pasted Google Maps link names. When it
// can't, it returns the HTTP status and the message to show instead.
func (h *Handler) resolveMapsLink(ctx context.Context, link string) (*places.Place, int, string) {
	if len(link) > maxMapsLinkBytes || !places.IsMapsLink(link) {
		return nil, http.StatusBadRequest, notMapsLinkMessage
	}
	if !h.placesConfigured() {
		return nil, http.StatusServiceUnavailable, mapsLinkNotConfiguredError
	}
	place, err := h.places.ResolveMapsLink(ctx, link)
	switch {
	case errors.Is(err, places.ErrNotMapsLink):
		return nil, http.StatusBadRequest, notMapsLinkMessage
	case errors.Is(err, places.ErrLinkUnresolved):
		slog.Warn("maps link unresolved", "error", err)
		return nil, http.StatusUnprocessableEntity, unresolvedMapsLinkMessage
	case err != nil:
		slog.Error("maps link", "error", err)
		return nil, http.StatusInternalServerError, mapsLinkLookupFailMessage
	}
	if place.DisplayName.Text == "" {
		return nil, http.StatusUnprocessableEntity, unresolvedMapsLinkMessage
	}
	return place, 0, ""
}

// wantToTryLinkValues resolves a pasted Google Maps link into the save form
// values for its place. On failure it shows the Want to Try list again with the
// reason and the pasted link, and returns false.
func (h *Handler) wantToTryLinkValues(w http.ResponseWriter, r *http.Request, link string) (url.Values, bool) {
	place, status, message := h.resolveMapsLink(r.Context(), link)
	if place == nil {
		data := ui.WantToTryData{LayoutData: h.layout(r, "Want to Try"), MapsLink: link}
		data.Error = message
		h.renderWantToTry(w, r, status, data)
		return nil, false
	}
	values := ui.WantToTryPlaceValues(*place)
	values.Set("return_to", r.PostFormValue("return_to"))
	return values, true
}
