package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/placesync"
	"github.com/bitofbytes-io/dined/internal/ui"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (h *Handler) Restaurant(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid restaurant ID", http.StatusBadRequest)
		return
	}
	restaurant, err := h.store.Restaurant(r.Context(), id)
	if err != nil {
		h.error(w, "restaurant", err)
		return
	}
	if restaurant == nil {
		http.NotFound(w, r)
		return
	}
	visits, err := h.store.RestaurantVisits(r.Context(), id)
	if err != nil {
		h.error(w, "restaurant visits", err)
		return
	}
	data := ui.PageData{
		Title:          restaurant.Name,
		Restaurant:     restaurant,
		Visits:         visits,
		ReadOnlyVisits: true,
	}
	h.addWantToTrySheet(r, &data)
	h.render(w, "restaurant", r, data)
}

func (h *Handler) EditRestaurantPage(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid restaurant ID", http.StatusBadRequest)
		return
	}
	search, ok := readPlaceSearch(w, r)
	if !ok {
		return
	}
	data, err := h.restaurantEditData(r, id)
	if err != nil {
		h.error(w, "restaurant edit", err)
		return
	}
	if data.Restaurant == nil {
		http.NotFound(w, r)
		return
	}
	if !data.Restaurant.HasGooglePlace() {
		h.addPlaceSearch(&data, r, search)
	}
	h.render(w, "restaurant-edit", r, data)
}

func (h *Handler) DeleteRestaurant(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid restaurant ID", http.StatusBadRequest)
		return
	}
	deleted, err := h.store.DeleteRestaurantIfUnvisited(r.Context(), id)
	if err != nil {
		h.error(w, "delete restaurant", err)
		return
	}
	if !deleted {
		http.Error(w, "Restaurant has visits and cannot be removed from saved spots", http.StatusConflict)
		return
	}
	slog.Info("restaurant deleted", "restaurant_id", id)
	http.Redirect(w, r, searchRedirect(r.FormValue("q"), r.FormValue("near")), http.StatusSeeOther) //nolint:gosec // G710: redirect target is a server-relative path with a fixed prefix
}

func (h *Handler) UpdateRestaurant(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid restaurant ID", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	returnVisitID, err := h.restaurantReturnVisitID(r, id)
	if err != nil {
		h.error(w, "restaurant return visit", err)
		return
	}
	input, err := h.restaurantInput(r)
	if err != nil {
		h.renderRestaurantEditError(w, r, id, err.Error())
		return
	}
	if err := h.store.UpdateRestaurant(r.Context(), id, input); err != nil {
		slog.Error("update restaurant", "restaurant_id", id, "error", err)
		h.renderRestaurantEditError(w, r, id, "Could not save this restaurant. Please try again.")
		return
	}
	slog.Info("restaurant updated", "restaurant_id", id, "is_chain", input.IsChain, "closed", input.Closed)
	if returnVisitID != "" {
		http.Redirect(w, r, "/visits/"+returnVisitID+"/edit", http.StatusSeeOther) //nolint:gosec // G710: redirect target is a server-relative path with a fixed prefix
		return
	}
	http.Redirect(w, r, "/restaurants/"+id.String(), http.StatusSeeOther) //nolint:gosec // G710: redirect target is a server-relative path with a fixed prefix
}

func (h *Handler) ToggleChain(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid restaurant ID", http.StatusBadRequest)
		return
	}
	isChain := r.FormValue("is_chain") == "true"
	if err := h.store.ToggleChain(r.Context(), id, isChain); err != nil {
		h.error(w, "toggle chain", err)
		return
	}
	slog.Info("restaurant chain flag updated", "restaurant_id", id, "is_chain", isChain)
	http.Redirect(w, r, "/restaurants/"+id.String(), http.StatusSeeOther) //nolint:gosec // G710: redirect target is a server-relative path with a fixed prefix
}

func (h *Handler) RefreshRestaurantGoogle(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid restaurant ID", http.StatusBadRequest)
		return
	}
	restaurant, err := h.store.Restaurant(r.Context(), id)
	if err != nil {
		h.error(w, "restaurant", err)
		return
	}
	if restaurant == nil {
		http.NotFound(w, r)
		return
	}
	returnVisitID, err := h.restaurantReturnVisitID(r, id)
	if err != nil {
		h.error(w, "restaurant google refresh return visit", err)
		return
	}
	if !h.placesConfigured() {
		redirectRestaurantGoogleRefresh(w, r, id, "unconfigured", returnVisitID)
		return
	}
	if restaurant.GooglePlaceID == nil || strings.TrimSpace(*restaurant.GooglePlaceID) == "" {
		redirectRestaurantGoogleRefresh(w, r, id, "missing-place-id", returnVisitID)
		return
	}
	place, err := h.places.Details(r.Context(), *restaurant.GooglePlaceID)
	if err != nil {
		slog.Warn("places details refresh failed", "restaurant_id", id, "place_id", *restaurant.GooglePlaceID, "error", err)
		redirectRestaurantGoogleRefresh(w, r, id, "failed", returnVisitID)
		return
	}
	if place == nil {
		redirectRestaurantGoogleRefresh(w, r, id, "failed", returnVisitID)
		return
	}
	if err := h.store.UpdateRestaurantGoogleMetadata(r.Context(), id, placesync.MetadataFromPlace(*place)); err != nil {
		h.error(w, "refresh restaurant google metadata", err)
		return
	}
	slog.Info("restaurant google metadata refreshed", "restaurant_id", id, "place_id", *restaurant.GooglePlaceID)
	if placesync.SuggestsClosure(*place) && !restaurant.IsClosed() {
		redirectRestaurantGoogleRefresh(w, r, id, "closed", returnVisitID)
		return
	}
	redirectRestaurantGoogleRefresh(w, r, id, "updated", returnVisitID)
}

