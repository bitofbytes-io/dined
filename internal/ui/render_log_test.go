package ui

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/apptime"
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/google/uuid"
)

func TestRenderDefaultsNowLocalToEasternTime(t *testing.T) {
	before := apptime.FormatDatetimeLocal(time.Now())
	rendered := renderPage(t, "log", LogData{VisitFields: VisitFields{Draft: NewVisitForm()}})
	after := apptime.FormatDatetimeLocal(time.Now())

	if !strings.Contains(rendered, `value="`+before+`"`) && !strings.Contains(rendered, `value="`+after+`"`) {
		t.Fatalf("rendered HTML did not include Eastern datetime-local default %q or %q:\n%s", before, after, rendered)
	}
	if strings.Contains(rendered, "data-default-local-now") {
		t.Fatalf("rendered HTML still includes browser-local datetime override hook:\n%s", rendered)
	}
}

func TestRenderLogCarriesGoogleMetadataPrefill(t *testing.T) {
	rendered := renderPage(t, "log", LogData{VisitFields: VisitFields{
		Draft: VisitForm{Place: url.Values{
			"phone": {"919-555-0100"}, "website": {"https://example.com"},
			"google_rating": {"4.7"}, "google_price_level": {"3"},
			"latitude": {"35.779600"}, "longitude": {"-78.638200"},
		}},
	}})
	requireFragments(t, rendered,
		`name="phone" value="919-555-0100"`,
		`name="website" value="https://example.com"`,
		`name="google_rating" value="4.7"`,
		`name="google_price_level" value="3"`,
		`name="latitude" value="35.779600"`,
		`name="longitude" value="-78.638200"`,
	)
}

func TestRenderLogIncludesMappedCategoryOptions(t *testing.T) {
	requireFragments(t, renderPage(t, "log", LogData{}), ">Other</option>")
	for _, category := range places.Categories() {
		t.Run(category, func(t *testing.T) {
			draft := VisitForm{Place: url.Values{"category": {category}}}
			rendered := renderPage(t, "log", LogData{VisitFields: VisitFields{Draft: draft}})
			requireFragments(t, rendered, `<option selected>`+category+`</option>`)
		})
	}
}

func TestRenderLogShowsRatingRequirementWhenNoRating(t *testing.T) {
	rendered := renderPage(t, "log", LogData{VisitFields: VisitFields{People: []model.Person{{ID: uuid.New(), Name: "Daniel"}}}})
	requireFragments(t, rendered, "At least one rating is required before saving.")
	if strings.Contains(rendered, `data-rating-message aria-live="polite" hidden`) {
		t.Fatalf("rendered log hid rating requirement without a rating:\n%s", rendered)
	}
}

func TestRenderLogIncludesPhotoUploadAndPrefilledPhotos(t *testing.T) {
	rendered := renderPage(t, "log", LogData{VisitFields: VisitFields{
		Draft: VisitForm{PhotoDataURIs: []string{testPhotoDataURI}},
	}})
	requireFragments(t, rendered,
		`data-photo-uploader data-photo-limit="4" data-photo-max-bytes="512000"`,
		`Food, fun, memories. Up to 4.`,
		`name="photo_data_uri" value="`+strings.ReplaceAll(testPhotoDataURI, "+", "&#43;")+`"`,
		`type="file" accept="image/*" multiple data-photo-input`,
		`id="photo-preview-modal"`,
		`<script type="module" src="/static/app.js"></script>`,
	)
	addIndex := strings.Index(rendered, `data-photo-add`)
	photoIndex := strings.Index(rendered, `name="photo_data_uri" value="`+strings.ReplaceAll(testPhotoDataURI, "+", "&#43;")+`"`)
	if addIndex < 0 || photoIndex < 0 || addIndex > photoIndex {
		t.Fatalf("rendered log should place add-photo tile before photo thumbnails:\n%s", rendered)
	}
}
