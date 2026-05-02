package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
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

	transitions []DiscussionTransition

	// D35 attachment fixtures.
	attachments       map[string][]*AttachmentInfo // session_id -> ordered list
	attachmentContent map[string]string            // attachment_id -> markdown
	attachmentBlobs   map[string]*AttachmentBlob   // attachment_id -> original PDF bytes (PDF uploads only)
	attachmentReads   map[attachmentReadKey]struct{}
	speakers          map[string]map[string]struct{} // session_id -> set(agent_id)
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
	if m.speakers == nil {
		m.speakers = make(map[string]map[string]struct{})
	}
	if m.speakers[p.SessionID] == nil {
		m.speakers[p.SessionID] = make(map[string]struct{})
	}
	m.speakers[p.SessionID][lease.AgentID] = struct{}{}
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

// --- Attachment mock surface (D35) ---
//
// Stored on the mock so attachment-related tests don't need a separate fixture.

func (m *mockDiscussionStore) attachmentBucket(sessionID string) []*AttachmentInfo {
	if m.attachments == nil {
		return nil
	}
	return m.attachments[sessionID]
}

func (m *mockDiscussionStore) CreateDiscussionAttachment(_ context.Context, p CreateAttachmentParams) (*AttachmentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.attachments == nil {
		m.attachments = make(map[string][]*AttachmentInfo)
	}
	if m.attachmentContent == nil {
		m.attachmentContent = make(map[string]string)
	}
	if m.attachmentBlobs == nil {
		m.attachmentBlobs = make(map[string]*AttachmentBlob)
	}
	format := "markdown"
	if p.SourceFormat == "pdf" {
		format = "pdf"
	}
	att := &AttachmentInfo{
		AttachmentID: p.AttachmentID,
		SessionID:    p.SessionID,
		ItemID:       "box-itm-" + p.AttachmentID,
		Ordinal:      p.Ordinal,
		Title:        p.Title,
		Format:       format,
		ContentHash:  fmt.Sprintf("h-%s", p.AttachmentID),
		UploadedBy:   p.UploadedBy,
	}
	m.attachments[p.SessionID] = append(m.attachments[p.SessionID], att)
	m.attachmentContent[p.AttachmentID] = p.Content
	if p.Blob != nil {
		blobCopy := *p.Blob
		m.attachmentBlobs[p.AttachmentID] = &blobCopy
	}
	return att, nil
}

func (m *mockDiscussionStore) GetAttachmentBlob(_ context.Context, attachmentID string) (*AttachmentBlob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.attachmentBlobs[attachmentID]; ok {
		cp := *b
		return &cp, nil
	}
	return nil, ErrNotFound
}

func (m *mockDiscussionStore) ListDiscussionAttachments(_ context.Context, sessionID string) ([]AttachmentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bucket := m.attachmentBucket(sessionID)
	out := make([]AttachmentInfo, 0, len(bucket))
	for _, a := range bucket {
		out = append(out, *a)
	}
	return out, nil
}

func (m *mockDiscussionStore) GetDiscussionAttachment(_ context.Context, attachmentID string) (*AttachmentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, bucket := range m.attachments {
		for _, a := range bucket {
			if a.AttachmentID == attachmentID {
				cp := *a
				return &cp, nil
			}
		}
	}
	return nil, ErrNotFound
}

func (m *mockDiscussionStore) GetAttachmentContent(_ context.Context, attachmentID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.attachmentContent[attachmentID]; ok {
		return c, nil
	}
	return "", ErrNotFound
}

func (m *mockDiscussionStore) DeleteDiscussionAttachment(_ context.Context, sessionID, attachmentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	bucket := m.attachments[sessionID]
	for i, a := range bucket {
		if a.AttachmentID == attachmentID {
			m.attachments[sessionID] = append(bucket[:i], bucket[i+1:]...)
			delete(m.attachmentContent, attachmentID)
			// Drop any reads tied to this item.
			for k := range m.attachmentReads {
				if k.attachmentID == attachmentID {
					delete(m.attachmentReads, k)
				}
			}
			return nil
		}
	}
	return ErrNotFound
}

func (m *mockDiscussionStore) CountDiscussionAttachments(_ context.Context, sessionID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.attachments[sessionID]), nil
}

func (m *mockDiscussionStore) NextAttachmentOrdinal(_ context.Context, sessionID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maxOrd := 0
	for _, a := range m.attachments[sessionID] {
		if a.Ordinal > maxOrd {
			maxOrd = a.Ordinal
		}
	}
	return maxOrd + 1, nil
}

func (m *mockDiscussionStore) RecordAttachmentRead(_ context.Context, attachmentID, agentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.attachmentReads == nil {
		m.attachmentReads = make(map[attachmentReadKey]struct{})
	}
	m.attachmentReads[attachmentReadKey{attachmentID, agentID}] = struct{}{}
	return nil
}

func (m *mockDiscussionStore) HasAgentSpoken(_ context.Context, sessionID, agentID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if bucket, ok := m.speakers[sessionID]; ok {
		_, has := bucket[agentID]
		return has, nil
	}
	return false, nil
}

