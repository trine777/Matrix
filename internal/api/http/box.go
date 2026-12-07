package http

// Deprecated: Matrix Box API is frozen (2026-12-04).
//
// These routes stay for compatibility; new artifact storage should go through
// box-model. See docs/_process/ops/2026-12-04-box-deprecation.md.

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/windborneos/matrix/internal/service"
)

type boxHandler struct {
	svc *service.BoxService
}

// RegisterBoxAdminRoutes registers the 2 Box admin endpoints.
// adminMW is D34 auth middleware; nil → 503 stub for fail-closed.
func RegisterBoxAdminRoutes(mux *http.ServeMux, svc *service.BoxService, adminMW func(http.Handler) http.Handler) {
	h := &boxHandler{svc: svc}
	wrap := func(pattern string, fn http.HandlerFunc) {
		if adminMW == nil {
			mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeError(w, http.StatusServiceUnavailable, "admin endpoint disabled: no auth middleware configured")
			}))
			return
		}
		mux.Handle(pattern, adminMW(fn))
	}
	wrap("POST /api/admin/create-box", h.createBox)
	wrap("POST /api/admin/seal-box", h.sealBox)
}

// RegisterBoxRoutes registers the Box operation endpoints.
func RegisterBoxRoutes(mux *http.ServeMux, svc *service.BoxService) {
	h := &boxHandler{svc: svc}
	mux.HandleFunc("POST /api/box/{box_id}/store", h.storeItem)
	mux.HandleFunc("POST /api/box/{box_id}/store-external", h.storeExternal)
	mux.HandleFunc("GET /api/box/{box_id}/items", h.listItems)
	mux.HandleFunc("GET /api/box/{box_id}/items/{item_id}", h.getItem)
	mux.HandleFunc("GET /api/box/{box_id}/summary", h.summary)
}

func (h *boxHandler) createBox(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req struct {
		BoxKey    string `json:"box_key"`
		OwnerType string `json:"owner_type"`
		OwnerID   string `json:"owner_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.CreateBox(r.Context(), caller, service.CreateBoxParams{
		BoxKey:    req.BoxKey,
		OwnerType: req.OwnerType,
		OwnerID:   req.OwnerID,
	})
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *boxHandler) sealBox(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	var req struct {
		BoxID string `json:"box_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	err := h.svc.SealBox(r.Context(), caller, req.BoxID)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"box_id": req.BoxID,
		"status": "sealed",
	})
}

func (h *boxHandler) storeItem(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	boxID := r.PathValue("box_id")
	var req service.StoreItemReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	item, err := h.svc.StoreItem(r.Context(), caller, boxID, req)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"item_id":   item.ItemID,
		"box_id":    item.BoxID,
		"format":    item.Format,
		"stored_at": item.StoredAt,
	})
}

func (h *boxHandler) storeExternal(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	boxID := r.PathValue("box_id")
	var req service.StoreExternalReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	item, err := h.svc.StoreExternal(r.Context(), caller, boxID, req)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"item_id":   item.ItemID,
		"box_id":    item.BoxID,
		"format":    item.Format,
		"stored_at": item.StoredAt,
	})
}

func (h *boxHandler) listItems(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	boxID := r.PathValue("box_id")
	q := r.URL.Query()

	filter := service.ListItemsFilter{
		RoomKey:        q.Get("room_key"),
		TaskType:       q.Get("task_type"),
		NodeID:         q.Get("node_id"),
		Latest:         q.Get("latest") == "true",
		IncludeContent: q.Get("include_content") == "true",
	}
	// Parse ref.* query params for generic source_ref filtering.
	for key, vals := range q {
		if strings.HasPrefix(key, "ref.") && len(vals) > 0 {
			fieldName := key[4:] // strip "ref." prefix
			if fieldName != "" {
				if filter.RefFilters == nil {
					filter.RefFilters = make(map[string]string)
				}
				filter.RefFilters[fieldName] = vals[0]
			}
		}
	}
	if v := q.Get("since"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			filter.Since = &t
		}
	}
	if v := q.Get("until"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			filter.Until = &t
		}
	}
	if v := q.Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			filter.Offset = n
		}
	}
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			filter.Limit = n
		}
	}

	resp, err := h.svc.ListItems(r.Context(), caller, boxID, filter)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *boxHandler) summary(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	boxID := r.PathValue("box_id")
	resp, err := h.svc.Summary(r.Context(), caller, boxID)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *boxHandler) getItem(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	itemID := r.PathValue("item_id")
	item, err := h.svc.GetItem(r.Context(), caller, itemID)
	if err != nil {
		writeAreaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}
