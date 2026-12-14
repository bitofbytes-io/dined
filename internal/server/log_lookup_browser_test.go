package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/bitofbytes-io/dined/internal/ui"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func logLookupBrowser(t *testing.T) (context.Context, *repository.MemoryStore, []model.Person) {
	t.Helper()
	return logLookupBrowserWithResult(t, nil)
}

// logLookupBrowserWithResult opens the log form in a signed-in headless Chrome.
// A result fixture uses the real log template and submits to the real lookup route.
func logLookupBrowserWithResult(t *testing.T, result *places.Place) (context.Context, *repository.MemoryStore, []model.Person) {
	t.Helper()
	chromePath := chromeExecutableForTest()
	if chromePath == "" {
		t.Skip("Chrome or Chromium executable not found")
	}
	t.Chdir(filepath.Join("..", ".."))

	store := repository.NewMemoryStore()
	people, err := store.People(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	router, token := newAuthenticatedTestRouterWithPlaces(t, store, places.NewClient("test-key"))
	logPath := "/log"
	if result != nil {
		logPath = "/log-result-fixture"
		mux := http.NewServeMux()
		mux.Handle("/", router)
		mux.HandleFunc("GET "+logPath, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if err := ui.Render(w, "log", ui.PageData{
				Authenticated:    true,
				People:           people,
				PlacesConfigured: true,
				PlaceQuery:       "ramen",
				Places:           []places.Place{*result},
			}); err != nil {
				t.Error(err)
			}
		})
		router = mux
	}
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	options := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chromePath),
		chromedp.Headless,
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.DisableGPU,
		chromedp.Flag("disable-dev-shm-usage", true),
	)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), options...)
	t.Cleanup(cancelAlloc)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx, chromedp.WithLogf(func(string, ...any) {}))
	t.Cleanup(cancelBrowser)
	browserCtx, cancelTimeout := context.WithTimeout(browserCtx, 20*time.Second)
	t.Cleanup(cancelTimeout)

	if err := chromedp.Do(browserCtx,
		enableNetwork(),
		chromedp.Navigate(server.URL+"/health"),
		setSessionCookie(server.URL, token),
		chromedp.Navigate(server.URL+logPath),
		chromedp.WaitVisible(css(`[data-log-form]`)),
	); err != nil {
		t.Fatal(err)
	}
	return browserCtx, store, people
}

