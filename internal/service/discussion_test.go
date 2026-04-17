package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- Mock DiscussionStore ---

type mockDiscussionStore struct {
	mu              sync.Mutex
	topics          map[string]*TopicInfo
	sessions        map[string]*DiscussionSessionInfo
	leases          map[string]*SeatLeaseInfo
	speeches        map[string][]SpeechInfo
	confirmations   map[string]map[int][]ConfirmationInfo // session -> revision -> []
	resolutions     map[string]*ResolutionInfo
	idempotencyKeys map[string]*IdempotencyHit
	runtimes        map[string]*AgentRuntimeInfo
	activeDiscRTs   map[string]int // agent_id -> count of active discussion runtimes
	roleCount       map[string]int // session:role -> count

	// D31: Invitations.
	invites      map[string]*SeatInvitationInfo // invite_id -> info
	inviteHashes map[string]string              // invite_id -> token_hash
	// joinSeatFailAgent: if non-empty, JoinSeatAtomic returns an error when
	// called for this agent_id (used to test compensation path).
	joinSeatFailAgent string

	transitions []DiscussionTransition
}

func newMockDiscussionStore() *mockDiscussionStore {
	return &mockDiscussionStore{
		topics:          make(map[string]*TopicInfo),
		sessions:        make(map[string]*DiscussionSessionInfo),
		leases:          make(map[string]*SeatLeaseInfo),
		speeches:        make(map[string][]SpeechInfo),
		confirmations:   make(map[string]map[int][]ConfirmationInfo),
		resolutions:     make(map[string]*ResolutionInfo),
		idempotencyKeys: make(map[string]*IdempotencyHit),
		runtimes:        make(map[string]*AgentRuntimeInfo),
		activeDiscRTs:   make(map[string]int),
		roleCount:       make(map[string]int),
		invites:         make(map[string]*SeatInvitationInfo),
		inviteHashes:    make(map[string]string),
	}
}

func (m *mockDiscussionStore) CreateTopic(_ context.Context, p CreateTopicParams) (*TopicInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := &TopicInfo{
		TopicID: p.TopicID, Title: p.Title, Question: p.Question,
		Background: p.Background, Constraints: p.Constraints,
		ExpectedOutputType: p.ExpectedOutputType, EvidenceRefs: p.EvidenceRefs,
		SourceTaskID: p.SourceTaskID, Urgency: p.Urgency, OwnerID: p.OwnerID,
	}
	m.topics[p.TopicID] = t
	return t, nil
}

func (m *mockDiscussionStore) GetTopic(_ context.Context, topicID string) (*TopicInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.topics[topicID]
	if !ok {
		return nil, ErrNotFound
	}
	return t, nil
}

func (m *mockDiscussionStore) ConfirmTopic(_ context.Context, topicID string, overrides TopicOverrides) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.topics[topicID]
	if !ok {
		return ErrNotFound
	}
	t.Confirmed = true
	t.DiscussionTaskID = overrides.DiscussionTaskID
	if overrides.Title != "" {
		t.Title = overrides.Title
	}
	return nil
}

func (m *mockDiscussionStore) ListTopicsByOwner(_ context.Context, ownerID string, _ bool) ([]TopicInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []TopicInfo
	for _, t := range m.topics {
		if t.OwnerID == ownerID {
			result = append(result, *t)
		}
	}
	return result, nil
}

func (m *mockDiscussionStore) CreateDiscussionTask(_ context.Context, _, _, _, _ string) error {
	return nil
}

func (m *mockDiscussionStore) ConfirmTopicAndCreateSession(_ context.Context, topicID string, overrides TopicOverrides, taskID string, sessionP CreateDiscussionSessionParams) (*SessionResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Apply confirm.
	if t, ok := m.topics[topicID]; ok {
		t.Confirmed = true
		t.DiscussionTaskID = overrides.DiscussionTaskID
		if overrides.Title != "" { t.Title = overrides.Title }
	}
	// Create session.
	m.sessions[sessionP.InstanceID] = &DiscussionSessionInfo{
		InstanceID: sessionP.InstanceID, RoomDefinitionID: sessionP.RoomDefinitionID,
		TaskID: taskID, Status: "seating", OwnerID: sessionP.OwnerID,
		TopicID: topicID, SessionType: "discussion",
		CurrentPhase: "framing", RoundBudget: sessionP.RoundBudget, RevisionBudget: sessionP.RevisionBudget,
	}
	return &SessionResult{InstanceID: sessionP.InstanceID, Status: "seating"}, nil
}

