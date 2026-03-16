package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type adminHandler struct {
	svc *service.AdminService
}

// RegisterAdminRoutes registers the 5 admin registration endpoints.
// If svc is nil, all endpoints return 501 Not Implemented.
func RegisterAdminRoutes(mux *http.ServeMux, svc *service.AdminService) {
	h := &adminHandler{svc: svc}
	mux.HandleFunc("POST /api/admin/register-skill", h.registerSkill)
	mux.HandleFunc("POST /api/admin/register-cell", h.registerCell)
	mux.HandleFunc("POST /api/admin/register-node-template", h.registerNodeTemplate)
	mux.HandleFunc("POST /api/admin/register-workflow", h.registerWorkflow)
	mux.HandleFunc("POST /api/admin/register-room", h.registerRoom)
}

func (h *adminHandler) registerSkill(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.RegisterSkillReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.svc.RegisterSkill(r.Context(), req); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"skill_spec_id": req.SkillSpecID,
		"status":        "registered",
	})
}

func (h *adminHandler) registerCell(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.RegisterCellReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.svc.RegisterCell(r.Context(), req); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"cell_spec_id": req.CellSpecID,
		"status":       "registered",
	})
}

func (h *adminHandler) registerNodeTemplate(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.RegisterNodeTemplateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.svc.RegisterNodeTemplate(r.Context(), req); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"node_template_id": req.NodeTemplateID,
		"status":           "registered",
	})
}

func (h *adminHandler) registerWorkflow(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.RegisterWorkflowReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.svc.RegisterWorkflow(r.Context(), req); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"workflow_template_id": req.WorkflowTemplateID,
		"status":               "registered",
	})
}

func (h *adminHandler) registerRoom(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.RegisterRoomReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.svc.RegisterRoom(r.Context(), req); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"room_definition_id": req.RoomDefinitionID,
		"status":             "registered",
	})
}

func writeServiceError(w http.ResponseWriter, err error) {
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if errors.Is(err, service.ErrAlreadyExists) {
		writeError(w, http.StatusConflict, "asset already exists")
		return
	}
	writeError(w, http.StatusInternalServerError, "internal error")
}
