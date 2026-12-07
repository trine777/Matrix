package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type stubWMClient struct {
	guidance *WMGuidance
	err      error
	calls    int
	lastDom  string
	lastAttr TraceAttribution
}

func (s *stubWMClient) Guidance(ctx context.Context, domain string) (*WMGuidance, error) {
	s.calls++
	s.lastDom = domain
	s.lastAttr = TraceAttributionFrom(ctx)
	return s.guidance, s.err
}

func sampleWMGuidance(score int, label string) *WMGuidance {
	g := &WMGuidance{Domain: "windborne"}
	g.Health.Score = score
	g.Health.Label = label
	g.Health.Summary = "2 critical gaps detected"
	g.Actions = []struct {
		Priority string `json:"priority"`
		Title    string `json:"title"`
		Reason   string `json:"reason"`
		Source   string `json:"source"`
	}{
		{Priority: "critical", Title: "补齐 payment dead-letter 告警", Reason: "webhook 异常无告警", Source: "gap"},
		{Priority: "recommended", Title: "补充 entitlement 契约测试", Reason: "下游未覆盖", Source: "composition"},
		{Priority: "optional", Title: "整理归档节点", Reason: "清理历史噪音", Source: "evolution"},
	}
	return g
}

func TestRunWorldModelGates_SoftModeNeverBlocks(t *testing.T) {
	raw := json.RawMessage(`[{
		"gate_id": "gate-wm-soft",
		"applies_to": ["nt-1"],
		"world_model": {
			"domain": "windborne",
			"mode": "soft",
			"min_health": 80,
			"block_on": ["critical"],
			"max_advisories": 2
		}
	}]`)
	client := &stubWMClient{guidance: sampleWMGuidance(45, "有风险")}

	res, reasons := RunWorldModelGates(context.Background(), client, "nt-1", raw)
	if res == nil {
		t.Fatal("expected WorldModelGateResult, got nil")
	}
	if !res.Passed || len(reasons) != 0 {
		t.Fatalf("soft gate must never block: passed=%v reasons=%v", res.Passed, reasons)
	}
	if len(res.Gates) != 1 {
		t.Fatalf("expected 1 gate run, got %d", len(res.Gates))
	}
	run := res.Gates[0]
	if !run.Available || run.HealthScore == nil || *run.HealthScore != 45 {
		t.Fatalf("unexpected health run: %+v", run)
	}
	if len(run.Advisories) != 2 {
		t.Fatalf("expected max_advisories=2 to cap advisories, got %d", len(run.Advisories))
	}
	if len(run.Violations) != 2 {
		t.Fatalf("soft mode should still surface what would block in Violations, got %v", run.Violations)
	}
	if run.Counts["critical"] != 1 || run.Counts["recommended"] != 1 {
		t.Fatalf("unexpected action counts: %+v", run.Counts)
	}
}

func TestRunWorldModelGates_HardModeBlocksOnViolations(t *testing.T) {
	raw := json.RawMessage(`[{
		"gate_id": "gate-wm-hard",
		"applies_to": ["nt-1"],
		"world_model": {
			"domain": "windborne",
			"mode": "hard",
			"min_health": 70
		}
	}]`)
	client := &stubWMClient{guidance: sampleWMGuidance(55, "需关注")}

	res, reasons := RunWorldModelGates(context.Background(), client, "nt-1", raw)
	if res == nil || res.Passed {
		t.Fatalf("expected hard gate to fail, got %+v", res)
	}
	// Should report both min_health violation and default block_on=[critical].
	if len(reasons) != 2 {
		t.Fatalf("expected 2 failure reasons, got %v", reasons)
	}
	if !strings.HasPrefix(reasons[0], "gate-wm-hard.wm:") {
		t.Fatalf("unexpected reason prefix: %q", reasons[0])
	}
}

func TestRunWorldModelGates_UnreachableFailOpenVsFailClosed(t *testing.T) {
	client := &stubWMClient{err: errors.New("connection refused")}

	// 1) Hard default (fail_closed=false) → fail-open with warning
	rawOpen := json.RawMessage(`[{
		"gate_id": "gate-open",
		"applies_to": ["nt-1"],
		"world_model": {"domain": "windborne", "mode": "hard"}
	}]`)
	res, reasons := RunWorldModelGates(context.Background(), client, "nt-1", rawOpen)
	if res == nil || !res.Passed || len(reasons) != 0 {
		t.Fatalf("expected fail-open when wm unreachable, got passed=%v reasons=%v", res.Passed, reasons)
	}
	if res.Gates[0].Available || !strings.Contains(res.Gates[0].Warning, "unavailable") {
		t.Fatalf("expected unavailable warning, got %+v", res.Gates[0])
	}

	// 2) Hard + fail_closed=true → blocks
	rawClosed := json.RawMessage(`[{
		"gate_id": "gate-closed",
		"applies_to": ["nt-1"],
		"world_model": {"domain": "windborne", "mode": "hard", "fail_closed": true}
	}]`)
	res2, reasons2 := RunWorldModelGates(context.Background(), nil, "nt-1", rawClosed)
	if res2 == nil || res2.Passed || len(reasons2) != 1 {
		t.Fatalf("expected fail-closed failure when client nil, got %+v reasons=%v", res2, reasons2)
	}
}