func (m *mockDiscussionStore) CreateDiscussionSession(_ context.Context, p CreateDiscussionSessionParams) (*SessionResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[p.InstanceID] = &DiscussionSessionInfo{
		InstanceID: p.InstanceID, RoomDefinitionID: p.RoomDefinitionID,
		TaskID: p.TaskID, Status: "seating", OwnerID: p.OwnerID,
		TopicID: p.TopicID, SessionType: "discussion",
		CurrentPhase: "framing", RoundBudget: p.RoundBudget, RevisionBudget: p.RevisionBudget,
	}
	return &SessionResult{InstanceID: p.InstanceID, Status: "seating"}, nil
}

func (m *mockDiscussionStore) GetDiscussionSession(_ context.Context, sessionID string) (*DiscussionSessionInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok {
		return nil, ErrNotFound
	}
	return s, nil
}

func (m *mockDiscussionStore) GetSeatLease(_ context.Context, leaseID string) (*SeatLeaseInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.leases[leaseID]
	if !ok {
		return nil, ErrNotFound
	}
	return l, nil
}

func (m *mockDiscussionStore) JoinSeatAtomic(_ context.Context, agentID string, runtimeP CreateAgentRuntimeParams, leaseP CreateSeatLeaseParams) (*AgentRuntimeInfo, *SeatLeaseInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.joinSeatFailAgent != "" && m.joinSeatFailAgent == agentID {
		return nil, nil, fmt.Errorf("injected join-seat failure")
	}
	// Check lineage exclusivity.
	if m.activeDiscRTs[agentID] > 0 {
		return nil, nil, fmt.Errorf("agent lineage %s already has an active discussion runtime", agentID)
	}
	// Check cardinality.
	roleKey := leaseP.SessionID + ":" + leaseP.SeatRole
	if leaseP.MaxCardinality > 0 && m.roleCount[roleKey] >= leaseP.MaxCardinality {
		return nil, nil, fmt.Errorf("seat role %s at max cardinality", leaseP.SeatRole)
	}
	idx := m.roleCount[roleKey]
	m.roleCount[roleKey]++
	m.activeDiscRTs[agentID]++
	rt := &AgentRuntimeInfo{RuntimeID: runtimeP.RuntimeID, AgentID: agentID, ActiveSession: leaseP.SessionID, Status: "active"}
	m.runtimes[runtimeP.RuntimeID] = rt
	lease := &SeatLeaseInfo{
		LeaseID: leaseP.LeaseID, RuntimeID: runtimeP.RuntimeID,
		AgentID: agentID,
		SessionID: leaseP.SessionID, SeatID: leaseP.SeatID,
		SeatRole: leaseP.SeatRole, SeatVersion: leaseP.SeatVersion,
		SeatInstanceIndex: idx, Powers: leaseP.Powers,
	}
	m.leases[leaseP.LeaseID] = lease
	return rt, lease, nil
}

func (m *mockDiscussionStore) GetActiveLeasesForSession(_ context.Context, sessionID string) ([]SeatLeaseInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []SeatLeaseInfo
	for _, l := range m.leases {
		if l.SessionID == sessionID && l.ReleasedAt == nil {
			result = append(result, *l)
		}
	}
	return result, nil
}

func (m *mockDiscussionStore) GetAllLeasesForSession(_ context.Context, sessionID string) ([]SeatLeaseInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []SeatLeaseInfo
	for _, l := range m.leases {
		if l.SessionID == sessionID {
			result = append(result, *l)
		}
	}
	return result, nil
}

func (m *mockDiscussionStore) ReleaseLease(_ context.Context, leaseID, _ string) error {
	return nil
}

func (m *mockDiscussionStore) ReleaseAgentRuntime(_ context.Context, _ string) error {
	return nil
}

func (m *mockDiscussionStore) CreateSpeech(_ context.Context, p CreateSpeechParams) (*SpeechInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Validate lease belongs to session.
	lease, ok := m.leases[p.LeaseID]
	if !ok || lease.SessionID != p.SessionID || lease.ReleasedAt != nil {
		return nil, fmt.Errorf("invalid lease")
	}
	sp := SpeechInfo{
		SpeechID: p.SpeechID, SessionID: p.SessionID, SeatRole: lease.SeatRole,
		Phase: p.Phase, Round: p.Round, Content: p.Content,
	}
	m.speeches[p.SessionID] = append(m.speeches[p.SessionID], sp)
	return &sp, nil
}

func (m *mockDiscussionStore) GetSpeeches(_ context.Context, sessionID string) ([]SpeechInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.speeches[sessionID], nil
}

