package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bitofbytes-io/dined/internal/metrics"
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/placesync"
	"github.com/bitofbytes-io/dined/internal/ui"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	visits, err := h.store.Visits(r.Context(), 3)
	if err != nil {
		h.error(w, "home visits", err)
		return
	}
	data := ui.HomeData{
		LayoutData:     h.layout(r, ""),
		Visits:         visits,
		WantToTryCount: h.wantToTryCount(r),
	}
	counts, err := h.store.PickCounts(r.Context(), time.Now().AddDate(0, 0, -spinTurnDays))
	if err != nil {
		slog.Warn("home pick counts", "error", err)
	} else {
		data.Turn = whoseTurn(counts)
	}
	h.render(w, "home", data)
}

const (
	dinesPageSize = 20
	maxDinesPage  = 100000
	// saveVisitFailedMessage is shown when the store rejects a validated dine;
	// the underlying error is logged rather than shown.
	saveVisitFailedMessage = "Could not save this dine. Please try again."
	// invalidPickerMessage answers a picker that is neither Everybody nor one of the people.
	invalidPickerMessage = "Picked by must be Everybody or one of the family."
)

func (h *Handler) Dines(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, ok := dinesPage(query.Get("page"))
	if !ok {
		http.Error(w, "Invalid page", http.StatusBadRequest)
		return
	}
	params := readDinesFilterParams(query)
	year, ok := dinesYear(params.get(yearParam))
	if !ok {
		http.Error(w, "Invalid year", http.StatusBadRequest)
		return
	}
	if year != 0 {
		params[yearParam] = strconv.Itoa(year) // "02026" is the 2026 choice.
	}
	choices, err := h.dinesFilterChoices(r)
	if err != nil {
		h.error(w, "dines filter choices", err)
		return
	}
	filter, matchable := choices.filter(params, year)

	total, err := h.store.CountVisits(r.Context(), model.VisitFilter{})
	if err != nil {
		h.error(w, "count visits", err)
		return
	}
	matched := total
	if !matchable {
		matched = 0
	} else if params.active() > 0 {
		if matched, err = h.store.CountVisits(r.Context(), filter); err != nil {
			h.error(w, "count filtered visits", err)
			return
		}
	}
	pages := max(1, (matched+dinesPageSize-1)/dinesPageSize)
	if page > pages {
		http.NotFound(w, r)
		return
	}
	var visits []model.Visit
	if matched > 0 {
		if visits, err = h.store.VisitsPage(r.Context(), filter, dinesPageSize, (page-1)*dinesPageSize); err != nil {
			h.error(w, "all visits", err)
			return
		}
	}
	h.render(w, "dines", ui.DinesData{
		LayoutData:  h.layout(r, "All Dines"),
		Visits:      visits,
		DinesFilter: choices.view(params, matched, total, page, pages),
	})
}

// dinesVisitURL links to the /dines page that lists the visit, anchored to its card.
func (h *Handler) dinesVisitURL(r *http.Request, id uuid.UUID) string {
	target := "/dines"
	position, found, err := h.store.VisitPosition(r.Context(), id)
	if err != nil {
		slog.Warn("visit position", "visit_id", id, "error", err)
	}
	if page := position/dinesPageSize + 1; found && page > 1 {
		target += "?page=" + strconv.Itoa(page)
	}
	return target + "#" + id.String()
}

// dinesPage parses the optional 1-based page query value.
func dinesPage(value string) (int, bool) {
	if value == "" {
		return 1, true
	}
	page, err := strconv.Atoi(value)
	if err != nil || page < 1 || page > maxDinesPage {
		return 0, false
	}
	return page, true
}

func (h *Handler) LogPage(w http.ResponseWriter, r *http.Request) {
	data, err := h.logData(r)
	if err != nil {
		h.error(w, "log page", err)
		return
	}
	h.render(w, "log", data)
}

// overlayLogPlace puts a Google place's values (see ui.LogPlaceValues) in the
// restaurant fields of a log form.
func overlayLogPlace(data *ui.LogData, values url.Values) {
	data.Draft.Place = ui.PlaceFields(values, false)
	data.Draft.PriceLevel, _ = strconv.Atoi(values.Get("price_level"))
}

// LogLookup is "Find on Google" on the log form. The form is posted whole, so
// the dine in progress (ratings, notes, tags, photos) comes back with the
// results, or with the chosen place in its restaurant fields.
func (h *Handler) LogLookup(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	typed, search, withinLimit := readLookupSearch(r.PostForm)
	data, err := h.logData(r)
	if err != nil {
		h.error(w, "log lookup", err)
		return
	}
	data.Draft = visitPostForm(r)
	chosen := r.URL.Query()
	switch {
	case chosen.Get("google_place_id") != "":
		overlayLogPlace(&data, chosen)
		data.Draft.Place.Del("restaurant_id")
	case !withinLimit:
		data.PlaceQuery, data.PlaceNear, data.MapsLink = typed.Query, typed.Near, typed.Link
		data.Error = placeSearchTooLongMessage
	case data.PlacesConfigured:
		h.addLogLookup(&data, r, search)
	}
	h.render(w, "log", data)
}

