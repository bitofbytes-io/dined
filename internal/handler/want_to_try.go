package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/ui"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const (
	// wantToTrySheetHeader marks a save sent by the save sheet's script, which
	// wants a status rather than a redirect so the page it is on stays put.
	wantToTrySheetHeader = "X-Dined-Want-To-Try-Sheet"
	// invalidSuggesterMessage answers a suggester that is neither Everybody nor one of the people.
	invalidSuggesterMessage    = "Whose idea? must be Everybody or one of the family."
	saveWantToTryFailedMessage = "Could not save this place. Please try again."
)

func (h *Handler) WantToTry(w http.ResponseWriter, r *http.Request) {
	notice, err := h.wantToTryNotice(r)
	if err != nil {
		h.error(w, "want to try notice", err)
		return
	}
	data := ui.WantToTryData{LayoutData: h.layout(r, "Want to Try")}
	data.Notice = notice
	h.renderWantToTry(w, r, http.StatusOK, data)
}

// renderWantToTry shows the list with whatever the caller put in data, such
// as a notice or the error and pasted link of a failed lookup.
func (h *Handler) renderWantToTry(w http.ResponseWriter, r *http.Request, status int, data ui.WantToTryData) {
	items, err := h.store.WantToTry(r.Context())
	if err != nil {
		h.error(w, "want to try", err)
		return
	}
	data.WantToTryItems = items
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
	}
	h.render(w, "want-to-try", data)
}

// wantToTryNotice confirms the save or dine that led back to the list.
func (h *Handler) wantToTryNotice(r *http.Request) (string, error) {
	query := r.URL.Query()
	for _, key := range []string{"logged", "saved"} {
		id, err := uuid.Parse(query.Get(key))
		if err != nil {
			continue
		}
		item, err := h.store.WantToTryItem(r.Context(), id)
		if err != nil || item == nil {
			return "", err
		}
		if key == "logged" && item.DoneAt != nil {
			return "Logged " + item.Restaurant.Name + ". It's off the Want to Try list.", nil
		}
		if key == "saved" && item.DoneAt == nil {
			if item.Restaurant.IsClosed() {
				return "Saved " + item.Restaurant.Name + ". It will appear on Want to Try if it reopens.", nil
			}
			return "Saved " + item.Restaurant.Name + " to Want to Try.", nil
		}
	}
	return "", nil
}

// NewWantToTryPage is the save form for browsers without the save sheet. It
// only reads its query: a pasted link is looked up by LookupWantToTryLink.
func (h *Handler) NewWantToTryPage(w http.ResponseWriter, r *http.Request) {
	h.renderWantToTryForm(w, r, r.URL.Query())
}

// LookupWantToTryLink resolves a pasted Google Maps link and shows the save
// form for its place. It is a POST because the lookup spends Google Places
// quota, which a cross-site navigation must not be able to trigger.
func (h *Handler) LookupWantToTryLink(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	values, ok := h.wantToTryLinkValues(w, r, strings.TrimSpace(r.PostFormValue(mapsLinkParam)))
	if !ok {
		return
	}
	h.renderWantToTryForm(w, r, values)
}

func (h *Handler) renderWantToTryForm(w http.ResponseWriter, r *http.Request, values url.Values) {
	data, ok := h.wantToTryFormData(w, r, values)
	if !ok {
		return
	}
	data.WantToTrySuggester = ui.EverybodyPickerValue
	h.render(w, "want-to-try-new", data)
}