func (m *mockDiscussionStore) CreateConfirmation(_ context.Context, p CreateConfirmationParams) (*ConfirmationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	lease, ok := m.leases[p.LeaseID]
	if !ok || lease.SessionID != p.SessionID || lease.ReleasedAt != nil {
		return nil, fmt.Errorf("invalid lease")
	}
	c := ConfirmationInfo{
		ConfirmationID: p.ConfirmationID, SessionID: p.SessionID,
		SeatRole: lease.SeatRole, SeatID: lease.SeatID,
		SeatInstanceIndex: lease.SeatInstanceIndex,
		Revision: p.Revision, Stance: p.Stance, Reason: p.Reason,
	}
	if m.confirmations[p.SessionID] == nil {
		m.confirmations[p.SessionID] = make(map[int][]ConfirmationInfo)
	}
	m.confirmations[p.SessionID][p.Revision] = append(m.confirmations[p.SessionID][p.Revision], c)
	return &c, nil
}

func (m *mockDiscussionStore) GetConfirmations(_ context.Context, sessionID string, revision int) ([]ConfirmationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.confirmations[sessionID] == nil {
		return nil, nil
	}
	return m.confirmations[sessionID][revision], nil
}

func (m *mockDiscussionStore) CreateResolution(_ context.Context, p CreateResolutionParams) (*ResolutionInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := &ResolutionInfo{
		ResolutionID: p.ResolutionID, SessionID: p.SessionID, TopicID: p.TopicID,
		ResolutionType: p.ResolutionType, RoundsUsed: p.RoundsUsed,
		RevisionsUsed: p.RevisionsUsed, HumanReviewed: p.HumanReviewed,
		SeatConfirmations: p.SeatConfirmations,
	}
	m.resolutions[p.SessionID] = r
	return r, nil
}

func (m *mockDiscussionStore) GetResolution(_ context.Context, sessionID string) (*ResolutionInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.resolutions[sessionID]
	if !ok {
		return nil, ErrNotFound
	}
	return r, nil
}

func (m *mockDiscussionStore) SetHumanReviewed(_ context.Context, resolutionID string) error {
	return nil
}
func (m *mockDiscussionStore) FinalizeResolution(_ context.Context, _ string) error {
	return nil
}

func (m *mockDiscussionStore) PersistDiscussionTransition(_ context.Context, p DiscussionTransition) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.transitions = append(m.transitions, p)
	// Apply status changes to mock session.
	if s, ok := m.sessions[p.SessionID]; ok {
		switch p.Branch {
		case "seat_ready":
			s.Status = "running"
		case "phase_advance", "round_loop", "enter_concluding", "revision_loop":
			s.CurrentPhase = p.ToPhase
			if p.Branch == "enter_concluding" {
				s.Status = "concluding"
			}
			if p.Branch == "round_loop" {
				s.RoundCount++
			}
			if p.Branch == "revision_loop" {
				s.RevisionCount++
			}
		case "resolve":
			s.Status = "completed"
		case "owner_pause":
			s.PausedFrom = p.FromPhase
			s.Status = "paused"
		case "owner_resume":
			s.Status = s.PausedFrom
			s.PausedFrom = ""
		case "owner_cancel":
			s.Status = "cancelled"
		case "owner_escalate":
			s.Status = "escalated"
		case "owner_extend":
			s.Status = "running"
			s.ExtendedRounds += p.ExtendAmount
		case "owner_accept_split":
			s.Status = "concluding"
		case "round_exhausted":
			s.Status = "stalled"
		case "revision_exhausted", "disagree_deadlock":
			s.Status = "no_consensus"
		}
	}
	return nil
}

func (m *mockDiscussionStore) UpdatePhase(_ context.Context, instanceID, phase string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[instanceID]; ok {
		s.CurrentPhase = phase
	}
	return nil
}

func (m *mockDiscussionStore) IncrementRoundCount(_ context.Context, _ string) error    { return nil }
func (m *mockDiscussionStore) IncrementRevisionCount(_ context.Context, _ string) error { return nil }
func (m *mockDiscussionStore) UpdateExtendedRounds(_ context.Context, _ string, _ int) error {
	return nil
}
func (m *mockDiscussionStore) SetPausedFrom(_ context.Context, _, _ string) error { return nil }
func (m *mockDiscussionStore) UpdateLeaseHeartbeat(_ context.Context, _ string) error {
	return nil
}
func (m *mockDiscussionStore) GetRoomSeatPolicy(_ context.Context, _ string) (*SeatPolicy, error) {
	return nil, fmt.Errorf("no room def in mock") // triggers fallback to defaults
}

func (m *mockDiscussionStore) GetExpiredLeases(_ context.Context) ([]SeatLeaseInfo, error) {
	return nil, nil
}

func (m *mockDiscussionStore) CheckIdempotency(_ context.Context, key, _ string) (*IdempotencyHit, error) {
	if hit, ok := m.idempotencyKeys[key]; ok {
		return hit, nil
	}
	return nil, nil
}

func (m *mockDiscussionStore) RecordIdempotency(_ context.Context, _, _, _ string, _ json.RawMessage, _ int) error {
	return nil
}

