// F1 变律 A3: feedback ingestion endpoint.
//
// Rollback posture: this file is 100% additive. If /api/workflow/... feedback
// becomes a liability, delete the RegisterVarianceRoutes call from wiring and
// the route stops responding. No schema changes depend on it.
package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/windborneos/matrix/internal/service/variance"
)

type varianceHandler struct {
	feedback          *variance.FeedbackService
	evolutionRequests *variance.EvolutionRequestService
}

// RegisterVarianceFeedbackRoutes mounts the feedback ingestion endpoint.
// Nil service = routes return 501. Caller identity comes from the existing
// plugin D27-triple headers (X-Caller-ID + X-Framework + X-Model), matching
// how other plugin endpoints authenticate.
func RegisterVarianceFeedbackRoutes(mux *http.ServeMux, feedback *variance.FeedbackService) {
	h := &varianceHandler{feedback: feedback}
	mux.HandleFunc("POST /api/workflow/{room_id}/path/{path_id}/feedback", h.postFeedback)
}

// RegisterVarianceAdminRoutes mounts the evolution_requests dashboard endpoints.
// Must be called AFTER JWT middleware is wrapped around the handler so that
// list/get/resolve/reject require an authenticated user. `adminMW` may be nil
// in environments without auth wired up (tests), in which case the routes
// refuse with 503 to prevent accidentally exposing a public admin surface.
func RegisterVarianceAdminRoutes(
	mux *http.ServeMux,
	er *variance.EvolutionRequestService,
	adminMW func(http.Handler) http.Handler,
) {
	h := &varianceHandler{evolutionRequests: er}
	if adminMW == nil {
		// Defensive: unwrapped admin routes are a latent auth bypass. Refuse.
		stub := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusServiceUnavailable, "evolution_requests requires admin auth middleware")
		})
		mux.Handle("GET /api/admin/evolution-requests", stub)
		mux.Handle("GET /api/admin/evolution-requests/{id}", stub)
		mux.Handle("POST /api/admin/evolution-requests/{id}/resolve", stub)
		mux.Handle("POST /api/admin/evolution-requests/{id}/reject", stub)
		return
	}
	mux.Handle("GET /api/admin/evolution-requests", adminMW(http.HandlerFunc(h.listEvolutionRequests)))
	mux.Handle("GET /api/admin/evolution-requests/{id}", adminMW(http.HandlerFunc(h.getEvolutionRequest)))
	mux.Handle("POST /api/admin/evolution-requests/{id}/resolve", adminMW(http.HandlerFunc(h.resolveEvolutionRequest)))
	mux.Handle("POST /api/admin/evolution-requests/{id}/reject", adminMW(http.HandlerFunc(h.rejectEvolutionRequest)))
}

type feedbackReq struct {
	QualityScore    float64 `json:"quality_score"`
	UsefulnessScore float64 `json:"usefulness_score"`
	Issue           string  `json:"issue,omitempty"`
	Suggestion      string  `json:"suggestion,omitempty"`
}

func (h *varianceHandler) postFeedback(w http.ResponseWriter, r *http.Request) {
	if h.feedback == nil {
		writeError(w, http.StatusNotImplemented, "feedback service not configured")
		return
	}
	roomID := r.PathValue("room_id")
	pathID := r.PathValue("path_id")
	if roomID == "" || pathID == "" {
		writeError(w, http.StatusBadRequest, "missing room_id or path_id in path")
		return
	}

	// D27 triple identity — caller_id × framework × model from headers.
	callerID := strings.TrimSpace(r.Header.Get("X-Caller-ID"))
	if callerID == "" {
		callerID = strings.TrimSpace(r.Header.Get("X-Agent-ID"))
	}
	if callerID == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID or X-Agent-ID header")
		return
	}

	var body feedbackReq
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	in := variance.FeedbackInput{
		RoomDefinitionID: roomID,
		PathID:           pathID,
		CallerID:         callerID,
		Framework:        strings.TrimSpace(r.Header.Get("X-Framework")),
		Model:            strings.TrimSpace(r.Header.Get("X-Model")),
		QualityScore:     body.QualityScore,
		UsefulnessScore:  body.UsefulnessScore,
		Issue:            body.Issue,
		Suggestion:       body.Suggestion,
	}
	if err := h.feedback.Record(r.Context(), in); err != nil {
		// validation + not-found both land here; expose as 4xx when we can
		// tell them apart, 500 otherwise.
		msg := err.Error()
		switch {
		case strings.Contains(msg, "required") || strings.Contains(msg, "must be"):
			writeError(w, http.StatusBadRequest, msg)
		case strings.Contains(msg, "not found"):
			writeError(w, http.StatusNotFound, msg)
		default:
			writeError(w, http.StatusInternalServerError, msg)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"updated": true})
}