func (m *mockDiscussionStore) ReplaceDiscussionAttachment(_ context.Context, p ReplaceAttachmentParams) (*AttachmentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bucket := m.attachments[p.SessionID]
	for _, a := range bucket {
		if a.AttachmentID == p.AttachmentID {
			a.Title = p.Title
			a.ContentHash = fmt.Sprintf("h2-%s-%d", p.AttachmentID, len(p.Content))
			m.attachmentContent[p.AttachmentID] = p.Content
			// Invalidate every prior read of this attachment — the test
			// store keys reads by attachment_id, so a swap is logically
			// the same as deleting all read records and starting over.
			for k := range m.attachmentReads {
				if k.attachmentID == p.AttachmentID {
					delete(m.attachmentReads, k)
				}
			}
			cp := *a
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (m *mockDiscussionStore) ListUnreadAttachments(_ context.Context, sessionID, agentID string) ([]AttachmentInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bucket := m.attachmentBucket(sessionID)
	out := []AttachmentInfo{}
	for _, a := range bucket {
		if _, ok := m.attachmentReads[attachmentReadKey{a.AttachmentID, agentID}]; !ok {
			out = append(out, *a)
		}
	}
	return out, nil
}

type attachmentReadKey struct {
	attachmentID string
	agentID      string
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

// D32 fix #5: owner can advance the phase without a chair lease when the
// chair agent has gone offline (session is already running, chair lease
// expired / released). Test by joining chair (session→running), then
// omitting lease_id on advance, authed as owner.
func TestDiscussion_OwnerAdvanceWithoutLease(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-ov", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-ov",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-ov", RoomDefinitionID: "room-1", CallerID: "owner-ov",
	})
	sid := confirmResp.SessionID
	// Chair joins so session → running.
	svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair-ov"})

	// Owner advances WITHOUT a lease — chair-lease validation is skipped.
	_, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sid, TargetPhase: "exploring", CallerID: "owner-ov",
	})
	if err != nil {
		t.Fatalf("owner should be able to advance without lease, got: %v", err)
	}
}

// D32 fix #5: a non-owner without a lease still gets rejected.
func TestDiscussion_NonOwnerAdvanceWithoutLeaseRejected(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-nov", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-nov",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-nov", RoomDefinitionID: "room-1", CallerID: "owner-nov",
	})
	sid := confirmResp.SessionID
	svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair-nov"})

	_, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sid, TargetPhase: "exploring", CallerID: "someone-else",
	})
	if err == nil {
		t.Fatal("expected rejection for non-owner advancing without lease")
	}
}

// D32 fix #10: expected_output_type accepts "discussion" (and aliases).
func TestDiscussion_ExpectedOutputTypeDiscussion(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	for _, ot := range []string{"decision", "discussion", "exploration", "review", "recommendation", "risk_assessment"} {
		_, err := svc.CreateTopic(ctx, CreateTopicReq{
			TopicID: "top-" + ot, Title: "T", Question: "Q?",
			ExpectedOutputType: ot, CallerID: "owner-" + ot,
		})
		if err != nil {
			t.Fatalf("expected_output_type %q should be accepted, got: %v", ot, err)
		}
	}
	_, err := svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-bad", Title: "T", Question: "Q?",
		ExpectedOutputType: "nonsense", CallerID: "owner-bad",
	})
	if err == nil {
		t.Fatal("expected rejection for nonsense output type")
	}
}

// D32 fix #7: batch-submit-confirmation records multiple stances in one call.
func TestDiscussion_BatchSubmitConfirmation(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-b", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-b",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-b", RoomDefinitionID: "room-1", CallerID: "owner-b",
	})
	sid := confirmResp.SessionID

	chair, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair-b"})
	expert, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "expert", AgentID: "a-expert-b"})

	// Walk to confirming via chair.
	for _, ph := range []string{"exploring", "narrowing", "proposing", "confirming"} {
		if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
			SessionID: sid, LeaseID: chair.LeaseID, TargetPhase: ph, CallerID: "a-chair-b",
		}); err != nil {
			t.Fatalf("advance %s: %v", ph, err)
		}
	}

	resp, err := svc.BatchSubmitConfirmation(ctx, BatchSubmitConfirmationReq{
		SessionID: sid,
		Items: []BatchSubmitConfirmationItem{
			{LeaseID: chair.LeaseID, Stance: "agree", Reason: "chair approves"},
			{LeaseID: expert.LeaseID, Stance: "agree", Reason: "expert approves"},
		},
	})
	if err != nil {
		t.Fatalf("batch confirm: %v", err)
	}
	if len(resp.Recorded) != 2 {
		t.Fatalf("expected 2 recorded, got %d", len(resp.Recorded))
	}
}

// D32 fix #7: validation failures fail fast before any write.
func TestDiscussion_BatchSubmitConfirmation_RejectsEmptyItems(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	_, err := svc.BatchSubmitConfirmation(context.Background(), BatchSubmitConfirmationReq{
		SessionID: "sid",
		Items:     []BatchSubmitConfirmationItem{},
	})
	if err == nil {
		t.Fatal("expected validation error on empty items")
	}
}