// --- D31 Invitation mock methods ---

func (m *mockDiscussionStore) CreateSeatInvitation(_ context.Context, p CreateSeatInvitationParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	personaCopy := append(json.RawMessage(nil), p.Persona...)
	m.invites[p.InviteID] = &SeatInvitationInfo{
		InviteID:  p.InviteID,
		SessionID: p.SessionID,
		SeatRole:  p.SeatRole,
		Persona:   personaCopy,
		CreatedBy: p.CreatedBy,
		Status:    "pending",
		ExpiresAt: p.ExpiresAt,
		CreatedAt: time.Now(),
	}
	// Track token_hash via a sidecar map keyed by invite_id.
	m.inviteHashes[p.InviteID] = p.TokenHash
	return nil
}

func (m *mockDiscussionStore) RedeemSeatInvitation(_ context.Context, tokenHash, agentID string) (*SeatInvitationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, inv := range m.invites {
		if m.inviteHashes[id] != tokenHash {
			continue
		}
		if inv.Status != "pending" {
			return nil, nil
		}
		if !inv.ExpiresAt.After(time.Now()) {
			return nil, nil
		}
		inv.Status = "redeemed"
		inv.RedeemedBy = agentID
		now := time.Now()
		inv.RedeemedAt = &now
		// Return a copy.
		cp := *inv
		return &cp, nil
	}
	return nil, nil
}

func (m *mockDiscussionStore) GetSeatInvitation(_ context.Context, inviteID string) (*SeatInvitationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.invites[inviteID]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *inv
	return &cp, nil
}

func (m *mockDiscussionStore) RevokeSeatInvitation(_ context.Context, inviteID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.invites[inviteID]
	if !ok {
		return nil // idempotent — store treats as no-op
	}
	if inv.Status == "pending" {
		inv.Status = "revoked"
	}
	return nil
}

func (m *mockDiscussionStore) ListSeatInvitationsBySession(_ context.Context, sessionID string) ([]SeatInvitationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []SeatInvitationInfo
	for _, inv := range m.invites {
		if inv.SessionID == sessionID {
			out = append(out, *inv)
		}
	}
	return out, nil
}

func (m *mockDiscussionStore) RevertRedeemedSeatInvitation(_ context.Context, inviteID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.invites[inviteID]
	if !ok {
		return nil
	}
	if inv.Status == "redeemed" {
		inv.Status = "pending"
		inv.RedeemedBy = ""
		inv.RedeemedAt = nil
	}
	return nil
}

func (m *mockDiscussionStore) GetSessionChairAgentID(_ context.Context, sessionID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.leases {
		if l.SessionID == sessionID && l.SeatRole == "chair" && l.ReleasedAt == nil {
			return l.AgentID, nil
		}
	}
	return "", ErrNotFound
}

// --- Tests ---

func TestDiscussion_MainPath(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	// 1. Create topic.
	topic, err := svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-1", Title: "Test Topic", Question: "Should we do X?",
		ExpectedOutputType: "recommendation", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}
	if topic.TopicID != "top-1" {
		t.Fatalf("expected top-1, got %s", topic.TopicID)
	}

	// 2. Confirm topic.
	confirmResp, err := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-1", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("ConfirmTopic: %v", err)
	}
	if confirmResp.Status != "seating" {
		t.Fatalf("expected seating, got %s", confirmResp.Status)
	}
	sessionID := confirmResp.SessionID

	// 3. Join seats.
	chairResp, err := svc.JoinSeat(ctx, JoinSeatReq{
		SessionID: sessionID, SeatRole: "chair", AgentID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("JoinSeat chair: %v", err)
	}
	chairLeaseID := chairResp.LeaseID

	expertResp, err := svc.JoinSeat(ctx, JoinSeatReq{
		SessionID: sessionID, SeatRole: "expert", AgentID: "agent-expert",
	})
	if err != nil {
		t.Fatalf("JoinSeat expert: %v", err)
	}
	expertLeaseID := expertResp.LeaseID

	// Session should be running now (chair joined).
	sess, _ := store.GetDiscussionSession(ctx, sessionID)
	if sess.Status != "running" {
		t.Fatalf("expected running after chair join, got %s", sess.Status)
	}

	// 4. Advance to exploring.
	_, err = svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chairLeaseID, TargetPhase: "exploring",
		CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("AdvancePhase framing->exploring: %v", err)
	}

	// 5. Speak.
	_, err = svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: expertLeaseID,
		Content: "I think we should do X.", CallerID: "agent-expert",
	})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}

	// 6. Advance to narrowing.
	_, err = svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chairLeaseID, TargetPhase: "narrowing",
		CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("AdvancePhase exploring->narrowing: %v", err)
	}

	// 7. Advance to proposing (enter concluding).
	_, err = svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chairLeaseID, TargetPhase: "proposing",
		CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("AdvancePhase narrowing->proposing: %v", err)
	}

	// 8. Advance to confirming.
	_, err = svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chairLeaseID, TargetPhase: "confirming",
		CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("AdvancePhase proposing->confirming: %v", err)
	}

	// 9. Submit confirmations.
	_, err = svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
		SessionID: sessionID, LeaseID: chairLeaseID,
		Stance: "agree", Reason: "I agree", CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("SubmitConfirmation chair: %v", err)
	}

	_, err = svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
		SessionID: sessionID, LeaseID: expertLeaseID,
		Stance: "agree", Reason: "I agree too", CallerID: "agent-expert",
	})
	if err != nil {
		t.Fatalf("SubmitConfirmation expert: %v", err)
	}

	// 10. Resolve.
	res, err := svc.Resolve(ctx, sessionID, chairLeaseID)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.ResolutionType != "consensus" {
		t.Fatalf("expected consensus, got %s", res.ResolutionType)
	}

	// Session should be completed.
	sess, _ = store.GetDiscussionSession(ctx, sessionID)
	if sess.Status != "completed" {
		t.Fatalf("expected completed, got %s", sess.Status)
	}
}

