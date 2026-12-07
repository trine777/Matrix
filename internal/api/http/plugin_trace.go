package http

// RSN-022 (plugin 侧): 统一身份 / trace 传播。
//
// Admin 端点已由 admin_auth 记录 caller/framework/model + trace_id；这里把
// 同一套 header 应用到 plugin 端点（enter-room / contract / submit / finish），
// 并在响应里回写 X-Trace-ID，使一次任务的调用链可以用同一个 id 串起来。
//
// 只做归属与传播，不做鉴权：plugin 的 agent 校验仍由 service 层负责。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
)

type pluginTrace struct {
	TraceID   string
	CallerID  string
	Framework string
	Model     string
}

type pluginTraceKey struct{}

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

// withPluginTrace parses attribution headers, echoes X-Trace-ID and puts the
// trace into the request context.
func withPluginTrace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t := pluginTraceFromHeaders(r.Header)
		w.Header().Set("X-Trace-ID", t.TraceID)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), pluginTraceKey{}, t)))
	})
}

func traceFromContext(ctx context.Context) pluginTrace {
	t, _ := ctx.Value(pluginTraceKey{}).(pluginTrace)
	return t
}