func TestDiscussion_BatchSubmitConfirmation_BadStanceRejected(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	_, err := svc.BatchSubmitConfirmation(context.Background(), BatchSubmitConfirmationReq{
		SessionID: "sid",
		Items: []BatchSubmitConfirmationItem{
			{LeaseID: "l", Stance: "maybe", Reason: "r"},
		},
	})
	if err == nil {
		t.Fatal("expected validation error on bad stance")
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

// --- M3 · GetSession.PendingConfirmations ---
//
// FYD M3 ticket: external orchestrators need to see partial confirmations
// during phase >= confirming and before /resolve, so they don't have to
// poll /resolve in a tight loop and parse 422 errors. The field must
// always be present (empty slice when none) — never nil — so JSON
// consumers don't have to disambiguate "no field" vs "no confirmations".

// setupConfirmingSession brings a session up to phase=confirming with
// chair + 2 expert leases. Returns store/svc/sessionID/leases.
func setupConfirmingSession(t *testing.T) (*mockDiscussionStore, *DiscussionService, string, string, string, string) {
	t.Helper()
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	if _, err := svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-m3", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-m3",
	}); err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}
	confirmResp, err := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-m3", RoomDefinitionID: "room-m3", CallerID: "owner-m3",
	})
	if err != nil {
		t.Fatalf("ConfirmTopic: %v", err)
	}
	sid := confirmResp.SessionID

	chair, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair"})
	exp1, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "expert", AgentID: "a-exp1"})
	exp2, _ := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "expert", AgentID: "a-exp2"})

	for _, target := range []string{"exploring", "narrowing", "proposing", "confirming"} {
		if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
			SessionID: sid, LeaseID: chair.LeaseID, TargetPhase: target,
			CallerID: "a-chair",
		}); err != nil {
			t.Fatalf("AdvancePhase ->%s: %v", target, err)
		}
	}
	return store, svc, sid, chair.LeaseID, exp1.LeaseID, exp2.LeaseID
}

// T1 · session in confirming phase, 0 confirmations → returns []
func TestDiscussion_PendingConfirmations_T1_EmptyArray(t *testing.T) {
	_, svc, sid, _, _, _ := setupConfirmingSession(t)
	resp, err := svc.GetSession(context.Background(), sid, "owner-m3")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if resp.PendingConfirmations == nil {
		t.Fatal("PendingConfirmations must be non-nil even when empty (T1 contract)")
	}
	if len(resp.PendingConfirmations) != 0 {
		t.Fatalf("expected 0 confirmations, got %d", len(resp.PendingConfirmations))
	}
}

// T2 · session in confirming phase, 2/3 confirmations submitted → returns 2-element array
func TestDiscussion_PendingConfirmations_T2_PartialProgress(t *testing.T) {
	_, svc, sid, chairLease, exp1Lease, _ := setupConfirmingSession(t)
	ctx := context.Background()

	if _, err := svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
		SessionID: sid, LeaseID: chairLease, Stance: "agree",
		Reason: "ok", CallerID: "a-chair",
	}); err != nil {
		t.Fatalf("chair confirm: %v", err)
	}
	if _, err := svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
		SessionID: sid, LeaseID: exp1Lease, Stance: "agree",
		Reason: "looks good", CallerID: "a-exp1",
	}); err != nil {
		t.Fatalf("expert1 confirm: %v", err)
	}

	resp, err := svc.GetSession(ctx, sid, "owner-m3")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if len(resp.PendingConfirmations) != 2 {
		t.Fatalf("expected 2 confirmations (2 of 3 seats in), got %d", len(resp.PendingConfirmations))
	}
	// FYD reads stance/seat_role to render UI; check both present.
	for _, c := range resp.PendingConfirmations {
		if c.Stance == "" || c.SeatRole == "" {
			t.Errorf("confirmation missing stance/role: %+v", c)
		}
	}
}

// T3 · resolved session → array consistent with resolution.SeatConfirmations.
func TestDiscussion_PendingConfirmations_T3_ConsistentAfterResolve(t *testing.T) {
	_, svc, sid, chairLease, exp1Lease, exp2Lease := setupConfirmingSession(t)
	ctx := context.Background()

	for _, p := range []struct{ Lease, Caller string }{
		{chairLease, "a-chair"}, {exp1Lease, "a-exp1"}, {exp2Lease, "a-exp2"},
	} {
		if _, err := svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
			SessionID: sid, LeaseID: p.Lease, Stance: "agree",
			Reason: "ok", CallerID: p.Caller,
		}); err != nil {
			t.Fatalf("confirm %s: %v", p.Caller, err)
		}
	}

	if _, err := svc.Resolve(ctx, sid, chairLease); err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	resp, err := svc.GetSession(ctx, sid, "owner-m3")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if len(resp.PendingConfirmations) != 3 {
		t.Fatalf("post-resolve PendingConfirmations should still expose the 3 rows, got %d",
			len(resp.PendingConfirmations))
	}
	if resp.Resolution == nil {
		t.Fatal("expected Resolution populated post-resolve")
	}
}