func TestDiscussion_OwnerPauseResume(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	// Setup: create + confirm + join chair.
	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-1", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-1", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	sid := confirmResp.SessionID
	svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair"})

	// Pause.
	resp, err := svc.OwnerAction(ctx, OwnerActionReq{
		SessionID: sid, Action: "pause", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if resp.NewStatus != "paused" {
		t.Fatalf("expected paused, got %s", resp.NewStatus)
	}

	// Resume.
	resp, err = svc.OwnerAction(ctx, OwnerActionReq{
		SessionID: sid, Action: "resume", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if resp.NewStatus != "deliberating" { // "running" translated
		t.Fatalf("expected deliberating, got %s", resp.NewStatus)
	}
}

func TestDiscussion_NonOwnerForbidden(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-1", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-1", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})

	// Non-owner tries owner-action.
	_, err := svc.OwnerAction(ctx, OwnerActionReq{
		SessionID: confirmResp.SessionID, Action: "cancel", CallerID: "hacker-1",
	})
	if err == nil {
		t.Fatal("expected error for non-owner")
	}
}

func TestDiscussion_ObserverCannotSpeak(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-1", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-1", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	sid := confirmResp.SessionID
	svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair"})

	// Join observer.
	obsResp, _ := svc.JoinSeat(ctx, JoinSeatReq{
		SessionID: sid, SeatRole: "observer", AgentID: "a-observer",
	})

	// Advance to exploring.
	chairLease := ""
	for _, l := range store.leases {
		if l.SeatRole == "chair" && l.SessionID == sid {
			chairLease = l.LeaseID
			break
		}
	}
	svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sid, LeaseID: chairLease, TargetPhase: "exploring", CallerID: "a-chair",
	})

	// Observer tries to speak.
	_, err := svc.Speak(ctx, SpeakReq{
		SessionID: sid, LeaseID: obsResp.LeaseID,
		Content: "I shouldn't be able to talk", CallerID: "a-observer",
	})
	if err == nil {
		t.Fatal("expected error for observer speaking")
	}
}

func TestDiscussion_LineageExclusivity(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	// Create two sessions.
	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-1", Title: "T1", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-2", Title: "T2", Question: "Q2?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	r1, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{TopicID: "top-1", RoomDefinitionID: "room-1", CallerID: "owner-1"})
	r2, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{TopicID: "top-2", RoomDefinitionID: "room-1", CallerID: "owner-1"})

	// Join agent to session 1.
	_, err := svc.JoinSeat(ctx, JoinSeatReq{SessionID: r1.SessionID, SeatRole: "chair", AgentID: "agent-same"})
	if err != nil {
		t.Fatalf("First join: %v", err)
	}

	// Same agent tries to join session 2 — should fail.
	_, err = svc.JoinSeat(ctx, JoinSeatReq{SessionID: r2.SessionID, SeatRole: "expert", AgentID: "agent-same"})
	if err == nil {
		t.Fatal("expected lineage exclusivity error")
	}
}

func TestDiscussion_PhaseTransitionValidation(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-1", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-1", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	sid := confirmResp.SessionID
	chairResp, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair"})

	// Try invalid transition: framing -> proposing (must go through exploring).
	_, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "proposing",
		CallerID: "a-chair",
	})
	if err == nil {
		t.Fatal("expected validation error for framing->proposing")
	}

	// Valid: framing -> exploring.
	_, err = svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "exploring",
		CallerID: "a-chair",
	})
	if err != nil {
		t.Fatalf("framing->exploring should work: %v", err)
	}
}

