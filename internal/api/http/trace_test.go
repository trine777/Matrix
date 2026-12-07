package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	pgstore "github.com/windborneos/matrix/internal/store/postgres"
)

type mockTraceQuerier struct {
	lastTraceID string
	lastLimit   int
	events      []pgstore.TraceTimelineEntry
	err         error
}

func (m *mockTraceQuerier) QueryTrace(_ context.Context, traceID string, limit int) ([]pgstore.TraceTimelineEntry, error) {
	m.lastTraceID = traceID
	m.lastLimit = limit
	return m.events, m.err
}

type mockTraceRecorder struct {
	mu     sync.Mutex
	events []pgstore.TraceEvent
	ch     chan pgstore.TraceEvent
}

func newMockTraceRecorder() *mockTraceRecorder {
	return &mockTraceRecorder{ch: make(chan pgstore.TraceEvent, 8)}
}

func (m *mockTraceRecorder) RecordTraceEvent(_ context.Context, e pgstore.TraceEvent) error {
	m.mu.Lock()
	m.events = append(m.events, e)
	m.mu.Unlock()
	select {
	case m.ch <- e:
	default:
	}
	return nil
}

func addAdminHeaders(r *http.Request, token string) {
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("X-Caller-ID", "trine")
	r.Header.Set("X-Agent-Framework", "script")
	r.Header.Set("X-Agent-Model", "trace-merge")
}

func TestTraceQuery_AuthorizedReturnsTimeline(t *testing.T) {
	status200 := 200
	authTrue := true
	dur := int64(42)
	q := &mockTraceQuerier{
		events: []pgstore.TraceTimelineEntry{
			{
				TS:         time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC),
				System:     "matrix",
				Source:     "admin",
				Op:         "matrix.admin.create_task",
				TraceID:    "trace-e2e-1",
				CallerID:   "trine",
				Framework:  "codex",
				Model:      "gpt-5",
				Method:     "POST",
				Path:       "/api/admin/create-task",
				StatusCode: &status200,
				AuthOK:     &authTrue,
			},
			{
				TS:         time.Date(2026, 12, 7, 2, 0, 1, 0, time.UTC),
				System:     "matrix",
				Source:     "plugin",
				Op:         "matrix.enter_room",
				TraceID:    "trace-e2e-1",
				CallerID:   "trine",
				Framework:  "codex",
				Model:      "gpt-5",
				Method:     "POST",
				Path:       "/api/plugin/enter-room",
				StatusCode: &status200,
				DurationMs: &dur,
				Refs:       map[string]string{"task_id": "t-1", "instance_id": "inst-1"},
			},
		},
	}

	mux := http.NewServeMux()
	adminMW := RequireAdminToken(AdminAuthConfig{
		PrimaryToken: "super-secret-token",
		Mode:         AdminAuthModeEnforce,
	})
	RegisterTraceRoutes(mux, q, adminMW)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/trace/trace-e2e-1?limit=50", nil)
	addAdminHeaders(req, "super-secret-token")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if q.lastTraceID != "trace-e2e-1" || q.lastLimit != 50 {
		t.Fatalf("unexpected query args: traceID=%q limit=%d", q.lastTraceID, q.lastLimit)
	}
	var resp TraceQueryResp
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.TraceID != "trace-e2e-1" || resp.Count != 2 || len(resp.Events) != 2 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Events[1].Refs["instance_id"] != "inst-1" {
		t.Fatalf("expected instance_id ref, got %+v", resp.Events[1].Refs)
	}
}

func TestTraceQuery_AuthAndValidationErrors(t *testing.T) {
	q := &mockTraceQuerier{}
	mux := http.NewServeMux()
	adminMW := RequireAdminToken(AdminAuthConfig{
		PrimaryToken: "super-secret-token",
		Mode:         AdminAuthModeEnforce,
	})
	RegisterTraceRoutes(mux, q, adminMW)

	// 1) Missing bearer token → 401
	req := httptest.NewRequest(http.MethodGet, "/api/admin/trace/t-1", nil)
	addAdminHeaders(req, "")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on missing token, got %d", rr.Code)
	}

	// 2) Invalid limit → 400
	req = httptest.NewRequest(http.MethodGet, "/api/admin/trace/t-1?limit=0", nil)
	addAdminHeaders(req, "super-secret-token")
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad limit, got %d", rr.Code)
	}

	// 3) Store failure → 500
	q.err = errors.New("db down")
	req = httptest.NewRequest(http.MethodGet, "/api/admin/trace/t-1", nil)
	addAdminHeaders(req, "super-secret-token")
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on store error, got %d", rr.Code)
	}
}

func TestTraceQuery_FailClosedWhenDisabled(t *testing.T) {
	mux := http.NewServeMux()
	RegisterTraceRoutes(mux, nil, nil)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/admin/trace/t-1", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when trace store disabled, got %d", rr.Code)
	}
}

func TestWithPluginTrace_PersistsEventAndRefs(t *testing.T) {
	rec := newMockTraceRecorder()
	SetPluginTraceRecorder(rec)
	t.Cleanup(func() { SetPluginTraceRecorder(nil) })

	h := withPluginTrace(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		noteTraceRefs(r.Context(), "instance_id", "inst-99", "artifact_id", "art-7", "empty", "")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/plugin/submit-artifact", nil)
	req.Header.Set("X-Trace-ID", "trace-plugin-1")
	req.Header.Set("X-Caller-ID", "trine")
	req.Header.Set("X-Agent-Framework", "claude-code")
	req.Header.Set("X-Agent-Model", "claude-opus")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	select {
	case ev := <-rec.ch:
		if ev.TraceID != "trace-plugin-1" || ev.Op != "matrix.submit_artifact" {
			t.Fatalf("unexpected trace event: %+v", ev)
		}
		if ev.CallerID != "trine" || ev.Framework != "claude-code" || ev.Model != "claude-opus" {
			t.Fatalf("unexpected attribution: %+v", ev)
		}
		if ev.StatusCode != http.StatusCreated {
			t.Fatalf("expected status 201, got %d", ev.StatusCode)
		}
		if ev.Refs["instance_id"] != "inst-99" || ev.Refs["artifact_id"] != "art-7" {
			t.Fatalf("unexpected refs: %+v", ev.Refs)
		}
		if _, exists := ev.Refs["empty"]; exists {
			t.Fatalf("empty ref value should be omitted: %+v", ev.Refs)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for async trace event write")
	}
}

func TestOpFromPath(t *testing.T) {
	cases := map[string]string{
		"/api/plugin/enter-room":       "matrix.enter_room",
		"/api/plugin/contract/inst-1":  "matrix.contract",
		"/api/plugin/finish-node":      "matrix.finish_node",
		"/api/admin/register-room":     "matrix.admin.register_room",
		"/api/area/area-1/define-flow": "matrix.area.define_flow",
		"/api/box/box-1/store":         "matrix.box.store",
		"/health":                      "matrix.http",
	}
	for path, want := range cases {
		if got := pgstore.OpFromPath(path); got != want {
			t.Errorf("OpFromPath(%q) = %q, want %q", path, got, want)
		}
	}
}
