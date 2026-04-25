package http_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	handler "github.com/windborneos/matrix/internal/api/http"
)

func setupMux() *http.ServeMux {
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
	// Passthrough middleware for general routing smoke tests.
	passthrough := func(h http.Handler) http.Handler { return h }
	handler.RegisterAdminRoutes(mux, nil, passthrough)
	handler.RegisterPluginRoutes(mux, nil)
	handler.RegisterReviewRoutes(mux, nil)
	handler.RegisterDeployRoutes(mux, nil, "")
	handler.RegisterEvolveRoutes(mux, nil, passthrough)
	return mux
}

func TestRoot(t *testing.T) {
	mux := setupMux()
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body map[string]string
	json.NewDecoder(w.Body).Decode(&body)
	if body["name"] != "Matrix v1" {
		t.Fatalf("expected Matrix v1, got %s", body["name"])
	}
}

func TestHealth(t *testing.T) {
	mux := setupMux()
	r := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestPixelHealth(t *testing.T) {
	mux := setupMux()
	r := httptest.NewRequest("GET", "/api/pixel/health", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestAdminStubs(t *testing.T) {
	paths := []string{
		"/api/admin/register-skill",
		"/api/admin/register-cell",
		"/api/admin/register-node-template",
		"/api/admin/register-workflow",
		"/api/admin/register-room",
		"/api/admin/room-add-node",
		"/api/admin/room-remove-node",
		"/api/admin/room-evolve",
		"/api/admin/create-task",
		"/api/admin/accept-task",
		"/api/admin/reset-task",
	}
	mux := setupMux()
	for _, path := range paths {
		r := httptest.NewRequest("POST", path, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 501 {
			t.Errorf("%s: expected 501, got %d", path, w.Code)
		}
	}
}

func TestAdminQueryStubs(t *testing.T) {
	cases := []struct {
		method string
		path   string
	}{
		{"GET", "/api/admin/rooms"},
		{"GET", "/api/admin/tasks"},
		{"GET", "/api/admin/tasks/test-task-id"},
	}
	mux := setupMux()
	for _, tc := range cases {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 501 {
			t.Errorf("%s %s: expected 501, got %d", tc.method, tc.path, w.Code)
		}
	}
}

func TestPluginStubs(t *testing.T) {
	cases := []struct {
		method string
		path   string
	}{
		{"POST", "/api/plugin/request-plugin"},
		{"POST", "/api/plugin/enter-room"},
		{"GET", "/api/plugin/contract/test-instance"},
		{"POST", "/api/plugin/submit-artifact"},
		{"POST", "/api/plugin/finish-node"},
		{"POST", "/api/plugin/heartbeat"},
		{"POST", "/api/plugin/resume-instance"},
		{"POST", "/api/plugin/force-release-seat"},
	}
	mux := setupMux()
	for _, tc := range cases {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 501 {
			t.Errorf("%s %s: expected 501, got %d", tc.method, tc.path, w.Code)
		}
	}
}

func TestReviewStubs(t *testing.T) {
	cases := []struct {
		method string
		path   string
	}{
		{"GET", "/api/review/status/test-task"},
		{"POST", "/api/review/submit"},
		{"POST", "/api/review/close"},
		{"POST", "/api/review/abandon"},
	}
	mux := setupMux()
	for _, tc := range cases {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 501 {
			t.Errorf("%s %s: expected 501, got %d", tc.method, tc.path, w.Code)
		}
	}
}

func TestRequestIDHeader(t *testing.T) {
	mux := setupMux()
	srv := handler.RequestLogging(mux)
	r := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, r)
	if w.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected X-Request-ID header")
	}
}

func TestRequestIDPassthrough(t *testing.T) {
	mux := setupMux()
	srv := handler.RequestLogging(mux)
	r := httptest.NewRequest("GET", "/health", nil)
	r.Header.Set("X-Request-ID", "custom-id")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, r)
	if w.Header().Get("X-Request-ID") != "custom-id" {
		t.Fatalf("expected custom-id, got %s", w.Header().Get("X-Request-ID"))
	}
}