// T4 · phases before confirming → empty array (no error, idempotent semantics).
func TestDiscussion_PendingConfirmations_T4_EarlyPhasesEmpty(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()

	svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "top-m3-early", Title: "T", Question: "Q?",
		ExpectedOutputType: "decision", CallerID: "owner-m3",
	})
	confirmResp, _ := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "top-m3-early", RoomDefinitionID: "room-m3", CallerID: "owner-m3",
	})
	sid := confirmResp.SessionID
	svc.JoinSeat(ctx, JoinSeatReq{SessionID: sid, SeatRole: "chair", AgentID: "a-chair"})

	// Phases: framing → exploring → narrowing. Each must return [].
	chair, _ := store.GetActiveLeasesForSession(ctx, sid)
	chairLease := chair[0].LeaseID

	for _, phase := range []string{"exploring", "narrowing"} {
		if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
			SessionID: sid, LeaseID: chairLease, TargetPhase: phase,
			CallerID: "a-chair",
		}); err != nil {
			t.Fatalf("advance to %s: %v", phase, err)
		}
		resp, err := svc.GetSession(ctx, sid, "owner-m3")
		if err != nil {
			t.Fatalf("GetSession in phase %s: %v", phase, err)
		}
		if resp.PendingConfirmations == nil {
			t.Fatalf("phase=%s: PendingConfirmations is nil, must be empty slice", phase)
		}
		if len(resp.PendingConfirmations) != 0 {
			t.Fatalf("phase=%s: expected 0 confirmations, got %d", phase, len(resp.PendingConfirmations))
		}
	}
}

// --- D35: attachment tests ---

// Boots a discussion to a chosen phase with chair + expert seats and returns
// the IDs needed for attachment tests. The owner is "owner-1".
func bootDiscussionToPhase(t *testing.T, svc *DiscussionService, store *mockDiscussionStore, phase string) (sessionID, chairLease, expertLease string) {
	t.Helper()
	ctx := context.Background()

	if _, err := svc.CreateTopic(ctx, CreateTopicReq{
		TopicID: "att-top", Title: "T", Question: "Q?",
		ExpectedOutputType: "discussion", CallerID: "owner-1",
	}); err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}
	confirm, err := svc.ConfirmTopic(ctx, ConfirmTopicReq{
		TopicID: "att-top", RoomDefinitionID: "room-1", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("ConfirmTopic: %v", err)
	}
	sessionID = confirm.SessionID

	chair, err := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sessionID, SeatRole: "chair", AgentID: "agent-chair"})
	if err != nil {
		t.Fatalf("JoinSeat chair: %v", err)
	}
	expert, err := svc.JoinSeat(ctx, JoinSeatReq{SessionID: sessionID, SeatRole: "expert", AgentID: "agent-expert"})
	if err != nil {
		t.Fatalf("JoinSeat expert: %v", err)
	}
	chairLease = chair.LeaseID
	expertLease = expert.LeaseID

	// Walk forward as needed. framing -> exploring -> narrowing -> proposing -> confirming.
	target := phase
	current := "framing"
	stops := []string{"exploring", "narrowing", "proposing", "confirming"}
	if target == current {
		return
	}
	for _, p := range stops {
		if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
			SessionID: sessionID, LeaseID: chairLease, TargetPhase: p, CallerID: "agent-chair",
		}); err != nil {
			t.Fatalf("AdvancePhase ->%s: %v", p, err)
		}
		current = p
		if current == target {
			break
		}
	}
	return
}

func TestDiscussionAttach_OwnerCanUploadUpToThree(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")
	ctx := context.Background()

	for i := 1; i <= 3; i++ {
		att, err := svc.AttachFile(ctx, AttachFileReq{
			SessionID: sessionID, Title: fmt.Sprintf("brief-%d", i),
			Content: fmt.Sprintf("# Brief %d\n\nContent.", i), CallerID: "owner-1",
		})
		if err != nil {
			t.Fatalf("attach %d: %v", i, err)
		}
		if att.Ordinal != i {
			t.Fatalf("attach %d: ordinal want %d got %d", i, i, att.Ordinal)
		}
	}

	// Fourth must be rejected.
	_, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "brief-4", Content: "# 4", CallerID: "owner-1",
	})
	if err == nil {
		t.Fatalf("expected limit-reached error on 4th attach")
	}
	var ve *ValidationError
	if !errorsAs(err, &ve) {
		t.Fatalf("expected ValidationError, got %T (%v)", err, err)
	}
}

func TestDiscussionAttach_NonOwnerRejected(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")

	_, err := svc.AttachFile(context.Background(), AttachFileReq{
		SessionID: sessionID, Title: "x", Content: "y", CallerID: "agent-expert",
	})
	if err != ErrForbidden {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
}

func TestDiscussionAttach_LockedAfterExploring(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	// In narrowing: past exploring, upload window closed.
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "narrowing")

	_, err := svc.AttachFile(context.Background(), AttachFileReq{
		SessionID: sessionID, Title: "late", Content: "late", CallerID: "owner-1",
	})
	if err == nil {
		t.Fatalf("expected phase-locked error")
	}
}

