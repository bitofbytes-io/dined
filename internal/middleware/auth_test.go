package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/auth"
)

func TestAuthAllowsSessionCookie(t *testing.T) {
	authService, token := testAuthServiceWithSession(t)
	req := httptest.NewRequest(http.MethodPost, "/visits", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	rec := httptest.NewRecorder()
	called := false
	Auth(authService, false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	})).ServeHTTP(rec, req)
	if !called {
		t.Fatal("handler was not called")
	}
}

func TestAuthRejectsSessionRemovedFromAllowlist(t *testing.T) {
	repo := auth.NewMemoryRepository()
	loginService := auth.NewService(repo, time.Hour, nil)
	user, err := loginService.CreateOrUpdateUser(t.Context(), &auth.GoogleClaims{Sub: "google-user-id", Email: "removed@example.com", EmailVerified: true})
	if err != nil {
		t.Fatal(err)
	}
	token, err := loginService.CreateSession(t.Context(), user.ID, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	authService := auth.NewService(repo, time.Hour, auth.NewAllowlist([]string{"family@example.com"}, nil).Allowed)

	req := httptest.NewRequest(http.MethodGet, "/log", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	rec := httptest.NewRecorder()
	Auth(authService, false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler should not be called for a user removed from the allowlist")
	})).ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/login") {
		t.Fatalf("status = %d, location = %q, want redirect to login", rec.Code, rec.Header().Get("Location"))
	}
	cleared := false
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == CookieName && cookie.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("session cookie was not cleared")
	}
}

func TestLoggerEmitsDebugAccessLog(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previous)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	Logger(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(rec, req)

	logs := buf.String()
	if !strings.Contains(logs, "http request") {
		t.Fatalf("log output = %q, want request log", logs)
	}
	if !strings.Contains(logs, "path=/health") {
		t.Fatalf("log output = %q, want path", logs)
	}
	if !strings.Contains(logs, "status=204") {
		t.Fatalf("log output = %q, want status", logs)
	}
	if !strings.Contains(logs, "level=DEBUG") {
		t.Fatalf("log output = %q, want debug level", logs)
	}
}

func TestLoggerElevatesClientAndServerErrors(t *testing.T) {
	tests := []struct {
		name  string
		code  int
		level string
	}{
		{name: "client error", code: http.StatusNotFound, level: "level=WARN"},
		{name: "server error", code: http.StatusInternalServerError, level: "level=ERROR"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
			defer slog.SetDefault(previous)

			req := httptest.NewRequest(http.MethodGet, "/missing", nil)
			rec := httptest.NewRecorder()

			Logger(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.code)
			})).ServeHTTP(rec, req)

			if logs := buf.String(); !strings.Contains(logs, tt.level) {
				t.Fatalf("log output = %q, want %s", logs, tt.level)
			}
		})
	}
}

func testAuthServiceWithSession(t *testing.T) (*auth.Service, string) {
	t.Helper()
	authService := auth.NewService(auth.NewMemoryRepository(), time.Hour, nil)
	user, err := authService.CreateOrUpdateUser(t.Context(), &auth.GoogleClaims{
		Sub:           "google-user-id",
		Email:         "family@example.com",
		EmailVerified: true,
		Name:          "Family",
	})
	if err != nil {
		t.Fatal(err)
	}
	token, err := authService.CreateSession(t.Context(), user.ID, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return authService, token
}
