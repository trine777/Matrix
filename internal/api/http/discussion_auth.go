package http

import (
	"net/http"
	"strings"

	"github.com/windborneos/matrix/internal/service"
)

// callerContext bundles whatever the resolver could extract from the
// request. At most one of (agent, user, service) is non-nil; legacy=true
// is set instead when we fell through to the X-Caller-ID / X-Agent-ID
// raw header path (no validated identity).
type callerContext struct {
	callerID string                    // effective identity string (agent_id, user_id, or legacy header)
	agent    *service.AgentInfo        // non-nil when AgentSecret resolved
	user     *service.UserInfo         // non-nil when cookie session OR Bearer JWT resolved
	service  *service.ServiceTokenInfo // non-nil when Bearer svc_xxx + X-On-Behalf-Of resolved
	legacy   bool                      // true when only X-Caller-ID / X-Agent-ID was available
}

// resolveCaller picks the strongest available identity in this priority:
//
//  1. Authorization: AgentSecret mas_xxx        — plugin daemon (PR #53)
//  2. Authorization: Bearer svc_xxx +           — service token (trusted proxy
//     X-On-Behalf-Of: <user_id>                   like FYD; PR #56)
//  3. Authorization: Bearer <Matrix JWT>        — shell app or browser
//                                                  post /api/auth/login
//                                                  or /api/auth/google-exchange
//  4. matrix_session cookie                     — same-domain browser
//  5. X-Caller-ID  (deprecated)                 — legacy scripts; deprecation hdr
//  6. X-Agent-ID   (deprecated)                 — legacy seat holders; deprecation hdr
//
// Returns nil when no path produced an identity. The handler is then
// responsible for emitting 401. The first match short-circuits — we
// don't try to mix paths so the caller can't confuse the server about
// who they are. An invalid AgentSecret OR Bearer header rejects 401
// immediately rather than silently falling through (would let an
// attacker probe via smuggled headers).
//
// Service-token branch checks the on-behalf-of value against the
// service's pre-registered caller_pattern (regex). A mismatch is 403,
// not 401, since the token itself was valid.
func (h *discussionHandler) resolveCaller(w http.ResponseWriter, r *http.Request) *callerContext {
	auth := r.Header.Get("Authorization")
	// 1. AgentSecret.
	if h.agentSvc != nil && strings.HasPrefix(auth, "AgentSecret ") {
		raw := strings.TrimSpace(strings.TrimPrefix(auth, "AgentSecret "))
		if a, err := h.agentSvc.IntrospectSecret(r.Context(), raw); err == nil {
			return &callerContext{callerID: a.AgentID, agent: a}
		}
		writeError(w, http.StatusUnauthorized, "invalid AgentSecret")
		return nil
	}
	// 2 & 3. Bearer — could be service token (svc_xxx) or Matrix JWT.
	if strings.HasPrefix(auth, "Bearer ") {
		raw := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		// 2. Service token (trusted proxy) — checked first because the
		//    svc_ prefix is a cheap discriminator.
		if h.svcTokenSvc != nil && service.IsServiceToken(raw) {
			st, err := h.svcTokenSvc.VerifyRaw(r.Context(), raw)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "invalid service token")
				return nil
			}
			onBehalf := strings.TrimSpace(r.Header.Get("X-On-Behalf-Of"))
			if onBehalf == "" {
				writeError(w, http.StatusUnauthorized,
					"X-On-Behalf-Of required when using a service token")
				return nil
			}
			if !st.MatchesCaller(onBehalf) {
				writeError(w, http.StatusForbidden,
					"X-On-Behalf-Of value does not match service caller_pattern")
				return nil
			}
			return &callerContext{callerID: onBehalf, service: st}
		}
		// 3. Matrix JWT (user-issued).
		if h.authSvc != nil {
			if claims, err := h.authSvc.ParseJWT(raw); err == nil {
				return &callerContext{
					callerID: claims.UserID,
					user:     &service.UserInfo{UserID: claims.UserID, Email: claims.Email},
				}
			}
		}
		writeError(w, http.StatusUnauthorized, "invalid Bearer token")
		return nil
	}
	// 4. Cookie session.
	if h.sessionSvc != nil {
		if u, err := userFromCookie(r, h.sessionSvc); err == nil && u != nil {
			return &callerContext{callerID: u.UserID, user: u}
		}
	}
	// 5 & 6. Legacy headers — emit deprecation hint so plugin authors notice.
	if id := r.Header.Get("X-Caller-ID"); id != "" {
		w.Header().Set("X-Deprecation", "X-Caller-ID is legacy; switch to AgentSecret, Bearer, or cookie")
		return &callerContext{callerID: id, legacy: true}
	}
	if id := r.Header.Get("X-Agent-ID"); id != "" {
		w.Header().Set("X-Deprecation", "X-Agent-ID is legacy; switch to AgentSecret, Bearer, or cookie")
		return &callerContext{callerID: id, legacy: true}
	}
	return nil
}
