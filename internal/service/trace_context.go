package service

import "context"

// TraceAttribution carries the trace-contract v1 identity through the
// service layer (see box-model/docs/trace-contract.md). It is attribution
// only — never used for authorization.
type TraceAttribution struct {
	TraceID   string
	CallerID  string
	Framework string
	Model     string
}

type traceAttributionKey struct{}

// WithTraceAttribution stores t in ctx. The HTTP layer calls this so
// outbound calls made by services (e.g. the world-model gate) can forward
// the same X-Trace-ID.
func WithTraceAttribution(ctx context.Context, t TraceAttribution) context.Context {
	return context.WithValue(ctx, traceAttributionKey{}, t)
}

// TraceAttributionFrom returns the attribution stored in ctx (zero value if none).
func TraceAttributionFrom(ctx context.Context) TraceAttribution {
	t, _ := ctx.Value(traceAttributionKey{}).(TraceAttribution)
	return t
}