func TestDiscussionAttach_DeleteOnlyInFraming(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")
	ctx := context.Background()

	att, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "t", Content: "c", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}

	// Delete in framing — ok.
	if err := svc.DeleteAttachment(ctx, DeleteAttachmentReq{
		SessionID: sessionID, AttachmentID: att.AttachmentID, CallerID: "owner-1",
	}); err != nil {
		t.Fatalf("delete in framing: %v", err)
	}

	// Re-upload, advance past framing, delete should fail.
	att2, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "t2", Content: "c2", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("re-attach: %v", err)
	}
	// Find chair lease id from store fixtures.
	var chairLeaseID string
	for id, l := range store.leases {
		if l.SessionID == sessionID && l.SeatRole == "chair" {
			chairLeaseID = id
			break
		}
	}
	if _, err := svc.AdvancePhase(context.Background(), AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chairLeaseID, TargetPhase: "exploring", CallerID: "agent-chair",
	}); err != nil {
		t.Fatalf("advance: %v", err)
	}
	err = svc.DeleteAttachment(ctx, DeleteAttachmentReq{
		SessionID: sessionID, AttachmentID: att2.AttachmentID, CallerID: "owner-1",
	})
	if err == nil {
		t.Fatalf("expected delete-locked error after framing")
	}
}

func TestDiscussionAttach_SpeakBlockedUntilAck(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()
	sessionID, _, expertLease := bootDiscussionToPhase(t, svc, store, "framing")

	// Owner uploads two briefs while still in framing.
	a1, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "brief-1", Content: "# 1", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("attach 1: %v", err)
	}
	a2, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "brief-2", Content: "# 2", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("attach 2: %v", err)
	}

	// Advance to exploring so speak is allowed phase-wise.
	var chairLeaseID string
	for id, l := range store.leases {
		if l.SessionID == sessionID && l.SeatRole == "chair" {
			chairLeaseID = id
			break
		}
	}
	if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chairLeaseID, TargetPhase: "exploring", CallerID: "agent-chair",
	}); err != nil {
		t.Fatalf("advance: %v", err)
	}

	// Expert tries to speak — blocked by 2 unread.
	_, err = svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: expertLease, Content: "go", CallerID: "agent-expert",
	})
	var mre *MustReadError
	if !errorsAs(err, &mre) {
		t.Fatalf("expected MustReadError, got %T (%v)", err, err)
	}
	if len(mre.Unread) != 2 {
		t.Fatalf("expected 2 unread, got %d", len(mre.Unread))
	}

	// Ack only one — still blocked.
	if err := svc.AcknowledgeRead(ctx, AcknowledgeReadReq{
		SessionID: sessionID, AttachmentID: a1.AttachmentID, LeaseID: expertLease, CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("ack 1: %v", err)
	}
	_, err = svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: expertLease, Content: "go", CallerID: "agent-expert",
	})
	if !errorsAs(err, &mre) {
		t.Fatalf("expected MustReadError after partial ack, got %v", err)
	}
	if len(mre.Unread) != 1 {
		t.Fatalf("expected 1 unread after one ack, got %d", len(mre.Unread))
	}

	// Ack the second — speak now allowed.
	if err := svc.AcknowledgeRead(ctx, AcknowledgeReadReq{
		SessionID: sessionID, AttachmentID: a2.AttachmentID, LeaseID: expertLease, CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("ack 2: %v", err)
	}
	if _, err := svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: expertLease, Content: "now I can speak", CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("speak after full ack: %v", err)
	}
}

func TestDiscussionAttach_OwnerExemptFromReadGate(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")

	if _, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "b", Content: "# b", CallerID: "owner-1",
	}); err != nil {
		t.Fatalf("attach: %v", err)
	}

	// Owner joins as a seat to speak — typical when running a chair-self pattern.
	ownerSeat, err := svc.JoinSeat(ctx, JoinSeatReq{
		SessionID: sessionID, SeatRole: "observer", AgentID: "owner-1",
	})
	if err != nil {
		t.Fatalf("JoinSeat owner: %v", err)
	}
	// Find chair lease and advance to exploring.
	var chairLeaseID string
	for id, l := range store.leases {
		if l.SessionID == sessionID && l.SeatRole == "chair" {
			chairLeaseID = id
			break
		}
	}
	if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chairLeaseID, TargetPhase: "exploring", CallerID: "agent-chair",
	}); err != nil {
		t.Fatalf("advance: %v", err)
	}

	// Owner speaks without ack — observer powers may not include speak; if so
	// the test only validates the read-gate path. We bail when the seat lacks
	// 'speak' so we don't accidentally test the wrong assertion.
	if _, err := svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: ownerSeat.LeaseID, Content: "owner speaks", CallerID: "owner-1",
	}); err != nil {
		var mre *MustReadError
		if errorsAs(err, &mre) {
			t.Fatalf("owner unexpectedly hit read-gate: %v", err)
		}
		// Other errors (like seat power) are fine — we only assert that the
		// owner is never blocked by MustReadError.
	}
}

