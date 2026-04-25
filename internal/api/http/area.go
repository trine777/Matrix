package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type areaHandler struct {
	svc *service.AreaService
}

// RegisterAreaRoutes registers the Area API endpoints.
func RegisterAreaRoutes(mux *http.ServeMux, svc *service.AreaService) {
	h := &areaHandler{svc: svc}
	mux.HandleFunc("GET /api/area/{area_id}", h.getAreaOverview)
	mux.HandleFunc("POST /api/area/register-room", h.registerRoom)
	mux.HandleFunc("POST /api/area/deregister-room", h.deregisterRoom)
	mux.HandleFunc("POST /api/area/define-flow", h.defineFlow)
	mux.HandleFunc("GET /api/area/list-flows", h.listFlows)
	mux.HandleFunc("POST /api/area/trigger-flow", h.triggerFlow)
	mux.HandleFunc("POST /api/area/define-flow-routing", h.defineFlowRouting)
	mux.HandleFunc("GET /api/area/{area_id}/flow-routing", h.listFlowRoutings)
	mux.HandleFunc("DELETE /api/area/{area_id}/flow-routing/{task_type}", h.deleteFlowRouting)
}

// RegisterAreaAdminRoutes registers the Area admin endpoints.
// adminMW is D34 auth middleware; nil → 503 stub for fail-closed.
func RegisterAreaAdminRoutes(mux *http.ServeMux, svc *service.AreaService, adminMW func(http.Handler) http.Handler) {
	h := &areaHandler{svc: svc}
	wrap := func(pattern string, fn http.HandlerFunc) {
		if adminMW == nil {
			mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeError(w, http.StatusServiceUnavailable, "admin endpoint disabled: no auth middleware configured")
			}))
			return
		}
		mux.Handle(pattern, adminMW(fn))
	}
	wrap("POST /api/admin/create-area", h.createArea)
	wrap("POST /api/admin/set-room-inbound", h.setRoomInbound)
	wrap("POST /api/admin/grant-plugin-auth", h.grantPluginAuth)
	wrap("POST /api/area/{area_id}/mount-mcp", h.mountMCP)
	wrap("POST /api/area/{area_id}/unmount-mcp", h.unmountMCP)
}

// grantPluginAuth adds (or rotates) an agent's auth_registry row for a room
// already registered in the caller's area. Unblocks plugin flow for new agents
// without requiring room re-registration.
func (h *areaHandler) grantPluginAuth(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req service.GrantPluginAuthReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.GrantPluginAuth(r.Context(), caller, req)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *areaHandler) mountMCP(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	areaID := r.PathValue("area_id")
	var req struct {
		MCPKey   string          `json:"mcp_key"`
		MCPType  string          `json:"mcp_type"`
		Endpoint string          `json:"endpoint"`
		Config   json.RawMessage `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	mcp, err := h.svc.MountMCP(r.Context(), caller, service.MCPMountParams{
		AreaID:   areaID,
		MCPKey:   req.MCPKey,
		MCPType:  req.MCPType,
		Endpoint: req.Endpoint,
		Config:   req.Config,
	})
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mcp)
}

func (h *areaHandler) unmountMCP(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	areaID := r.PathValue("area_id")
	var req struct {
		MCPKey string `json:"mcp_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.svc.UnmountMCP(r.Context(), caller, areaID, req.MCPKey); err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"area_id":   areaID,
		"mcp_key":   req.MCPKey,
		"unmounted": true,
	})
}

