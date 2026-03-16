package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/windborneos/matrix/internal/api/http/reqid"
)

// RequestLogging logs method, path, status, and duration for every request.
func RequestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := reqid.FromRequest(r)
		start := time.Now()

		rw := &responseWriter{ResponseWriter: w, status: 200}
		rw.Header().Set("X-Request-ID", id)

		next.ServeHTTP(rw, r)

		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rw.status,
			"ms", time.Since(start).Milliseconds(),
			"req_id", id,
		)
	})
}

type responseWriter struct {
	http.ResponseWriter
	status int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.status = code
	rw.ResponseWriter.WriteHeader(code)
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	json.NewEncoder(w).Encode(map[string]string{"detail": "Not implemented"})
}