// errorsAs delegates to errors.As; named locally to keep test call sites short.
func errorsAs(err error, target any) bool {
	return errors.As(err, target)
}

// stubExtractor returns a deterministic string for tests; nil to simulate
// "not configured" path.
func stubExtractor(out string) PDFExtractor {
	return func(_ context.Context, _ []byte) (string, error) {
		return out, nil
	}
}

// fakePDFBytes builds a minimal byte sequence that passes the magic-byte
// sniff at the HTTP layer + matches the extractor stub. The actual content
// is irrelevant since the service uses the injected extractor, not poppler.
func fakePDFBytes(filler string) []byte {
	return append([]byte("%PDF-1.4\n"), []byte(filler)...)
}

// --- PDF attachment tests (D35 v1.1) ---

func TestDiscussionAttach_PDF_HappyPath(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store).WithPDFExtractor(stubExtractor("Heading\n\nBody paragraph one.\nBody paragraph two."))
	ctx := context.Background()
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")

	att, err := svc.AttachPDF(ctx, AttachPDFReq{
		SessionID:        sessionID,
		Title:            "Q4 plan",
		OriginalFilename: "q4-plan.pdf",
		MimeType:         "application/pdf",
		Bytes:            fakePDFBytes("ignored-payload"),
		CallerID:         "owner-1",
	})
	if err != nil {
		t.Fatalf("AttachPDF: %v", err)
	}
	if att.Format != "pdf" {
		t.Fatalf("expected format=pdf, got %q", att.Format)
	}
	if att.Ordinal != 1 {
		t.Fatalf("expected ordinal=1, got %d", att.Ordinal)
	}

	// Content the agent will receive should be the extracted text wrapped
	// in a code fence.
	got, err := svc.GetAttachmentContent(ctx, att.AttachmentID, "owner-1")
	if err != nil {
		t.Fatalf("GetAttachmentContent: %v", err)
	}
	if !strings.Contains(got, "Body paragraph one") {
		t.Fatalf("extracted text missing from content: %q", got)
	}

	// Original PDF bytes should be retrievable via the blob path.
	blob, err := svc.GetAttachmentBlob(ctx, att.AttachmentID, "owner-1")
	if err != nil {
		t.Fatalf("GetAttachmentBlob: %v", err)
	}
	if blob.OriginalFilename != "q4-plan.pdf" {
		t.Fatalf("filename round-trip: %q", blob.OriginalFilename)
	}
	if !bytes2HasPrefix(blob.Bytes, "%PDF-") {
		t.Fatalf("blob bytes missing magic header")
	}
}

func TestDiscussionAttach_PDF_EmptyExtractionWarns(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store).WithPDFExtractor(stubExtractor("   \n\t  ")) // whitespace-only
	ctx := context.Background()
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")

	att, err := svc.AttachPDF(ctx, AttachPDFReq{
		SessionID: sessionID, Title: "scanned", MimeType: "application/pdf",
		Bytes: fakePDFBytes("scanned"), CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("AttachPDF should accept empty extraction: %v", err)
	}

	got, err := svc.GetAttachmentContent(ctx, att.AttachmentID, "owner-1")
	if err != nil {
		t.Fatalf("GetAttachmentContent: %v", err)
	}
	if !strings.Contains(got, "PDF text extraction returned empty") {
		t.Fatalf("expected warning banner, got: %q", got)
	}
}

func TestDiscussionAttach_PDF_SizeCap(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store).WithPDFExtractor(stubExtractor("ignored"))
	ctx := context.Background()
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")

	huge := make([]byte, MaxPDFBytes+1)
	copy(huge, []byte("%PDF-1.4\n"))

	_, err := svc.AttachPDF(ctx, AttachPDFReq{
		SessionID: sessionID, Title: "huge", MimeType: "application/pdf",
		Bytes: huge, CallerID: "owner-1",
	})
	if err == nil {
		t.Fatalf("expected size-cap error")
	}
	var ve *ValidationError
	if !errorsAs(err, &ve) {
		t.Fatalf("expected ValidationError, got %T (%v)", err, err)
	}
}

func TestDiscussionAttach_PDF_NonOwnerRejected(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store).WithPDFExtractor(stubExtractor("text"))
	ctx := context.Background()
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")

	_, err := svc.AttachPDF(ctx, AttachPDFReq{
		SessionID: sessionID, Title: "x", MimeType: "application/pdf",
		Bytes: fakePDFBytes("x"), CallerID: "agent-expert",
	})
	if err != ErrForbidden {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
}

