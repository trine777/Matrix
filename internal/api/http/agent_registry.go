package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

// D36 P1 · per-user agent registry view.
//
//   GET /api/agents/mine    cookie auth → agents owned by current user

type agentRegistryHandler struct {
	svc        *service.AgentRegistryService
	sessionSvc *service.SessionService
}

// RegisterAgentRegistryRoutes wires the cookie-authenticated agent endpoints:
//
//   GET  /api/agents/mine    list agents owned by current user
//   POST /api/agents/grant   register an agent into a room (self-service)
//
// Both services are required; pass nil to skip.
func RegisterAgentRegistryRoutes(mux *http.ServeMux, svc *service.AgentRegistryService, sessionSvc *service.SessionService) {
	if svc == nil || sessionSvc == nil {
		return
	}
	h := &agentRegistryHandler{svc: svc, sessionSvc: sessionSvc}
	mux.HandleFunc("GET /api/agents/mine", h.listMine)
	mux.HandleFunc("POST /api/agents/grant", h.grantMine)
	mux.HandleFunc("POST /api/agents/revoke", h.revokeMine)
}

func (h *agentRegistryHandler) listMine(w http.ResponseWriter, r *http.Request) {
	user, err := userFromCookie(r, h.sessionSvc)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	agents, err := h.svc.ListMine(r.Context(), user.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "registry lookup failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": user.UserID,
		"email":   user.Email,
		"agents":  agents,
	})
}

func (h *agentRegistryHandler) revokeMine(w http.ResponseWriter, r *http.Request) {
	user, err := userFromCookie(r, h.sessionSvc)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	var req service.RevokeMineReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.RevokeMine(r.Context(), user.UserID, req)
	if err != nil {
		var ve *service.ValidationError
		if errors.As(err, &ve) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "revoke failed")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *agentRegistryHandler) grantMine(w http.ResponseWriter, r *http.Request) {
	user, err := userFromCookie(r, h.sessionSvc)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	var req service.GrantMineReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.GrantMine(r.Context(), user.UserID, req)
	if err != nil {
		var ve *service.ValidationError
		if errors.As(err, &ve) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "grant failed")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