// --- evolution_requests admin endpoints ---

func (h *varianceHandler) listEvolutionRequests(w http.ResponseWriter, r *http.Request) {
	if h.evolutionRequests == nil {
		writeError(w, http.StatusNotImplemented, "evolution_requests service not configured")
		return
	}
	filter := variance.EvolutionRequestFilter{
		RoomDefinitionID: r.URL.Query().Get("room_id"),
		Status:           r.URL.Query().Get("status"),
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 500 {
			filter.Limit = n
		}
	}
	rows, err := h.evolutionRequests.List(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rows == nil {
		rows = []variance.EvolutionRequest{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"requests": rows})
}

func (h *varianceHandler) getEvolutionRequest(w http.ResponseWriter, r *http.Request) {
	if h.evolutionRequests == nil {
		writeError(w, http.StatusNotImplemented, "evolution_requests service not configured")
		return
	}
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing id")
		return
	}
	er, err := h.evolutionRequests.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if er == nil {
		writeError(w, http.StatusNotFound, "evolution_request not found")
		return
	}
	writeJSON(w, http.StatusOK, er)
}

type resolveReq struct {
	ResolutionNote string `json:"resolution_note,omitempty"`
}
type rejectReq struct {
	RejectionReason string `json:"rejection_reason"`
}

// adminCaller resolves the persisted resolved_by identity for admin
// state changes. JWT middleware in front of these routes populates
// ctxUserID with the authenticated user_id (middleware.go:73), which is
// unforgeable. The X-Caller-ID header fallback is retained only for the
// 503-stub path where middleware isn't wired; it should never be reached
// in production.
func adminCaller(r *http.Request) string {
	if uid := UserIDFromContext(r.Context()); uid != "" {
		return uid
	}
	// Last-resort fallback: this code path only fires in dev/test harnesses
	// that skip middleware. Production has JWT gating per main.go:225.
	if v := strings.TrimSpace(r.Header.Get("X-Caller-ID")); v != "" {
		return v
	}
	return strings.TrimSpace(r.Header.Get("X-Agent-ID"))
}

func (h *varianceHandler) resolveEvolutionRequest(w http.ResponseWriter, r *http.Request) {
	if h.evolutionRequests == nil {
		writeError(w, http.StatusNotImplemented, "evolution_requests service not configured")
		return
	}
	id := r.PathValue("id")
	caller := adminCaller(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "no authenticated user (JWT required for admin endpoints)")
		return
	}
	var body resolveReq
	if r.ContentLength > 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	if err := h.evolutionRequests.Resolve(r.Context(), id, caller, body.ResolutionNote); err != nil {
		writeEvolutionRequestErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"resolved": true})
}

func (h *varianceHandler) rejectEvolutionRequest(w http.ResponseWriter, r *http.Request) {
	if h.evolutionRequests == nil {
		writeError(w, http.StatusNotImplemented, "evolution_requests service not configured")
		return
	}
	id := r.PathValue("id")
	caller := adminCaller(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "no authenticated user (JWT required for admin endpoints)")
		return
	}
	var body rejectReq
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.RejectionReason == "" {
		writeError(w, http.StatusBadRequest, "rejection_reason required")
		return
	}
	if err := h.evolutionRequests.Reject(r.Context(), id, caller, body.RejectionReason); err != nil {
		writeEvolutionRequestErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"rejected": true})
}

func writeEvolutionRequestErr(w http.ResponseWriter, err error) {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "required"):
		writeError(w, http.StatusBadRequest, msg)
	case strings.Contains(msg, "not found") || strings.Contains(msg, "not open"):
		writeError(w, http.StatusConflict, msg)
	default:
		writeError(w, http.StatusInternalServerError, msg)
	}
}

// ensure the package-level errors symbol stays referenced when variance-only
// builds strip unused imports.
var _ = errors.New
