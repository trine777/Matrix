package http

import (
	"encoding/json"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type deployHandler struct {
	svc *service.DeployService
}

// RegisterDeployRoutes registers the deploy endpoint.
// If svc is nil, the endpoint returns 501 Not Implemented.
func RegisterDeployRoutes(mux *http.ServeMux, svc *service.DeployService) {
	h := &deployHandler{svc: svc}
	mux.HandleFunc("POST /api/deploy/room", h.deployRoom)
}

func (h *deployHandler) deployRoom(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}

	var req service.DeployRoomReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.BundleDir == "" || req.TargetEnv == "" || req.ReleaseID == "" {
		writeError(w, http.StatusBadRequest, "bundle_dir, target_env, and release_id are required")
		return
	}

	result, err := h.svc.DeployRoom(r.Context(), req)
	if err != nil {
		// Deploy step failure: result carries structured details, err carries summary.
		// Return 200 with result so caller can inspect per-step outcomes.
		if result != nil {
			writeJSON(w, http.StatusOK, result)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, result)
}
