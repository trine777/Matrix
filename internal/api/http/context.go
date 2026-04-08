package http

import "context"

type contextKey string

const (
	ctxUserID     contextKey = "user_id"
	ctxAgentToken contextKey = "agent_token"
)

// UserIDFromContext extracts the authenticated user ID from context (set by JWT middleware).
func UserIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxUserID).(string)
	return v
}

// AgentTokenFromContext extracts the raw agent token from context (set by AgentToken middleware).
func AgentTokenFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxAgentToken).(string)
	return v
}
