package http

import "net/http"

func RegisterPluginRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/plugin/request-plugin", notImplemented)
	mux.HandleFunc("POST /api/plugin/enter-room", notImplemented)
	mux.HandleFunc("GET /api/plugin/contract/{instance_id}", notImplemented)
	mux.HandleFunc("POST /api/plugin/submit-artifact", notImplemented)
	mux.HandleFunc("POST /api/plugin/finish-node", notImplemented)
	mux.HandleFunc("POST /api/plugin/heartbeat", notImplemented)
	mux.HandleFunc("POST /api/plugin/resume-instance", notImplemented)
	mux.HandleFunc("POST /api/plugin/force-release-seat", notImplemented)
}
