package server

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/middleware"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

func css(selector string) chromedp.CSS {
	return chromedp.CSS(selector)
}

func enableNetwork() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, network.Enable, network.EnableParams{})
		return err
	})
}

func clearBrowserCookies() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, network.ClearBrowserCookies, cdp.Empty{})
		return err
	})
}

func setSessionCookie(pageURL, token string) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, network.SetCookie, network.SetCookieParams{
			Name:  middleware.CookieName,
			Value: token,
			URL:   pageURL,
			Path:  "/",
		})
		return err
	})
}

func setEmulatedMediaFeatures(features []*emulation.MediaFeature) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
			Features: features,
		})
		return err
	})
}

// resultInto runs an action and stores its value. chromedp v0.22 actions
// return their result, and Do only sequences actions that return nothing.
func resultInto[T any](action chromedp.Action[T], dest *T) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		value, err := action(ctx, target)
		if err != nil {
			return err
		}
		*dest = value
		return nil
	})
}

func evalInto[T any](expression string, dest *T) chromedp.Action[chromedp.Void] {
	return resultInto(chromedp.Evaluate[T](expression), dest)
}

// newBrowser opens a headless Chrome for one test, closing it when the test
// ends, and serves static files such as app.js from the repository root. The
// test skips when no Chrome executable is found.
func newBrowser(t *testing.T, timeout time.Duration) context.Context {
	t.Helper()
	chromePath := chromeExecutableForTest()
	if chromePath == "" {
		t.Skip("Chrome or Chromium executable not found")
	}
	t.Chdir(filepath.Join("..", ".."))

	options := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chromePath),
		chromedp.Headless,
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.DisableGPU,
		chromedp.Flag("disable-dev-shm-usage", true),
	)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, options...)
	t.Cleanup(cancelAlloc)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx, chromedp.WithLogf(func(string, ...any) {}))
	t.Cleanup(cancelBrowser)
	// The first Do owns Chrome's lifetime. Bound startup and tab attachment
	// with a timer we can stop before the page interaction timeout starts.
	startup := time.AfterFunc(45*time.Second, cancel)
	err := chromedp.Do(browserCtx)
	if !startup.Stop() {
		t.Fatal("Chrome did not finish starting and attaching to a tab within 45s")
	}
	if err != nil {
		t.Fatal(err)
	}
	browserCtx, cancelTimeout := context.WithTimeout(browserCtx, timeout)
	t.Cleanup(cancelTimeout)
	return browserCtx
}

func chromeExecutableForTest() string {
	if path := os.Getenv("CHROME_BIN"); isExecutable(path) {
		return path
	}
	if path := os.Getenv("CHROMIUM_BIN"); isExecutable(path) {
		return path
	}

	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = append(candidates,
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing",
		)
	case "linux":
		candidates = append(candidates,
			"/usr/bin/google-chrome",
			"/usr/bin/google-chrome-stable",
			"/usr/bin/chromium",
			"/usr/bin/chromium-browser",
		)
	}
	for _, candidate := range candidates {
		if isExecutable(candidate) {
			return candidate
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".cache", "puppeteer", "chrome", "*", "chrome-*", "Google Chrome for Testing.app", "Contents", "MacOS", "Google Chrome for Testing"))
	sort.Strings(matches)
	for i := len(matches) - 1; i >= 0; i-- {
		if isExecutable(matches[i]) {
			return matches[i]
		}
	}
	return ""
}

func isExecutable(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}

func openSignedIn(base, token, path string) chromedp.Action[chromedp.Void] {
	return chromedp.Steps(
		enableNetwork(),
		chromedp.Navigate(base+"/health"),
		setSessionCookie(base, token),
		chromedp.Navigate(base+path),
	)
}