func (h *areaHandler) getAreaOverview(w http.ResponseWriter, r *http.Request) {
	areaID := r.PathValue("area_id")
	if areaID == "" {
		writeError(w, http.StatusBadRequest, "missing area_id")
		return
	}
	overview, err := h.svc.GetAreaOverview(r.Context(), areaID)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

func (h *areaHandler) createArea(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req struct {
		AreaKey string `json:"area_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.CreateArea(r.Context(), caller, req.AreaKey)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *areaHandler) setRoomInbound(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req struct {
		AreaID             string `json:"area_id"`
		RoomDefinitionID   string `json:"room_definition_id"`
		AcceptInboundFlows bool   `json:"accept_inbound_flows"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	err := h.svc.SetRoomInbound(r.Context(), caller, req.AreaID, req.RoomDefinitionID, req.AcceptInboundFlows)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *areaHandler) registerRoom(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req struct {
		AreaID           string `json:"area_id"`
		RoomDefinitionID string `json:"room_definition_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	info, err := h.svc.RegisterRoom(r.Context(), caller, req.AreaID, req.RoomDefinitionID)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"area_id":    info.AreaID,
		"room_key":   info.RoomKey,
		"registered": true,
	})
}

func (h *areaHandler) deregisterRoom(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req struct {
		AreaID           string `json:"area_id"`
		RoomDefinitionID string `json:"room_definition_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	disabled, err := h.svc.DeregisterRoom(r.Context(), caller, req.AreaID, req.RoomDefinitionID)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"deregistered":   true,
		"flows_disabled": disabled,
	})
}

func (h *areaHandler) defineFlow(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req struct {
		AreaID             string          `json:"area_id"`
		SourceRoomKey      string          `json:"source_room_key"`
		SourceOutputType   string          `json:"source_output_type"`
		SourceSchemaFilter json.RawMessage `json:"source_schema_filter"`
		TargetType         string          `json:"target_type"`
		TargetRoomKey      string          `json:"target_room_key"`
		TargetTaskType     string          `json:"target_task_type"`
		TargetBoxID        string          `json:"target_box_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	flow, err := h.svc.DefineFlow(r.Context(), caller, service.DefineFlowParams{
		AreaID:             req.AreaID,
		SourceRoomKey:      req.SourceRoomKey,
		SourceOutputType:   req.SourceOutputType,
		SourceSchemaFilter: req.SourceSchemaFilter,
		TargetType:         req.TargetType,
		TargetRoomKey:      req.TargetRoomKey,
		TargetTaskType:     req.TargetTaskType,
		TargetBoxID:        req.TargetBoxID,
	})
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"flow_id": flow.FlowID,
		"enabled": flow.Enabled,
	})
}

func (h *areaHandler) listFlows(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	areaID := r.URL.Query().Get("area_id")
	if areaID == "" {
		writeError(w, http.StatusBadRequest, "area_id query param required")
		return
	}
	resp, err := h.svc.ListFlows(r.Context(), areaID)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *areaHandler) triggerFlow(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req struct {
		FlowID           string `json:"flow_id"`
		SourceArtifactID string `json:"source_artifact_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.TriggerFlow(r.Context(), caller, req.FlowID, req.SourceArtifactID)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeAreaError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrAreaForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrAreaConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrAreaNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrAreaTargetRoomClosed):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	}
}

// --- D19: Flow Routing ---

func (h *areaHandler) defineFlowRouting(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req struct {
		AreaID   string   `json:"area_id"`
		TaskType string   `json:"task_type"`
		FlowIDs  []string `json:"flow_ids"`
		Strategy string   `json:"strategy"`
		Fallback string   `json:"fallback,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	routing, err := h.svc.DefineFlowRouting(r.Context(), caller, service.DefineFlowRoutingParams{
		AreaID:   req.AreaID,
		TaskType: req.TaskType,
		FlowIDs:  req.FlowIDs,
		Strategy: req.Strategy,
		Fallback: req.Fallback,
	})
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, routing)
}

func (h *areaHandler) listFlowRoutings(w http.ResponseWriter, r *http.Request) {
	areaID := r.PathValue("area_id")
	if areaID == "" {
		writeError(w, http.StatusBadRequest, "missing area_id")
		return
	}
	routings, err := h.svc.ListFlowRoutings(r.Context(), areaID)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"area_id": areaID, "routings": routings})
}

func (h *areaHandler) deleteFlowRouting(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	areaID := r.PathValue("area_id")
	taskType := r.PathValue("task_type")
	if areaID == "" || taskType == "" {
		writeError(w, http.StatusBadRequest, "missing area_id or task_type")
		return
	}
	if err := h.svc.DeleteFlowRouting(r.Context(), caller, areaID, taskType); err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "task_type": taskType})
}
