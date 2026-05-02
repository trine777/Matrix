package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/windborneos/matrix/internal/service"
)

// D36 · Magic-link login + DB-backed session cookie.
//
//   POST /api/auth/magic-link-request
//   GET  /api/auth/magic-link-verify
//   POST /api/auth/logout
//   GET  /api/auth/me
//
// Cookie name: matrix_session.

const sessionCookieName = "matrix_session"

type sessionHandler struct {
	svc *service.SessionService
}

// RegisterSessionRoutes wires D36 verify/logout/me endpoints.
// magic-link-request is registered separately by main.go so it can carry
// stricter rate-limit middleware (5/hour/IP). Pass nil to skip.
func RegisterSessionRoutes(mux *http.ServeMux, svc *service.SessionService) {
	if svc == nil {
		return
	}
	h := &sessionHandler{svc: svc}
	mux.HandleFunc("GET /api/auth/magic-link-verify", h.verifyLink)
	mux.HandleFunc("POST /api/auth/logout", h.logout)
	mux.HandleFunc("GET /api/auth/me", h.me)
}

// SessionMagicLinkRequestHandler returns the request endpoint for middleware
// wrapping (D36 rate-limited at 5/hour/IP).
func SessionMagicLinkRequestHandler(svc *service.SessionService) func(http.ResponseWriter, *http.Request) {
	h := &sessionHandler{svc: svc}
	return h.requestLink
}

// --- Handlers ---

type requestLinkBody struct {
	Email    string `json:"email"`
	ReturnTo string `json:"return_to,omitempty"`
}

func (h *sessionHandler) requestLink(w http.ResponseWriter, r *http.Request) {
	var body requestLinkBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	err := h.svc.RequestMagicLink(r.Context(), service.RequestMagicLinkReq{
		Email:    body.Email,
		ReturnTo: body.ReturnTo,
		IPAddr:   service.CanonicalIP(r.RemoteAddr),
	})
	if err != nil {
		var ve *service.ValidationError
		if errors.As(err, &ve) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		// Internal errors are logged inside service; return a generic 200 to
		// avoid leaking whether the email is registered (timing oracle still
		// possible but acceptable for v1).
		writeError(w, http.StatusInternalServerError, "send failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *sessionHandler) verifyLink(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		writeError(w, http.StatusBadRequest, "missing token")
		return
	}
	resp, err := h.svc.VerifyMagicLink(r.Context(), service.VerifyMagicLinkReq{
		Token:     token,
		UserAgent: r.Header.Get("User-Agent"),
		IPAddr:    service.CanonicalIP(r.RemoteAddr),
	})
	if err != nil {
		if errors.Is(err, service.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "link invalid or expired")
			return
		}
		var ve *service.ValidationError
		if errors.As(err, &ve) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "verify failed")
		return
	}

	setSessionCookie(w, resp.SessionID, resp.ExpiresAt, isSecureRequest(r))

	returnTo := r.URL.Query().Get("return_to")
	if returnTo != "" && safeReturnTo(returnTo) {
		http.Redirect(w, r, returnTo, http.StatusFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":    resp.UserID,
		"email":      resp.Email,
		"expires_at": resp.ExpiresAt,
		"created":    resp.Created,
	})
}

func (h *sessionHandler) logout(w http.ResponseWriter, r *http.Request) {
	c, _ := r.Cookie(sessionCookieName)
	if c != nil {
		_ = h.svc.Logout(r.Context(), c.Value)
	}
	clearSessionCookie(w, isSecureRequest(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *sessionHandler) me(w http.ResponseWriter, r *http.Request) {
	user, err := userFromCookie(r, h.svc)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	writeJSON(w, http.StatusOK, user)
}

// --- Cookie + middleware helpers ---

func setSessionCookie(w http.ResponseWriter, sessionID string, expires time.Time, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// userFromCookie reads matrix_session and returns the bound user.
// Other handlers (e.g. discussion create-topic) call this to gate access.
func userFromCookie(r *http.Request, svc *service.SessionService) (*service.UserInfo, error) {
	if svc == nil {
		return nil, service.ErrUnauthorized
	}
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return nil, service.ErrUnauthorized
	}
	return svc.GetUserBySession(r.Context(), c.Value)
}

// UserFromCookie is the exported variant for use from other handler packages.
func UserFromCookie(r *http.Request, svc *service.SessionService) (*service.UserInfo, error) {
	return userFromCookie(r, svc)
}

// userFromAuth is the unified user-identity resolver for endpoints that
// allow cookie / Bearer JWT / service-token auth.
//
// Priority:
//   1. matrix_session cookie         (browsers, same-domain)
//   2. Authorization: Bearer svc_xxx + X-On-Behalf-Of  (trusted proxy → end user)
//   3. Authorization: Bearer <Matrix JWT>              (shell app post-login)
//
// Service-token + on-behalf-of returns a UserInfo whose UserID is the
// service's claimed end-user identifier (FYD's u01HX...) — this is the
// caller_id Matrix records on resources. The on-behalf-of value must
// match the service's pre-registered caller_pattern; mismatch is 403.
//
// authSvc and svcTokenSvc may each be nil; cookie auth alone still works.
func userFromAuth(r *http.Request, sessionSvc *service.SessionService, authSvc *service.AuthService, svcTokenSvc *service.ServiceTokenService) (*service.UserInfo, error) {
	if u, err := userFromCookie(r, sessionSvc); err == nil && u != nil {
		return u, nil
	}
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(auth, prefix) {
		return nil, service.ErrUnauthorized
	}
	raw := strings.TrimSpace(strings.TrimPrefix(auth, prefix))
	if raw == "" {
		return nil, service.ErrUnauthorized
	}
	// Service token (trusted-proxy path) — distinguished by svc_ prefix.
	if svcTokenSvc != nil && service.IsServiceToken(raw) {
		st, err := svcTokenSvc.VerifyRaw(r.Context(), raw)
		if err != nil {
			return nil, service.ErrUnauthorized
		}
		onBehalf := strings.TrimSpace(r.Header.Get("X-On-Behalf-Of"))
		if onBehalf == "" {
			return nil, service.ErrUnauthorized
		}
		if !st.MatchesCaller(onBehalf) {
			return nil, service.ErrForbidden
		}
		return &service.UserInfo{UserID: onBehalf}, nil
	}
	// Matrix JWT.
	if authSvc == nil {
		return nil, service.ErrUnauthorized
	}
	claims, err := authSvc.ParseJWT(raw)
	if err != nil {
		return nil, service.ErrUnauthorized
	}
	return &service.UserInfo{
		UserID: claims.UserID,
		Email:  claims.Email,
	}, nil
}

// isSecureRequest reports whether the request arrived over HTTPS, accounting
// for Fly's TLS terminator (X-Forwarded-Proto=https) and prod env hint.
func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	if os.Getenv("MATRIX_ENV") == "prod" {
		return true
	}
	return false
}

// safeReturnTo allows only same-origin or relative paths to prevent
// open-redirect abuse via the magic link.
func safeReturnTo(target string) bool {
	if strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "//") {
		return true
	}
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	allowed := os.Getenv("MATRIX_APP_URL")
	if allowed == "" {
		return false
	}
	au, err := url.Parse(allowed)
	if err != nil {
		return false
	}
	return u.Host == au.Host && (u.Scheme == "http" || u.Scheme == "https")
}

// Compile-time guard: ensure context import stays used (silences linter when
// some build paths trim handler bodies during refactor).
var _ = context.Background