// addLogLookup runs a submitted lookup. A pasted link that resolves fills the
// restaurant fields at once; anything else lists the places found.
func (h *Handler) addLogLookup(data *ui.LogData, r *http.Request, search placeSearch) {
	if !search.Submitted() {
		return
	}
	found, fromLink, message := h.findGooglePlaces(r.Context(), search)
	if fromLink && len(found) == 1 {
		overlayLogPlace(data, ui.LogPlaceValues(found[0]))
		data.Draft.Place.Del("restaurant_id")
		return
	}
	data.PlaceQuery, data.PlaceNear, data.MapsLink = search.Query, search.Near, search.Link
	data.Places, data.PlaceStatus = found, message
}

func (h *Handler) CreateVisit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	uploadResult := metrics.ResultFailure
	defer countPhotoUploads(r, &uploadResult)
	input, err := prepareVisitForm(r)
	if errors.Is(err, errInvalidPicker) {
		http.Error(w, invalidPickerMessage, http.StatusBadRequest)
		return
	}
	if err != nil {
		h.renderLogError(w, r, err.Error())
		return
	}
	enrichedInput, err := placesync.EnrichVisitInput(r.Context(), h.places, input)
	if err != nil {
		slog.Warn("places details failed", "place_id", input.GooglePlaceID, "error", err)
	} else {
		input = enrichedInput
	}
	visitID, err := h.store.CreateVisit(r.Context(), input)
	if errors.Is(err, model.ErrUnknownPicker) {
		http.Error(w, invalidPickerMessage, http.StatusBadRequest)
		return
	}
	if errors.Is(err, model.ErrAmbiguousRestaurant) {
		h.renderLogError(w, r, "Several restaurants match this name and address. Select a Google result or enter the Google Place ID.")
		return
	}
	var placeConflict *model.PlaceConflictError
	if errors.As(err, &placeConflict) {
		slog.Warn("create visit place conflict", "place_id", input.GooglePlaceID, "error", err)
		h.renderLogError(w, r, placeConflictMessage(placeConflict))
		return
	}
	if err != nil {
		slog.Error("create visit", "error", err)
		h.renderLogError(w, r, saveVisitFailedMessage)
		return
	}
	uploadResult = metrics.ResultSuccess
	slog.Info("visit created", "visit_id", visitID, "picker_id", pickerLogValue(input.PickerID), "rating_count", len(input.Ratings), "tag_count", len(input.TagIDs), "photo_count", len(input.Photos))
	http.Redirect(w, r, h.createdVisitURL(r, *visitID), http.StatusSeeOther) //nolint:gosec // G710: redirect target is a server-relative path with a fixed prefix
}

func (h *Handler) EditVisitPage(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid visit ID", http.StatusBadRequest)
		return
	}
	data, err := h.visitEditData(r, id)
	if err != nil {
		h.error(w, "visit edit", err)
		return
	}
	if data.Visit == nil {
		http.NotFound(w, r)
		return
	}
	h.render(w, "visit-edit", data)
}

func (h *Handler) UpdateVisit(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid visit ID", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	uploadResult := metrics.ResultFailure
	defer countPhotoUploads(r, &uploadResult)
	input, err := prepareVisitForm(r)
	if errors.Is(err, errInvalidPicker) {
		http.Error(w, invalidPickerMessage, http.StatusBadRequest)
		return
	}
	if err != nil {
		h.renderVisitEditError(w, r, id, err.Error())
		return
	}
	if input.RestaurantID == nil {
		h.renderVisitEditError(w, r, id, "restaurant is required")
		return
	}
	err = h.store.UpdateVisit(r.Context(), id, input)
	if errors.Is(err, model.ErrUnknownPicker) {
		http.Error(w, invalidPickerMessage, http.StatusBadRequest)
		return
	}
	if err != nil {
		slog.Error("update visit", "visit_id", id, "error", err)
		h.renderVisitEditError(w, r, id, saveVisitFailedMessage)
		return
	}
	uploadResult = metrics.ResultSuccess
	slog.Info("visit updated", "visit_id", id, "picker_id", pickerLogValue(input.PickerID), "rating_count", len(input.Ratings), "tag_count", len(input.TagIDs), "photo_count", len(input.Photos))
	http.Redirect(w, r, h.dinesVisitURL(r, id), http.StatusSeeOther) //nolint:gosec // G710: redirect target is a server-relative path with a fixed prefix
}

func (h *Handler) DeleteVisit(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid visit ID", http.StatusBadRequest)
		return
	}
	if err := h.store.DeleteVisit(r.Context(), id); err != nil {
		h.error(w, "delete visit", err)
		return
	}
	slog.Info("visit deleted", "visit_id", id)
	http.Redirect(w, r, "/dines", http.StatusSeeOther)
}

