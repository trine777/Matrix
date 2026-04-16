package http

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type discussionHandler struct {
	svc *service.DiscussionService
}

// RegisterDiscussionRoutes registers the Discussion Room API endpoints.
func RegisterDiscussionRoutes(mux *http.ServeMux, svc *service.DiscussionService) {
	h := &discussionHandler{svc: svc}
	mux.HandleFunc("POST /api/discussion/create-topic", h.createTopic)
	mux.HandleFunc("POST /api/discussion/confirm-topic", h.confirmTopic)
	mux.HandleFunc("POST /api/discussion/join-seat", h.joinSeat)
	mux.HandleFunc("POST /api/discussion/speak", h.speak)
	mux.HandleFunc("POST /api/discussion/advance-phase", h.advancePhase)
	mux.HandleFunc("POST /api/discussion/submit-confirmation", h.submitConfirmation)
	mux.HandleFunc("POST /api/discussion/owner-action", h.ownerAction)
	mux.HandleFunc("POST /api/discussion/resolve", h.resolve)
	mux.HandleFunc("GET /api/discussion/get-session", h.getSession)
	mux.HandleFunc("GET /api/discussion/list-topics", h.listTopics)
}

// callerID extracts the caller identity from request headers.
// Human: X-Caller-ID, Agent: X-Agent-ID.
func callerID(r *http.Request) string {
	if id := r.Header.Get("X-Caller-ID"); id != "" {
		return id
	}
	return r.Header.Get("X-Agent-ID")
}

func (h *discussionHandler) createTopic(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID or X-Agent-ID")
		return
	}
	var req service.CreateTopicReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.CreateTopic(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) confirmTopic(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	var req service.ConfirmTopicReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.ConfirmTopic(r.Context(), req)
	if err != nil {
		slog.Error("confirm-topic failed", "error", err, "topic_id", req.TopicID)
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) joinSeat(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID or X-Agent-ID")
		return
	}
	var req service.JoinSeatReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.AgentID = caller
	if r.Header.Get("X-Caller-ID") != "" {
		req.CallerType = "human"
	} else {
		req.CallerType = "agent"
	}
	resp, err := h.svc.JoinSeat(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) speak(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	var req service.SpeakReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.Speak(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) advancePhase(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	var req service.AdvancePhaseReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.AdvancePhase(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) submitConfirmation(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	var req service.SubmitConfirmationReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.SubmitConfirmation(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) ownerAction(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	var req service.OwnerActionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.OwnerAction(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) getSession(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id query param required")
		return
	}
	resp, err := h.svc.GetSession(r.Context(), sessionID, caller)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) listTopics(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	confirmedOnly := r.URL.Query().Get("confirmed") == "true"
	topics, err := h.svc.ListTopics(r.Context(), caller, confirmedOnly)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, topics)
}

func (h *discussionHandler) resolve(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		LeaseID   string `json:"lease_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.SessionID == "" || req.LeaseID == "" {
		writeError(w, http.StatusBadRequest, "session_id and lease_id required")
		return
	}
	resp, err := h.svc.Resolve(r.Context(), req.SessionID, req.LeaseID)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// writeDiscussionError maps service errors to HTTP status codes.
// Reuses the same pattern as writePluginError.
func writeDiscussionError(w http.ResponseWriter, err error) {
	writePluginError(w, err) // Same error mapping — uses ValidationError, ErrForbidden, etc.
}
