package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"time"
)

// AuditStore abstracts persistence for audit events.
type AuditStore interface {
	WriteEvent(ctx context.Context, p WriteAuditEventParams) error
	QueryEvents(ctx context.Context, p AuditQueryParams) ([]AuditEvent, error)
}

// --- DTOs ---

type WriteAuditEventParams struct {
	EventID    string
	TokenID    string
	UserID     string
	AgentID    string
	AreaID     string
	RoomID     string
	InstanceID string
	EventType  string
	Payload    json.RawMessage
}

type AuditQueryParams struct {
	AreaID    string
	TokenID   string
	EventType string
	Since     *time.Time
	Limit     int
}

type AuditEvent struct {
	EventID    string          `json:"event_id"`
	TokenID    string          `json:"token_id,omitempty"`
	UserID     string          `json:"user_id,omitempty"`
	AgentID    string          `json:"agent_id,omitempty"`
	AreaID     string          `json:"area_id"`
	RoomID     string          `json:"room_id,omitempty"`
	InstanceID string          `json:"instance_id,omitempty"`
	EventType  string          `json:"event_type"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

type AuditQueryResp struct {
	Events []AuditEvent `json:"events"`
	Count  int          `json:"count"`
}

// --- Service ---

// AuditService handles audit event recording and querying.
type AuditService struct {
	store AuditStore
}

// NewAuditService creates an AuditService.
func NewAuditService(store AuditStore) *AuditService {
	return &AuditService{store: store}
}

// RecordEvent writes a single audit event (best-effort, errors logged not propagated).
func (s *AuditService) RecordEvent(ctx context.Context, p WriteAuditEventParams) {
	if p.EventID == "" {
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		p.EventID = "evt-" + hex.EncodeToString(b)
	}
	if err := s.store.WriteEvent(ctx, p); err != nil {
		slog.Error("audit write failed", "event_type", p.EventType, "error", err)
	}
}

// QueryEvents retrieves audit events with filtering.
func (s *AuditService) QueryEvents(ctx context.Context, p AuditQueryParams) (*AuditQueryResp, error) {
	if p.AreaID == "" {
		return nil, validationErr("area_id", "required")
	}
	if p.Limit <= 0 || p.Limit > 200 {
		p.Limit = 50
	}
	events, err := s.store.QueryEvents(ctx, p)
	if err != nil {
		return nil, err
	}
	return &AuditQueryResp{Events: events, Count: len(events)}, nil
}
