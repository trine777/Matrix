package http

import (
	"encoding/json"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type evolveHandler struct {
	svc *service.EvolveService
}

// RegisterEvolveRoutes registers the room evolution endpoints.
// If svc is nil, all endpoints return 501 Not Implemented.
func RegisterEvolveRoutes(mux *http.ServeMux, svc *service.EvolveService) {
	h := &evolveHandler{svc: svc}
	mux.HandleFunc("POST /api/admin/room-add-node", h.addNode)
	mux.HandleFunc("POST /api/admin/room-remove-node", h.removeNode)
	mux.HandleFunc("POST /api/admin/room-evolve", h.evolve)
}

func (h *evolveHandler) addNode(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.AddNodeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	result, err := h.svc.AddNode(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *evolveHandler) removeNode(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.RemoveNodeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	result, err := h.svc.RemoveNode(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *evolveHandler) evolve(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	var req service.EvolveReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	result, err := h.svc.Evolve(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
