package handler

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bitofbytes-io/dined/internal/auth"
	"github.com/bitofbytes-io/dined/internal/metrics"
	"github.com/bitofbytes-io/dined/internal/middleware"
)

const (
	oauthStateCookieName = "dined_oauth_state"
	oauthStateCookieTTL  = 10 * time.Minute
)

type googleAuthenticator interface {
	AuthURL(state string) string
	Exchange(ctx context.Context, code string) (*auth.GoogleClaims, error)
	IsAllowed(claims *auth.GoogleClaims) bool
}

type oauthStatePayload struct {
	State    string `json:"s"`
	Redirect string `json:"r,omitempty"`
}

func (h *Handler) StartGoogleLogin(w http.ResponseWriter, r *http.Request) {
	state, err := auth.GenerateState()
	if err != nil {
		slog.Error("generate oauth state", "error", err)
		http.Error(w, "Unable to start login", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure follows SECURE_COOKIES so local HTTP development works
		Name:     oauthStateCookieName,
		Value:    state,
		Path:     "/api/auth",
		HttpOnly: true,
		Secure:   h.cfg.SecureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(oauthStateCookieTTL.Seconds()),
	})

	payload := oauthStatePayload{State: state}
	if redirect := r.URL.Query().Get("redirect"); isSafeRedirectPath(redirect) {
		payload.Redirect = redirect
	}

	stateJSON, _ := json.Marshal(payload)
	encodedState := base64.RawURLEncoding.EncodeToString(stateJSON)
	slog.Info("oauth login started", "redirect_to", payload.Redirect)
	http.Redirect(w, r, h.googleAuth.AuthURL(encodedState), http.StatusTemporaryRedirect)
}

func (h *Handler) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	stateCookie, err := r.Cookie(oauthStateCookieName)
	if err != nil || stateCookie.Value == "" {
		slog.Info("oauth callback rejected", "reason", "missing_state_cookie")
		h.redirectLoginError(w, r, "Session expired. Please try again.")
		return
	}

	redirect := "/"
	stateParam := r.URL.Query().Get("state")
	stateBytes, err := base64.RawURLEncoding.DecodeString(stateParam)
	if err != nil {
		slog.Info("oauth callback rejected", "reason", "invalid_state_encoding")
		h.redirectLoginError(w, r, "Invalid login state. Please try again.")
		return
	}

	var payload oauthStatePayload
	if err := json.Unmarshal(stateBytes, &payload); err != nil {
		slog.Info("oauth callback rejected", "reason", "invalid_state_payload")
		h.redirectLoginError(w, r, "Invalid login state. Please try again.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(payload.State), []byte(stateCookie.Value)) != 1 {
		slog.Info("oauth callback rejected", "reason", "state_mismatch")
		h.redirectLoginError(w, r, "Invalid login state. Please try again.")
		return
	}
	if isSafeRedirectPath(payload.Redirect) {
		redirect = payload.Redirect
	}

	clearOAuthStateCookie(w, h.cfg.SecureCookies)

	if errParam := r.URL.Query().Get("error"); errParam != "" {
		message := r.URL.Query().Get("error_description")
		if message == "" {
			message = "Google login was not completed."
		}
		slog.Warn("oauth provider error", "error", errParam)
		h.redirectLoginError(w, r, message)
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		slog.Info("oauth callback rejected", "reason", "missing_code")
		h.redirectLoginError(w, r, "Google did not return an authorization code.")
		return
	}

	claims, err := h.googleAuth.Exchange(r.Context(), code)
	if err != nil {
		slog.Error("oauth exchange", "error", err)
		h.redirectLoginError(w, r, "Failed to complete Google login.")
		return
	}
	if !claims.EmailVerified {
		slog.Warn("oauth email not verified", "email", claims.Email)
		h.refuseLogin(w, r, "Please verify your Google email address before logging in.")
		return
	}
	if !h.googleAuth.IsAllowed(claims) {
		slog.Warn("oauth email not allowed", "email", claims.Email)
		h.refuseLogin(w, r, "That Google account is not allowed to access Dined.")
		return
	}

	user, err := h.authService.CreateOrUpdateUser(r.Context(), claims)
	if err != nil {
		slog.Error("oauth user", "error", err)
		h.redirectLoginError(w, r, "Failed to create your Dined session.")
		return
	}

	token, err := h.authService.CreateSession(r.Context(), user.ID, r.UserAgent(), clientIPFromRequest(r))
	if err != nil {
		slog.Error("oauth session", "error", err)
		h.redirectLoginError(w, r, "Failed to create your Dined session.")
		return
	}

	middleware.SetSessionCookie(w, token, h.cfg.SecureCookies, h.cfg.AuthSessionTTL)
	slog.Info("oauth login successful", "user_id", user.ID, "email", user.Email, "redirect_to", redirect)
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// redirectLoginError counts a failed OAuth callback and returns to the login
// page with message.
func (h *Handler) redirectLoginError(w http.ResponseWriter, r *http.Request, message string) {
	metrics.OAuthFailure(metrics.ProviderGoogle)
	redirectToLogin(w, r, message)
}

// refuseLogin counts a sign-in refused for an account Google authenticated,
// and returns to the login page with message.
func (h *Handler) refuseLogin(w http.ResponseWriter, r *http.Request, message string) {
	metrics.LoginFailure()
	redirectToLogin(w, r, message)
}

func redirectToLogin(w http.ResponseWriter, r *http.Request, message string) {
	target := "/login?message=" + url.QueryEscape(message)
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func googleLoginPath(redirect string) string {
	target := "/api/auth/google"
	if isSafeRedirectPath(redirect) {
		target += "?redirect=" + url.QueryEscape(redirect)
	}
	return target
}

func isSafeRedirectPath(target string) bool {
	if containsUnsafeRedirectCharacters(target) {
		return false
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.Opaque != "" || parsed.User != nil {
		return false
	}
	// Browsers treat backslashes as slashes. Check the decoded path as well as
	// the original URL so an encoded authority cannot become an external redirect.
	if !strings.HasPrefix(parsed.Path, "/") || strings.HasPrefix(parsed.Path, "//") {
		return false
	}
	decoded, err := url.PathUnescape(target)
	return err == nil && !containsUnsafeRedirectCharacters(decoded)
}

func containsUnsafeRedirectCharacters(value string) bool {
	return strings.ContainsFunc(value, func(r rune) bool {
		return r == '\\' || r < 0x20 || r == 0x7f
	})
}

func clearOAuthStateCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure follows SECURE_COOKIES so local HTTP development works
		Name:     oauthStateCookieName,
		Value:    "",
		Path:     "/api/auth",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

func clientIPFromRequest(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
