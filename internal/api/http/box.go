package http

import (
	"encoding/json"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type boxHandler struct {
	svc *service.BoxService
}

// RegisterBoxAdminRoutes registers the 2 Box admin endpoints.
func RegisterBoxAdminRoutes(mux *http.ServeMux, svc *service.BoxService) {
	h := &boxHandler{svc: svc}
	mux.HandleFunc("POST /api/admin/create-box", h.createBox)
	mux.HandleFunc("POST /api/admin/seal-box", h.sealBox)
}

// RegisterBoxRoutes registers the 3 Box operation endpoints.
func RegisterBoxRoutes(mux *http.ServeMux, svc *service.BoxService) {
	h := &boxHandler{svc: svc}
	mux.HandleFunc("POST /api/box/{box_id}/store", h.storeItem)
	mux.HandleFunc("GET /api/box/{box_id}/items", h.listItems)
	mux.HandleFunc("GET /api/box/{box_id}/items/{item_id}", h.getItem)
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

func (h *boxHandler) listItems(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusBadRequest, "missing X-Caller-ID")
		return
	}
	boxID := r.PathValue("box_id")
	resp, err := h.svc.ListItems(r.Context(), caller, boxID)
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
