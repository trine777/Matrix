package http

import "net/http"

func RegisterReviewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/review/status/{task_id}", notImplemented)
	mux.HandleFunc("POST /api/review/submit", notImplemented)
	mux.HandleFunc("POST /api/review/close", notImplemented)
	mux.HandleFunc("POST /api/review/abandon", notImplemented)
}
