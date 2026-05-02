package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

// L1 product · /api/me/agents — user-owned agent CRUD + actions feed.
//
//   POST   /api/me/agents                  create + return secret (once)
//   GET    /api/me/agents                  list mine
//   PATCH  /api/me/agents/{agent_id}       rename / change role / system_prompt
//   DELETE /api/me/agents/{agent_id}       delete (also drops the secret)
//   GET    /api/me/agent-pending-actions   AgentSecret auth → todo for daemon
//
// pending-actions is the bridge for the self-hosted plugin daemon:
// poll → for each action, invoke Claude Code with the agent's
// system_prompt + session context → speak / vote.

type myAgentHandler struct {
	svc         *service.MyAgentService
	sessionSvc  *service.SessionService
	authSvc     *service.AuthService         // optional; enables Authorization: Bearer <Matrix JWT> path
	svcTokenSvc *service.ServiceTokenService // optional; enables Bearer svc_xxx + X-On-Behalf-Of (trusted proxy)
}

// RegisterMyAgentRoutes wires the cookie-authenticated agent endpoints
// plus the AgentSecret-authenticated pending-actions feed.
// svc + sessionSvc are required; authSvc + svcTokenSvc are optional —
// when non-nil they enable Bearer paths (Matrix JWT or service token +
// on-behalf-of) for cross-domain integrations.
func RegisterMyAgentRoutes(mux *http.ServeMux, svc *service.MyAgentService, sessionSvc *service.SessionService, authSvc *service.AuthService, svcTokenSvc *service.ServiceTokenService) {
	if svc == nil || sessionSvc == nil {
		return
	}
	h := &myAgentHandler{svc: svc, sessionSvc: sessionSvc, authSvc: authSvc, svcTokenSvc: svcTokenSvc}
	mux.HandleFunc("POST /api/me/agents", h.create)
	mux.HandleFunc("GET /api/me/agents", h.list)
	mux.HandleFunc("PATCH /api/me/agents/{agent_id}", h.update)
	mux.HandleFunc("DELETE /api/me/agents/{agent_id}", h.delete)
	mux.HandleFunc("GET /api/me/agent-pending-actions", h.pendingActions)
}

func (h *myAgentHandler) create(w http.ResponseWriter, r *http.Request) {
	user, err := userFromAuth(r, h.sessionSvc, h.authSvc, h.svcTokenSvc)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	var req service.CreateAgentReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.CreateAgent(r.Context(), user.UserID, req)
	if err != nil {
		writeMyAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *myAgentHandler) list(w http.ResponseWriter, r *http.Request) {
	user, err := userFromAuth(r, h.sessionSvc, h.authSvc, h.svcTokenSvc)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	agents, err := h.svc.ListAgents(r.Context(), user.UserID)
	if err != nil {
		writeMyAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agents": agents,
	})
}

func (h *myAgentHandler) update(w http.ResponseWriter, r *http.Request) {
	user, err := userFromAuth(r, h.sessionSvc, h.authSvc, h.svcTokenSvc)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	agentID := r.PathValue("agent_id")
	if agentID == "" {
		writeError(w, http.StatusBadRequest, "agent_id required")
		return
	}
	var req service.UpdateAgentReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	info, err := h.svc.UpdateAgent(r.Context(), user.UserID, agentID, req)
	if err != nil {
		writeMyAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (h *myAgentHandler) delete(w http.ResponseWriter, r *http.Request) {
	user, err := userFromAuth(r, h.sessionSvc, h.authSvc, h.svcTokenSvc)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	agentID := r.PathValue("agent_id")
	if agentID == "" {
		writeError(w, http.StatusBadRequest, "agent_id required")
		return
	}
	if err := h.svc.DeleteAgent(r.Context(), user.UserID, agentID); err != nil {
		writeMyAgentError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pendingActions reads the agent identity from `Authorization: AgentSecret <raw>`
// (NOT cookie — the daemon owns this credential, the user logged-in
// session does not), then returns the agent's todo feed. Empty list
// means "nothing to do, sleep and re-poll".
func (h *myAgentHandler) pendingActions(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	const prefix = "AgentSecret "
	if len(auth) < len(prefix) || auth[:len(prefix)] != prefix {
		writeError(w, http.StatusUnauthorized, "Authorization: AgentSecret <secret> required")
		return
	}
	raw := auth[len(prefix):]
	agent, err := h.svc.IntrospectSecret(r.Context(), raw)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid AgentSecret")
		return
	}
	actions, err := h.svc.PendingActions(r.Context(), agent)
	if err != nil {
		writeMyAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_id":      agent.AgentID,
		"display_name":  agent.DisplayName,
		"seat_role":     agent.DefaultSeatRole,
		"system_prompt": agent.SystemPrompt,
		"actions":       actions,
	})
}

func writeMyAgentError(w http.ResponseWriter, err error) {
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if errors.Is(err, service.ErrUnauthorized) {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	if errors.Is(err, service.ErrForbidden) {
		writeError(w, http.StatusForbidden, "not your agent")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusNotFound, "agent not found")
		return
	}
	writeError(w, http.StatusInternalServerError, "internal error")
}
