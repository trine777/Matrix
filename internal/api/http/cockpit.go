package http

import (
	"net/http"
	"time"

	"github.com/windborneos/matrix/internal/service"
)

type cockpitHandler struct {
	svc *service.CockpitService
}

// CockpitHandler returns the dashboard handler for middleware wrapping.
func CockpitHandler(svc *service.CockpitService) func(http.ResponseWriter, *http.Request) {
	h := &cockpitHandler{svc: svc}
	return h.getDashboard
}

func (h *cockpitHandler) getDashboard(w http.ResponseWriter, r *http.Request) {
	// userID may be empty when service is in public mode (no tokenSvc injected).
	// Service layer decides whether to enforce auth based on its own config.
	userID := UserIDFromContext(r.Context())

	q := r.URL.Query()
	areaID := q.Get("area_id")
	if areaID == "" {
		writeError(w, http.StatusBadRequest, "area_id query parameter required")
		return
	}

	// Default: last 7 days.
	until := time.Now()
	since := until.AddDate(0, 0, -7)

	if v := q.Get("since"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "since must be RFC3339 format")
			return
		}
		since = t
	}
	if v := q.Get("until"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "until must be RFC3339 format")
			return
		}
		until = t
	}

	dash, err := h.svc.GetDashboard(r.Context(), userID, areaID, since, until)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dash)
}
