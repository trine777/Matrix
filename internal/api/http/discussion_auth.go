package http

import (
	"net/http"
	"strings"

	"github.com/windborneos/matrix/internal/service"
)

// callerContext bundles whatever the resolver could extract from the
// request. Exactly one of (agent, user) is non-nil unless we fell through
// to the legacy header path, in which case both are nil and legacy=true.
type callerContext struct {
	callerID string             // effective identity string (agent_id, user_id, or legacy header)
	agent    *service.AgentInfo // non-nil when AgentSecret resolved
	user     *service.UserInfo  // non-nil when cookie session resolved
	legacy   bool               // true when only X-Caller-ID / X-Agent-ID was available
}

// resolveCaller picks the strongest available identity in this priority:
//
//  1. Authorization: AgentSecret <raw>  — plugin daemon bound to a user-owned agent
//  2. matrix_session cookie             — human user via browser / curl
//  3. X-Caller-ID  (deprecated)         — legacy scripts; sets X-Deprecation header
//  4. X-Agent-ID   (deprecated)         — legacy seat holder; sets X-Deprecation header
//
// Returns nil when no path produced an identity. The handler is then
// responsible for emitting 401.
//
// "Strongest" means: agent secret > cookie > raw header. The first
// match short-circuits — we don't try to mix paths so the caller can't
// confuse the server about who they are.
func (h *discussionHandler) resolveCaller(w http.ResponseWriter, r *http.Request) *callerContext {
	// 1. AgentSecret
	if h.agentSvc != nil {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "AgentSecret ") {
			raw := strings.TrimSpace(strings.TrimPrefix(auth, "AgentSecret "))
			if a, err := h.agentSvc.IntrospectSecret(r.Context(), raw); err == nil {
				return &callerContext{callerID: a.AgentID, agent: a}
			}
			// An invalid AgentSecret is an explicit assertion of identity
			// that failed; don't silently fall through to legacy headers
			// (would let an attacker probe agent IDs via header smuggling).
			writeError(w, http.StatusUnauthorized, "invalid AgentSecret")
			return nil
		}
	}
	// 2. Cookie session.
	if h.sessionSvc != nil {
		if u, err := userFromCookie(r, h.sessionSvc); err == nil && u != nil {
			return &callerContext{callerID: u.UserID, user: u}
		}
	}
	// 3 & 4. Legacy headers — emit deprecation hint so plugin authors notice.
	if id := r.Header.Get("X-Caller-ID"); id != "" {
		w.Header().Set("X-Deprecation", "X-Caller-ID is legacy; switch to AgentSecret or cookie")
		return &callerContext{callerID: id, legacy: true}
	}
	if id := r.Header.Get("X-Agent-ID"); id != "" {
		w.Header().Set("X-Deprecation", "X-Agent-ID is legacy; switch to AgentSecret or cookie")
		return &callerContext{callerID: id, legacy: true}
	}
	return nil
}
