package server

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/google/uuid"
)

func TestHomeCTAFitsBothAudiencesAtMobileAndDesktopWidths(t *testing.T) {
	// Use the synthetic memory fixture and real session middleware; no external
	// identity provider, personal photos, or production credentials are needed.
	router, token := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	server := httptest.NewServer(router)
	defer server.Close()
	for _, audience := range []struct {
		name, href, alt string
		authenticated   bool
	}{
		{"logged-out", "/api/auth/google", "Log In", false},
		{"logged-in", "/log", "Log a Dine", true},
	} {
		t.Run(audience.name, func(t *testing.T) {
			browser := newBrowser(t, 45*time.Second)
			if err := chromedp.Do(browser, enableNetwork(), clearBrowserCookies(), chromedp.Navigate(server.URL+"/health")); err != nil {
				t.Fatal(err)
			}
			if audience.authenticated {
				if err := chromedp.Do(browser, setSessionCookie(server.URL, token)); err != nil {
					t.Fatal(err)
				}
			}
			for _, width := range []int64{320, 360, 390, 414, 1024, 1440} {
				t.Run(fmt.Sprint(width), func(t *testing.T) {
					height := int64(844)
					if width == 1440 {
						height = 900
					}
					if err := chromedp.Do(browser,
						setEmulatedMediaFeatures([]*emulation.MediaFeature{{Name: "prefers-reduced-motion", Value: "no-preference"}}),
						chromedp.EmulateViewport(width, height), chromedp.Navigate(server.URL+"/"),
						chromedp.Poll[chromedp.Void](`(()=>{const i=document.querySelector('.special .host');return i && i.complete && i.naturalWidth>0;})()`),
						chromedp.Poll[chromedp.Void](`document.getAnimations().every(a=>a.playState!=="running" || a.effect.getComputedTiming().iterations===Infinity)`),
					); err != nil {
						t.Fatal(err)
					}
					if dir := os.Getenv("DINED_HOME_SCREENSHOT_DIR"); dir != "" {
						if err := os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						data, err := chromedp.Run(browser, chromedp.CaptureScreenshot())
						if err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%d.png", audience.name, width)), data, 0600); err != nil {
							t.Fatal(err)
						}
					}
					var metrics struct {
						SearchWidth float64 `json:"searchWidth"`
						Href        string  `json:"href"`
						Alt         string  `json:"alt"`
						Width       float64 `json:"width"`
						Height      float64 `json:"height"`
						Left        float64 `json:"left"`
						Right       float64 `json:"right"`
						Visible     bool    `json:"visible"`
						Loaded      bool    `json:"loaded"`
						Overflow    bool    `json:"overflow"`
						Overlap     bool    `json:"overlap"`
					}
					if err := chromedp.Do(browser, evalInto(`(()=>{
      const a=document.querySelector('.header-action'), i=document.querySelector('.special .host'), r=a.getBoundingClientRect(), s=getComputedStyle(a);
      return {searchWidth:document.querySelector('.quick-search')?.getBoundingClientRect().width || 0,href:a.getAttribute('href'),alt:a.textContent.trim(),width:r.width,height:r.height,left:r.left,right:r.right,
       visible:s.display!=='none' && s.visibility==='visible' && r.width>0 && r.height>0,
       loaded:i.complete && i.naturalWidth>0,overflow:document.documentElement.scrollWidth>innerWidth,
       overlap:r.left < document.querySelector('.brand').getBoundingClientRect().right};
     })()`, &metrics)); err != nil {
						t.Fatal(err)
					}
					if metrics.Href != audience.href || metrics.Alt != audience.alt {
						t.Errorf("CTA destination/label = %q/%q, want %q/%q", metrics.Href, metrics.Alt, audience.href, audience.alt)
					}
					if !metrics.Visible || !metrics.Loaded {
						t.Fatalf("CTA visible=%v, loaded=%v", metrics.Visible, metrics.Loaded)
					}
					if metrics.Width > 224 || metrics.Height < 44 || metrics.Left < 0 || metrics.Right > float64(width) || metrics.Overflow {
						t.Errorf("CTA does not fit viewport: %+v", metrics)
					}
					if metrics.Overlap {
						t.Error("header action overlaps the diner logo")
					}
					if width >= 861 {
						var evenGaps bool
						if err := chromedp.Do(browser, evalInto(`(()=>{
      const links = [...document.querySelectorAll('.primary-nav a, .header-action')].map(a => a.getBoundingClientRect());
      const gaps = links.slice(1).map((r, i) => r.left - links[i].right);
      // Allow a few pixels for the skew on the action button.
      return Math.min(...gaps) > 0 && Math.max(...gaps) - Math.min(...gaps) < 4;
    })()`, &evenGaps)); err != nil {
							t.Fatal(err)
						}
						if !evenGaps {
							t.Error("desktop links and header action should have equal gaps")
						}
					}
					if audience.authenticated && metrics.SearchWidth < float64(min(width-60, 300)) {
						t.Errorf("search field squeezed to %.1fpx", metrics.SearchWidth)
					}
					// Reach the link with actual keyboard navigation, including on phones
					// where the collapsed menu changes the tab sequence.
					focused := false
					for n := 0; n < 30 && !focused; n++ {
						if err := chromedp.Do(browser, chromedp.KeyEvent(kb.Tab), evalInto(`document.activeElement===document.querySelector('.header-action')`, &focused)); err != nil {
							t.Fatal(err)
						}
					}
					var focusVisible, reduced bool
					if err := chromedp.Do(browser, evalInto(`document.querySelector('.header-action').matches(':focus-visible') && getComputedStyle(document.querySelector('.header-action')).outlineStyle!=='none'`, &focusVisible),
						setEmulatedMediaFeatures([]*emulation.MediaFeature{{Name: "prefers-reduced-motion", Value: "reduce"}}),
						evalInto(`(()=>{const s=getComputedStyle(document.querySelector('.header-action'));return parseFloat(s.animationDuration)<0.01 && s.animationIterationCount==='1';})()`, &reduced),
					); err != nil {
						t.Fatal(err)
					}
					if !focused || !focusVisible {
						t.Error("CTA cannot receive visible keyboard focus")
					}
					if !reduced {
						t.Error("CTA ignores reduced-motion preference")
					}
				})
			}
		})
	}
}

