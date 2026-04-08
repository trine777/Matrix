package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// --- Mock ---

type mockAuditStore struct {
	events []AuditEvent
}

func (m *mockAuditStore) WriteEvent(_ context.Context, p WriteAuditEventParams) error {
	m.events = append(m.events, AuditEvent{
		EventID:   p.EventID,
		TokenID:   p.TokenID,
		AreaID:    p.AreaID,
		EventType: p.EventType,
		Payload:   p.Payload,
		CreatedAt: time.Now(),
	})
	return nil
}

func (m *mockAuditStore) QueryEvents(_ context.Context, p AuditQueryParams) ([]AuditEvent, error) {
	var result []AuditEvent
	for _, e := range m.events {
		if e.AreaID != p.AreaID {
			continue
		}
		if p.EventType != "" && e.EventType != p.EventType {
			continue
		}
		if p.TokenID != "" && e.TokenID != p.TokenID {
			continue
		}
		result = append(result, e)
	}
	if p.Limit > 0 && len(result) > p.Limit {
		result = result[:p.Limit]
	}
	return result, nil
}

// --- Tests ---

func TestAuditService_RecordAndQuery(t *testing.T) {
	store := &mockAuditStore{}
	svc := NewAuditService(store)

	// Record events
	svc.RecordEvent(context.Background(), WriteAuditEventParams{
		AreaID: "area-1", EventType: "agent.task_discovered",
		Payload: json.RawMessage(`{"task_id":"t1"}`),
	})
	svc.RecordEvent(context.Background(), WriteAuditEventParams{
		AreaID: "area-1", EventType: "agent.submit_failed",
		Payload: json.RawMessage(`{"task_id":"t2"}`),
	})
	svc.RecordEvent(context.Background(), WriteAuditEventParams{
		AreaID: "area-2", EventType: "agent.task_discovered",
	})

	if len(store.events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(store.events))
	}
	// Auto-generated event IDs
	for _, e := range store.events {
		if e.EventID == "" {
			t.Fatal("event_id should be auto-generated")
		}
	}

	// Query by area
	resp, err := svc.QueryEvents(context.Background(), AuditQueryParams{AreaID: "area-1"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if resp.Count != 2 {
		t.Fatalf("expected 2 events for area-1, got %d", resp.Count)
	}

	// Query by event_type
	resp, err = svc.QueryEvents(context.Background(), AuditQueryParams{AreaID: "area-1", EventType: "agent.submit_failed"})
	if err != nil {
		t.Fatalf("query by type: %v", err)
	}
	if resp.Count != 1 {
		t.Fatalf("expected 1 submit_failed event, got %d", resp.Count)
	}

	// Query requires area_id
	_, err = svc.QueryEvents(context.Background(), AuditQueryParams{})
	if err == nil {
		t.Fatal("query without area_id should fail")
	}
}
