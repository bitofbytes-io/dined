package server

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/chromedp/chromedp"
)

func TestTrophyBannerFitsMascotAndStats(t *testing.T) {
	router, _ := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	browser := newBrowser(t, 30*time.Second)

	for _, width := range []int64{320, 375, 390, 430, 1280} {
		var layout struct {
			Gap      float64
			Overlap  bool
			Overflow bool
		}
		if err := chromedp.Do(browser,
			chromedp.EmulateViewport(width, 844),
			chromedp.Navigate(server.URL+"/trophy-case"),
			chromedp.Poll[chromedp.Void](`document.querySelector(".trophy-title .mascot")?.naturalWidth > 0 && document.fonts.status === "loaded"`),
			evalInto(`(() => {
				const rect = selector => document.querySelector(selector).getBoundingClientRect();
				const banner = rect(".trophy-title");
				const mascot = rect(".trophy-title .mascot");
				const title = rect(".trophy-title h1");
				const stats = rect(".totals");
				return {
					gap: banner.bottom - mascot.bottom,
					overlap: mascot.right > Math.min(title.left, stats.left) || title.bottom > stats.top,
					overflow: mascot.top < banner.top || mascot.left < banner.left ||
						stats.right > banner.right || document.documentElement.scrollWidth > innerWidth
				};
			})()`, &layout),
		); err != nil {
			t.Fatal(err)
		}
		if layout.Gap <= 0 || layout.Overlap || layout.Overflow {
			t.Errorf("Trophy Case at %dpx: %+v", width, layout)
		}
	}
}

func TestBannerRecoversFromFailedFontAndStaleBoostedStylesheet(t *testing.T) {
	router, _ := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	const heroFont = "/static/fonts/lobster-latin-400-normal.woff2"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == heroFont && requests.Add(1) == 1 {
			http.Error(w, "temporary failure", http.StatusServiceUnavailable)
			return
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	browser := newBrowser(t, 20*time.Second)

	// A failed face must recover on the first document, without a reload.
	const dinerLoaded = `[...document.fonts].some(f => f.family === "Diner" && f.status === "loaded")`
	if err := chromedp.Do(browser,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(server.URL+"/"),
		chromedp.WaitReady(css(`head link[rel="preload"][as="font"][crossorigin][href="`+heroFont+`"]`)),
		chromedp.Poll[chromedp.Void](dinerLoaded),
	); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatalf("got %d hero font requests, want one failure and one retry", requests.Load())
	}

	// Simulate a tab opened before the stylesheet version changed. The new
	// page has to update the existing head while preserving boosted navigation.
	const sheet = `document.querySelector('link[rel="stylesheet"]')`
	const staleSheet = sheet + `.href = "/static/styles.css?v=old";`
	const currentSheet = sheet + `.href === window.originalSheet`
	if err := chromedp.Do(browser,
		chromedp.Evaluate[chromedp.Void](`window.originalSheet = `+sheet+`.href;
			document.querySelector(".app-shell").dataset.stylesheet = "/static/styles.css?v=old";`+staleSheet),
		chromedp.Click(css(`.primary-nav a[href="/trophy-case"]`)),
		chromedp.WaitVisible(css(".trophy-title")),
		chromedp.Poll[chromedp.Void](currentSheet),
		chromedp.Poll[chromedp.Void](dinerLoaded),

		// Cached history restores each version of the page and its styles.
		chromedp.NavigateBack(),
		chromedp.WaitVisible(css(".special")),
		chromedp.Poll[chromedp.Void](sheet+`.href.endsWith("?v=old")`),
		chromedp.NavigateForward(),
		chromedp.WaitVisible(css(".trophy-title")),
		chromedp.Poll[chromedp.Void](currentSheet),

		// Back fetches Home again when the history entry has been evicted.
		chromedp.Evaluate[chromedp.Void](`localStorage.removeItem("htmx-history-cache");`+staleSheet),
		chromedp.NavigateBack(),
		chromedp.WaitVisible(css(".special")),
		chromedp.Poll[chromedp.Void](currentSheet),
		chromedp.Poll[chromedp.Void](dinerLoaded),
	); err != nil {
		t.Fatal(err)
	}
}
