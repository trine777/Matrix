// Package tests — HTTP-level integration tests.
//
// These tests exercise the full HTTP routing + handler + service layer,
// verifying JSON serialization, status codes, and end-to-end request flow.
package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	handler "github.com/windborneos/matrix/internal/api/http"
	"github.com/windborneos/matrix/internal/service"
)

// setupHTTPServer creates an httptest.Server wired to real handlers + mock store.
func setupHTTPServer(t *testing.T) (*httptest.Server, *e2eStore) {
	t.Helper()
	store := newE2EStore()
	setupE2ERoom(store)

	pluginSvc := service.NewPluginService(store)
	reviewSvc := service.NewReviewService(store)

	mux := http.NewServeMux()
	handler.RegisterPluginRoutes(mux, pluginSvc)
	handler.RegisterReviewRoutes(mux, reviewSvc)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, store
}

func postJSON(t *testing.T, url string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var result map[string]any
	_ = json.Unmarshal(raw, &result)
	return resp.StatusCode, result
}

func getJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var result map[string]any
	_ = json.Unmarshal(raw, &result)
	return resp.StatusCode, result
}

// ─── HTTP E2E: Normal chain ──────────────────────────────────────────────────
// Full chain through HTTP: request-plugin → enter-room → submit → finish → submit → finish → review → close

func TestHTTP_NormalChain(t *testing.T) {
	srv, store := setupHTTPServer(t)

	// 1. request-plugin
	code, body := postJSON(t, srv.URL+"/api/plugin/request-plugin", map[string]string{
		"room_definition_id": "room-1",
		"agent_id":           "agent-1",
		"credentials":        "test",
	})
	if code != 200 {
		t.Fatalf("request-plugin: expected 200, got %d: %v", code, body)
	}
	if body["verified"] != true {
		t.Fatalf("request-plugin: expected verified=true, got %v", body["verified"])
	}

	// 2. enter-room
	code, body = postJSON(t, srv.URL+"/api/plugin/enter-room", map[string]string{
		"room_definition_id":    "room-1",
		"task_id":               "task-1",
		"agent_id":              "agent-1",
		"enter_room_request_id": "er-http-1",
	})
	if code != 200 {
		t.Fatalf("enter-room: expected 200, got %d: %v", code, body)
	}
	instanceID, _ := body["instance_id"].(string)
	seatID, _ := body["seat_id"].(string)
	if instanceID == "" || seatID == "" {
		t.Fatal("enter-room: missing instance_id or seat_id")
	}
	// Verify lease_generation is returned (Fix 1 validation).
	leaseGen, ok := body["lease_generation"].(float64)
	if !ok || leaseGen < 1 {
		t.Fatalf("enter-room: expected lease_generation >= 1, got %v", body["lease_generation"])
	}
	if body["contract"] == nil {
		t.Fatal("enter-room: missing contract")
	}

	// 3. get-contract
	code, body = getJSON(t, srv.URL+"/api/plugin/contract/"+instanceID)
	if code != 200 {
		t.Fatalf("get-contract: expected 200, got %d: %v", code, body)
	}

	// 4. submit-artifact node-prod
	code, body = postJSON(t, srv.URL+"/api/plugin/submit-artifact", map[string]any{
		"instance_id":       instanceID,
		"node_id":           "node-prod",
		"artifact_type":     "content",
		"content":           map[string]string{"title": "hello"},
		"submit_request_id": "sa-http-1",
	})
	if code != 200 {
		t.Fatalf("submit-artifact-1: expected 200, got %d: %v", code, body)
	}

	// 5. finish-node-1 (advance)
	code, body = postJSON(t, srv.URL+"/api/plugin/finish-node", map[string]any{
		"instance_id":       instanceID,
		"finish_request_id": "fn-http-1",
	})
	if code != 200 {
		t.Fatalf("finish-node-1: expected 200, got %d: %v", code, body)
	}
	if body["result"] != "next_node" {
		t.Fatalf("finish-node-1: expected next_node, got %v", body["result"])
	}

	// 6. submit-artifact node-val
	code, body = postJSON(t, srv.URL+"/api/plugin/submit-artifact", map[string]any{
		"instance_id":       instanceID,
		"node_id":           "node-val",
		"artifact_type":     "content",
		"content":           map[string]string{"result": "pass"},
		"submit_request_id": "sa-http-2",
	})
	if code != 200 {
		t.Fatalf("submit-artifact-2: expected 200, got %d: %v", code, body)
	}

	// 7. finish-node-2 (complete → pending_review)
	code, body = postJSON(t, srv.URL+"/api/plugin/finish-node", map[string]any{
		"instance_id":       instanceID,
		"finish_request_id": "fn-http-2",
	})
	if code != 200 {
		t.Fatalf("finish-node-2: expected 200, got %d: %v", code, body)
	}
	if body["result"] != "pending_review" {
		t.Fatalf("finish-node-2: expected pending_review, got %v", body["result"])
	}

	// 8. review-status
	code, body = getJSON(t, srv.URL+"/api/review/status/task-1")
	if code != 200 {
		t.Fatalf("review-status: expected 200, got %d: %v", code, body)
	}
	if body["status"] != "pending_review" {
		t.Fatalf("review-status: expected pending_review, got %v", body["status"])
	}

	// 9. review-submit approved
	store.artSummaries[instanceID] = []service.ArtifactSummary{{ArtifactID: "art-http"}}
	code, body = postJSON(t, srv.URL+"/api/review/submit", map[string]string{
		"task_id":           "task-1",
		"instance_id":       instanceID,
		"decision":          "approved",
		"reviewer_id":       "reviewer-1",
		"review_request_id": "rr-http-1",
	})
	if code != 200 {
		t.Fatalf("review-submit: expected 200, got %d: %v", code, body)
	}
	if body["task_status"] != "approved" {
		t.Fatalf("review-submit: expected approved, got %v", body["task_status"])
	}

	// 10. close-task
	code, body = postJSON(t, srv.URL+"/api/review/close", map[string]string{
		"task_id":          "task-1",
		"close_request_id": "cr-http-1",
	})
	if code != 200 {
		t.Fatalf("close-task: expected 200, got %d: %v", code, body)
	}
	if body["status"] != "closed" {
		t.Fatalf("close-task: expected closed, got %v", body["status"])
	}
}

