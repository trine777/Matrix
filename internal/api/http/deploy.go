package http

import (
	"crypto/subtle"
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
	svc   *service.DeployService
	token string // required Bearer token; empty = reject all
}

// RegisterDeployRoutes registers the deploy endpoint.
// If svc is nil, the endpoint returns 501 Not Implemented.
// deployToken is a shared secret checked via Bearer auth; pass "" to reject all.
func RegisterDeployRoutes(mux *http.ServeMux, svc *service.DeployService, deployToken string) {
	h := &deployHandler{svc: svc, token: deployToken}
	mux.HandleFunc("POST /api/deploy/room", h.deployRoom)
}

func (h *deployHandler) deployRoom(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}

	// Auth check: require Bearer token matching MATRIX_DEPLOY_TOKEN.
	if h.token == "" {
		writeError(w, http.StatusForbidden, "deploy endpoint disabled: no deploy token configured")
		return
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") ||
		subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(auth, "Bearer ")), []byte(h.token)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid or missing deploy token")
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