// Enter in a dine field saves the dine; it must not press Search Google, which
// comes first on the page.
func TestLogEnterInDineFieldSavesTheDine(t *testing.T) {
	browserCtx, store, people := logLookupBrowser(t)
	seeded, err := store.Visits(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}

	var pathname string
	err = chromedp.Do(browserCtx,
		chromedp.SetValue(css(`input[name="rating_`+people[0].ID.String()+`"]`), "7"),
		chromedp.SendKeys(css(`input[name="restaurant_name"]`), "Entered Name"+kb.Enter),
		chromedp.Poll[chromedp.Void](`location.pathname !== "/log"`),
		evalInto(`location.pathname`, &pathname),
	)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasSuffix(pathname, "/log/lookup") {
		t.Fatalf("Enter in a dine field ran a lookup: %s", pathname)
	}
	visits, err := store.Visits(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(visits) != len(seeded)+1 {
		t.Fatalf("Enter saved %d visits, want %d", len(visits), len(seeded)+1)
	}
	var saved bool
	for _, visit := range visits {
		if visit.Restaurant.Name == "Entered Name" {
			saved = true
		}
	}
	if !saved {
		t.Fatal("Enter in a dine field did not save the typed restaurant")
	}
}

// Search Google and Use link look a place up; neither may save the dine in
// progress, even when the draft is complete enough to save.
func TestLogLookupButtonsDoNotSaveTheDraft(t *testing.T) {
	browserCtx, store, people := logLookupBrowser(t)
	storeCtx := context.Background()
	seeded, err := store.Visits(storeCtx, 100)
	if err != nil {
		t.Fatal(err)
	}

	const tooLong = "That Google search is too long"
	const notMapsLink = "look like a Google Maps link"
	const status = `#find-on-google [role="status"]`
	const flash = `.flash[role="alert"]`
	var linkStatus, searchFlash, draft, pathname string
	err = chromedp.Do(browserCtx,
		// A draft that Save Dine would accept.
		chromedp.SetValue(css(`input[name="restaurant_name"]`), "Typed Name"),
		chromedp.SetValue(css(`textarea[name="notes"]`), "Keep me"),
		chromedp.SetValue(css(`input[name="rating_`+people[0].ID.String()+`"]`), "7"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector("#find-on-google details").open = true`),
		// An overlong search name must not block Use link.
		chromedp.SetValue(css(`input[name="place_q"]`), strings.Repeat("a", 161)),
		chromedp.SetValue(css(`input[name="maps_url"]`), "https://example.com/maps/place/x"),
		chromedp.Click(css(`button[name="lookup"][value="link"]`)),
		chromedp.WaitVisible(css(status)),
		resultInto(chromedp.TextContent(css(status)), &linkStatus),
		// Search Google shows its own error instead of failing silently. The link
		// lookup left only the link in the form, so enter the name again.
		chromedp.Evaluate[chromedp.Void](`document.querySelector("#find-on-google details").open = true`),
		chromedp.SetValue(css(`input[name="place_q"]`), strings.Repeat("a", 161)),
		chromedp.Click(css(`button[name="lookup"][value="search"]`)),
		chromedp.WaitVisible(css(flash)),
		resultInto(chromedp.TextContent(css(flash)), &searchFlash),
		evalInto(`document.querySelector('textarea[name="notes"]').value + "|" + document.querySelector('input[name="restaurant_name"]').value`, &draft),
		evalInto(`location.pathname`, &pathname),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(linkStatus, notMapsLink) {
		t.Fatalf("Use link answered %q, want the not-a-Maps-link message", linkStatus)
	}
	if !strings.Contains(searchFlash, tooLong) {
		t.Fatalf("Search Google answered %q, want the too-long message", searchFlash)
	}
	if draft != "Keep me|Typed Name" {
		t.Fatalf("draft after lookups = %q, want notes and restaurant kept", draft)
	}
	if strings.HasPrefix(pathname, "/dines") {
		t.Fatalf("a lookup navigated to %s", pathname)
	}
	visits, err := store.Visits(storeCtx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(visits) != len(seeded) {
		t.Fatalf("a lookup saved the dine: %d visits, want %d", len(visits), len(seeded))
	}
}

func TestLogComposingEnterDoesNotStartLookup(t *testing.T) {
	browserCtx, _, _ := logLookupBrowser(t)
	var result struct {
		ComposingEnterIgnored  bool `json:"composingEnterIgnored"`
		PlainEnterStartsLookup bool `json:"plainEnterStartsLookup"`
	}
	if err := chromedp.Do(browserCtx, evalInto(`(() => {
		const field = document.querySelector('input[name="place_q"]');
		const button = document.querySelector('button[name="lookup"][value="search"]');
		let clicks = 0;
		button.addEventListener("click", event => {
			event.preventDefault();
			clicks++;
		});
		const dispatchEnter = isComposing => field.dispatchEvent(new KeyboardEvent("keydown", {
			key: "Enter", isComposing, bubbles: true, cancelable: true,
		}));
		const composingEnterIgnored = dispatchEnter(true) && clicks === 0;
		clicks = 0;
		const plainEnterStartsLookup = !dispatchEnter(false) && clicks === 1;
		return {composingEnterIgnored, plainEnterStartsLookup};
	})()`, &result)); err != nil {
		t.Fatal(err)
	}
	if !result.ComposingEnterIgnored {
		t.Error("composing Enter was canceled or clicked Search Google")
	}
	if !result.PlainEnterStartsLookup {
		t.Error("non-composing Enter did not cancel the keydown and click Search Google once")
	}
}

func TestLogUseThisPlaceKeepsTheDraft(t *testing.T) {
	place := places.Place{
		ID:          "ramen-1",
		DisplayName: places.Name{Text: "Bull City Ramen"},
		Address:     "12 Bull St, Durham, NC",
	}
	browserCtx, _, people := logLookupBrowserWithResult(t, &place)
	rating := "rating_" + people[0].ID.String()
	var fields map[string]string
	if err := chromedp.Do(browserCtx,
		chromedp.SetValue(css(`input[name="restaurant_name"]`), "Typed Name"),
		chromedp.SetValue(css(`textarea[name="notes"]`), "Keep me"),
		chromedp.SetValue(css(`input[name="`+rating+`"]`), "8.5"),
		chromedp.Click(css(`#find-on-google .place-row button`)),
		chromedp.WaitVisible(css(`#log-form .place-source`)),
		evalInto(`Object.fromEntries(new FormData(document.getElementById("log-form")))`, &fields),
	); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"restaurant_name": place.DisplayName.Text,
		"address":         place.Address,
		"google_place_id": place.ID,
		"notes":           "Keep me",
		rating:            "8.5",
	} {
		if got := fields[name]; got != want {
			t.Errorf("log form %s = %q, want %q", name, got, want)
		}
	}
}