// ─── HTTP E2E: Error mapping ─────────────────────────────────────────────────
// Verify HTTP status codes map correctly for various error conditions.

func TestHTTP_ErrorMapping(t *testing.T) {
	srv, _ := setupHTTPServer(t)

	// 403: enter-room without request-plugin
	code, _ := postJSON(t, srv.URL+"/api/plugin/enter-room", map[string]string{
		"room_definition_id":    "room-1",
		"task_id":               "task-1",
		"agent_id":              "agent-1",
		"enter_room_request_id": "er-err-1",
	})
	if code != 403 {
		t.Errorf("enter-room without auth: expected 403, got %d", code)
	}

	// 422: missing required field
	code, _ = postJSON(t, srv.URL+"/api/plugin/request-plugin", map[string]string{
		"agent_id": "agent-1",
	})
	if code != 422 {
		t.Errorf("missing room_definition_id: expected 422, got %d", code)
	}

	// 404: review-status for nonexistent task
	code, _ = getJSON(t, srv.URL+"/api/review/status/nonexistent")
	if code != 404 {
		t.Errorf("review nonexistent task: expected 404, got %d", code)
	}

	// 409: review-submit on non-pending_review task
	code, _ = postJSON(t, srv.URL+"/api/review/submit", map[string]string{
		"task_id":           "task-1",
		"instance_id":       "i",
		"decision":          "approved",
		"reviewer_id":       "reviewer-1",
		"review_request_id": "rr-err-1",
	})
	if code != 409 {
		t.Errorf("review on assigned task: expected 409, got %d", code)
	}
}

// ─── HTTP E2E: Heartbeat after enter-room ────────────────────────────────────
// Validates that lease_generation from enter-room enables heartbeat.

func TestHTTP_HeartbeatAfterEnterRoom(t *testing.T) {
	srv, _ := setupHTTPServer(t)

	// Setup: request-plugin + enter-room
	postJSON(t, srv.URL+"/api/plugin/request-plugin", map[string]string{
		"room_definition_id": "room-1",
		"agent_id":           "agent-1",
		"credentials":        "test",
	})
	code, body := postJSON(t, srv.URL+"/api/plugin/enter-room", map[string]string{
		"room_definition_id":    "room-1",
		"task_id":               "task-1",
		"agent_id":              "agent-1",
		"enter_room_request_id": "er-hb-1",
	})
	if code != 200 {
		t.Fatalf("enter-room: %d", code)
	}

	instanceID := body["instance_id"].(string)
	seatID := body["seat_id"].(string)
	leaseGen := int(body["lease_generation"].(float64))

	// Heartbeat using lease_generation from enter-room response.
	code, hbBody := postJSON(t, srv.URL+"/api/plugin/heartbeat", map[string]any{
		"instance_id":      instanceID,
		"seat_id":          seatID,
		"lease_generation": leaseGen,
	})
	if code != 200 {
		t.Fatalf("heartbeat: expected 200, got %d: %v", code, hbBody)
	}
	if hbBody["renewed"] != true {
		t.Errorf("heartbeat: expected renewed=true, got %v", hbBody["renewed"])
	}
}

// ─── HTTP E2E: Disconnect + Resume ───────────────────────────────────────────

func TestHTTP_DisconnectResume(t *testing.T) {
	srv, store := setupHTTPServer(t)

	// Setup through enter-room.
	postJSON(t, srv.URL+"/api/plugin/request-plugin", map[string]string{
		"room_definition_id": "room-1",
		"agent_id":           "agent-1",
		"credentials":        "test",
	})
	code, body := postJSON(t, srv.URL+"/api/plugin/enter-room", map[string]string{
		"room_definition_id":    "room-1",
		"task_id":               "task-1",
		"agent_id":              "agent-1",
		"enter_room_request_id": "er-dc-http",
	})
	if code != 200 {
		t.Fatalf("enter-room: %d", code)
	}
	instanceID := body["instance_id"].(string)

	// Simulate disconnect: set instance to blocked + resumable.
	store.instances[instanceID].Status = "blocked"
	store.instances[instanceID].Resumable = true
	for _, seat := range store.seats {
		if seat.InstanceID == instanceID {
			seat.Status = "released"
		}
	}

	// Resume via HTTP.
	code, body = postJSON(t, srv.URL+"/api/plugin/resume-instance", map[string]string{
		"instance_id":        instanceID,
		"agent_id":           "agent-1",
		"resume_request_id":  "res-http-1",
	})
	if code != 200 {
		t.Fatalf("resume-instance: expected 200, got %d: %v", code, body)
	}
	if body["contract"] == nil {
		t.Fatal("resume: missing contract")
	}
	if body["lease_generation"] == nil {
		t.Fatal("resume: missing lease_generation")
	}
}
