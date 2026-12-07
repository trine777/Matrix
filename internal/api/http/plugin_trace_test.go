package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWithPluginTrace_EchoesAndStores(t *testing.T) {
	var got pluginTrace
	h := withPluginTrace(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = traceFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/plugin/enter-room", nil)
	req.Header.Set("X-Trace-ID", "trace-9")
	req.Header.Set("X-Caller-ID", "trine")
	req.Header.Set("X-Agent-Framework", "codex")
	req.Header.Set("X-Agent-Model", "gpt-5-codex")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if got.TraceID != "trace-9" || got.CallerID != "trine" ||
		got.Framework != "codex" || got.Model != "gpt-5-codex" {
		t.Fatalf("trace not captured: %+v", got)
	}
	if rr.Header().Get("X-Trace-ID") != "trace-9" {
		t.Fatalf("trace header not echoed: %q", rr.Header().Get("X-Trace-ID"))
	}
}

func TestWithPluginTrace_GeneratesWhenMissing(t *testing.T) {
	var got pluginTrace
	h := withPluginTrace(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = traceFromContext(r.Context())
	}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/plugin/contract/x", nil))

	if !strings.HasPrefix(got.TraceID, "mtx-") {
		t.Fatalf("expected generated trace id, got %q", got.TraceID)
	}
	if rr.Header().Get("X-Trace-ID") != got.TraceID {
		t.Fatal("generated trace not echoed")
	}
}

func TestWithPluginTrace_LegacyHeaderAliases(t *testing.T) {
	var got pluginTrace
	h := withPluginTrace(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = traceFromContext(r.Context())
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/plugin/submit-artifact", nil)
	req.Header.Set("X-Framework", "claude-code")
	req.Header.Set("X-Model", "claude-opus")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if got.Framework != "claude-code" || got.Model != "claude-opus" {
		t.Fatalf("legacy aliases not honored: %+v", got)
	}
}