func TestHomeRecentDinesFitInsideMenu(t *testing.T) {
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	now := time.Now()
	longNote := strings.Repeat("Loved the noodles, service, desserts, and the table wanted to come back for another family dinner. ", 18)
	for i, name := range []string{"Very Long Restaurant Name Test One", "Very Long Restaurant Name Test Two", "Very Long Restaurant Name Test Three"} {
		createVisit(t, store, model.VisitInput{
			RestaurantName: name,
			Address:        "123 Long Menu Lane, Raleigh, NC 27601, USA",
			VisitedAt:      now.Add(-time.Duration(i) * time.Hour),
			PickerID:       &people[i%len(people)].ID,
			Notes:          longNote,
			Ratings: map[uuid.UUID]float64{
				people[0].ID: 8,
				people[1].ID: 8.5,
				people[2].ID: 7.5,
				people[3].ID: 9,
			},
			NewTag: "Would Return",
			Photos: []model.VisitPhotoInput{
				{DataURI: testutil.PhotoURI(1)},
				{DataURI: testutil.PhotoURI(2)},
				{DataURI: testutil.PhotoURI(9)},
			},
		})
	}

	router, token := newAuthenticatedTestRouter(t, store)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	browserCtx := newBrowser(t, 20*time.Second)

	var metrics struct {
		VisibleCards   int     `json:"visibleCards"`
		SceneBottom    float64 `json:"sceneBottom"`
		Overflow       bool    `json:"overflow"`
		MaxCardBottom  float64 `json:"maxCardBottom"`
		ActionBottom   float64 `json:"actionBottom"`
		RecentTop      float64 `json:"recentTop"`
		RecentPosition string  `json:"recentPosition"`
	}
	err := chromedp.Do(browserCtx,
		chromedp.EmulateViewport(1440, 900),
		openSignedIn(server.URL, token, "/"),
		chromedp.WaitVisible(css(`.recent .recent-dine`)),
		evalInto(`(() => {
			const scene = document.querySelector(".home").getBoundingClientRect();
			const action = document.querySelector(".special").getBoundingClientRect();
			const recent = document.querySelector(".recent");
			const cards = Array.from(document.querySelectorAll(".recent .recent-dine"))
				.filter((card) => getComputedStyle(card).display !== "none");
			return {
				visibleCards: cards.length,
				sceneBottom: scene.bottom,
				overflow: document.documentElement.scrollWidth > innerWidth,
				maxCardBottom: Math.max(...cards.map((card) => card.getBoundingClientRect().bottom)),
				actionBottom: action.bottom,
				recentTop: recent.getBoundingClientRect().top,
				recentPosition: getComputedStyle(recent).position
			};
		})()`, &metrics),
	)
	if err != nil {
		t.Fatal(err)
	}
	if metrics.VisibleCards != 3 {
		t.Fatalf("visible recent cards = %d, want 3", metrics.VisibleCards)
	}
	if metrics.RecentPosition == "absolute" {
		t.Fatal("recent dines should participate in desktop menu layout, but position is absolute")
	}
	if metrics.RecentTop < metrics.ActionBottom {
		t.Fatalf("recent dines overlap search action: recent top %.1f, action bottom %.1f", metrics.RecentTop, metrics.ActionBottom)
	}
	if metrics.Overflow {
		t.Error("long restaurant names overflow the menu")
	}
	if metrics.MaxCardBottom > metrics.SceneBottom+1 {
		t.Fatalf("recent cards overflow menu: card bottom %.1f, scene bottom %.1f", metrics.MaxCardBottom, metrics.SceneBottom)
	}

	// Just above the stacked layout, the divider must yield to the hint.
	for _, width := range []int64{491, 521, 600, 701} {
		var fits bool
		if err := chromedp.Do(browserCtx,
			chromedp.EmulateViewport(width, 900),
			chromedp.Poll[chromedp.Void](`document.fonts.status === "loaded"`),
			evalInto(`(() => {
				const input = document.querySelector(".recent input[type=search]");
				const style = getComputedStyle(input);
				const ctx = document.createElement("canvas").getContext("2d");
				ctx.font = style.font;
				const padding = parseFloat(style.paddingLeft) + parseFloat(style.paddingRight);
				return input.clientWidth - padding >= ctx.measureText(input.placeholder).width;
			})()`, &fits),
		); err != nil {
			t.Fatal(err)
		}
		if !fits {
			t.Errorf("search hint clipped at %dpx", width)
		}
	}
}

