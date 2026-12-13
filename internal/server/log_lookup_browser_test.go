package server

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/places"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/chromedp/chromedp"
)

// Search Google and Use link look a place up; neither may save the dine in
// progress, even when the draft is complete enough to save.
func TestLogLookupButtonsDoNotSaveTheDraft(t *testing.T) {
	chromePath := chromeExecutableForTest()
	if chromePath == "" {
		t.Skip("Chrome or Chromium executable not found")
	}
	t.Chdir(filepath.Join("..", ".."))

	storeCtx := context.Background()
	store := repository.NewMemoryStore()
	people, err := store.People(storeCtx)
	if err != nil {
		t.Fatal(err)
	}

	seeded, err := store.Visits(storeCtx, 100)
	if err != nil {
		t.Fatal(err)
	}

	// The key is never used: both lookups below are rejected before Google is called.
	router, token := newAuthenticatedTestRouterWithPlaces(t, store, places.NewClient("test-key"))
	server := httptest.NewServer(router)
	defer server.Close()

	options := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chromePath),
		chromedp.Headless,
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.DisableGPU,
		chromedp.Flag("disable-dev-shm-usage", true),
	)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), options...)
	defer cancelAlloc()
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx, chromedp.WithLogf(func(string, ...any) {}))
	defer cancelBrowser()
	browserCtx, cancelTimeout := context.WithTimeout(browserCtx, 20*time.Second)
	defer cancelTimeout()

	const tooLong = "That Google search is too long"
	const notMapsLink = "look like a Google Maps link"
	const status = `#find-on-google [role="status"]`
	const flash = `.flash[role="alert"]`
	var linkStatus, searchFlash, draft, pathname string
	err = chromedp.Do(browserCtx,
		enableNetwork(),
		chromedp.Navigate(server.URL+"/health"),
		setSessionCookie(server.URL, token),
		chromedp.Navigate(server.URL+"/log"),
		chromedp.WaitVisible(css(`[data-log-form]`)),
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
