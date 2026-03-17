package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	handler "github.com/windborneos/matrix/internal/api/http"
	"github.com/windborneos/matrix/internal/service"
)

const testDeployToken = "test-token-secret"

func setupDeployMux(svc *service.DeployService) *http.ServeMux {
	mux := http.NewServeMux()
	handler.RegisterDeployRoutes(mux, svc, testDeployToken)
	return mux
}

func addDeployAuth(r *http.Request) *http.Request {
	r.Header.Set("Authorization", "Bearer "+testDeployToken)
	return r
}

func TestDeploy_NilService_Returns501(t *testing.T) {
	mux := setupDeployMux(nil)
	body, _ := json.Marshal(service.DeployRoomReq{
		BundleDir: "/tmp/bundle", TargetEnv: "staging", ReleaseID: "rel-1",
	})
	r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestDeploy_NoAuth_Returns401(t *testing.T) {
	svc := service.NewDeployService(&stubValidator{}, nil, nil, nil)
	mux := setupDeployMux(svc)
	body, _ := json.Marshal(service.DeployRoomReq{
		BundleDir: "/tmp/bundle", TargetEnv: "staging", ReleaseID: "rel-1",
	})
	r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestDeploy_InvalidJSON_Returns400(t *testing.T) {
	svc := service.NewDeployService(&stubValidator{}, nil, nil, nil)
	mux := setupDeployMux(svc)

	r := addDeployAuth(httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBufferString("not json")))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestDeploy_MissingFields_Returns400(t *testing.T) {
	svc := service.NewDeployService(&stubValidator{}, nil, nil, nil)
	mux := setupDeployMux(svc)

	cases := []struct {
		name string
		req  service.DeployRoomReq
	}{
		{"no bundle_dir", service.DeployRoomReq{TargetEnv: "staging", ReleaseID: "rel-1"}},
		{"no target_env", service.DeployRoomReq{BundleDir: "/tmp/b", ReleaseID: "rel-1"}},
		{"no release_id", service.DeployRoomReq{BundleDir: "/tmp/b", TargetEnv: "staging"}},
		{"all empty", service.DeployRoomReq{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(tc.req)
			r := addDeployAuth(httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body)))
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d; body: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestDeploy_InvalidReleaseID_Returns400(t *testing.T) {
	svc := service.NewDeployService(&stubValidator{}, nil, nil, nil)
	mux := setupDeployMux(svc)

	cases := []struct {
		name      string
		releaseID string
	}{
		{"LIKE wildcard %", "rel-%"},
		{"path traversal in id", "../etc/passwd"},
		{"spaces", "rel 1"},
		{"shell metachar", "rel;drop"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(service.DeployRoomReq{
				BundleDir: "/tmp/bundle", TargetEnv: "staging", ReleaseID: tc.releaseID,
			})
			r := addDeployAuth(httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body)))
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != http.StatusBadRequest {
				t.Errorf("expected 400 for release_id %q, got %d; body: %s",
					tc.releaseID, w.Code, w.Body.String())
			}
		})
	}
}

func TestDeploy_PathTraversal_Returns400(t *testing.T) {
	svc := service.NewDeployService(&stubValidator{}, nil, nil, nil)
	mux := setupDeployMux(svc)

	body, _ := json.Marshal(service.DeployRoomReq{
		BundleDir: "/tmp/../etc/shadow", TargetEnv: "staging", ReleaseID: "rel-1",
	})
	r := addDeployAuth(httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for path traversal, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestDeploy_StubRouteRegistered(t *testing.T) {
	mux := setupMux() // uses nil svc via routes_test.go setupMux
	body, _ := json.Marshal(service.DeployRoomReq{
		BundleDir: "/tmp/bundle", TargetEnv: "staging", ReleaseID: "rel-1",
	})
	r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501 from stub mux, got %d", w.Code)
	}
}

// stubValidator is a BundleValidator that always passes.
type stubValidator struct{}

func (v *stubValidator) Validate(_ context.Context, _ string) (*service.BundleValidationResult, error) {
	return &service.BundleValidationResult{Passed: true}, nil
}