func (h *Handler) logData(r *http.Request) (ui.LogData, error) {
	people, err := h.store.People(r.Context())
	if err != nil {
		return ui.LogData{}, err
	}
	tags, err := h.store.Tags(r.Context())
	if err != nil {
		return ui.LogData{}, err
	}
	restaurants, err := h.store.Restaurants(r.Context(), "")
	if err != nil {
		return ui.LogData{}, err
	}
	data := ui.LogData{
		LayoutData:  h.layout(r, "Log a Dine"),
		PlaceLookup: ui.PlaceLookup{PlacesConfigured: h.placesConfigured()},
		VisitFields: ui.VisitFields{People: people, Tags: tags, Draft: ui.NewVisitForm()},
		Restaurants: restaurants,
	}
	overlayLogPlace(&data, r.URL.Query())
	return data, h.addWantToTryLogPrefill(r, &data)
}

// countPhotoUploads records the new photos in a parsed dine form as uploads
// with *result once the handler returns, so photos are counted even when
// another field is rejected.
func countPhotoUploads(r *http.Request, result *string) {
	count := 0
	for _, value := range r.PostForm["photo_data_uri"] {
		if strings.TrimSpace(value) != "" {
			count++
		}
	}
	metrics.Uploads(count, *result)
}

// placeConflictMessage tells the user why a dine at a chosen restaurant was
// not saved and how to fix the form.
func placeConflictMessage(conflict *model.PlaceConflictError) string {
	if conflict.Owner != "" {
		return "That Google place is already saved as " + conflict.Owner + ". To log this dine at " + conflict.Restaurant +
			", clear the Google Place ID; to log it at " + conflict.Owner + ", choose " + conflict.Owner + " instead."
	}
	return conflict.Restaurant + " is linked to a different Google place. Clear the Google Place ID to log this dine there."
}

func (h *Handler) renderLogError(w http.ResponseWriter, r *http.Request, message string) {
	data, err := h.logData(r)
	if err != nil {
		h.error(w, "log error data", err)
		return
	}
	data.Draft = visitPostForm(r)
	data.Error = message
	h.render(w, "log", data)
}

func visitPostForm(r *http.Request) ui.VisitForm {
	draft := ui.VisitForm{
		Place:         ui.PlaceFields(r.Form, false),
		VisitedAt:     r.FormValue("visited_at"),
		PickerID:      r.FormValue("picker_id"),
		Notes:         r.FormValue("notes"),
		NewTag:        r.FormValue("new_tag"),
		IsChain:       r.FormValue("is_chain") == "true",
		Ratings:       map[string]string{},
		TagIDs:        map[string]bool{},
		PhotoDataURIs: r.PostForm["photo_data_uri"],
	}
	if strings.TrimSpace(draft.PickerID) == "" {
		draft.PickerID = ui.EverybodyPickerValue
	}
	draft.PriceLevel, _ = strconv.Atoi(r.FormValue("price_level"))
	for key, values := range r.PostForm {
		if id, ok := strings.CutPrefix(key, ratingFieldPrefix); ok && len(values) > 0 {
			draft.Ratings[id] = values[0]
		}
	}
	for _, tagID := range r.PostForm["tag_id"] {
		draft.TagIDs[tagID] = true
	}
	return draft
}

func (h *Handler) visitEditData(r *http.Request, id uuid.UUID) (ui.VisitEditData, error) {
	visit, err := h.store.Visit(r.Context(), id)
	if err != nil {
		return ui.VisitEditData{}, err
	}
	if visit == nil {
		return ui.VisitEditData{}, nil
	}
	people, err := h.store.People(r.Context())
	if err != nil {
		return ui.VisitEditData{}, err
	}
	tags, err := h.store.Tags(r.Context())
	if err != nil {
		return ui.VisitEditData{}, err
	}
	return ui.VisitEditData{
		LayoutData:  h.layout(r, "Edit Dine"),
		VisitFields: ui.VisitFields{Visit: visit, People: people, Tags: tags, Draft: ui.EditVisitForm(visit)},
		DinesURL:    h.dinesVisitURL(r, id),
	}, nil
}

func (h *Handler) renderVisitEditError(w http.ResponseWriter, r *http.Request, id uuid.UUID, message string) {
	data, err := h.visitEditData(r, id)
	if err != nil {
		h.error(w, "visit edit error data", err)
		return
	}
	if data.Visit == nil {
		http.NotFound(w, r)
		return
	}
	overlayVisitEditPostForm(&data, r)
	data.Error = message
	h.render(w, "visit-edit", data)
}

// overlayVisitEditPostForm keeps the user's submitted edits, including photo changes, after a failed save.
func overlayVisitEditPostForm(data *ui.VisitEditData, r *http.Request) {
	data.Draft = visitPostForm(r)

	existing := map[string]model.VisitPhoto{}
	for _, photo := range data.Visit.Photos {
		existing[photo.ID.String()] = photo
	}
	for _, id := range r.PostForm["keep_photo_id"] {
		if photo, ok := existing[id]; ok {
			data.Draft.Photos = append(data.Draft.Photos, photo)
			delete(existing, id)
		}
	}
}
