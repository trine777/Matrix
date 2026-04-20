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
	"strings"

	"github.com/windborneos/matrix/internal/service/variance"
)

type varianceHandler struct {
	feedback *variance.FeedbackService
}

// RegisterVarianceRoutes mounts F1 routing-governance endpoints.
// Caller passes nil services to keep them disabled (handler returns 501).
func RegisterVarianceRoutes(mux *http.ServeMux, feedback *variance.FeedbackService) {
	h := &varianceHandler{feedback: feedback}
	mux.HandleFunc("POST /api/workflow/{room_id}/path/{path_id}/feedback", h.postFeedback)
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

// ensure the package-level errors symbol stays referenced when variance-only
// builds strip unused imports.
var _ = errors.New
