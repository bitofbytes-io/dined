package handler

import (
	"log/slog"
	"net/http"

	"github.com/bitofbytes-io/dined/internal/middleware"
	"github.com/bitofbytes-io/dined/internal/ui"
)

func (h *Handler) LoginPage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	data := ui.LoginData{LayoutData: h.layout(r, "Login"), GoogleLoginPath: googleLoginPath(query.Get("redirect"))}
	data.Error = query.Get("message")
	h.render(w, "login", data)
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	slog.Info("login requested", "provider", "google")
	http.Redirect(w, r, googleLoginPath(r.FormValue("redirect")), http.StatusSeeOther) //nolint:gosec // G710: redirect target is a server-relative path with a fixed prefix
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	hadSession := false
	if cookie, err := r.Cookie(middleware.CookieName); err == nil && cookie.Value != "" && h.authService != nil {
		hadSession = true
		if err := h.authService.DeleteSession(r.Context(), cookie.Value); err != nil {
			slog.Error("delete session", "error", err)
		}
	}
	middleware.ClearSessionCookie(w, h.cfg.SecureCookies)
	slog.Info("logout", "had_session", hadSession)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
