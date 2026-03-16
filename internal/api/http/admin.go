package http

import "net/http"

func RegisterAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/admin/register-skill", notImplemented)
	mux.HandleFunc("POST /api/admin/register-cell", notImplemented)
	mux.HandleFunc("POST /api/admin/register-node-template", notImplemented)
	mux.HandleFunc("POST /api/admin/register-workflow", notImplemented)
	mux.HandleFunc("POST /api/admin/register-room", notImplemented)
}
