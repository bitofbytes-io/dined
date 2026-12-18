package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/bitofbytes-io/dined/internal/middleware"
	"github.com/bitofbytes-io/dined/internal/repository"
)

func TestRouterWantToTryListOffersMapsLinkForm(t *testing.T) {
	router, token := newAuthenticatedTestRouter(t, repository.NewMemoryStore())

	body := getWithSession(router, token, "/want-to-try").Body.String()

	for _, want := range []string{`method="post" action="/want-to-try/link"`, `name="maps_url"`, "Add from a Google Maps link"} {
		if !strings.Contains(body, want) {
			t.Fatalf("list missing %q:\n%s", want, body)
		}
	}
}

func TestRouterWantToTryMapsLinkLookupOrigins(t *testing.T) {
	router, token := newAuthenticatedTestRouter(t, repository.NewMemoryStore())
	const link = "https://maps.app.goo.gl/abc123"
	for _, tc := range []struct {
		name, header, value string
		status              int
	}{
		{"cross-site", "Sec-Fetch-Site", "cross-site", http.StatusForbidden},
		{"foreign origin", "Origin", "https://evil.example", http.StatusForbidden},
		{"no origin headers", "", "", http.StatusServiceUnavailable},
		{"same origin", "Origin", "http://example.com", http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := newFormRequest("/want-to-try/link", url.Values{"maps_url": {link}})
			req.AddCookie(&http.Cookie{Name: middleware.CookieName, Value: token})
			if tc.header != "" {
				req.Header.Set(tc.header, tc.value)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if tc.status == http.StatusForbidden {
				return
			}
			// Allowed requests reach the handler. Without a Places key it returns the form.
			if got := rec.Result().Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
				t.Fatalf("Content-Type = %q, want HTML", got)
			}
			body := rec.Body.String()
			if !strings.Contains(body, "Google Places is not configured") || !strings.Contains(body, `value="`+link+`"`) {
				t.Fatalf("want the error and the pasted link back in the form:\n%s", body)
			}
		})
	}
}
