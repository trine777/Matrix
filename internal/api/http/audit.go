package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/windborneos/matrix/internal/service"
)

type auditHandler struct {
	svc      *service.AuditService
	tokenSvc *service.TokenService // for area-role authorization
}

// AuditQueryHandler returns the audit query handler for middleware wrapping.
// Requires tokenSvc for area-role authorization check.
func AuditQueryHandler(svc *service.AuditService, tokenSvc *service.TokenService) func(http.ResponseWriter, *http.Request) {
	h := &auditHandler{svc: svc, tokenSvc: tokenSvc}
	return h.query
}

// AgentEventHandler returns the agent event ingestion handler for middleware wrapping.
// Accepts AgentToken auth — agents can report operational events.
func AgentEventHandler(svc *service.AuditService, tokenSvc *service.TokenService) func(http.ResponseWriter, *http.Request) {
	h := &auditHandler{svc: svc, tokenSvc: tokenSvc}
	return h.ingestAgentEvent
}

func (h *auditHandler) ingestAgentEvent(w http.ResponseWriter, r *http.Request) {
	rawToken := AgentTokenFromContext(r.Context())
	if rawToken == "" {
		writeError(w, http.StatusUnauthorized, "agent token required")
		return
	}

	// Introspect to get token_id and area_id
	info, err := h.tokenSvc.Introspect(r.Context(), rawToken)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid agent token")
		return
	}

	var req struct {
		EventType  string          `json:"event_type"`
		InstanceID string          `json:"instance_id,omitempty"`
		RoomID     string          `json:"room_id,omitempty"`
		Payload    json.RawMessage `json:"payload,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.EventType == "" {
		writeError(w, http.StatusBadRequest, "event_type required")
		return
	}

	h.svc.RecordEvent(r.Context(), service.WriteAuditEventParams{
		TokenID:    info.TokenID,
		AgentID:    info.TokenID,
		AreaID:     info.AreaID,
		RoomID:     req.RoomID,
		InstanceID: req.InstanceID,
		EventType:  "agent." + req.EventType,
		Payload:    req.Payload,
	})

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *auditHandler) query(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	q := r.URL.Query()
	areaID := q.Get("area_id")
	if areaID == "" {
		writeError(w, http.StatusBadRequest, "area_id query parameter required")
		return
	}

	// H-3 fix: verify user has admin role for this area before allowing audit access.
	if h.tokenSvc != nil {
		role, err := h.tokenSvc.GetUserAreaRole(r.Context(), userID, areaID)
		if err != nil || role == nil || role.Role != "admin" {
			writeError(w, http.StatusForbidden, "admin role required for audit access")
			return
		}
	}

	params := service.AuditQueryParams{
		AreaID:    areaID,
		TokenID:   q.Get("token_id"),
		EventType: q.Get("event_type"),
	}

	if since := q.Get("since"); since != "" {
		t, err := time.Parse(time.RFC3339, since)
		if err != nil {
			writeError(w, http.StatusBadRequest, "since must be RFC3339 format")
			return
		}
		params.Since = &t
	}

	if limit := q.Get("limit"); limit != "" {
		n, err := strconv.Atoi(limit)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		params.Limit = n
	}

	resp, err := h.svc.QueryEvents(r.Context(), params)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