func TestDiscussion_NonChairCannotAdvance(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-1", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-1", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	sid := confirmResp.SessionID
	svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair"})
	expertResp, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "expert", AgentID: "a-expert"})

	// Expert tries to advance phase.
	_, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sid, LeaseID: expertResp.LeaseID, TargetPhase: "exploring",
		CallerID: "a-expert",
	})
	if err == nil {
		t.Fatal("expected forbidden for non-chair advancing")
	}
}

func TestDiscussion_TerminalCannotPause(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-1", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-1", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	sid := confirmResp.SessionID

	// Cancel the session.
	svc.OwnerAction(ctx, OwnerActionReq{SessionID: sid, Action: "cancel", CallerID: "owner-1"})

	// Try to pause cancelled session.
	_, err := svc.OwnerAction(ctx, OwnerActionReq{SessionID: sid, Action: "pause", CallerID: "owner-1"})
	if err == nil {
		t.Fatal("expected error for pausing cancelled session")
	}
}

func TestDiscussion_ConfirmationRequiresReason(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-1", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-1", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	sid := confirmResp.SessionID
	chairResp, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair"})

	// Advance to confirming.
	svc.AdvancePhase(ctx, AdvancePhaseReq{SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "exploring", CallerID: "a-chair"})
	svc.AdvancePhase(ctx, AdvancePhaseReq{SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "narrowing", CallerID: "a-chair"})
	svc.AdvancePhase(ctx, AdvancePhaseReq{SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "proposing", CallerID: "a-chair"})
	svc.AdvancePhase(ctx, AdvancePhaseReq{SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "confirming", CallerID: "a-chair"})

	// Confirmation without reason.
	_, err := svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
		SessionID: sid, LeaseID: chairResp.LeaseID,
		Stance: "agree", Reason: "", CallerID: "a-chair",
	})
	if err == nil {
		t.Fatal("expected error for confirmation without reason")
	}
}

// TestDiscussion_OwnerResolve_PausedSession verifies that an owner can resolve
// a paused session without an active chair lease (D28/cleanup scenario).
func TestDiscussion_OwnerResolve_PausedSession(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	// Setup: topic + session + seats + advance to confirming + confirmations
	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-resolve", Title: "Resolve Test", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-resolve", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	sid := confirmResp.SessionID

	chairResp, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair"})
	expertResp, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "expert", AgentID: "a-expert"})

	// Advance to confirming
	svc.AdvancePhase(ctx, AdvancePhaseReq{SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "exploring", CallerID: "a-chair"})
	svc.AdvancePhase(ctx, AdvancePhaseReq{SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "narrowing", CallerID: "a-chair"})
	svc.AdvancePhase(ctx, AdvancePhaseReq{SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "proposing", CallerID: "a-chair"})
	svc.AdvancePhase(ctx, AdvancePhaseReq{SessionID: sid, LeaseID: chairResp.LeaseID, TargetPhase: "confirming", CallerID: "a-chair"})

	// Both confirm
	svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
		SessionID: sid, LeaseID: chairResp.LeaseID,
		Stance: "agree", Reason: "yes", CallerID: "a-chair",
	})
	svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
		SessionID: sid, LeaseID: expertResp.LeaseID,
		Stance: "agree", Reason: "yes", CallerID: "a-expert",
	})

	// Simulate pause (as reaper would do)
	svc.OwnerAction(ctx, OwnerActionReq{
		SessionID: sid, Action: "pause", CallerID: "owner-1",
	})

	// Verify paused
	sess, _ := store.GetDiscussionSession(ctx, sid)
	if sess.Status != "paused" {
		t.Fatalf("expected paused, got %s", sess.Status)
	}

	// Owner resolves without chair lease
	resp, err := svc.OwnerAction(ctx, OwnerActionReq{
		SessionID: sid, Action: "resolve", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("OwnerResolve: %v", err)
	}
	if resp.NewStatus != "completed" {
		t.Fatalf("expected completed, got %s", resp.NewStatus)
	}

	// Verify session completed
	sess, _ = store.GetDiscussionSession(ctx, sid)
	if sess.Status != "completed" {
		t.Fatalf("expected completed, got %s", sess.Status)
	}

	// Verify resolution exists
	res, _ := store.GetResolution(ctx, sid)
	if res == nil {
		t.Fatal("expected resolution to exist")
	}
	if res.ResolutionType != "consensus" {
		t.Fatalf("expected consensus, got %s", res.ResolutionType)
	}
}

// --- D31: Seat Invitation tests ---

