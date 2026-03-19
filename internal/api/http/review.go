package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type reviewHandler struct {
	svc *service.ReviewService
}

// RegisterReviewRoutes registers the 4 Review API endpoints.
// If svc is nil, all endpoints return 501 Not Implemented.
func RegisterReviewRoutes(mux *http.ServeMux, svc *service.ReviewService) {
	h := &reviewHandler{svc: svc}
	mux.HandleFunc("GET /api/review/status/{task_id}", h.reviewStatus)
	mux.HandleFunc("POST /api/review/submit", h.reviewSubmit)
	mux.HandleFunc("POST /api/review/close", h.closeTask)
	mux.HandleFunc("POST /api/review/abandon", h.abandonTask)
	mux.HandleFunc("GET /api/review/deliverable/{task_id}", h.getDeliverable)
	mux.HandleFunc("GET /api/review/deliverable/{task_id}/download", h.downloadDeliverable)
}

func (h *reviewHandler) reviewStatus(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	taskID := r.PathValue("task_id")
	if taskID == "" {
		writeError(w, http.StatusBadRequest, "task_id required")
		return
	}
	resp, err := h.svc.ReviewStatus(r.Context(), taskID)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *reviewHandler) reviewSubmit(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.ReviewSubmitReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.ReviewSubmit(r.Context(), req)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *reviewHandler) closeTask(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.CloseTaskReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.CloseTask(r.Context(), req)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *reviewHandler) abandonTask(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.AbandonTaskReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.AbandonTask(r.Context(), req)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *reviewHandler) getDeliverable(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	taskID := r.PathValue("task_id")
	if taskID == "" {
		writeError(w, http.StatusBadRequest, "task_id required")
		return
	}
	resp, err := h.svc.GetDeliverable(r.Context(), taskID)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *reviewHandler) downloadDeliverable(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	taskID := r.PathValue("task_id")
	if taskID == "" {
		writeError(w, http.StatusBadRequest, "task_id required")
		return
	}
	resp, err := h.svc.GetDeliverable(r.Context(), taskID)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	if !resp.HasExplicitPolicy {
		writeError(w, http.StatusConflict, "download not supported for this room/path (no deliverable policy)")
		return
	}

	var content map[string]interface{}
	json.Unmarshal(resp.Deliverable.Content, &content)

	var body string
	if v, ok := content["final_output"]; ok {
		body, _ = v.(string)
	} else if v, ok := content["article_draft"]; ok {
		body, _ = v.(string)
	} else {
		raw, _ := json.MarshalIndent(content, "", "  ")
		body = string(raw)
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.md"`, taskID))
	w.Write([]byte(body))
}

func writeReviewError(w http.ResponseWriter, err error) {
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if errors.Is(err, service.ErrForbidden) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if errors.Is(err, service.ErrConflict) {
		writeError(w, http.StatusConflict, "state conflict")
		return
	}
	writeError(w, http.StatusInternalServerError, "internal error")
}