// Check the signed-in pages that have different layouts, including the actual
// narrowest supported phone size. Wait for fonts before measuring the page.
func TestMenuResponsivePages(t *testing.T) {
	store := repository.NewMemoryStore()
	visits, err := store.Visits(t.Context(), 3)
	if err != nil {
		t.Fatal(err)
	}
	router, token := newAuthenticatedTestRouter(t, store)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	browser := newBrowser(t, 60*time.Second)
	restaurant := "/restaurants/" + visits[0].Restaurant.ID.String()
	if err := chromedp.Do(browser, openSignedIn(server.URL, token, "/")); err != nil {
		t.Fatal(err)
	}
	paths := []string{
		"/", "/dines", "/log", "/trophy-case", "/where-to-eat", "/nearby", "/dines?q=Hank",
		restaurant, restaurant + "/edit", "/visits/" + visits[0].ID.String() + "/edit", "/year/" + visits[0].VisitedAt.Format("2006"),
	}
	for _, width := range []int64{390, 1440, 320, 768} {
		for _, path := range paths {
			var overflow string
			if err := chromedp.Do(browser, chromedp.EmulateViewport(width, 900), chromedp.Navigate(server.URL+path),
				chromedp.WaitVisible(css("main")),
				chromedp.Poll[chromedp.Void](`document.fonts.status==='loaded' && [...document.querySelectorAll('img[src]:not([loading=lazy])')].every(i=>i.complete && i.naturalWidth>0)`),
				evalInto(`document.documentElement.scrollWidth > innerWidth ? [...document.querySelectorAll("body *")].filter(el=>el.getBoundingClientRect().right>innerWidth).map(el=>el.className || el.nodeName).join(",") || "page" : ""`, &overflow),
			); err != nil {
				t.Fatalf("%s at %d: %v", path, width, err)
			}
			if overflow != "" {
				t.Errorf("%s at %d overflows: %s", path, width, overflow)
			}
			if dir := os.Getenv("DINED_MENU_SCREENSHOT_DIR"); dir != "" {
				data, err := chromedp.Run(browser, chromedp.FullScreenshot(100))
				if err != nil {
					t.Fatal(err)
				}
				name := strings.NewReplacer("?", "-", "=", "-").Replace(path)
				if name == "/" {
					name = "/home"
				}
				file := fmt.Sprintf("%s-%d.png", strings.ReplaceAll(strings.Trim(name, "/"), "/", "-"), width)
				if err := os.WriteFile(filepath.Join(dir, file), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestMobileMenuAndPicker(t *testing.T) {
	router, token := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	browser := newBrowser(t, 20*time.Second)
	if err := chromedp.Do(browser,
		chromedp.EmulateViewport(390, 844),
		openSignedIn(server.URL, token, "/"),
		chromedp.Click(css(".nav-menu summary")),
		chromedp.Click(css(`.nav-menu a[href="/dines"]`)),
		chromedp.WaitVisible(css(".dines-banner")),
		chromedp.Click(css(".header-action")),
		chromedp.WaitVisible(css(".picker-menu summary")),
		chromedp.Click(css(".picker-menu summary")),
		chromedp.Click(css(".picker-chip:not(.picker-chip-everybody) .chip-name")),
		chromedp.Poll[chromedp.Void](`(() => {
            const chosen = document.querySelector(".picker-chip:not(.picker-chip-everybody) input:checked");
            const summary = document.querySelector(".picker-menu:not([open]) summary .chip-name");
            return !!chosen && summary?.textContent === chosen.parentElement.querySelector(".chip-name").textContent;
        })()`),
	); err != nil {
		t.Fatal(err)
	}
}

func TestDinesFiltersWithoutJavaScript(t *testing.T) {
	router, _ := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	browser := newBrowser(t, 15*time.Second)
	var visible bool
	if err := chromedp.Do(browser, chromedp.EmulateViewport(390, 844),
		chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
			_, err := cdp.Call(ctx, target, emulation.SetScriptExecutionDisabled, emulation.SetScriptExecutionDisabledParams{Value: true})
			return err
		}),
		chromedp.Navigate(server.URL+"/dines"),
		evalInto(`document.querySelector("[data-dines-filter-form] select").getClientRects().length > 0 &&
            !document.querySelector("[data-dines-filter-open]").getClientRects().length &&
            document.documentElement.scrollWidth <= innerWidth`, &visible),
	); err != nil {
		t.Fatal(err)
	}
	if !visible {
		t.Error("expected inline Dines filters in place of the dialog button without JavaScript")
	}
}
