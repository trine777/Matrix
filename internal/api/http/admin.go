package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/windborneos/matrix/internal/service"
)

type adminHandler struct {
	svc *service.AdminService
}

// RegisterAdminRoutes registers the admin endpoints.
// If svc is nil, all endpoints return 501 Not Implemented.
//
// adminMW is the auth middleware (D34); if nil, routes register a 503 stub
// to fail-closed against accidental public exposure.
func RegisterAdminRoutes(mux *http.ServeMux, svc *service.AdminService, adminMW func(http.Handler) http.Handler) {
	h := &adminHandler{svc: svc}
	wrap := func(pattern string, fn http.HandlerFunc) {
		if adminMW == nil {
			mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeError(w, http.StatusServiceUnavailable, "admin endpoint disabled: no auth middleware configured")
			}))
			return
		}
		mux.Handle(pattern, adminMW(fn))
	}
	wrap("POST /api/admin/register-skill", h.registerSkill)
	wrap("POST /api/admin/register-cell", h.registerCell)
	wrap("POST /api/admin/register-node-template", h.registerNodeTemplate)
	wrap("POST /api/admin/register-workflow", h.registerWorkflow)
	wrap("POST /api/admin/register-room", h.registerRoom)
	wrap("PATCH /api/admin/update-room", h.updateRoom)
	wrap("POST /api/admin/create-task", h.createTask)
	wrap("POST /api/admin/accept-task", h.acceptTask)
	wrap("POST /api/admin/reset-task", h.resetTask)
	wrap("GET /api/admin/rooms", h.listRooms)
	wrap("GET /api/admin/tasks", h.listTasks)
	wrap("GET /api/admin/tasks/{task_id}", h.getTaskDetail)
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

func (h *adminHandler) updateRoom(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.UpdateRoomParams
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.svc.UpdateRoom(r.Context(), req); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"room_definition_id": req.RoomDefinitionID,
		"status":             "updated",
	})
}

func (h *adminHandler) createTask(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.CreateTaskReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.CreateTask(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *adminHandler) acceptTask(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.AcceptTaskReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.AcceptTask(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminHandler) resetTask(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.ResetTaskReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.ResetTask(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func queryInt(r *http.Request, key string, defaultVal int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return defaultVal
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return defaultVal
	}
	return n
}

func (h *adminHandler) listRooms(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	limit := queryInt(r, "limit", 50)
	offset := queryInt(r, "offset", 0)
	rooms, err := h.svc.ListRooms(r.Context(), limit, offset)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rooms": rooms, "count": len(rooms)})
}

func (h *adminHandler) listTasks(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	status := r.URL.Query().Get("status")
	executor := r.URL.Query().Get("executor")
	limit := queryInt(r, "limit", 50)
	offset := queryInt(r, "offset", 0)

	// executor=xxx → worker poll path: pinned + unpinned tasks, oldest-first.
	if executor != "" {
		tasks, err := h.svc.ListTasksByExecutor(r.Context(), executor, status, limit, offset)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks, "count": len(tasks), "executor": executor})
		return
	}

	tasks, err := h.svc.ListTasks(r.Context(), status, limit, offset)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks, "count": len(tasks)})
}

func (h *adminHandler) getTaskDetail(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	taskID := r.PathValue("task_id")
	if taskID == "" {
		writeError(w, http.StatusBadRequest, "task_id required")
		return
	}
	detail, err := h.svc.GetTaskDetail(r.Context(), taskID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func writeServiceError(w http.ResponseWriter, err error) {
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if errors.Is(err, service.ErrPayloadMismatch) {
		writeError(w, http.StatusConflict, "idempotency_key reused with different payload")
		return
	}
	if errors.Is(err, service.ErrTaskIDConflict) {
		writeError(w, http.StatusConflict, "task_id already exists")
		return
	}
	if errors.Is(err, service.ErrAlreadyExists) {
		writeError(w, http.StatusConflict, "asset already exists")
		return
	}
	if errors.Is(err, service.ErrConflict) {
		writeError(w, http.StatusConflict, "conflict: invalid state transition")
		return
	}
	if errors.Is(err, service.ErrForbidden) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	slog.Error("unhandled service error", "error", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}