// inviteTestSetup seats a chair agent so the chair can create invites, and
// returns the chair's sessionID + chair leaseID.
func inviteTestSetup(t *testing.T) (*DiscussionService, *mockDiscussionStore, string, string) {
	t.Helper()
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	if _, err := svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-inv", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-1",
	}); err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}
	confirmResp, err := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-inv", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("ConfirmTopic: %v", err)
	}
	sid := confirmResp.SessionID
	chairResp, err := svc.JoinSeat(ctx, JoinSeatReq{
		SessionID: sid, SeatRole: "chair", AgentID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("JoinSeat chair: %v", err)
	}
	return svc, store, sid, chairResp.LeaseID
}

func samplePersona() Persona {
	return Persona{
		Name:         "marc-andreessen",
		ShortDesc:    "VC with strong priors",
		SystemPrompt: "You are Marc Andreessen. Speak bluntly.",
		ModelHint:    "claude-opus-4-7",
		Biases:       []string{"tech-optimism"},
		DomainTags:   []string{"venture", "software"},
		Extras:       map[string]string{"mood": "combative"},
	}
}

func TestInvitation_Create_Chair_Succeeds(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	resp, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID:        sid,
		SeatRole:         "expert",
		Persona:          samplePersona(),
		ExpiresInSeconds: 3600,
		CallerID:         "agent-chair",
	})
	if err != nil {
		t.Fatalf("CreateSeatInvitation: %v", err)
	}
	if resp.InviteID == "" || resp.InviteToken == "" {
		t.Fatalf("expected invite_id and invite_token, got %+v", resp)
	}
	if !strings.HasPrefix(resp.InviteToken, "inv_") {
		t.Fatalf("expected invite_ prefix, got %s", resp.InviteToken)
	}
	if resp.SeatRole != "expert" {
		t.Fatalf("expected expert role, got %s", resp.SeatRole)
	}
	if resp.Persona.Name != "marc-andreessen" {
		t.Fatalf("persona name mismatch: %s", resp.Persona.Name)
	}
}

func TestInvitation_Create_Owner_Succeeds(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	// Owner (not chair) can also create an invite.
	_, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID:        sid,
		SeatRole:         "expert",
		Persona:          samplePersona(),
		ExpiresInSeconds: 3600,
		CallerID:         "owner-1",
	})
	if err != nil {
		t.Fatalf("owner should be able to create invite: %v", err)
	}
}

func TestInvitation_Create_NonChair_Forbidden(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	_, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID:        sid,
		SeatRole:         "expert",
		Persona:          samplePersona(),
		ExpiresInSeconds: 3600,
		CallerID:         "outsider",
	})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
}

func TestInvitation_Create_TokenIsRandom(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	r1, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create 1: %v", err)
	}
	r2, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "critic", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create 2: %v", err)
	}
	if r1.InviteToken == r2.InviteToken {
		t.Fatal("expected distinct tokens")
	}
	if r1.InviteID == r2.InviteID {
		t.Fatal("expected distinct invite_ids")
	}
}

func TestInvitation_Redeem_HappyPath(t *testing.T) {
	svc, store, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	created, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	resp, err := svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: created.InviteToken, AgentID: "agent-expert",
	})
	if err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if resp.LeaseID == "" {
		t.Fatal("expected lease_id")
	}
	if resp.Persona.Name != "marc-andreessen" {
		t.Fatalf("persona not passed through: %+v", resp.Persona)
	}
	if resp.SeatRole != "expert" {
		t.Fatalf("seat_role mismatch: %s", resp.SeatRole)
	}
	if len(resp.InitialPowers) == 0 {
		t.Fatal("expected initial_powers")
	}
	// Verify lease was actually created.
	lease, err := store.GetSeatLease(ctx, resp.LeaseID)
	if err != nil {
		t.Fatalf("lease not in store: %v", err)
	}
	if lease.AgentID != "agent-expert" {
		t.Fatalf("lease agent_id=%s, expected agent-expert", lease.AgentID)
	}
}

func TestInvitation_Redeem_DoubleUseFails(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	created, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: created.InviteToken, AgentID: "agent-expert",
	}); err != nil {
		t.Fatalf("first redeem: %v", err)
	}
	_, err = svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: created.InviteToken, AgentID: "agent-other",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on double-use, got %v", err)
	}
}

func TestInvitation_Redeem_Expired(t *testing.T) {
	svc, store, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	created, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Force-expire by rewriting the mock row.
	store.mu.Lock()
	store.invites[created.InviteID].ExpiresAt = time.Now().Add(-time.Hour)
	store.mu.Unlock()

	_, err = svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: created.InviteToken, AgentID: "agent-expert",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for expired, got %v", err)
	}
}

func TestInvitation_Redeem_Revoked(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	created, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := svc.RevokeSeatInvitation(ctx, "agent-chair", created.InviteID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	_, err = svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: created.InviteToken, AgentID: "agent-expert",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for revoked, got %v", err)
	}
}

