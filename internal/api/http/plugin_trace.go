package http

// RSN-022 (plugin 侧): 统一身份 / trace 传播。
//
// Admin 端点已由 admin_auth 记录 caller/framework/model + trace_id；这里把
// 同一套 header 应用到 plugin 端点（enter-room / contract / submit / finish），
// 并在响应里回写 X-Trace-ID，使一次任务的调用链可以用同一个 id 串起来。
//
// 持久化（033_trace_events）：若通过 SetPluginTraceRecorder 配置了 recorder，
// 每次 plugin 调用结束后异步写一行 matrix_trace_events（op / status /
// duration / refs）。写失败只记日志，绝不影响请求。
//
// 只做归属与传播，不做鉴权：plugin 的 agent 校验仍由 service 层负责。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/windborneos/matrix/internal/service"
	pgstore "github.com/windborneos/matrix/internal/store/postgres"
)

type pluginTrace struct {
	TraceID   string
	CallerID  string
	Framework string
	Model     string
	refs      *traceRefs
}

// traceRefs collects business ids (task_id / instance_id / ...) that
// handlers learn while serving, so the persisted trace row can point at them.
type traceRefs struct {
	mu sync.Mutex
	m  map[string]string
}

func (t *traceRefs) set(k, v string) {
	if t == nil || k == "" || v == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]string{}
	}
	t.m[k] = v
}

func (t *traceRefs) snapshot() map[string]string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.m) == 0 {
		return nil
	}
	out := make(map[string]string, len(t.m))
	for k, v := range t.m {
		out[k] = v
	}
	return out
}

type pluginTraceKey struct{}

// TraceRecorder persists one trace event. Implemented by pgstore.TraceStore.
type TraceRecorder interface {
	RecordTraceEvent(ctx context.Context, e pgstore.TraceEvent) error
}

var (
	pluginTraceRecorderMu sync.RWMutex
	pluginTraceRecorder   TraceRecorder
)

// SetPluginTraceRecorder configures persistence for plugin trace events.
// Call once at startup; nil disables persistence (header propagation stays).
func SetPluginTraceRecorder(r TraceRecorder) {
	pluginTraceRecorderMu.Lock()
	defer pluginTraceRecorderMu.Unlock()
	pluginTraceRecorder = r
}

func currentPluginTraceRecorder() TraceRecorder {
	pluginTraceRecorderMu.RLock()
	defer pluginTraceRecorderMu.RUnlock()
	return pluginTraceRecorder
}

func randomTraceID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "mtx-" + hex.EncodeToString(b[:])
}

func pluginTraceFromHeaders(h http.Header) pluginTrace {
	t := pluginTrace{
		TraceID:   strings.TrimSpace(h.Get("X-Trace-ID")),
		CallerID:  strings.TrimSpace(h.Get("X-Caller-ID")),
		Framework: firstNonEmpty(h.Get("X-Agent-Framework"), h.Get("X-Framework")),
		Model:     firstNonEmpty(h.Get("X-Agent-Model"), h.Get("X-Model")),
	}
	if t.TraceID == "" {
		t.TraceID = randomTraceID()
	}
	return t
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if v := strings.TrimSpace(x); v != "" {
			return v
		}
	}
	return ""
}

// statusRecorder captures the response status code.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

// withPluginTrace parses attribution headers, echoes X-Trace-ID, puts the
// trace into the request context (both http-layer and service-layer keys)
// and, when a recorder is configured, persists one row per call.
func withPluginTrace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t := pluginTraceFromHeaders(r.Header)
		t.refs = &traceRefs{}
		w.Header().Set("X-Trace-ID", t.TraceID)

		ctx := context.WithValue(r.Context(), pluginTraceKey{}, t)
		ctx = service.WithTraceAttribution(ctx, service.TraceAttribution{
			TraceID: t.TraceID, CallerID: t.CallerID, Framework: t.Framework, Model: t.Model,
		})

		rec := &statusRecorder{ResponseWriter: w}
		start := time.Now()
		next.ServeHTTP(rec, r.WithContext(ctx))

		recorder := currentPluginTraceRecorder()
		if recorder == nil {
			return
		}
		ev := pgstore.TraceEvent{
			TraceID:    t.TraceID,
			Op:         pgstore.OpFromPath(r.URL.Path),
			CallerID:   t.CallerID,
			Framework:  t.Framework,
			Model:      t.Model,
			Method:     r.Method,
			Path:       r.URL.Path,
			StatusCode: rec.status,
			DurationMs: time.Since(start).Milliseconds(),
			Refs:       t.refs.snapshot(),
		}
		go func() {
			wctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := recorder.RecordTraceEvent(wctx, ev); err != nil {
				slog.Error("matrix_trace_events write failed",
					"error", err, "trace_id", ev.TraceID, "op", ev.Op)
			}
		}()
	})
}

func traceFromContext(ctx context.Context) pluginTrace {
	t, _ := ctx.Value(pluginTraceKey{}).(pluginTrace)
	return t
}

// noteTraceRefs attaches business ids to the current call's trace row.
// kv is a flat list of key, value pairs; empty values are ignored.
func noteTraceRefs(ctx context.Context, kv ...string) {
	t := traceFromContext(ctx)
	for i := 0; i+1 < len(kv); i += 2 {
		t.refs.set(kv[i], kv[i+1])
	}
}
