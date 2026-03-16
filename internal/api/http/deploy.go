package http

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/windborneos/matrix/internal/service"
)

// releaseIDPattern allows alphanumeric, hyphens, dots, and underscores.
var releaseIDPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,128}$`)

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

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MiB limit
	var req service.DeployRoomReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.BundleDir == "" || req.TargetEnv == "" || req.ReleaseID == "" {
		writeError(w, http.StatusBadRequest, "bundle_dir, target_env, and release_id are required")
		return
	}

	// Validate release_id format to prevent LIKE-pattern abuse in cleanup queries.
	if !releaseIDPattern.MatchString(req.ReleaseID) {
		writeError(w, http.StatusBadRequest, "release_id must be alphanumeric with hyphens, dots, or underscores (max 128)")
		return
	}

	// Reject path traversal before cleaning (Clean resolves ".." away).
	if strings.Contains(req.BundleDir, "..") {
		writeError(w, http.StatusBadRequest, "bundle_dir must not contain path traversal")
		return
	}
	req.BundleDir = filepath.Clean(req.BundleDir)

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