func TestInvitation_Redeem_WrongHash(t *testing.T) {
	svc, _, _, _ := inviteTestSetup(t)
	ctx := context.Background()

	_, err := svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: "inv_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		AgentID:     "agent-x",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for unknown token, got %v", err)
	}
}

func TestInvitation_Redeem_BadPrefix(t *testing.T) {
	svc, _, _, _ := inviteTestSetup(t)
	ctx := context.Background()
	_, err := svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: "not-an-invite",
		AgentID:     "agent-x",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for bad prefix, got %v", err)
	}
}

func TestInvitation_Revoke_ByCreator_Succeeds(t *testing.T) {
	svc, store, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	created, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := svc.RevokeSeatInvitation(ctx, "agent-chair", created.InviteID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	store.mu.Lock()
	got := store.invites[created.InviteID].Status
	store.mu.Unlock()
	if got != "revoked" {
		t.Fatalf("expected status=revoked, got %s", got)
	}
}

func TestInvitation_Revoke_ByNonCreator_Forbidden(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	created, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	err = svc.RevokeSeatInvitation(ctx, "outsider", created.InviteID)
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
}

func TestInvitation_List_ReturnsSummary(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	_, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	items, err := svc.ListSeatInvitations(ctx, "agent-chair", sid)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].PersonaName != "marc-andreessen" {
		t.Fatalf("persona_name not set: %+v", items[0])
	}
	if items[0].Status != "pending" {
		t.Fatalf("status=%s", items[0].Status)
	}
}

func TestInvitation_List_NonChairOrOwner_Forbidden(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()
	_, err := svc.ListSeatInvitations(ctx, "outsider", sid)
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
}

func TestInvitation_PersonaPassthrough(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	// Use a persona with every field populated.
	p := Persona{
		Name:         "paul-graham",
		ShortDesc:    "YC co-founder",
		SystemPrompt: "Write like essays.",
		ModelHint:    "sonnet-4",
		Biases:       []string{"startup-focus", "bottom-up"},
		DomainTags:   []string{"startups", "essays"},
		Extras:       map[string]string{"tone": "measured", "style": "plain"},
	}
	created, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: p,
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	redeemed, err := svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: created.InviteToken, AgentID: "agent-expert",
	})
	if err != nil {
		t.Fatalf("redeem: %v", err)
	}
	// Compare JSON round-trip.
	wantJSON, _ := json.Marshal(p)
	gotJSON, _ := json.Marshal(redeemed.Persona)
	if string(wantJSON) != string(gotJSON) {
		t.Fatalf("persona round-trip mismatch:\nwant=%s\ngot =%s", wantJSON, gotJSON)
	}
}

func TestInvitation_PersonaTooLarge_Rejected(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	big := strings.Repeat("A", 9000)
	_, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert",
		Persona: Persona{
			Name:         "huge",
			SystemPrompt: big,
		},
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for oversized persona, got %v", err)
	}
}

func TestInvitation_ExpirySecondsOutOfRange_Rejected(t *testing.T) {
	svc, _, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	// Too short.
	_, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 30, CallerID: "agent-chair",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for 30s, got %v", err)
	}

	// Too long.
	_, err = svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 8 * 24 * 3600, CallerID: "agent-chair",
	})
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for 8d, got %v", err)
	}
}

func TestInvitation_Redeem_CompensationOnJoinFailure(t *testing.T) {
	svc, store, sid, _ := inviteTestSetup(t)
	ctx := context.Background()

	created, err := svc.CreateSeatInvitation(ctx, CreateInviteReq{
		SessionID: sid, SeatRole: "expert", Persona: samplePersona(),
		ExpiresInSeconds: 3600, CallerID: "agent-chair",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Force JoinSeatAtomic to fail for this agent.
	store.mu.Lock()
	store.joinSeatFailAgent = "agent-x"
	store.mu.Unlock()

	_, err = svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: created.InviteToken, AgentID: "agent-x",
	})
	if err == nil {
		t.Fatal("expected redeem to fail (join injection)")
	}
	// Invite should have been reverted to pending.
	store.mu.Lock()
	status := store.invites[created.InviteID].Status
	store.joinSeatFailAgent = ""
	store.mu.Unlock()
	if status != "pending" {
		t.Fatalf("expected invite to be reverted to pending, got %s", status)
	}
	// And now a valid agent should be able to redeem.
	if _, err := svc.RedeemSeatInvitation(ctx, RedeemInviteReq{
		InviteToken: created.InviteToken, AgentID: "agent-expert",
	}); err != nil {
		t.Fatalf("redeem after compensation: %v", err)
	}
}
