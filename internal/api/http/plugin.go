package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/windborneos/matrix/internal/service"
)

type pluginHandler struct {
	svc *service.PluginService
}

// RegisterPluginRoutes registers the 8 Plugin API endpoints.
// If svc is nil, all endpoints return 501 Not Implemented.
func RegisterPluginRoutes(mux *http.ServeMux, svc *service.PluginService) {
	h := &pluginHandler{svc: svc}
	mux.Handle("POST /api/plugin/request-plugin", withPluginTrace(http.HandlerFunc(h.requestPlugin)))
	mux.Handle("POST /api/plugin/enter-room", withPluginTrace(http.HandlerFunc(h.enterRoom)))
	mux.Handle("GET /api/plugin/contract/{instance_id}", withPluginTrace(http.HandlerFunc(h.getContract)))
	mux.Handle("POST /api/plugin/submit-artifact", withPluginTrace(http.HandlerFunc(h.submitArtifact)))
	mux.Handle("POST /api/plugin/finish-node", withPluginTrace(http.HandlerFunc(h.finishNode)))
	mux.Handle("POST /api/plugin/heartbeat", withPluginTrace(http.HandlerFunc(h.heartbeat)))
	mux.Handle("POST /api/plugin/block-instance", withPluginTrace(http.HandlerFunc(h.blockInstance)))
	mux.Handle("POST /api/plugin/resume-instance", withPluginTrace(http.HandlerFunc(h.resumeInstance)))
	mux.Handle("POST /api/plugin/force-release-seat", withPluginTrace(http.HandlerFunc(h.forceReleaseSeat)))
	mux.Handle("POST /api/plugin/record-gate-approval", withPluginTrace(http.HandlerFunc(h.recordGateApproval)))
}

func (h *pluginHandler) requestPlugin(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.RequestPluginReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.RequestPlugin(r.Context(), req)
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *pluginHandler) enterRoom(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.EnterRoomReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.EnterRoom(r.Context(), req)
	if err != nil {
		writePluginError(w, err)
		return
	}
	noteTraceRefs(r.Context(), "task_id", resp.TaskID, "instance_id", resp.InstanceID,
		"room_definition_id", resp.RoomDefinitionID, "seat_id", resp.SeatID)
	resp.TraceID = traceFromContext(r.Context()).TraceID
	writeJSON(w, http.StatusOK, resp)
}

func (h *pluginHandler) getContract(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	instanceID := r.PathValue("instance_id")
	if instanceID == "" {
		writeError(w, http.StatusBadRequest, "instance_id required")
		return
	}
	noteTraceRefs(r.Context(), "instance_id", instanceID)
	resp, err := h.svc.GetContract(r.Context(), instanceID)
	if err != nil {
		writePluginError(w, err)
		return
	}
	resp.TraceID = traceFromContext(r.Context()).TraceID
	writeJSON(w, http.StatusOK, resp)
}

func (h *pluginHandler) submitArtifact(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.SubmitArtifactReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	// Attestation cross-check: capture D27 triple from headers so the
	// service layer can verify the on-body claim matches what headers say.
	// Service ignores empty headers — keeps back-compat for callers that
	// didn't set them before attestation gate existed.
	req.HeaderCallerID = strings.TrimSpace(r.Header.Get("X-Caller-ID"))
	req.HeaderFramework = firstNonEmpty(r.Header.Get("X-Framework"), r.Header.Get("X-Agent-Framework"))
	req.HeaderModel = firstNonEmpty(r.Header.Get("X-Model"), r.Header.Get("X-Agent-Model"))
	noteTraceRefs(r.Context(), "instance_id", req.InstanceID, "node_id", req.NodeID)
	resp, err := h.svc.SubmitArtifact(r.Context(), req)
	if err != nil {
		writePluginError(w, err)
		return
	}
	noteTraceRefs(r.Context(), "task_id", resp.TaskID, "artifact_id", resp.ArtifactID)
	resp.TraceID = traceFromContext(r.Context()).TraceID
	writeJSON(w, http.StatusOK, resp)
}

func (h *pluginHandler) finishNode(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.FinishNodeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	noteTraceRefs(r.Context(), "instance_id", req.InstanceID)
	resp, err := h.svc.FinishNode(r.Context(), req)
	if err != nil {
		writePluginError(w, err)
		return
	}
	noteTraceRefs(r.Context(), "task_id", resp.TaskID, "result", resp.Result)
	resp.TraceID = traceFromContext(r.Context()).TraceID
	writeJSON(w, http.StatusOK, resp)
}

func (h *pluginHandler) heartbeat(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.HeartbeatReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.Heartbeat(r.Context(), req)
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *pluginHandler) blockInstance(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.BlockInstanceReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.svc.BlockInstance(r.Context(), req); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"instance_id": req.InstanceID,
		"status":      "blocked",
		"reason":      req.BlockReason,
	})
}

func (h *pluginHandler) resumeInstance(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.ResumeInstanceReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.ResumeInstance(r.Context(), req)
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *pluginHandler) forceReleaseSeat(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.ForceReleaseSeatReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.ForceReleaseSeat(r.Context(), req)
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *pluginHandler) recordGateApproval(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	agentID := r.Header.Get("X-Agent-ID")
	var req service.RecordGateApprovalReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.RecordGateApproval(r.Context(), req, agentID)
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func writePluginError(w http.ResponseWriter, err error) {
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	var rfe *service.ResumeFailedError
	if errors.As(err, &rfe) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{
			"status": rfe.InstanceStatus,
			"reason": rfe.Reason,
		})
		return
	}
	if errors.Is(err, service.ErrAlreadyExists) {
		writeError(w, http.StatusConflict, "already exists")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if errors.Is(err, service.ErrUnauthorized) {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if errors.Is(err, service.ErrForbidden) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if errors.Is(err, service.ErrGone) {
		writeError(w, http.StatusGone, "resource archived or deprecated")
		return
	}
	if errors.Is(err, service.ErrConflict) {
		writeError(w, http.StatusConflict, "state conflict")
		return
	}
	writeError(w, http.StatusInternalServerError, "internal error")
}