func TestDiscussionAttach_PDF_FormatDistinguishedInList(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store).WithPDFExtractor(stubExtractor("pdf body"))
	ctx := context.Background()
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")

	// Mix one markdown + one PDF on the same session.
	if _, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "md", Content: "# md", CallerID: "owner-1",
	}); err != nil {
		t.Fatalf("attach md: %v", err)
	}
	if _, err := svc.AttachPDF(ctx, AttachPDFReq{
		SessionID: sessionID, Title: "pdf", MimeType: "application/pdf",
		Bytes: fakePDFBytes("body"), CallerID: "owner-1",
	}); err != nil {
		t.Fatalf("attach pdf: %v", err)
	}

	atts, err := svc.ListAttachments(ctx, sessionID, "owner-1", false)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(atts) != 2 {
		t.Fatalf("expected 2 attachments, got %d", len(atts))
	}
	gotMd, gotPDF := false, false
	for _, a := range atts {
		switch a.Format {
		case "markdown":
			gotMd = true
		case "pdf":
			gotPDF = true
		}
	}
	if !gotMd || !gotPDF {
		t.Fatalf("expected one of each format, got %+v", atts)
	}
}

// bytes2HasPrefix avoids pulling bytes import into the discussion test file.
func bytes2HasPrefix(buf []byte, prefix string) bool {
	if len(buf) < len(prefix) {
		return false
	}
	return string(buf[:len(prefix)]) == prefix
}

// --- D35 follow-up tests ---

// findChairLease returns the chair lease id for a session by walking the
// mock store's lease registry.
func findChairLease(t *testing.T, store *mockDiscussionStore, sessionID string) string {
	t.Helper()
	for id, l := range store.leases {
		if l.SessionID == sessionID && l.SeatRole == "chair" {
			return id
		}
	}
	t.Fatalf("chair lease not found for session %s", sessionID)
	return ""
}

// TestDiscussionAttach_MidSessionUploadDoesntBlockActiveSpeaker covers P0-3:
// once an agent has spoken at least once, mid-session uploads should not
// retroactively force a 409 on their next speak.
func TestDiscussionAttach_MidSessionUploadDoesntBlockActiveSpeaker(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()
	sessionID, _, expertLease := bootDiscussionToPhase(t, svc, store, "framing")

	// One brief uploaded before the discussion starts.
	a1, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "brief-1", Content: "# 1", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("attach 1: %v", err)
	}

	// Move to exploring.
	chair := findChairLease(t, store, sessionID)
	if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chair, TargetPhase: "exploring", CallerID: "agent-chair",
	}); err != nil {
		t.Fatalf("advance: %v", err)
	}

	// Expert ack-reads brief 1, then speaks.
	if err := svc.AcknowledgeRead(ctx, AcknowledgeReadReq{
		SessionID: sessionID, AttachmentID: a1.AttachmentID, LeaseID: expertLease, CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("ack 1: %v", err)
	}
	if _, err := svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: expertLease, Content: "first take", CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("first speak: %v", err)
	}

	// Owner uploads a second brief mid-discussion. This is a phase=exploring
	// upload, allowed by the rules.
	if _, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "brief-2", Content: "# 2", CallerID: "owner-1",
	}); err != nil {
		t.Fatalf("mid-session attach: %v", err)
	}

	// Expert speaks again — must NOT be blocked by the new unread brief.
	if _, err := svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: expertLease, Content: "second take", CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("second speak should not 409 after mid-session upload: %v", err)
	}
}

