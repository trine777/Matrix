// Package tests contains integration and end-to-end tests.
//
// Unit tests live alongside source code (internal/*_test.go).
// This directory holds tests that exercise the full server or cross-cutting concerns.
package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	handler "github.com/windborneos/matrix/internal/api/http"
)

// newTestServer builds the full mux identical to cmd/matrix-api/main.go.
func newTestServer() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"name":"Matrix v1","status":"running"}`))
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})
	handler.RegisterPixelRoutes(mux)
	// D34 passthrough: smoke test uses nil services, focuses on routing.
	passthrough := func(h http.Handler) http.Handler { return h }
	handler.RegisterAdminRoutes(mux, nil, passthrough)
	handler.RegisterPluginRoutes(mux, nil)
	handler.RegisterReviewRoutes(mux, nil)
	handler.RegisterDeployRoutes(mux, nil, "")
	return handler.RequestLogging(mux)
}

// TestSmoke_HealthEndpoint verifies the health endpoint returns 200 with correct body.
func TestSmoke_HealthEndpoint(t *testing.T) {
	srv := newTestServer()
	r := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, r)

	if w.Code != 200 {
		t.Fatalf("GET /health: expected 200, got %d", w.Code)
	}
	var body map[string]string
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("expected status=ok, got %s", body["status"])
	}
}

// TestSmoke_AllRoutesMounted checks every expected route returns a non-404 status.
func TestSmoke_AllRoutesMounted(t *testing.T) {
	routes := []struct {
		method string
		path   string
		expect int
	}{
		// Implemented
		{"GET", "/", 200},
		{"GET", "/health", 200},
		{"GET", "/api/pixel/health", 200},
		// Admin stubs
		{"POST", "/api/admin/register-skill", 501},
		{"POST", "/api/admin/register-cell", 501},
		{"POST", "/api/admin/register-node-template", 501},
		{"POST", "/api/admin/register-workflow", 501},
		{"POST", "/api/admin/register-room", 501},
		// Plugin stubs
		{"POST", "/api/plugin/request-plugin", 501},
		{"POST", "/api/plugin/enter-room", 501},
		{"GET", "/api/plugin/contract/test-id", 501},
		{"POST", "/api/plugin/submit-artifact", 501},
		{"POST", "/api/plugin/finish-node", 501},
		{"POST", "/api/plugin/heartbeat", 501},
		{"POST", "/api/plugin/resume-instance", 501},
		{"POST", "/api/plugin/force-release-seat", 501},
		// Review stubs
		{"GET", "/api/review/status/test-task", 501},
		{"POST", "/api/review/submit", 501},
		{"POST", "/api/review/close", 501},
		{"POST", "/api/review/abandon", 501},
		// Deploy stubs
		{"POST", "/api/deploy/room", 501},
	}

	srv := newTestServer()
	for _, tc := range routes {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != tc.expect {
			t.Errorf("%s %s: expected %d, got %d", tc.method, tc.path, tc.expect, w.Code)
		}
	}
}

// TestSmoke_UnknownRouteReturns404 ensures unregistered paths return 404.
func TestSmoke_UnknownRouteReturns404(t *testing.T) {
	srv := newTestServer()
	r := httptest.NewRequest("GET", "/api/nonexistent", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}
