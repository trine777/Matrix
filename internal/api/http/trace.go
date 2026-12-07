package http

// Trace query (RSN-022 follow-up): read-only Matrix-side timeline for one
// trace_id, merging admin_access_log + matrix_trace_events.
//
//	GET /api/admin/trace/{trace_id}?limit=N
//
// Admin-gated (D34). Response shape is consumed directly by
// box-model/scripts/trace_merge.py (MATRIX_URL mode), replacing the manual
// psql export.

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	pgstore "github.com/windborneos/matrix/internal/store/postgres"
)

// TraceQuerier reads a trace timeline. Implemented by pgstore.TraceStore.
type TraceQuerier interface {
	QueryTrace(ctx context.Context, traceID string, limit int) ([]pgstore.TraceTimelineEntry, error)
}

// TraceQueryResp is the response of GET /api/admin/trace/{trace_id}.
type TraceQueryResp struct {
	TraceID string                       `json:"trace_id"`
	Count   int                          `json:"count"`
	Events  []pgstore.TraceTimelineEntry `json:"events"`
}

// RegisterTraceRoutes mounts the trace query endpoint behind adminMW.
// A nil querier or nil adminMW registers a fail-closed 503 stub.
func RegisterTraceRoutes(mux *http.ServeMux, q TraceQuerier, adminMW func(http.Handler) http.Handler) {
	const pattern = "GET /api/admin/trace/{trace_id}"
	if q == nil || adminMW == nil {
		mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusServiceUnavailable, "trace query disabled: no database or admin auth configured")
		}))
		return
	}
	mux.Handle(pattern, adminMW(http.HandlerFunc(traceQueryHandler(q))))
}

func traceQueryHandler(q TraceQuerier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		traceID := strings.TrimSpace(r.PathValue("trace_id"))
		if traceID == "" || len(traceID) > 256 {
			writeError(w, http.StatusBadRequest, "trace_id required (max 256 chars)")
			return
		}
		limit := 0
		if s := r.URL.Query().Get("limit"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n <= 0 {
				writeError(w, http.StatusBadRequest, "limit must be a positive integer")
				return
			}
			limit = n
		}
		events, err := q.QueryTrace(r.Context(), traceID, limit)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "trace query failed")
			return
		}
		if events == nil {
			events = []pgstore.TraceTimelineEntry{}
		}
		writeJSON(w, http.StatusOK, TraceQueryResp{TraceID: traceID, Count: len(events), Events: events})
	}
}