func (h *Handler) SaveWantToTry(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	input, err := wantToTryInput(r.PostForm)
	if errors.Is(err, errInvalidPicker) {
		http.Error(w, invalidSuggesterMessage, http.StatusBadRequest)
		return
	}
	if err == nil {
		err = input.Validate()
	}
	if err != nil {
		h.wantToTrySaveError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := h.store.SaveWantToTry(r.Context(), input)
	if errors.Is(err, model.ErrUnknownPicker) {
		http.Error(w, invalidSuggesterMessage, http.StatusBadRequest)
		return
	}
	if errors.Is(err, model.ErrRestaurantNotFound) {
		http.Error(w, "Restaurant not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, model.ErrAmbiguousRestaurant) {
		h.wantToTrySaveError(w, r, http.StatusConflict, "Several restaurants match. Open the restaurant in Search and save it from there.")
		return
	}
	var placeConflict *model.PlaceConflictError
	if errors.As(err, &placeConflict) {
		slog.Warn("save want to try place conflict", "place_id", input.GooglePlaceID, "error", err)
		message := placeConflict.Restaurant + " is linked to a different Google place."
		if placeConflict.Owner != "" {
			message = "That Google place is already saved as " + placeConflict.Owner + "."
		}
		h.wantToTrySaveError(w, r, http.StatusConflict, message)
		return
	}
	if err != nil {
		slog.Error("save want to try", "error", err)
		h.wantToTrySaveError(w, r, http.StatusInternalServerError, saveWantToTryFailedMessage)
		return
	}
	slog.Info("want to try saved", "want_to_try_id", saved.ID, "suggested_by", pickerLogValue(input.SuggestedByID))
	if r.Header.Get(wantToTrySheetHeader) != "" {
		if saved.Closed {
			w.Header().Set("X-Dined-Restaurant-Closed", "1")
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/want-to-try?saved="+saved.ID.String(), http.StatusSeeOther) //nolint:gosec // G710: redirect target is a server-relative path with a fixed prefix
}

// wantToTrySaveError answers the save sheet with the message alone, and
// shows the save form page again with the message otherwise.
func (h *Handler) wantToTrySaveError(w http.ResponseWriter, r *http.Request, status int, message string) {
	if r.Header.Get(wantToTrySheetHeader) != "" {
		http.Error(w, message, status)
		return
	}
	data, ok := h.wantToTryFormData(w, r, r.PostForm)
	if !ok {
		return
	}
	data.Error = message
	data.WantToTrySuggester = r.PostFormValue("suggested_by")
	data.WantToTryNote = r.PostFormValue("note")
	w.WriteHeader(status)
	h.render(w, "want-to-try-new", data)
}

func (h *Handler) DeleteWantToTry(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "Invalid Want to Try ID", http.StatusBadRequest)
		return
	}
	if err := h.store.DeleteWantToTry(r.Context(), id); err != nil {
		h.error(w, "delete want to try", err)
		return
	}
	slog.Info("want to try removed", "want_to_try_id", id)
	http.Redirect(w, r, "/want-to-try", http.StatusSeeOther)
}

// wantToTryFormData describes the restaurant a save form page names: a saved
// restaurant by ID, or a place by name. It answers the request itself and
// returns false when there is no such restaurant.
func (h *Handler) wantToTryFormData(w http.ResponseWriter, r *http.Request, values url.Values) (ui.WantToTryNewData, bool) {
	form := ui.PlaceFields(values, true)
	people, err := h.store.People(r.Context())
	if err != nil {
		h.error(w, "want to try people", err)
		return ui.WantToTryNewData{}, false
	}
	data := ui.WantToTryNewData{
		WantToTryName:      form.Get("restaurant_name"),
		WantToTryFields:    ui.WantToTryFields{People: people, WantToTryForm: form},
		WantToTryAddress:   form.Get("address"),
		WantToTryCancelURL: localPath(values.Get("return_to"), "/want-to-try"),
	}
	if value := form.Get("restaurant_id"); value != "" {
		id, err := uuid.Parse(value)
		if err != nil {
			http.Error(w, "Invalid restaurant ID", http.StatusBadRequest)
			return ui.WantToTryNewData{}, false
		}
		restaurant, err := h.store.Restaurant(r.Context(), id)
		if err != nil {
			h.error(w, "want to try restaurant", err)
			return ui.WantToTryNewData{}, false
		}
		if restaurant == nil {
			http.NotFound(w, r)
			return ui.WantToTryNewData{}, false
		}
		data.WantToTryName = restaurant.Name
		data.WantToTryAddress = model.ValueOrEmpty(restaurant.Address)
		data.WantToTryForm = url.Values{"restaurant_id": {id.String()}}
	}
	if data.WantToTryName == "" {
		http.Error(w, "restaurant is required", http.StatusBadRequest)
		return ui.WantToTryNewData{}, false
	}
	data.LayoutData = h.layout(r, "Add "+data.WantToTryName+" to Want to Try")
	return data, true
}

func wantToTryInput(form url.Values) (model.WantToTryInput, error) {
	suggestedByID, err := parsePickerID(form.Get("suggested_by"))
	if err != nil {
		return model.WantToTryInput{}, err
	}
	metadata, err := parseGoogleMetadata(form)
	if err != nil {
		return model.WantToTryInput{}, err
	}
	input := model.WantToTryInput{
		RestaurantName: form.Get("restaurant_name"),
		Address:        form.Get("address"),
		City:           form.Get("city"),
		GooglePlaceID:  form.Get("google_place_id"),
		GoogleMetadata: metadata,
		Category:       form.Get("category"),
		SuggestedByID:  suggestedByID,
		Note:           form.Get("note"),
	}
	if value := strings.TrimSpace(form.Get("restaurant_id")); value != "" {
		id, err := uuid.Parse(value)
		if err != nil {
			return model.WantToTryInput{}, errors.New("invalid restaurant")
		}
		input.RestaurantID = &id
	}
	return input, nil
}

// wantToTrySheet marks which places on the page are already on the Want
// to Try list and adds the save sheet. A failed lookup only leaves every
// place offering "+ Want to Try", which saves without harm.
func (h *Handler) wantToTrySheet(r *http.Request) *ui.WantToTrySheetData {
	people, err := h.store.People(r.Context())
	if err != nil {
		slog.Warn("want to try people", "error", err)
	}
	data := &ui.WantToTrySheetData{
		RequestURI:      r.URL.RequestURI(),
		WantToTryFields: ui.WantToTryFields{People: people},
	}
	items, err := h.store.WantToTry(r.Context())
	if err != nil {
		slog.Warn("want to try keys", "error", err)
		return data
	}
	data.WantToTryKeys = make(map[string]bool, 2*len(items))
	for _, item := range items {
		data.WantToTryKeys[item.Restaurant.ID.String()] = true
		if placeID := strings.TrimSpace(model.ValueOrEmpty(item.Restaurant.GooglePlaceID)); placeID != "" {
			data.WantToTryKeys[placeID] = true
		}
	}
	return data
}

// wantToTryCount counts the open Want to Try items for the home teaser,
// which a failed count only hides.
func (h *Handler) wantToTryCount(r *http.Request) int {
	count, err := h.store.CountWantToTry(r.Context())
	if err != nil {
		slog.Warn("want to try count", "error", err)
		return 0
	}
	return count
}

// addWantToTryLogPrefill fills a log form from the open Want to Try item it
// was opened for: the restaurant, and Picked by set to whoever suggested it.
func (h *Handler) addWantToTryLogPrefill(r *http.Request, data *ui.LogData) error {
	id, err := uuid.Parse(strings.TrimSpace(r.FormValue("want_to_try")))
	if err != nil {
		return nil
	}
	item, err := h.store.WantToTryItem(r.Context(), id)
	if err != nil || item == nil || item.DoneAt != nil {
		return err
	}
	data.WantToTryItem = item
	data.Draft.PickerID = ui.EverybodyPickerValue
	if item.SuggestedBy != nil {
		data.Draft.PickerID = item.SuggestedBy.ID.String()
	}
	// A Google place picked on the form (Find on Google) stands in for the
	// item's restaurant, so its details are kept.
	if strings.TrimSpace(r.FormValue("google_place_id")) != "" {
		return nil
	}
	data.Draft.Place = url.Values{
		"restaurant_id": {item.Restaurant.ID.String()}, "restaurant_name": {item.Restaurant.Name},
		"address": {model.ValueOrEmpty(item.Restaurant.Address)}, "city": {model.ValueOrEmpty(item.Restaurant.City)},
		"category": {model.ValueOrEmpty(item.Restaurant.Category)},
	}
	if item.Restaurant.GooglePriceLevel != nil {
		data.Draft.PriceLevel = *item.Restaurant.GooglePriceLevel
	}
	return nil
}

// createdVisitURL is where saving a new dine lands: back on the Want to Try
// list when the dine was logged at the item it was opened from, which is now
// off the list, and on the dine in /dines otherwise (say, when the form was
// switched to another restaurant).
func (h *Handler) createdVisitURL(r *http.Request, visitID uuid.UUID) string {
	if id, err := uuid.Parse(strings.TrimSpace(r.PostFormValue("want_to_try"))); err == nil && h.visitClearedWantToTry(r, visitID, id) {
		return "/want-to-try?logged=" + id.String()
	}
	return h.dinesVisitURL(r, visitID)
}

// visitClearedWantToTry reports whether the visit is at the item's restaurant
// and the item is off the list.
func (h *Handler) visitClearedWantToTry(r *http.Request, visitID, itemID uuid.UUID) bool {
	item, err := h.store.WantToTryItem(r.Context(), itemID)
	if err != nil || item == nil || item.DoneAt == nil {
		if err != nil {
			slog.Warn("want to try after visit", "want_to_try_id", itemID, "error", err)
		}
		return false
	}
	belongs, err := h.store.VisitBelongsToRestaurant(r.Context(), visitID, item.Restaurant.ID)
	if err != nil {
		slog.Warn("visit after want to try", "visit_id", visitID, "error", err)
		return false
	}
	return belongs
}

// localPath returns value when it is a path on this site, else fallback.
// Browsers drop tabs and newlines from URLs and read backslashes as slashes,
// so values with those could still reach another site.
func localPath(value, fallback string) string {
	value = strings.TrimSpace(value)
	unsafe := strings.ContainsFunc(value, func(c rune) bool { return c < 0x20 || c == 0x7f || c == '\\' })
	if unsafe || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return fallback
	}
	return value
}
