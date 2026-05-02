package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- mockMyAgentStore ---

type mockMyAgentStore struct {
	mu     sync.Mutex
	agents map[string]*AgentInfo // agent_id -> info
	hashes map[string]string     // secret_hash -> agent_id
}

func newMockMyAgentStore() *mockMyAgentStore {
	return &mockMyAgentStore{
		agents: make(map[string]*AgentInfo),
		hashes: make(map[string]string),
	}
}

func (m *mockMyAgentStore) CreateAgent(_ context.Context, p CreateAgentParams) (*AgentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.agents[p.AgentID]; exists {
		return nil, ErrAlreadyExists
	}
	now := time.Now()
	a := &AgentInfo{
		AgentID:         p.AgentID,
		OwnerUserID:     p.OwnerUserID,
		DisplayName:     p.DisplayName,
		DefaultSeatRole: p.DefaultSeatRole,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	m.agents[p.AgentID] = a
	m.hashes[p.SecretHash] = p.AgentID
	cp := *a
	return &cp, nil
}

func (m *mockMyAgentStore) ListAgentsByOwner(_ context.Context, ownerUserID string) ([]AgentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentInfo{}
	for _, a := range m.agents {
		if a.OwnerUserID == ownerUserID {
			out = append(out, *a)
		}
	}
	return out, nil
}

func (m *mockMyAgentStore) GetAgentByID(_ context.Context, agentID string) (*AgentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.agents[agentID]; ok {
		cp := *a
		return &cp, nil
	}
	return nil, ErrNotFound
}

func (m *mockMyAgentStore) GetAgentBySecretHash(_ context.Context, secretHash string) (*AgentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.hashes[secretHash]; ok {
		cp := *m.agents[id]
		return &cp, nil
	}
	return nil, ErrNotFound
}

func (m *mockMyAgentStore) UpdateAgent(_ context.Context, agentID string, p UpdateAgentParams) (*AgentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.agents[agentID]
	if !ok {
		return nil, ErrNotFound
	}
	if p.DisplayName != nil {
		a.DisplayName = *p.DisplayName
	}
	if p.DefaultSeatRole != nil {
		a.DefaultSeatRole = *p.DefaultSeatRole
	}
	a.UpdatedAt = time.Now()
	cp := *a
	return &cp, nil
}

func (m *mockMyAgentStore) DeleteAgent(_ context.Context, agentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.agents[agentID]; !ok {
		return ErrNotFound
	}
	delete(m.agents, agentID)
	for hash, id := range m.hashes {
		if id == agentID {
			delete(m.hashes, hash)
		}
	}
	return nil
}

// --- Tests ---

func TestMyAgent_CreateReturnsSecretOnce(t *testing.T) {
	svc := NewMyAgentService(newMockMyAgentStore())
	ctx := context.Background()

	resp, err := svc.CreateAgent(ctx, "usr-trine", CreateAgentReq{
		DisplayName: "Researcher Bot", DefaultSeatRole: "expert",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.HasPrefix(resp.AgentSecret, "mas_") {
		t.Fatalf("expected mas_ prefix, got %q", resp.AgentSecret)
	}
	if resp.AgentID == "" || !strings.HasPrefix(resp.AgentID, "agt-") {
		t.Fatalf("expected agt- prefix, got %q", resp.AgentID)
	}
	if resp.DefaultSeatRole != "expert" {
		t.Fatalf("default seat role round-trip: %q", resp.DefaultSeatRole)
	}

	// List should NOT expose the secret.
	list, err := svc.ListAgents(ctx, "usr-trine")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 agent, got %d", len(list))
	}
	// AgentInfo has no AgentSecret field, so nothing to check beyond shape.
}

func TestMyAgent_BadSeatRoleRejected(t *testing.T) {
	svc := NewMyAgentService(newMockMyAgentStore())
	_, err := svc.CreateAgent(context.Background(), "usr-trine", CreateAgentReq{
		DisplayName: "x", DefaultSeatRole: "boss", // not in allowed set
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
}

func TestMyAgent_PerUserCap(t *testing.T) {
	svc := NewMyAgentService(newMockMyAgentStore())
	ctx := context.Background()
	for i := 0; i < MaxAgentsPerUser; i++ {
		if _, err := svc.CreateAgent(ctx, "usr-trine", CreateAgentReq{
			DisplayName: "n", DefaultSeatRole: "expert",
		}); err != nil {
			t.Fatalf("create #%d: %v", i, err)
		}
	}
	_, err := svc.CreateAgent(ctx, "usr-trine", CreateAgentReq{
		DisplayName: "n", DefaultSeatRole: "expert",
	})
	if err == nil {
		t.Fatalf("expected cap error after %d creates", MaxAgentsPerUser)
	}
}

func TestMyAgent_IntrospectSecretRoundTrip(t *testing.T) {
	svc := NewMyAgentService(newMockMyAgentStore())
	ctx := context.Background()
	resp, _ := svc.CreateAgent(ctx, "usr-trine", CreateAgentReq{
		DisplayName: "x", DefaultSeatRole: "chair",
	})

	a, err := svc.IntrospectSecret(ctx, resp.AgentSecret)
	if err != nil {
		t.Fatalf("IntrospectSecret: %v", err)
	}
	if a.AgentID != resp.AgentID {
		t.Fatalf("agent_id round-trip: %q vs %q", a.AgentID, resp.AgentID)
	}
	if a.DefaultSeatRole != "chair" {
		t.Fatalf("seat role round-trip: %q", a.DefaultSeatRole)
	}

	// Wrong secret rejected.
	if _, err := svc.IntrospectSecret(ctx, "mas_wrong"); err != ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized for wrong secret, got %v", err)
	}
}

func TestMyAgent_OnlyOwnerCanModify(t *testing.T) {
	svc := NewMyAgentService(newMockMyAgentStore())
	ctx := context.Background()
	mine, _ := svc.CreateAgent(ctx, "usr-trine", CreateAgentReq{
		DisplayName: "x", DefaultSeatRole: "expert",
	})

	newName := "Renamed"
	_, err := svc.UpdateAgent(ctx, "usr-attacker", mine.AgentID, UpdateAgentReq{DisplayName: &newName})
	if err != ErrForbidden {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
	if err := svc.DeleteAgent(ctx, "usr-attacker", mine.AgentID); err != ErrForbidden {
		t.Fatalf("expected ErrForbidden on delete, got %v", err)
	}

	// Owner can update.
	if _, err := svc.UpdateAgent(ctx, "usr-trine", mine.AgentID, UpdateAgentReq{DisplayName: &newName}); err != nil {
		t.Fatalf("owner update: %v", err)
	}
}
