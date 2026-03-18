package http

import (
	"encoding/json"
	"net/http"
)

var GitSHA = "dev"

func RegisterPixelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/pixel/health", pixelHealth)
}

func pixelHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"version": "1.0.0",
		"sha":     GitSHA,
	})
}