func TestRunWorldModelGates_SkipsUnrelatedNodes(t *testing.T) {
	raw := json.RawMessage(`[{
		"gate_id": "gate-other",
		"applies_to": ["nt-2"],
		"world_model": {"domain": "windborne"}
	}]`)
	client := &stubWMClient{guidance: sampleWMGuidance(90, "健康")}
	res, reasons := RunWorldModelGates(context.Background(), client, "nt-1", raw)
	if res != nil || len(reasons) != 0 || client.calls != 0 {
		t.Fatalf("expected no-op for non-matching node, got res=%+v calls=%d", res, client.calls)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHTTPWorldModelClient_ForwardsTraceAndAuthHeaders(t *testing.T) {
	var gotReq *http.Request
	c := &HTTPWorldModelClient{
		BaseURL: "http://wm.local:3001",
		APIKey:  "wm-secret",
		HTTP: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				gotReq = r
				body := `{"domain":"windborne","health":{"score":88,"label":"健康","summary":"ok"},"actions":[{"priority":"recommended","title":"add edge","reason":"io match","source":"composition"}],"insights":[]}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewBufferString(body)),
					Header:     make(http.Header),
				}, nil
			}),
		},
	}

	ctx := WithTraceAttribution(context.Background(), TraceAttribution{
		TraceID:   "trace-wm-42",
		CallerID:  "trine",
		Framework: "codex",
		Model:     "gpt-5-codex",
	})
	g, err := c.Guidance(ctx, "windborne")
	if err != nil {
		t.Fatalf("Guidance failed: %v", err)
	}
	if g.Health.Score != 88 || len(g.Actions) != 1 {
		t.Fatalf("unexpected decoded guidance: %+v", g)
	}
	if gotReq.URL.Path != "/api/v1/world/windborne/guidance" {
		t.Fatalf("unexpected URL path: %s", gotReq.URL.Path)
	}
	if gotReq.Header.Get("Authorization") != "Bearer wm-secret" {
		t.Fatalf("missing Authorization header: %q", gotReq.Header.Get("Authorization"))
	}
	if gotReq.Header.Get("X-Trace-ID") != "trace-wm-42" ||
		gotReq.Header.Get("X-Caller-ID") != "trine" ||
		gotReq.Header.Get("X-Agent-Framework") != "codex" ||
		gotReq.Header.Get("X-Agent-Model") != "gpt-5-codex" {
		t.Fatalf("trace-contract headers not forwarded: %+v", gotReq.Header)
	}
}

func TestFinishNode_WorldModelSoftAndHardGates(t *testing.T) {
	// 1) Soft gate: advances to next_node even with critical WM findings,
	//    attaching WorldModelGate advisories onto FinishNodeResp.
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 0, 3, true)
	store.rooms["room-1"].QualityGates = json.RawMessage(`[{
		"gate_id": "gate-wm-soft",
		"applies_to": ["nt-1"],
		"world_model": {"domain": "windborne", "mode": "soft", "min_health": 80}
	}]`)
	svc := NewPluginService(store)
	wm := &stubWMClient{guidance: sampleWMGuidance(50, "有风险")}
	svc.SetWorldModelClient(wm)

	ctx := WithTraceAttribution(context.Background(), TraceAttribution{TraceID: "trace-fn-1", CallerID: "trine"})
	resp, err := svc.FinishNode(ctx, FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-wm-soft",
	})
	if err != nil {
		t.Fatalf("FinishNode soft error: %v", err)
	}
	if resp.Result != "next_node" {
		t.Fatalf("expected soft gate to advance to next_node, got %s (reasons=%v)", resp.Result, resp.FailureReasons)
	}
	if resp.WorldModelGate == nil || len(resp.WorldModelGate.Gates) != 1 {
		t.Fatalf("expected WorldModelGate attached to FinishNodeResp, got %+v", resp.WorldModelGate)
	}
	if wm.lastAttr.TraceID != "trace-fn-1" {
		t.Fatalf("expected trace attribution propagated to wm client, got %+v", wm.lastAttr)
	}

	// 2) Hard gate: triggers retry when WM reports critical action / low health.
	store2 := newMockPluginStore()
	setupFinishNodeTest(store2, false, 0, 3, true)
	store2.rooms["room-1"].QualityGates = json.RawMessage(`[{
		"gate_id": "gate-wm-hard",
		"applies_to": ["nt-1"],
		"world_model": {"domain": "windborne", "mode": "hard", "min_health": 80}
	}]`)
	svc2 := NewPluginService(store2)
	svc2.SetWorldModelClient(&stubWMClient{guidance: sampleWMGuidance(50, "有风险")})

	resp2, err := svc2.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-wm-hard",
	})
	if err != nil {
		t.Fatalf("FinishNode hard error: %v", err)
	}
	if resp2.Result != "retry" {
		t.Fatalf("expected hard gate violation to trigger retry, got %s", resp2.Result)
	}
	if len(resp2.FailureReasons) == 0 || !strings.Contains(resp2.FailureReasons[0], "gate-wm-hard.wm:") {
		t.Fatalf("expected wm failure reason on retry, got %v", resp2.FailureReasons)
	}
}