// LinkRestaurantGoogle links a restaurant that has no Google place to the one
// chosen on its edit page, taking the place's details as Google has them.
func (h *Handler) LinkRestaurantGoogle(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid restaurant ID", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	restaurant, err := h.store.Restaurant(r.Context(), id)
	if err != nil {
		h.error(w, "restaurant", err)
		return
	}
	if restaurant == nil {
		http.NotFound(w, r)
		return
	}
	returnVisitID, err := h.restaurantReturnVisitID(r, id)
	if err != nil {
		h.error(w, "restaurant google link return visit", err)
		return
	}
	placeID := strings.TrimSpace(r.FormValue("google_place_id"))
	if placeID == "" {
		http.Error(w, "Google place is required", http.StatusBadRequest)
		return
	}
	if !h.placesConfigured() {
		redirectRestaurantGoogleRefresh(w, r, id, "unconfigured", returnVisitID)
		return
	}
	if restaurant.HasGooglePlace() && *restaurant.GooglePlaceID != placeID {
		redirectRestaurantGoogleRefresh(w, r, id, "already-linked", returnVisitID)
		return
	}
	place, err := h.places.Details(r.Context(), placeID)
	if err != nil || place == nil {
		slog.Warn("places details link failed", "restaurant_id", id, "place_id", placeID, "error", err)
		redirectRestaurantGoogleRefresh(w, r, id, "link-failed", returnVisitID)
		return
	}
	// Google may answer with a different ID than the one asked for (IDs can be
	// refreshed), so the ownership check and the link use the returned one.
	if returned := strings.TrimSpace(place.ID); returned != "" {
		placeID = returned
	}
	if restaurant.HasGooglePlace() && *restaurant.GooglePlaceID != placeID {
		redirectRestaurantGoogleRefresh(w, r, id, "already-linked", returnVisitID)
		return
	}
	err = h.store.LinkRestaurantGooglePlace(r.Context(), id, placesync.LinkFromPlace(placeID, *place))
	var conflict *model.PlaceConflictError
	switch {
	case errors.As(err, &conflict) && conflict.Owner != "":
		slog.Warn("restaurant google link place conflict", "restaurant_id", id, "place_id", placeID, "error", err)
		h.renderRestaurantEditError(w, r, id, "That Google place is already saved as "+conflict.Owner+".")
		return
	case errors.As(err, &conflict):
		redirectRestaurantGoogleRefresh(w, r, id, "already-linked", returnVisitID)
		return
	case errors.Is(err, model.ErrRestaurantNotFound):
		http.NotFound(w, r)
		return
	case err != nil:
		h.error(w, "link restaurant google place", err)
		return
	}
	slog.Info("restaurant linked to google place", "restaurant_id", id, "place_id", placeID)
	if placesync.SuggestsClosure(*place) && !restaurant.IsClosed() {
		redirectRestaurantGoogleRefresh(w, r, id, "closed", returnVisitID)
		return
	}
	redirectRestaurantGoogleRefresh(w, r, id, "linked", returnVisitID)
}

func redirectRestaurantGoogleRefresh(w http.ResponseWriter, r *http.Request, id uuid.UUID, status string, returnVisitID string) {
	query := url.Values{"google_refresh": {status}}
	if returnVisitID != "" {
		query.Set("return_visit_id", returnVisitID)
	}
	http.Redirect(w, r, "/restaurants/"+id.String()+"/edit?"+query.Encode(), http.StatusSeeOther)
}

func googleRefreshNotice(status string) string {
	switch status {
	case "updated":
		return "Google info refreshed"
	case "closed":
		return "Google info refreshed. Google reports this place as permanently closed; check Permanently closed and save to hide it from the spinner."
	case "failed":
		return "Google info refresh failed"
	case "linked":
		return "Linked to Google place"
	case "link-failed":
		return "Could not link that Google place. Please try again."
	case "already-linked":
		return "This restaurant is already linked to a Google place"
	case "missing-place-id":
		return "No Google Place ID saved for this restaurant"
	case "unconfigured":
		return "Google Places is not configured"
	default:
		return ""
	}
}

