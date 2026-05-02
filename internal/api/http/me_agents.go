package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

// L1 product · /api/me/agents — user-owned agent CRUD.
//
//   POST   /api/me/agents              create + return secret (once)
//   GET    /api/me/agents              list mine
//   PATCH  /api/me/agents/{agent_id}   rename / change default seat role
//   DELETE /api/me/agents/{agent_id}   delete (also drops the secret)

type myAgentHandler struct {
	svc        *service.MyAgentService
	sessionSvc *service.SessionService
}

// RegisterMyAgentRoutes wires the cookie-authenticated agent endpoints.
// Both services are required; pass nil to skip wiring (e.g. in tests
// without sessions).
func RegisterMyAgentRoutes(mux *http.ServeMux, svc *service.MyAgentService, sessionSvc *service.SessionService) {
	if svc == nil || sessionSvc == nil {
		return
	}
	h := &myAgentHandler{svc: svc, sessionSvc: sessionSvc}
	mux.HandleFunc("POST /api/me/agents", h.create)
	mux.HandleFunc("GET /api/me/agents", h.list)
	mux.HandleFunc("PATCH /api/me/agents/{agent_id}", h.update)
	mux.HandleFunc("DELETE /api/me/agents/{agent_id}", h.delete)
}

func (h *myAgentHandler) create(w http.ResponseWriter, r *http.Request) {
	user, err := userFromCookie(r, h.sessionSvc)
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
	user, err := userFromCookie(r, h.sessionSvc)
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
	user, err := userFromCookie(r, h.sessionSvc)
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
	user, err := userFromCookie(r, h.sessionSvc)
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