// TestDiscussionAttach_VoteRequiresReadEvenAfterSpeak covers P1-6: voting
// is high-stakes and always requires every brief read, even from an agent
// who has spoken.
func TestDiscussionAttach_VoteRequiresReadEvenAfterSpeak(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()
	sessionID, _, expertLease := bootDiscussionToPhase(t, svc, store, "framing")

	// 1 brief, expert acks + speaks.
	a1, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "b1", Content: "# 1", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	chair := findChairLease(t, store, sessionID)
	if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chair, TargetPhase: "exploring", CallerID: "agent-chair",
	}); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if err := svc.AcknowledgeRead(ctx, AcknowledgeReadReq{
		SessionID: sessionID, AttachmentID: a1.AttachmentID, LeaseID: expertLease, CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("ack: %v", err)
	}
	if _, err := svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: expertLease, Content: "x", CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("speak: %v", err)
	}

	// Owner adds a second brief and we walk to confirming. Expert has not
	// ack'd brief-2 yet — but they HAVE spoken, so future speaks are exempt.
	a2, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "b2", Content: "# 2", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("attach 2: %v", err)
	}
	for _, p := range []string{"narrowing", "proposing", "confirming"} {
		if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
			SessionID: sessionID, LeaseID: chair, TargetPhase: p, CallerID: "agent-chair",
		}); err != nil {
			t.Fatalf("advance ->%s: %v", p, err)
		}
	}

	// Now expert tries to vote — must 409 because brief-2 unread.
	_, err = svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
		SessionID: sessionID, LeaseID: expertLease, Stance: "agree", Reason: "lgtm",
		CallerID: "agent-expert",
	})
	var mre *MustReadError
	if !errorsAs(err, &mre) {
		t.Fatalf("vote should 409 on unread brief, got: %v", err)
	}
	if len(mre.Unread) != 1 || mre.Unread[0] != a2.AttachmentID {
		t.Fatalf("expected unread=[%s], got %v", a2.AttachmentID, mre.Unread)
	}

	// Ack and retry — vote now succeeds.
	if err := svc.AcknowledgeRead(ctx, AcknowledgeReadReq{
		SessionID: sessionID, AttachmentID: a2.AttachmentID, LeaseID: expertLease, CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("ack b2: %v", err)
	}
	if _, err := svc.SubmitConfirmation(ctx, SubmitConfirmationReq{
		SessionID: sessionID, LeaseID: expertLease, Stance: "agree", Reason: "lgtm",
		CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("vote after ack: %v", err)
	}
}

// TestDiscussionAttach_UpdateInvalidatesReads covers P1-4: replacing
// content rewrites the underlying box_item so prior reads no longer apply.
// Mock implementation drops reads on Replace, mirroring the postgres
// behavior where the new item_id has zero box_consumers entries.
func TestDiscussionAttach_UpdateInvalidatesReads(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()
	sessionID, _, expertLease := bootDiscussionToPhase(t, svc, store, "framing")

	a1, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "v1", Content: "# v1", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	chair := findChairLease(t, store, sessionID)
	if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
		SessionID: sessionID, LeaseID: chair, TargetPhase: "exploring", CallerID: "agent-chair",
	}); err != nil {
		t.Fatalf("advance: %v", err)
	}

	// Expert acks v1.
	if err := svc.AcknowledgeRead(ctx, AcknowledgeReadReq{
		SessionID: sessionID, AttachmentID: a1.AttachmentID, LeaseID: expertLease, CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("ack v1: %v", err)
	}

	// Owner pushes v2 — same attachment_id, new content.
	if _, err := svc.UpdateAttachment(ctx, UpdateAttachmentReq{
		SessionID: sessionID, AttachmentID: a1.AttachmentID,
		Title: "v2", Content: "# v2 (updated)", CallerID: "owner-1",
	}); err != nil {
		t.Fatalf("update: %v", err)
	}

	// Expert tries to speak — must be blocked because v2 has no ack yet.
	_, err = svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: expertLease, Content: "x", CallerID: "agent-expert",
	})
	var mre *MustReadError
	if !errorsAs(err, &mre) {
		t.Fatalf("speak should 409 after content update, got: %v", err)
	}

	// Re-ack and retry.
	if err := svc.AcknowledgeRead(ctx, AcknowledgeReadReq{
		SessionID: sessionID, AttachmentID: a1.AttachmentID, LeaseID: expertLease, CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("re-ack: %v", err)
	}
	if _, err := svc.Speak(ctx, SpeakReq{
		SessionID: sessionID, LeaseID: expertLease, Content: "x", CallerID: "agent-expert",
	}); err != nil {
		t.Fatalf("speak after re-ack: %v", err)
	}
}

// TestDiscussionAttach_UpdateLockedAfterExploring covers the upload-window
// boundary for updates: same as AttachFile, only framing/exploring.
func TestDiscussionAttach_UpdateLockedAfterExploring(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")

	a1, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "x", Content: "x", CallerID: "owner-1",
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	chair := findChairLease(t, store, sessionID)
	for _, p := range []string{"exploring", "narrowing"} {
		if _, err := svc.AdvancePhase(ctx, AdvancePhaseReq{
			SessionID: sessionID, LeaseID: chair, TargetPhase: p, CallerID: "agent-chair",
		}); err != nil {
			t.Fatalf("advance ->%s: %v", p, err)
		}
	}

	_, err = svc.UpdateAttachment(ctx, UpdateAttachmentReq{
		SessionID: sessionID, AttachmentID: a1.AttachmentID,
		Title: "y", Content: "y", CallerID: "owner-1",
	})
	if err == nil {
		t.Fatalf("expected phase-locked update error in narrowing")
	}
}

// TestDiscussionAttach_GetSessionWithContent covers P2-7 inline content.
func TestDiscussionAttach_GetSessionWithContent(t *testing.T) {
	store := newMockDiscussionStore()
	svc := NewDiscussionService(store)
	ctx := context.Background()
	sessionID, _, _ := bootDiscussionToPhase(t, svc, store, "framing")

	if _, err := svc.AttachFile(ctx, AttachFileReq{
		SessionID: sessionID, Title: "b", Content: "# inline-body", CallerID: "owner-1",
	}); err != nil {
		t.Fatalf("attach: %v", err)
	}

	// Plain GetSession — content omitted (small-payload default).
	plain, err := svc.GetSession(ctx, sessionID, "owner-1")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if len(plain.Attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(plain.Attachments))
	}
	if plain.Attachments[0].Content != "" {
		t.Fatalf("plain get-session should not inline content, got %q", plain.Attachments[0].Content)
	}

	// with_content path — content inlined.
	hot, err := svc.GetSessionWithContent(ctx, sessionID, "owner-1")
	if err != nil {
		t.Fatalf("GetSessionWithContent: %v", err)
	}
	if hot.Attachments[0].Content != "# inline-body" {
		t.Fatalf("expected inlined body, got %q", hot.Attachments[0].Content)
	}
}