func (h *Handler) restaurantInput(r *http.Request) (model.RestaurantInput, error) {
	googleRating, err := optionalFloat(r.FormValue("google_rating"), "Google rating")
	if err != nil {
		return model.RestaurantInput{}, err
	}
	googlePriceLevel, err := optionalInt(r.FormValue("google_price_level"), "Google price level")
	if err != nil {
		return model.RestaurantInput{}, err
	}
	input := model.RestaurantInput{
		Name:             r.FormValue("restaurant_name"),
		Address:          r.FormValue("address"),
		City:             r.FormValue("city"),
		Phone:            r.FormValue("phone"),
		Website:          r.FormValue("website"),
		GoogleRating:     googleRating,
		GooglePriceLevel: googlePriceLevel,
		Category:         r.FormValue("category"),
		IsChain:          r.FormValue("is_chain") == "true",
		Closed:           r.FormValue("closed") == "true",
	}
	if err := input.Validate(); err != nil {
		return model.RestaurantInput{}, err
	}
	return input, nil
}

func (h *Handler) restaurantEditData(r *http.Request, id uuid.UUID) (ui.PageData, error) {
	restaurant, err := h.store.Restaurant(r.Context(), id)
	if err != nil {
		return ui.PageData{}, err
	}
	if restaurant == nil {
		return ui.PageData{}, nil
	}
	returnVisitID, err := h.restaurantReturnVisitID(r, id)
	if err != nil {
		return ui.PageData{}, err
	}
	data := ui.PageData{
		Title:            "Edit " + restaurant.Name,
		Restaurant:       restaurant,
		Notice:           googleRefreshNotice(r.URL.Query().Get("google_refresh")),
		ReturnVisitID:    returnVisitID,
		PlacesConfigured: h.placesConfigured(),
	}
	if !restaurant.HasGooglePlace() {
		// The "Link to Google place" search starts from what we know of the restaurant.
		data.PlaceQuery, data.PlaceNear = restaurant.Name, valueOrEmpty(restaurant.City)
	}
	return data, nil
}

func (h *Handler) restaurantReturnVisitID(r *http.Request, restaurantID uuid.UUID) (string, error) {
	return h.validRestaurantReturnVisitID(r, restaurantID, r.FormValue("return_visit_id"))
}

func (h *Handler) validRestaurantReturnVisitID(r *http.Request, restaurantID uuid.UUID, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	visitID, err := uuid.Parse(value)
	if err != nil {
		return "", nil
	}
	visit, err := h.store.Visit(r.Context(), visitID)
	if err != nil {
		return "", err
	}
	if visit == nil || visit.Restaurant.ID != restaurantID {
		return "", nil
	}
	return visitID.String(), nil
}

func (h *Handler) renderRestaurantEditError(w http.ResponseWriter, r *http.Request, id uuid.UUID, message string) {
	data, err := h.restaurantEditData(r, id)
	if err != nil {
		h.error(w, "restaurant edit error data", err)
		return
	}
	if data.Restaurant == nil {
		http.NotFound(w, r)
		return
	}
	data.Error = message
	h.render(w, "restaurant-edit", r, data)
}

func (h *Handler) searchResults(r *http.Request, restaurants []model.Restaurant) ([]ui.RestaurantResult, error) {
	ids := make([]uuid.UUID, len(restaurants))
	for i, restaurant := range restaurants {
		ids[i] = restaurant.ID
	}
	visitsByRestaurant, err := h.store.RestaurantVisitSummaries(r.Context(), ids)
	if err != nil {
		return nil, err
	}
	results := make([]ui.RestaurantResult, 0, len(restaurants))
	for _, restaurant := range restaurants {
		results = append(results, restaurantResult(restaurant, visitsByRestaurant[restaurant.ID]))
	}
	return results, nil
}

func restaurantResult(restaurant model.Restaurant, visits []model.Visit) ui.RestaurantResult {
	result := ui.RestaurantResult{Restaurant: restaurant}
	tagNames := map[string]model.Tag{}
	var ratingSum float64
	var ratingCount int
	for _, visit := range visits {
		result.VisitCount++
		if result.LatestVisit == nil || visit.VisitedAt.After(result.LatestVisit.VisitedAt) {
			visitCopy := visit
			result.LatestVisit = &visitCopy
		}
		if visit.CountsInAggregates() {
			for _, rating := range visit.Ratings {
				ratingSum += rating.Score
				ratingCount++
			}
		}
		for _, tag := range visit.Tags {
			tagNames[strings.ToLower(tag.Name)] = tag
		}
	}
	if ratingCount > 0 {
		result.AverageRating = ratingSum / float64(ratingCount)
		result.HasAverage = true
	}
	for _, tag := range tagNames {
		result.Tags = append(result.Tags, tag)
	}
	sort.Slice(result.Tags, func(i, j int) bool { return result.Tags[i].Name < result.Tags[j].Name })
	return result
}
