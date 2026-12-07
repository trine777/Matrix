package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// --- Mock PluginStore ---

type discussionSessionMock struct {
	status         string
	sessionType    string
	agreeCount     int
	sourceTaskID   string
}

type mockPluginStore struct {
	agents         map[string]bool             // "agentID:roomDefID" → verified (static auth)
	verifiedAgents map[string]bool             // "agentID:roomDefID" → verified (session cache)
	rooms          map[string]*RoomDefInfo
	tasks          map[string]*TaskInfo
	instances      map[string]*InstanceInfo
	seats          map[string]*SeatInfo
	workflows      map[string][]WorkflowStep
	nodes          map[string]*NodeInfo
	cells          map[string]*CellInfo
	skills         map[string]*SkillInfo
	artifacts      map[string]*ArtifactInfo   // "instanceID:nodeID" → latest
	idemKeys       map[string]*IdempotencyHit // idempotency key → cached

	// D26: Discussion Gate
	gateApprovals      map[string]*GateApproval            // "instanceID:nodeID:gateID" → approval
	discussionSessions map[string]*discussionSessionMock   // sessionID → mock info

	// Context fetch override (default: success)
	contextFetchResult *ContextFetchResult

	// Capture calls
	enterRoomCalled    bool
	createArtifactReq  *CreateArtifactParams
	finishNodePersist  *FinishNodePersist
	resumeCalled       bool
	resumeParams       *ResumeParams
	forceReleaseCalled bool
	heartbeatCalled    bool
}

func newMockPluginStore() *mockPluginStore {
	return &mockPluginStore{
		agents:             make(map[string]bool),
		verifiedAgents:     make(map[string]bool),
		rooms:              make(map[string]*RoomDefInfo),
		tasks:              make(map[string]*TaskInfo),
		instances:          make(map[string]*InstanceInfo),
		seats:              make(map[string]*SeatInfo),
		workflows:          make(map[string][]WorkflowStep),
		nodes:              make(map[string]*NodeInfo),
		cells:              make(map[string]*CellInfo),
		skills:             make(map[string]*SkillInfo),
		artifacts:          make(map[string]*ArtifactInfo),
		idemKeys:           make(map[string]*IdempotencyHit),
		gateApprovals:      make(map[string]*GateApproval),
		discussionSessions: make(map[string]*discussionSessionMock),
	}
}

func (m *mockPluginStore) VerifyAgent(_ context.Context, agentID, roomDefID, _ string) error {
	key := agentID + ":" + roomDefID
	if !m.agents[key] {
		return ErrNotFound
	}
	return nil
}

func (m *mockPluginStore) RegisterVerifiedAgent(_ context.Context, agentID, roomDefID string) error {
	m.verifiedAgents[agentID+":"+roomDefID] = true
	return nil
}

func (m *mockPluginStore) IsAgentVerified(_ context.Context, agentID, roomDefID string) (bool, error) {
	return m.verifiedAgents[agentID+":"+roomDefID], nil
}

func (m *mockPluginStore) FetchNodeContext(_ context.Context, _, _ string) (*ContextFetchResult, error) {
	if m.contextFetchResult != nil {
		return m.contextFetchResult, nil
	}
	return &ContextFetchResult{Status: "success"}, nil
}

func (m *mockPluginStore) GetRoomDefinition(_ context.Context, id string) (*RoomDefInfo, error) {
	r, ok := m.rooms[id]
	if !ok {
		return nil, ErrNotFound
	}
	return r, nil
}

func (m *mockPluginStore) GetTask(_ context.Context, taskID string) (*TaskInfo, error) {
	t, ok := m.tasks[taskID]
	if !ok {
		return nil, ErrNotFound
	}
	return t, nil
}

func (m *mockPluginStore) GetInstance(_ context.Context, instanceID string) (*InstanceInfo, error) {
	inst, ok := m.instances[instanceID]
	if !ok {
		return nil, ErrNotFound
	}
	return inst, nil
}

func (m *mockPluginStore) GetActiveSeat(_ context.Context, instanceID string) (*SeatInfo, error) {
	for _, s := range m.seats {
		if s.InstanceID == instanceID && s.Status != "released" && s.Status != "recycled" {
			return s, nil
		}
	}
	return nil, ErrNotFound
}

func (m *mockPluginStore) GetSeat(_ context.Context, seatID string) (*SeatInfo, error) {
	s, ok := m.seats[seatID]
	if !ok {
		return nil, ErrNotFound
	}
	return s, nil
}

func (m *mockPluginStore) GetWorkflowSteps(_ context.Context, wfID string) ([]WorkflowStep, error) {
	steps, ok := m.workflows[wfID]
	if !ok {
		return nil, ErrNotFound
	}
	return steps, nil
}

func (m *mockPluginStore) GetNodeTemplate(_ context.Context, nodeID string) (*NodeInfo, error) {
	n, ok := m.nodes[nodeID]
	if !ok {
		return nil, ErrNotFound
	}
	return n, nil
}

func (m *mockPluginStore) GetCellSpec(_ context.Context, cellID string) (*CellInfo, error) {
	c, ok := m.cells[cellID]
	if !ok {
		return nil, ErrNotFound
	}
	return c, nil
}

func (m *mockPluginStore) GetSkillSpec(_ context.Context, skillSpecID string) (*SkillInfo, error) {
	sk, ok := m.skills[skillSpecID]
	if !ok {
		return nil, ErrNotFound
	}
	return sk, nil
}

func (m *mockPluginStore) GetLatestArtifact(_ context.Context, instanceID, nodeID string) (*ArtifactInfo, error) {
	a, ok := m.artifacts[instanceID+":"+nodeID]
	if !ok {
		return nil, ErrNotFound
	}
	return a, nil
}

func (m *mockPluginStore) HasArtifact(_ context.Context, instanceID, nodeID string) (bool, error) {
	_, ok := m.artifacts[instanceID+":"+nodeID]
	return ok, nil
}

func (m *mockPluginStore) MaxRevision(_ context.Context, _ string) (int, error) {
	return 0, nil
}

func (m *mockPluginStore) CheckIdempotency(_ context.Context, key, _ string) (*IdempotencyHit, error) {
	hit, ok := m.idemKeys[key]
	if !ok {
		return nil, nil
	}
	return hit, nil
}

func (m *mockPluginStore) RecordIdempotency(_ context.Context, _, _, _ string, _ json.RawMessage, _ int) error {
	return nil
}

func (m *mockPluginStore) EnterRoom(_ context.Context, p EnterRoomParams) (*EnterRoomResult, error) {
	m.enterRoomCalled = true
	if t, ok := m.tasks[p.TaskID]; ok {
		t.Status = "in_progress"
	}
	m.instances[p.InstanceID] = &InstanceInfo{
		InstanceID:       p.InstanceID,
		RoomDefinitionID: p.RoomDefinitionID,
		TaskID:           p.TaskID,
		Revision:         p.Revision,
		WorkflowPath:     p.WorkflowPath,
		CurrentNode:      p.FirstNode,
		Status:           "running",
	}
	return &EnterRoomResult{
		InstanceID:      p.InstanceID,
		SeatID:          p.SeatID,
		LeaseGeneration: 1,
	}, nil
}

func (m *mockPluginStore) CreateArtifact(_ context.Context, p CreateArtifactParams) (*ArtifactResult, error) {
	m.createArtifactReq = &p
	return &ArtifactResult{
		ArtifactID:       p.ArtifactID,
		ArtifactRevision: p.ArtifactRevision,
		ContentHash:      p.ContentHash,
	}, nil
}

func (m *mockPluginStore) PersistFinishNode(_ context.Context, p FinishNodePersist) error {
	m.finishNodePersist = &p
	return nil
}

func (m *mockPluginStore) ResumeInstance(_ context.Context, p ResumeParams) (*ResumeResult, error) {
	m.resumeCalled = true
	m.resumeParams = &p
	if p.Branch == "soft_failure" || p.Branch == "hard_failure" {
		return nil, nil
	}
	return &ResumeResult{
		SeatID:          p.SeatID,
		LeaseGeneration: 1,
	}, nil
}

func (m *mockPluginStore) ForceReleaseSeat(_ context.Context, _ ForceReleaseParams) error {
	m.forceReleaseCalled = true
	return nil
}

func (m *mockPluginStore) RenewHeartbeat(_ context.Context, _, _ string, _ int) (*HeartbeatResult, error) {
	m.heartbeatCalled = true
	return &HeartbeatResult{TTLRemaining: 300, LeaseGeneration: 1}, nil
}

func (m *mockPluginStore) RecoverHeartbeat(_ context.Context, _, _ string, _ int) (*HeartbeatResult, error) {
	m.heartbeatCalled = true
	return &HeartbeatResult{TTLRemaining: 300, LeaseGeneration: 1}, nil
}

func (m *mockPluginStore) HasPassedGateRecord(_ context.Context) (bool, error) {
	return true, nil
}

func (m *mockPluginStore) GetArtifactContent(_ context.Context, artifactID string) (*ArtifactInfo, error) {
	for _, a := range m.artifacts {
		if a.ArtifactID == artifactID {
			return a, nil
		}
	}
	return nil, ErrNotFound
}

func (m *mockPluginStore) UpdateFlowHints(_ context.Context, _ string, _ json.RawMessage) error {
	return nil
}

func (m *mockPluginStore) GetFlowHints(_ context.Context, _ string) (json.RawMessage, error) {
	return nil, ErrNotFound
}

// D21: Protocol v2 mock methods
func (m *mockPluginStore) GetRunningInstanceByTask(_ context.Context, _ string) (*RunningInstanceInfo, error) {
	return nil, ErrNotFound
}
func (m *mockPluginStore) RenewSeatOnRecovery(_ context.Context, _ string, _ int) error { return nil }
func (m *mockPluginStore) BlockInstance(_ context.Context, _ BlockInstanceParams) error  { return nil }
func (m *mockPluginStore) TouchHeartbeat(_ context.Context, _ string) error              { return nil }

// D26: Discussion Gate mock methods
func (m *mockPluginStore) GetActiveGateApproval(_ context.Context, instanceID, nodeID, gateID string) (*GateApproval, error) {
	key := instanceID + ":" + nodeID + ":" + gateID
	if a, ok := m.gateApprovals[key]; ok {
		return a, nil
	}
	return nil, ErrNotFound
}
func (m *mockPluginStore) SupersedeGateApproval(_ context.Context, instanceID, nodeID, gateID string) error {
	key := instanceID + ":" + nodeID + ":" + gateID
	delete(m.gateApprovals, key)
	return nil
}
func (m *mockPluginStore) CreateGateApproval(_ context.Context, p CreateGateApprovalParams) (*GateApproval, error) {
	a := &GateApproval{
		ApprovalID:          "gappr-test-001",
		InstanceID:          p.InstanceID,
		NodeID:              p.NodeID,
		GateID:              p.GateID,
		ArtifactID:          p.ArtifactID,
		DiscussionSessionID: p.DiscussionSessionID,
		ConfirmedCount:      p.ConfirmedCount,
		ResolutionType:      p.ResolutionType,
		Status:              "approved",
	}
	key := p.InstanceID + ":" + p.NodeID + ":" + p.GateID
	m.gateApprovals[key] = a
	return a, nil
}
func (m *mockPluginStore) GetDiscussionSessionStatus(_ context.Context, sessionID string) (string, string, error) {
	if info, ok := m.discussionSessions[sessionID]; ok {
		return info.status, info.sessionType, nil
	}
	return "", "", ErrNotFound
}
func (m *mockPluginStore) CountAgreeConfirmations(_ context.Context, sessionID string) (int, error) {
	if info, ok := m.discussionSessions[sessionID]; ok {
		return info.agreeCount, nil
	}
	return 0, nil
}
func (m *mockPluginStore) GetDiscussionSessionSourceTaskID(_ context.Context, sessionID string) (string, error) {
	if info, ok := m.discussionSessions[sessionID]; ok {
		return info.sourceTaskID, nil
	}
	return "", nil
}
func (m *mockPluginStore) ReplaceGateApproval(_ context.Context, instanceID, nodeID, gateID string, p CreateGateApprovalParams) (*GateApproval, error) {
	key := instanceID + ":" + nodeID + ":" + gateID
	delete(m.gateApprovals, key)
	a := &GateApproval{
		ApprovalID:          "gappr-test-001",
		InstanceID:          p.InstanceID,
		NodeID:              p.NodeID,
		GateID:              p.GateID,
		ArtifactID:          p.ArtifactID,
		DiscussionSessionID: p.DiscussionSessionID,
		ConfirmedCount:      p.ConfirmedCount,
		ResolutionType:      p.ResolutionType,
		Status:              "approved",
	}
	m.gateApprovals[key] = a
	return a, nil
}

// --- Helpers ---

func setupTestRoom(store *mockPluginStore) {
	store.rooms["room-1"] = &RoomDefInfo{
		RoomDefinitionID:  "room-1",
		RoomKey:           "test-room",
		Status:            "stable",
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     json.RawMessage(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        json.RawMessage(`{"max_seats":1,"ttl":300,"grace_period":30}`),
		InstancePolicy:    json.RawMessage(`{"human_review_required":false}`),
	}
	store.agents["agent-1:room-1"] = true
	store.verifiedAgents["agent-1:room-1"] = true // two-stage auth
	store.workflows["wf-1"] = []WorkflowStep{
		{Position: 0, NodeTemplateID: "nt-1", IsFinal: false},
		{Position: 1, NodeTemplateID: "nt-2", IsFinal: true},
	}
	store.nodes["nt-1"] = &NodeInfo{
		NodeTemplateID:       "nt-1",
		Name:                 "Node 1",
		NodeType:             "production",
		MainCellID:           "cell-1",
		OutputRequiredFields: []string{"result"},
	}
	store.nodes["nt-2"] = &NodeInfo{
		NodeTemplateID:       "nt-2",
		Name:                 "Node 2",
		NodeType:             "production",
		MainCellID:           "cell-1",
		OutputRequiredFields: []string{"result"},
	}
	store.cells["cell-1"] = &CellInfo{
		CellSpecID:     "cell-1",
		Goal:           "translate",
		InputSchema:    json.RawMessage(`{}`),
		OutputSchema:   json.RawMessage(`{}`),
		SkillRefs:      []string{"sk-1"},
		Plan:           json.RawMessage(`{}`),
		RetryPolicy:    json.RawMessage(`{"max_retries":3}`),
		ExitConditions: json.RawMessage(`{}`),
	}
	store.skills["sk-1"] = &SkillInfo{
		SkillSpecID: "sk-1",
		Name:        "Translate Text",
		Version:     1,
		Skeleton:    json.RawMessage(`{"input":{"type":"object"},"output":{"type":"object"}}`),
		Expression:  json.RawMessage(`{"type":"llm_call","prompt":{"system":"You are a translator.","user":"Translate: {text}"},"temperature":0.3}`),
		Constraints: json.RawMessage(`{}`),
	}
}

// ============================================================
// 1. request-plugin
// ============================================================

func TestRequestPlugin_Success(t *testing.T) {
	store := newMockPluginStore()
	store.rooms["room-1"] = &RoomDefInfo{
		RoomDefinitionID: "room-1",
		Status:           "stable",
	}
	store.agents["agent-1:room-1"] = true
	svc := NewPluginService(store)

	resp, err := svc.RequestPlugin(context.Background(), RequestPluginReq{
		RoomDefinitionID: "room-1",
		AgentID:          "agent-1",
		Credentials:      "hash",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Verified {
		t.Fatal("expected verified=true")
	}
	// Verify the agent is now registered in verified_agents cache.
	if !store.verifiedAgents["agent-1:room-1"] {
		t.Fatal("expected agent to be registered in verified_agents")
	}
}

func TestRequestPlugin_RoomNotFound(t *testing.T) {
	svc := NewPluginService(newMockPluginStore())
	_, err := svc.RequestPlugin(context.Background(), RequestPluginReq{
		RoomDefinitionID: "nonexistent",
		AgentID:          "agent-1",
		Credentials:      "hash",
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got: %v", err)
	}
}

func TestRequestPlugin_RoomArchived(t *testing.T) {
	store := newMockPluginStore()
	store.rooms["room-1"] = &RoomDefInfo{
		RoomDefinitionID: "room-1",
		Status:           "archived",
	}
	svc := NewPluginService(store)
	_, err := svc.RequestPlugin(context.Background(), RequestPluginReq{
		RoomDefinitionID: "room-1",
		AgentID:          "agent-1",
		Credentials:      "hash",
	})
	if !errors.Is(err, ErrGone) {
		t.Fatalf("expected ErrGone, got: %v", err)
	}
}

func TestRequestPlugin_InvalidCredentials(t *testing.T) {
	store := newMockPluginStore()
	store.rooms["room-1"] = &RoomDefInfo{
		RoomDefinitionID: "room-1",
		Status:           "stable",
	}
	// Agent NOT verified.
	svc := NewPluginService(store)
	_, err := svc.RequestPlugin(context.Background(), RequestPluginReq{
		RoomDefinitionID: "room-1",
		AgentID:          "agent-1",
		Credentials:      "wrong",
	})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got: %v", err)
	}
}

// ============================================================
// 2. enter-room
// ============================================================

func TestEnterRoom_Success(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.tasks["task-1"] = &TaskInfo{
		TaskID:                  "task-1",
		TaskType:                "translate",
		RequesterID:             "req-1",
		Status:                  "accepted",
		MatchedRoomDefinitionID: "room-1",
		InputPayload:            json.RawMessage(`{"text":"hello"}`),
	}
	svc := NewPluginService(store)

	resp, err := svc.EnterRoom(context.Background(), EnterRoomReq{
		RoomDefinitionID:   "room-1",
		TaskID:             "task-1",
		AgentID:            "agent-1",
		EnterRoomRequestID: "enter-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.TaskID != "task-1" {
		t.Fatalf("expected task-1, got %s", resp.TaskID)
	}
	if resp.WorkflowPath != "wf-1" {
		t.Fatalf("expected wf-1, got %s", resp.WorkflowPath)
	}
	if resp.Contract == nil {
		t.Fatal("expected contract")
	}
	if resp.Contract.CurrentNode.NodeID != "nt-1" {
		t.Fatalf("expected nt-1, got %s", resp.Contract.CurrentNode.NodeID)
	}
	if !store.enterRoomCalled {
		t.Fatal("EnterRoom store method not called")
	}
}

func TestEnterRoom_AgentNotVerified(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	delete(store.verifiedAgents, "agent-1:room-1") // remove session auth
	store.tasks["task-1"] = &TaskInfo{
		TaskID: "task-1", Status: "accepted",
		MatchedRoomDefinitionID: "room-1",
		InputPayload:            json.RawMessage(`{}`),
	}
	svc := NewPluginService(store)

	_, err := svc.EnterRoom(context.Background(), EnterRoomReq{
		RoomDefinitionID:   "room-1",
		TaskID:             "task-1",
		AgentID:            "agent-1",
		EnterRoomRequestID: "enter-1",
	})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got: %v", err)
	}
}

func TestEnterRoom_TaskWrongStatus(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.tasks["task-1"] = &TaskInfo{
		TaskID: "task-1", Status: "completed",
		MatchedRoomDefinitionID: "room-1",
		InputPayload:            json.RawMessage(`{}`),
	}
	svc := NewPluginService(store)

	_, err := svc.EnterRoom(context.Background(), EnterRoomReq{
		RoomDefinitionID:   "room-1",
		TaskID:             "task-1",
		AgentID:            "agent-1",
		EnterRoomRequestID: "enter-1",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

func TestEnterRoom_RoomMismatch(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.tasks["task-1"] = &TaskInfo{
		TaskID: "task-1", Status: "accepted",
		MatchedRoomDefinitionID: "room-other",
		InputPayload:            json.RawMessage(`{}`),
	}
	svc := NewPluginService(store)

	_, err := svc.EnterRoom(context.Background(), EnterRoomReq{
		RoomDefinitionID:   "room-1",
		TaskID:             "task-1",
		AgentID:            "agent-1",
		EnterRoomRequestID: "enter-1",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got: %v", err)
	}
}

// Auth closure: enter-room without request-plugin should fail.
func TestEnterRoom_WithoutRequestPlugin(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	// Static auth exists but session cache is empty (no request-plugin call).
	delete(store.verifiedAgents, "agent-1:room-1")
	store.tasks["task-1"] = &TaskInfo{
		TaskID: "task-1", Status: "accepted",
		MatchedRoomDefinitionID: "room-1",
		InputPayload:            json.RawMessage(`{}`),
	}
	svc := NewPluginService(store)

	_, err := svc.EnterRoom(context.Background(), EnterRoomReq{
		RoomDefinitionID:   "room-1",
		TaskID:             "task-1",
		AgentID:            "agent-1",
		EnterRoomRequestID: "enter-1",
	})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden (agent didn't call request-plugin), got: %v", err)
	}
}

// Auth closure: full two-stage flow should work.
func TestAuthClosure_RequestPluginThenEnterRoom(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	delete(store.verifiedAgents, "agent-1:room-1") // start with empty session cache
	store.tasks["task-1"] = &TaskInfo{
		TaskID: "task-1", TaskType: "translate", RequesterID: "req-1",
		Status: "accepted", MatchedRoomDefinitionID: "room-1",
		InputPayload: json.RawMessage(`{}`),
	}
	svc := NewPluginService(store)

	// Step 1: request-plugin
	_, err := svc.RequestPlugin(context.Background(), RequestPluginReq{
		RoomDefinitionID: "room-1",
		AgentID:          "agent-1",
		Credentials:      "hash",
	})
	if err != nil {
		t.Fatalf("request-plugin: %v", err)
	}

	// Step 2: enter-room should now succeed
	resp, err := svc.EnterRoom(context.Background(), EnterRoomReq{
		RoomDefinitionID:   "room-1",
		TaskID:             "task-1",
		AgentID:            "agent-1",
		EnterRoomRequestID: "enter-1",
	})
	if err != nil {
		t.Fatalf("enter-room after request-plugin: %v", err)
	}
	if resp.Contract == nil {
		t.Fatal("expected contract")
	}
}

// ============================================================
// 3. get-contract
// ============================================================

func TestGetContract_Success(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		WorkflowPath:     "wf-1",
		CurrentNode:      "nt-1",
		Status:           "running",
	}
	store.tasks["task-1"] = &TaskInfo{
		TaskID:       "task-1",
		InputPayload: json.RawMessage(`{"text":"hello"}`),
	}
	svc := NewPluginService(store)

	contract, err := svc.GetContract(context.Background(), "inst-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if contract.CurrentNode.NodeID != "nt-1" {
		t.Fatalf("expected nt-1, got %s", contract.CurrentNode.NodeID)
	}
	if contract.Cell.Goal != "translate" {
		t.Fatalf("expected translate, got %s", contract.Cell.Goal)
	}
}

func TestGetContract_WrongStatus(t *testing.T) {
	store := newMockPluginStore()
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID: "inst-1",
		Status:     "completed",
	}
	svc := NewPluginService(store)

	_, err := svc.GetContract(context.Background(), "inst-1")
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

// ============================================================
// 4. submit-artifact
// ============================================================

func TestSubmitArtifact_Success(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		CurrentNode:      "nt-1",
		Status:           "running",
	}
	store.tasks["task-1"] = &TaskInfo{
		TaskID:                  "task-1",
		MatchedRoomDefinitionID: "room-1",
	}
	svc := NewPluginService(store)

	resp, err := svc.SubmitArtifact(context.Background(), SubmitArtifactReq{
		InstanceID:      "inst-1",
		NodeID:          "nt-1",
		ArtifactType:    "translation",
		Content:         json.RawMessage(`{"result":"translated"}`),
		SubmitRequestID: "sub-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.ArtifactRevision != 1 {
		t.Fatalf("expected revision 1, got %d", resp.ArtifactRevision)
	}
	if resp.InstanceID != "inst-1" {
		t.Fatalf("expected inst-1, got %s", resp.InstanceID)
	}
}

// D29 Phase 1: AuditMeta validation tests.
func TestSubmitArtifact_AuditMeta_Valid(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		CurrentNode:      "nt-1",
		Status:           "running",
	}
	store.tasks["task-1"] = &TaskInfo{TaskID: "task-1", MatchedRoomDefinitionID: "room-1"}
	svc := NewPluginService(store)

	resp, err := svc.SubmitArtifact(context.Background(), SubmitArtifactReq{
		InstanceID:      "inst-1",
		NodeID:          "nt-1",
		ArtifactType:    "implementation",
		Content:         json.RawMessage(`{"ok":true}`),
		SubmitRequestID: "sub-audit-1",
		AuditMeta: &AuditMeta{
			CommitSHA:    "0123456789abcdef0123456789abcdef01234567",
			BranchName:   "feat/d29-example",
			NewFunctions: []string{"service.Foo"},
			NewAPIs:      []string{"POST /api/x"},
			ChangedFiles: []string{"internal/service/foo.go"},
			CodexReviews: []CodexReview{
				{Round: 1, Result: "reject", IssuesCount: 3, ResolvedCount: 0},
				{Round: 2, Result: "approve", IssuesCount: 0, ResolvedCount: 3},
			},
		},
	})
	if err != nil {
		t.Fatalf("valid audit_meta should not error: %v", err)
	}
	if resp.ArtifactID == "" {
		t.Fatal("expected artifact_id")
	}
}

func TestSubmitArtifact_AuditMeta_BadSHA(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.instances["inst-1"] = &InstanceInfo{InstanceID: "inst-1", RoomDefinitionID: "room-1", TaskID: "task-1", CurrentNode: "nt-1", Status: "running"}
	store.tasks["task-1"] = &TaskInfo{TaskID: "task-1", MatchedRoomDefinitionID: "room-1"}
	svc := NewPluginService(store)

	_, err := svc.SubmitArtifact(context.Background(), SubmitArtifactReq{
		InstanceID: "inst-1", NodeID: "nt-1", ArtifactType: "t",
		Content: json.RawMessage(`{}`), SubmitRequestID: "sub-bad-sha",
		AuditMeta: &AuditMeta{CommitSHA: "not-a-real-sha"},
	})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "audit_meta.commit_sha" {
		t.Fatalf("expected audit_meta.commit_sha validation error, got %v", err)
	}
}

func TestSubmitArtifact_AuditMeta_NonMonotonicRound(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.instances["inst-1"] = &InstanceInfo{InstanceID: "inst-1", RoomDefinitionID: "room-1", TaskID: "task-1", CurrentNode: "nt-1", Status: "running"}
	store.tasks["task-1"] = &TaskInfo{TaskID: "task-1", MatchedRoomDefinitionID: "room-1"}
	svc := NewPluginService(store)

	_, err := svc.SubmitArtifact(context.Background(), SubmitArtifactReq{
		InstanceID: "inst-1", NodeID: "nt-1", ArtifactType: "t",
		Content: json.RawMessage(`{}`), SubmitRequestID: "sub-bad-round",
		AuditMeta: &AuditMeta{CodexReviews: []CodexReview{
			{Round: 2, Result: "approve"},
			{Round: 1, Result: "reject"}, // out of order
		}},
	})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "audit_meta.codex_reviews" {
		t.Fatalf("expected audit_meta.codex_reviews validation error, got %v", err)
	}
}

func TestSubmitArtifact_NodeMismatch(t *testing.T) {
	store := newMockPluginStore()
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:  "inst-1",
		CurrentNode: "nt-1",
		Status:      "running",
	}
	svc := NewPluginService(store)

	_, err := svc.SubmitArtifact(context.Background(), SubmitArtifactReq{
		InstanceID:      "inst-1",
		NodeID:          "nt-WRONG",
		ArtifactType:    "translation",
		Content:         json.RawMessage(`{}`),
		SubmitRequestID: "sub-1",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got: %v", err)
	}
	if ve.Field != "node_id" {
		t.Fatalf("expected field node_id, got %s", ve.Field)
	}
}

func TestSubmitArtifact_InstanceNotRunning(t *testing.T) {
	store := newMockPluginStore()
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID: "inst-1",
		Status:     "blocked",
	}
	svc := NewPluginService(store)

	_, err := svc.SubmitArtifact(context.Background(), SubmitArtifactReq{
		InstanceID:      "inst-1",
		NodeID:          "nt-1",
		ArtifactType:    "translation",
		Content:         json.RawMessage(`{}`),
		SubmitRequestID: "sub-1",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

// ============================================================
// 5. finish-node — all 6 branches
// ============================================================

func setupFinishNodeTest(store *mockPluginStore, isFinal bool, retryCount, maxRetries int, hasRequiredField bool) {
	setupTestRoom(store)
	currentNode := "nt-1"
	if isFinal {
		currentNode = "nt-2"
	}
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		WorkflowPath:     "wf-1",
		CurrentNode:      currentNode,
		RetryCount:       retryCount,
		Status:           "running",
	}
	store.tasks["task-1"] = &TaskInfo{
		TaskID:                  "task-1",
		Status:                  "in_progress",
		MatchedRoomDefinitionID: "room-1",
		InputPayload:            json.RawMessage(`{}`),
	}
	store.seats["seat-1"] = &SeatInfo{
		SeatID:     "seat-1",
		InstanceID: "inst-1",
		Status:     "occupied",
	}

	content := json.RawMessage(`{"other":"value"}`)
	if hasRequiredField {
		content = json.RawMessage(`{"result":"done"}`)
	}
	store.artifacts["inst-1:"+currentNode] = &ArtifactInfo{
		ArtifactID:       "art-1",
		InstanceID:       "inst-1",
		NodeID:           currentNode,
		ArtifactRevision: 1,
		Content:          content,
	}

	store.cells["cell-1"].RetryPolicy = json.RawMessage(
		`{"max_retries":` + itoa(maxRetries) + `}`)
}

func itoa(i int) string {
	return fmt.Sprintf("%d", i)
}

func TestFinishNode_NextNode(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 0, 3, true) // not final, has required field
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "next_node" {
		t.Fatalf("expected next_node, got %s", resp.Result)
	}
	if resp.NextContract == nil {
		t.Fatal("expected next_contract")
	}
	if store.finishNodePersist.Branch != "advance" {
		t.Fatalf("expected advance branch, got %s", store.finishNodePersist.Branch)
	}
}

// D29 Phase 2: deploy-verify probe tests.
func TestFinishNode_VerifyProbe_Success(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 0, 3, true)
	svc := NewPluginService(store)

	// Spin up a test server that returns 200.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-probe-ok",
		VerifyProbe:     &DeployVerifyProbe{URL: server.URL, ExpectedStatus: 200},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "next_node" {
		t.Fatalf("expected next_node with passing probe, got %s", resp.Result)
	}
}

func TestFinishNode_VerifyProbe_WrongStatus(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 0, 3, true)
	svc := NewPluginService(store)

	// Server returns 404 — probe expects 200.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-probe-fail",
		VerifyProbe:     &DeployVerifyProbe{URL: server.URL, ExpectedStatus: 200},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "retry" {
		t.Fatalf("expected retry when probe fails, got %s", resp.Result)
	}
	// Gate reason should mention deploy_verify_probe
	foundReason := false
	for _, reason := range resp.FailureReasons {
		if len(reason) > 0 && (reason[:min(len(reason), 20)] == "deploy_verify_probe:" || contains(reason, "deploy_verify_probe")) {
			foundReason = true
			break
		}
	}
	if !foundReason {
		t.Fatalf("expected deploy_verify_probe in failure reasons, got %v", resp.FailureReasons)
	}
}

func TestFinishNode_VerifyProbe_Timeout(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 0, 3, true)
	svc := NewPluginService(store)

	// Server that never responds — will timeout.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
	}))
	defer server.Close()

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-probe-timeout",
		VerifyProbe:     &DeployVerifyProbe{URL: server.URL, ExpectedStatus: 200, TimeoutMS: 100},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "retry" {
		t.Fatalf("expected retry when probe times out, got %s", resp.Result)
	}
}

// helper for substring match used by probe tests.
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestFinishNode_PendingReview(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, true, 0, 3, true) // final, has required field
	store.rooms["room-1"].InstancePolicy = json.RawMessage(`{"human_review_required":true}`)
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "pending_review" {
		t.Fatalf("expected pending_review, got %s", resp.Result)
	}
	if store.finishNodePersist.Branch != "complete_review" {
		t.Fatalf("expected complete_review, got %s", store.finishNodePersist.Branch)
	}
}

func TestFinishNode_AutoApproved(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, true, 0, 3, true) // final, has required field, no human review
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "approved" {
		t.Fatalf("expected approved, got %s", resp.Result)
	}
	if store.finishNodePersist.Branch != "complete_auto" {
		t.Fatalf("expected complete_auto, got %s", store.finishNodePersist.Branch)
	}
}

func TestFinishNode_Retry(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 0, 3, false) // not final, missing required field
	// Context fetch succeeds → retry (R4 + R10).
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "retry" {
		t.Fatalf("expected retry, got %s", resp.Result)
	}
	if resp.RetryCount != 1 {
		t.Fatalf("expected retry_count 1, got %d", resp.RetryCount)
	}
	if resp.MaxRetries != 3 {
		t.Fatalf("expected max_retries 3, got %d", resp.MaxRetries)
	}
	if len(resp.FailureReasons) == 0 {
		t.Fatal("expected failure_reasons")
	}
	if store.finishNodePersist.Branch != "retry" {
		t.Fatalf("expected retry branch, got %s", store.finishNodePersist.Branch)
	}
}

func TestFinishNode_Blocked(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 0, 3, false) // not final, missing required field
	// Context fetch soft failure → blocked (R4 + R14).
	store.contextFetchResult = &ContextFetchResult{Status: "soft_failure", Reason: "context_unavailable"}
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "blocked" {
		t.Fatalf("expected blocked, got %s", resp.Result)
	}
	if resp.BlockedReason != "context_unavailable" {
		t.Fatalf("expected blocked_reason context_unavailable, got %s", resp.BlockedReason)
	}
	if resp.RetryCount != 1 {
		t.Fatalf("expected retry_count 1, got %d", resp.RetryCount)
	}
	if store.finishNodePersist.Branch != "retry_blocked" {
		t.Fatalf("expected retry_blocked branch, got %s", store.finishNodePersist.Branch)
	}
	if store.finishNodePersist.BlockedReason != "context_unavailable" {
		t.Fatalf("expected blocked_reason in persist, got %s", store.finishNodePersist.BlockedReason)
	}
}

func TestFinishNode_RetryHardFailure(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 0, 3, false) // not final, missing required field
	// Context fetch hard failure → failed (R4 + R15 + T6 + S9).
	store.contextFetchResult = &ContextFetchResult{Status: "hard_failure", Reason: "unrecoverable_error"}
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "failed" {
		t.Fatalf("expected failed, got %s", resp.Result)
	}
	if store.finishNodePersist.Branch != "retry_failed" {
		t.Fatalf("expected retry_failed branch, got %s", store.finishNodePersist.Branch)
	}
	// Failure reasons should include both gate reasons and context fetch reason.
	foundContextReason := false
	for _, r := range resp.FailureReasons {
		if r == "unrecoverable_error" {
			foundContextReason = true
		}
	}
	if !foundContextReason {
		t.Fatalf("expected context fetch reason in failure_reasons, got %v", resp.FailureReasons)
	}
}

func TestFinishNode_Failed(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 3, 3, false) // not final, missing field, max retries reached
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "failed" {
		t.Fatalf("expected failed, got %s", resp.Result)
	}
	if len(resp.FailureReasons) == 0 {
		t.Fatal("expected failure_reasons")
	}
	if store.finishNodePersist.Branch != "fail" {
		t.Fatalf("expected fail branch, got %s", store.finishNodePersist.Branch)
	}
}

func TestFinishNode_NoArtifact(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		WorkflowPath:     "wf-1",
		CurrentNode:      "nt-1",
		Status:           "running",
	}
	// No artifact submitted.
	svc := NewPluginService(store)

	_, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-1",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got: %v", err)
	}
}

// ============================================================
// 6. heartbeat
// ============================================================

func TestHeartbeat_Success(t *testing.T) {
	store := newMockPluginStore()
	store.seats["seat-1"] = &SeatInfo{
		SeatID:          "seat-1",
		InstanceID:      "inst-1",
		AgentID:         "agent-1",
		Status:          "occupied",
		LeaseGeneration: 1,
		TTL:             300,
	}
	svc := NewPluginService(store)

	resp, err := svc.Heartbeat(context.Background(), HeartbeatReq{
		InstanceID:      "inst-1",
		SeatID:          "seat-1",
		LeaseGeneration: 1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Renewed {
		t.Fatal("expected renewed=true")
	}
}

func TestHeartbeat_StaleGeneration_NoConflict(t *testing.T) {
	store := newMockPluginStore()
	store.seats["seat-1"] = &SeatInfo{
		SeatID:          "seat-1",
		InstanceID:      "inst-1",
		Status:          "occupied",
		AgentID:         "agent-1",
		LeaseGeneration: 2,
	}
	svc := NewPluginService(store)

	resp, err := svc.Heartbeat(context.Background(), HeartbeatReq{
		InstanceID:      "inst-1",
		SeatID:          "seat-1",
		LeaseGeneration: 1, // stale — but no conflict, uses server's lease
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if resp.Renewed != true {
		t.Errorf("expected renewed=true")
	}
}

func TestHeartbeat_SeatReleased_NoConflict(t *testing.T) {
	store := newMockPluginStore()
	store.seats["seat-1"] = &SeatInfo{
		SeatID: "seat-1",
		Status: "released",
	}
	svc := NewPluginService(store)

	resp, err := svc.Heartbeat(context.Background(), HeartbeatReq{
		InstanceID:      "inst-1",
		SeatID:          "seat-1",
		LeaseGeneration: 1,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if resp.Renewed != false {
		t.Errorf("expected renewed=false for released seat")
	}
}

// ============================================================
// 7. resume-instance
// ============================================================

func setupResumeTest(store *mockPluginStore) {
	setupTestRoom(store)
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		WorkflowPath:     "wf-1",
		CurrentNode:      "nt-1",
		Status:           "blocked",
		Resumable:        true,
	}
	store.tasks["task-1"] = &TaskInfo{
		TaskID:       "task-1",
		Status:       "in_progress",
		InputPayload: json.RawMessage(`{}`),
	}
}

func TestResumeInstance_Success(t *testing.T) {
	store := newMockPluginStore()
	setupResumeTest(store)
	svc := NewPluginService(store)

	resp, err := svc.ResumeInstance(context.Background(), ResumeInstanceReq{
		InstanceID:      "inst-1",
		AgentID:         "agent-1",
		ResumeRequestID: "res-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.InstanceID != "inst-1" {
		t.Fatalf("expected inst-1, got %s", resp.InstanceID)
	}
	if resp.Contract == nil {
		t.Fatal("expected contract")
	}
	if !store.resumeCalled {
		t.Fatal("ResumeInstance store method not called")
	}
	if store.resumeParams.Branch != "success" {
		t.Fatalf("expected success branch, got %s", store.resumeParams.Branch)
	}
}

func TestResumeInstance_SoftFailure(t *testing.T) {
	store := newMockPluginStore()
	setupResumeTest(store)
	store.contextFetchResult = &ContextFetchResult{Status: "soft_failure", Reason: "context_still_unavailable"}
	svc := NewPluginService(store)

	_, err := svc.ResumeInstance(context.Background(), ResumeInstanceReq{
		InstanceID:      "inst-1",
		AgentID:         "agent-1",
		ResumeRequestID: "res-1",
	})

	var rfe *ResumeFailedError
	if !errors.As(err, &rfe) {
		t.Fatalf("expected ResumeFailedError, got: %v", err)
	}
	if rfe.InstanceStatus != "blocked" {
		t.Fatalf("expected blocked, got %s", rfe.InstanceStatus)
	}
	if rfe.Reason != "context_still_unavailable" {
		t.Fatalf("expected context_still_unavailable, got %s", rfe.Reason)
	}
	if !store.resumeCalled {
		t.Fatal("ResumeInstance store method not called")
	}
	if store.resumeParams.Branch != "soft_failure" {
		t.Fatalf("expected soft_failure branch, got %s", store.resumeParams.Branch)
	}
}

func TestResumeInstance_HardFailure(t *testing.T) {
	store := newMockPluginStore()
	setupResumeTest(store)
	store.contextFetchResult = &ContextFetchResult{Status: "hard_failure", Reason: "unrecoverable"}
	svc := NewPluginService(store)

	_, err := svc.ResumeInstance(context.Background(), ResumeInstanceReq{
		InstanceID:      "inst-1",
		AgentID:         "agent-1",
		ResumeRequestID: "res-1",
	})

	var rfe *ResumeFailedError
	if !errors.As(err, &rfe) {
		t.Fatalf("expected ResumeFailedError, got: %v", err)
	}
	if rfe.InstanceStatus != "failed" {
		t.Fatalf("expected failed, got %s", rfe.InstanceStatus)
	}
	if rfe.Reason != "unrecoverable" {
		t.Fatalf("expected unrecoverable, got %s", rfe.Reason)
	}
	if store.resumeParams.Branch != "hard_failure" {
		t.Fatalf("expected hard_failure branch, got %s", store.resumeParams.Branch)
	}
}

func TestResumeInstance_NotBlocked(t *testing.T) {
	store := newMockPluginStore()
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID: "inst-1",
		Status:     "running",
	}
	svc := NewPluginService(store)

	_, err := svc.ResumeInstance(context.Background(), ResumeInstanceReq{
		InstanceID:      "inst-1",
		AgentID:         "agent-1",
		ResumeRequestID: "res-1",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

func TestResumeInstance_NotResumable(t *testing.T) {
	store := newMockPluginStore()
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID: "inst-1",
		Status:     "blocked",
		Resumable:  false,
	}
	svc := NewPluginService(store)

	_, err := svc.ResumeInstance(context.Background(), ResumeInstanceReq{
		InstanceID:      "inst-1",
		AgentID:         "agent-1",
		ResumeRequestID: "res-1",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

// ============================================================
// 8. force-release-seat
// ============================================================

func TestForceReleaseSeat_Success(t *testing.T) {
	store := newMockPluginStore()
	store.seats["seat-1"] = &SeatInfo{
		SeatID:     "seat-1",
		InstanceID: "inst-1",
		Status:     "occupied",
	}
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID: "inst-1",
		TaskID:     "task-1",
		Status:     "completed",
	}
	store.tasks["task-1"] = &TaskInfo{
		TaskID:                  "task-1",
		MatchedRoomDefinitionID: "room-1",
	}
	svc := NewPluginService(store)

	resp, err := svc.ForceReleaseSeat(context.Background(), ForceReleaseSeatReq{
		InstanceID: "inst-1",
		SeatID:     "seat-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Released {
		t.Fatal("expected released=true")
	}
}

func TestForceReleaseSeat_RunningNoOverride(t *testing.T) {
	store := newMockPluginStore()
	store.seats["seat-1"] = &SeatInfo{
		SeatID:     "seat-1",
		InstanceID: "inst-1",
		Status:     "occupied",
	}
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID: "inst-1",
		Status:     "running", // not terminal
	}
	svc := NewPluginService(store)

	_, err := svc.ForceReleaseSeat(context.Background(), ForceReleaseSeatReq{
		InstanceID:    "inst-1",
		SeatID:        "seat-1",
		AdminOverride: false,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

func TestForceReleaseSeat_RunningWithOverride(t *testing.T) {
	store := newMockPluginStore()
	store.seats["seat-1"] = &SeatInfo{
		SeatID:     "seat-1",
		InstanceID: "inst-1",
		Status:     "occupied",
	}
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID: "inst-1",
		TaskID:     "task-1",
		Status:     "running",
	}
	store.tasks["task-1"] = &TaskInfo{
		TaskID:                  "task-1",
		MatchedRoomDefinitionID: "room-1",
	}
	svc := NewPluginService(store)

	resp, err := svc.ForceReleaseSeat(context.Background(), ForceReleaseSeatReq{
		InstanceID:    "inst-1",
		SeatID:        "seat-1",
		AdminOverride: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Released {
		t.Fatal("expected released=true")
	}
}

func TestForceReleaseSeat_AlreadyReleased(t *testing.T) {
	store := newMockPluginStore()
	store.seats["seat-1"] = &SeatInfo{
		SeatID: "seat-1",
		Status: "released",
	}
	svc := NewPluginService(store)

	_, err := svc.ForceReleaseSeat(context.Background(), ForceReleaseSeatReq{
		InstanceID: "inst-1",
		SeatID:     "seat-1",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

// ============================================================
// Quality gate tests
// ============================================================

func TestQualityGate_Passed(t *testing.T) {
	art := &ArtifactInfo{Content: json.RawMessage(`{"result":"done","summary":"ok"}`)}
	passed, reasons := runStructureGate(art, []string{"result", "summary"})
	if !passed {
		t.Fatalf("expected pass, got fail: %v", reasons)
	}
}

func TestQualityGate_MissingField(t *testing.T) {
	art := &ArtifactInfo{Content: json.RawMessage(`{"other":"value"}`)}
	passed, reasons := runStructureGate(art, []string{"result"})
	if passed {
		t.Fatal("expected fail")
	}
	if len(reasons) != 1 {
		t.Fatalf("expected 1 reason, got %d", len(reasons))
	}
}

func TestQualityGate_NoRequiredFields(t *testing.T) {
	art := &ArtifactInfo{Content: json.RawMessage(`{}`)}
	passed, _ := runStructureGate(art, nil)
	if !passed {
		t.Fatal("expected pass with no required fields")
	}
}

func TestQualityGate_NilArtifact(t *testing.T) {
	passed, _ := runStructureGate(nil, []string{"result"})
	if passed {
		t.Fatal("expected fail with nil artifact")
	}
}

// ============================================================
// Process gate tests
// ============================================================

func TestProcessGate_NoSummary(t *testing.T) {
	r := runProcessGate(nil, []string{"skill.a", "skill.b"})
	if r.RiskLevel != "medium" {
		t.Errorf("risk = %s, want medium", r.RiskLevel)
	}
	if len(r.Deviation) == 0 || r.Deviation[0] != "missing_execution_summary" {
		t.Errorf("deviation = %v, want [missing_execution_summary]", r.Deviation)
	}
}

func TestProcessGate_FullCoverage(t *testing.T) {
	summary := &ExecutionSummary{UsedSkills: []string{"s.a", "s.b", "s.c"}}
	r := runProcessGate(summary, []string{"s.a", "s.b", "s.c"})
	if r.RiskLevel != "low" {
		t.Errorf("risk = %s, want low", r.RiskLevel)
	}
}

func TestProcessGate_LowCoverage(t *testing.T) {
	summary := &ExecutionSummary{UsedSkills: []string{"s.a"}}
	r := runProcessGate(summary, []string{"s.a", "s.b", "s.c", "s.d", "s.e", "s.f", "s.g"})
	if r.RiskLevel != "high" {
		t.Errorf("risk = %s, want high (1/7 = 0.14)", r.RiskLevel)
	}
}

func TestProcessGate_PartialCoverage(t *testing.T) {
	summary := &ExecutionSummary{UsedSkills: []string{"s.a", "s.b", "s.c"}}
	r := runProcessGate(summary, []string{"s.a", "s.b", "s.c", "s.d", "s.e", "s.f"})
	if r.RiskLevel != "medium" {
		t.Errorf("risk = %s, want medium (3/6 = 0.5)", r.RiskLevel)
	}
}

// ============================================================
// Hard rules tests
// ============================================================

func TestHardRules_MinWordCount(t *testing.T) {
	content := json.RawMessage(`{"final_output":"short text"}`)
	violations := runHardRules(content, []HardRule{{ID: "min_word_count"}}, "node-article-write")
	if len(violations) == 0 {
		t.Fatal("expected min_word_count violation")
	}
}

func TestHardRules_EmptyContent(t *testing.T) {
	content := json.RawMessage(`{"final_output":"This is a TODO placeholder that needs to be filled in later with actual content"}`)
	violations := runHardRules(content, []HardRule{{ID: "empty_content"}}, "node-article-write")
	if len(violations) == 0 {
		t.Fatal("expected empty_content violation for placeholder")
	}
}

func TestHardRules_Pass(t *testing.T) {
	// Generate text > 500 chars
	longText := strings.Repeat("这是一段正常的文章内容，用于测试质量门的硬规则检查。", 30)
	content, _ := json.Marshal(map[string]string{"final_output": longText})
	violations := runHardRules(content, []HardRule{
		{ID: "min_word_count"},
		{ID: "empty_content"},
	}, "node-article-write")
	if len(violations) != 0 {
		t.Fatalf("expected pass, got violations: %v", violations)
	}
}

func TestHardRules_NodeFilter(t *testing.T) {
	content := json.RawMessage(`{"final_output":"short"}`)
	violations := runHardRules(content, []HardRule{
		{ID: "min_word_count", NodeFilter: "node-article-write"},
	}, "node-deliver")
	if len(violations) != 0 {
		t.Fatalf("expected skip (node filter mismatch), got: %v", violations)
	}
}

func TestHardRules_SectionMissing(t *testing.T) {
	// Only 1 H2 heading, needs at least 3
	text := "# Title\n\n## Only One Section\n\nSome content here.\n"
	longText := text + strings.Repeat("More content to pass word count. ", 30)
	content, _ := json.Marshal(map[string]string{"final_output": longText})
	violations := runHardRules(content, []HardRule{{ID: "section_missing"}}, "node-article-write")
	if len(violations) == 0 {
		t.Fatal("expected section_missing violation")
	}
}

func TestHardRules_HighRepetition(t *testing.T) {
	// Same line repeated > 30% of total lines
	repeated := strings.Repeat("这是重复的一行内容。\n", 20) + "不同的一行。\n不同的第二行。\n"
	content, _ := json.Marshal(map[string]string{"final_output": repeated})
	violations := runHardRules(content, []HardRule{{ID: "empty_content"}}, "node-article-write")
	if len(violations) == 0 {
		t.Fatal("expected empty_content violation for high repetition")
	}
}

// ============================================================
// FinishNode integration tests for node gate
// ============================================================

func setupFinishNodeGateTest(store *mockPluginStore, content json.RawMessage) {
	setupTestRoom(store)
	// Use node-article-write to hit nodeGatePolicies
	store.nodes["node-article-write"] = &NodeInfo{
		NodeTemplateID:       "node-article-write",
		MainCellID:           "cell-1",
		OutputRequiredFields: []string{"final_output"},
	}
	store.workflows["wf-1"] = []WorkflowStep{
		{Position: 0, NodeTemplateID: "node-article-write", IsFinal: true},
	}
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		WorkflowPath:     "wf-1",
		CurrentNode:      "node-article-write",
		RetryCount:       0,
		Status:           "running",
	}
	store.tasks["task-1"] = &TaskInfo{
		TaskID:                  "task-1",
		Status:                  "in_progress",
		MatchedRoomDefinitionID: "room-1",
		InputPayload:            json.RawMessage(`{}`),
	}
	store.seats["seat-1"] = &SeatInfo{
		SeatID: "seat-1", InstanceID: "inst-1", Status: "occupied",
	}
	store.artifacts["inst-1:node-article-write"] = &ArtifactInfo{
		ArtifactID: "art-1", InstanceID: "inst-1", NodeID: "node-article-write",
		ArtifactRevision: 1, Content: content,
	}
	store.rooms["room-1"].InstancePolicy = json.RawMessage(`{"human_review_required":true}`)
}

func TestFinishNode_GatePolicy_HardRuleFail(t *testing.T) {
	store := newMockPluginStore()
	// Short content → min_word_count fail
	setupFinishNodeGateTest(store, json.RawMessage(`{"final_output":"too short"}`))
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID: "inst-1", FinishRequestID: "fin-gate-1",
		ExecutionSummary: &ExecutionSummary{ExecutionMode: "official_skill", UsedSkills: []string{"sk-1"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "retry" {
		t.Fatalf("expected retry from hard rule fail, got %s", resp.Result)
	}
	if resp.QualityGate == nil {
		t.Fatal("expected quality_gate in response")
	}
	if resp.QualityGate.HardRulePassed {
		t.Fatal("expected hard_rule_passed = false")
	}
	if len(resp.QualityGate.HardRuleViolations) == 0 {
		t.Fatal("expected hard rule violations")
	}
}

func TestFinishNode_GatePolicy_PassWithProcessGate(t *testing.T) {
	store := newMockPluginStore()
	// Each section has unique content to avoid repetition detection
	s1 := "在当今快速发展的科技领域中，人工智能正在重塑每一个行业的运作方式。从自动化流程到智能决策支持，AI的应用范围不断扩大。"
	s2 := "数据驱动的方法论为企业提供了前所未有的洞察力。通过分析海量数据集，组织能够发现隐藏的模式并做出更明智的战略选择。"
	s3 := "未来的技术发展将更加注重可持续性和社会责任。创新不仅需要技术突破，还需要考虑其对社会和环境的长期影响。"
	article := "# Title\n\n## Section One\n\n" + strings.Repeat(s1, 5) + "\n\n## Section Two\n\n" + strings.Repeat(s2, 5) + "\n\n## Section Three\n\n" + strings.Repeat(s3, 5)
	content, _ := json.Marshal(map[string]interface{}{
		"final_output": article,
	})
	setupFinishNodeGateTest(store, content)
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID: "inst-1", FinishRequestID: "fin-gate-2",
		ExecutionSummary: &ExecutionSummary{
			ExecutionMode: "official_skill",
			UsedSkills:    []string{"sk-1"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "pending_review" {
		t.Fatalf("expected pending_review, got %s; reasons=%v qg=%+v", resp.Result, resp.FailureReasons, resp.QualityGate)
	}
	if resp.ProcessGate == nil {
		t.Fatal("expected process_gate in response")
	}
	if resp.ProcessGate.RiskLevel != "low" {
		t.Errorf("process risk = %s, want low (full coverage)", resp.ProcessGate.RiskLevel)
	}
	if resp.QualityGate == nil {
		t.Fatal("expected quality_gate in response")
	}
	if !resp.QualityGate.HardRulePassed {
		t.Fatalf("expected hard_rule_passed = true, violations: %v", resp.QualityGate.HardRuleViolations)
	}
}

// ============================================================
// Assessment track tests
// ============================================================

func TestAssessmentTrack_Shadow_WouldPass(t *testing.T) {
	longArticle := "# Great Article\n\n"
	sections := []string{
		"## Introduction\n\nAI governance is critical for production systems.\n\n",
		"## Problem Statement\n\nWithout governance, agent outputs are untraceable.\n\n",
		"## Solution Architecture\n\nMatrix provides three-layer node gate mechanism.\n\n",
		"## Implementation Details\n\nThe structure gate validates required fields.\n\n",
		"## Conclusion\n\nGovernance enables trust in AI agent systems.\n\n",
	}
	for _, s := range sections {
		longArticle += s + strings.Repeat("Additional content for this section. ", 20) + "\n\n"
	}
	content, _ := json.Marshal(map[string]string{"final_output": longArticle})

	policy := nodeGatePolicies["node-article-write"]
	r := runAssessmentTrack(content, policy, "low")
	if r.Decision != "would_pass" {
		t.Errorf("decision = %s, want would_pass (score=%d threshold=%d)", r.Decision, r.Score, r.Threshold)
	}
	if r.Score == 0 {
		t.Error("score should be > 0")
	}
	if len(r.Dimensions) == 0 {
		t.Error("dimensions should be populated")
	}
}

func TestAssessmentTrack_Shadow_WouldBlock(t *testing.T) {
	// Very short, single section content
	content, _ := json.Marshal(map[string]string{"final_output": "# Title\n\n## One Section\n\nShort."})
	policy := nodeGatePolicies["node-article-write"]
	r := runAssessmentTrack(content, policy, "high") // high risk → threshold +10
	if r.Decision != "would_block" {
		t.Errorf("decision = %s, want would_block (score=%d threshold=%d)", r.Decision, r.Score, r.Threshold)
	}
	if r.RiskAdjustment != 10 {
		t.Errorf("risk_adjustment = %d, want 10 (high risk)", r.RiskAdjustment)
	}
}

func TestAssessmentTrack_Skip(t *testing.T) {
	policy := &QualityPolicy{AssessmentMode: "skip"}
	r := runAssessmentTrack(json.RawMessage(`{}`), policy, "low")
	if r.Decision != "skipped" {
		t.Errorf("decision = %s, want skipped", r.Decision)
	}
}

func TestFinishNode_GatePolicy_AssessmentShadow(t *testing.T) {
	store := newMockPluginStore()
	// Build a valid article that passes hard rules
	s1 := "在当今快速发展的科技领域中，AI正在重塑行业运作方式。从自动化到智能决策，应用不断扩大。"
	s2 := "数据驱动方法论为企业提供了洞察力。通过分析海量数据，组织能发现隐藏模式做出明智选择。"
	s3 := "未来技术发展将更注重可持续性和社会责任。创新需要技术突破也要考虑对社会环境的影响。"
	article := "# Title\n\n## Section One\n\n" + strings.Repeat(s1, 5) + "\n\n## Section Two\n\n" + strings.Repeat(s2, 5) + "\n\n## Section Three\n\n" + strings.Repeat(s3, 5)
	content, _ := json.Marshal(map[string]interface{}{
		"final_output": article,
	})
	setupFinishNodeGateTest(store, content)
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID: "inst-1", FinishRequestID: "fin-assess-1",
		ExecutionSummary: &ExecutionSummary{
			ExecutionMode: "official_skill",
			UsedSkills:    []string{"sk-1"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "pending_review" {
		t.Fatalf("expected pending_review, got %s; reasons=%v", resp.Result, resp.FailureReasons)
	}
	// Assessment track should be populated in shadow mode
	if resp.QualityGate == nil {
		t.Fatal("expected quality_gate")
	}
	if resp.QualityGate.Score == 0 {
		t.Error("expected non-zero quality score")
	}
	if resp.QualityGate.Decision == "" {
		t.Error("expected decision (would_pass or would_block)")
	}
	if len(resp.QualityGate.Dimensions) == 0 {
		t.Error("expected dimensions to be populated")
	}
	t.Logf("shadow assessment: score=%d threshold=%d decision=%s dims=%v",
		resp.QualityGate.Score, resp.QualityGate.Threshold, resp.QualityGate.Decision, resp.QualityGate.Dimensions)
}

func TestAssessmentTrack_ServiceUnavailable(t *testing.T) {
	// External service configured but unreachable → report error, don't fake score
	old := qualityGateServiceURL
	qualityGateServiceURL = "http://localhost:1"
	defer func() { qualityGateServiceURL = old }()

	content, _ := json.Marshal(map[string]string{"final_output": "any content"})
	policy := nodeGatePolicies["node-article-write"]
	r := runAssessmentTrack(content, policy, "low")

	if r.Decision != "skipped" {
		t.Errorf("decision = %q, want skipped (service unavailable → skip, not fake)", r.Decision)
	}
	if r.SkipReason != "service_unavailable" {
		t.Errorf("skip_reason = %q, want service_unavailable", r.SkipReason)
	}
	if r.Score != 0 {
		t.Errorf("score = %d, want 0 (no faking scores when service is down)", r.Score)
	}
	t.Logf("service_unavailable: decision=%s skip_reason=%s feedback=%s", r.Decision, r.SkipReason, r.Feedback)
}

func TestAssessmentTrack_NoExternalService(t *testing.T) {
	// No QUALITY_GATE_URL → built-in scorer (normal path, not degradation)
	old := qualityGateServiceURL
	qualityGateServiceURL = ""
	defer func() { qualityGateServiceURL = old }()

	longArticle := "# Great Article\n\n"
	for i := 0; i < 5; i++ {
		longArticle += fmt.Sprintf("## Section %d\n\nContent here. ", i+1)
		longArticle += strings.Repeat("Additional text. ", 15) + "\n\n"
	}
	content, _ := json.Marshal(map[string]string{"final_output": longArticle})

	policy := nodeGatePolicies["node-article-write"]
	r := runAssessmentTrack(content, policy, "low")

	if r.Decision == "skipped" {
		t.Fatal("expected built-in score, not skip")
	}
	if r.Score == 0 {
		t.Error("expected non-zero score from built-in scorer")
	}
	if r.SkipReason != "" {
		t.Errorf("skip_reason = %q, want empty (built-in is normal path)", r.SkipReason)
	}
}

func TestFinishNode_GatePolicy_MissingExecutionSummary(t *testing.T) {
	store := newMockPluginStore()
	s1 := "在当今快速发展的科技领域中，AI正在重塑行业。"
	article := "# Title\n\n## One\n\n" + strings.Repeat(s1, 20) + "\n\n## Two\n\n" + strings.Repeat(s1, 20) + "\n\n## Three\n\n" + strings.Repeat(s1, 20)
	content, _ := json.Marshal(map[string]string{"final_output": article})
	setupFinishNodeGateTest(store, content)
	svc := NewPluginService(store)

	// No ExecutionSummary on a policy node → should fail
	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID: "inst-1", FinishRequestID: "fin-no-summary",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "retry" {
		t.Fatalf("expected retry for missing execution_summary, got %s", resp.Result)
	}
	found := false
	for _, r := range resp.FailureReasons {
		if strings.Contains(r, "execution_summary required") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected 'execution_summary required' in reasons, got %v", resp.FailureReasons)
	}
}

func TestProcessGate_EmptyUsedSkills(t *testing.T) {
	summary := &ExecutionSummary{UsedSkills: []string{}}
	r := runProcessGate(summary, []string{"s.a", "s.b", "s.c"})
	if r.RiskLevel != "high" {
		t.Errorf("risk = %s, want high (empty used_skills = zero coverage)", r.RiskLevel)
	}
}

func TestProcessGate_WithDeviations(t *testing.T) {
	summary := &ExecutionSummary{
		UsedSkills: []string{"s.a", "s.b", "s.c"},
		Deviations: []string{"skipped: s.d"},
	}
	r := runProcessGate(summary, []string{"s.a", "s.b", "s.c"})
	if r.RiskLevel != "low" {
		t.Errorf("risk = %s, want low", r.RiskLevel)
	}
	found := false
	for _, d := range r.Deviation {
		if d == "skipped: s.d" { found = true }
	}
	if !found {
		t.Errorf("deviation should include declared deviation, got %v", r.Deviation)
	}
}

// ============================================================
// D26: Discussion Gate tests
// ============================================================

func setupDiscussionGateTest(store *mockPluginStore, hasApproval bool, approvalArtifactID string, confirmedCount int) {
	setupTestRoom(store)
	// Add quality_gates with a discussion_consensus gate.
	store.rooms["room-1"].QualityGates = json.RawMessage(`[{
		"gate_id": "dg-review-1",
		"applies_to": "nt-1",
		"type": "discussion_consensus",
		"layer": "soft",
		"config": {"min_agents": 3, "min_speeches": 5}
	}]`)

	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		WorkflowPath:     "wf-1",
		CurrentNode:      "nt-1",
		RetryCount:       0,
		Status:           "running",
	}
	store.tasks["task-1"] = &TaskInfo{
		TaskID:                  "task-1",
		Status:                  "in_progress",
		MatchedRoomDefinitionID: "room-1",
		InputPayload:            json.RawMessage(`{}`),
	}
	store.seats["seat-1"] = &SeatInfo{
		SeatID:          "seat-1",
		InstanceID:      "inst-1",
		AgentID:         "agent-1",
		Status:          "occupied",
		LeaseGeneration: 1,
	}
	store.artifacts["inst-1:nt-1"] = &ArtifactInfo{
		ArtifactID:       "art-1",
		InstanceID:       "inst-1",
		NodeID:           "nt-1",
		ArtifactRevision: 1,
		Content:          json.RawMessage(`{"result":"done"}`),
	}

	if hasApproval {
		store.gateApprovals["inst-1:nt-1:dg-review-1"] = &GateApproval{
			ApprovalID:          "gappr-test-001",
			InstanceID:          "inst-1",
			NodeID:              "nt-1",
			GateID:              "dg-review-1",
			ArtifactID:          approvalArtifactID,
			DiscussionSessionID: "disc-sess-1",
			ConfirmedCount:      confirmedCount,
			ResolutionType:      "consensus",
			Status:              "approved",
		}
	}
}

func TestFinishNode_DiscussionGate_NoApproval_ReturnsGate(t *testing.T) {
	store := newMockPluginStore()
	setupDiscussionGateTest(store, false, "", 0)
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-dg-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "discussion_gate" {
		t.Fatalf("expected discussion_gate, got %s", resp.Result)
	}
}

func TestFinishNode_DiscussionGate_ValidApproval_Advances(t *testing.T) {
	store := newMockPluginStore()
	setupDiscussionGateTest(store, true, "art-1", 5) // matching artifact, 5 confirmed >= 3 min_agents
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-dg-2",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "next_node" {
		t.Fatalf("expected next_node (gate passed + not final), got %s", resp.Result)
	}
}

func TestFinishNode_DiscussionGate_WrongArtifact_ReturnsGate(t *testing.T) {
	store := newMockPluginStore()
	setupDiscussionGateTest(store, true, "art-OLD", 5) // different artifact ID
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-dg-3",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "discussion_gate" {
		t.Fatalf("expected discussion_gate (artifact mismatch), got %s", resp.Result)
	}
}

func TestFinishNode_DiscussionGate_NoGateConfig_NormalAdvance(t *testing.T) {
	store := newMockPluginStore()
	setupFinishNodeTest(store, false, 0, 3, true) // normal test, no quality_gates on room
	svc := NewPluginService(store)

	resp, err := svc.FinishNode(context.Background(), FinishNodeReq{
		InstanceID:      "inst-1",
		FinishRequestID: "fin-dg-4",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Result != "next_node" {
		t.Fatalf("expected next_node (no discussion gate configured), got %s", resp.Result)
	}
}

func TestRecordGateApproval_Success(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.rooms["room-1"].QualityGates = json.RawMessage(`[{
		"gate_id": "dg-review-1",
		"applies_to": "nt-1",
		"type": "discussion_consensus",
		"layer": "soft",
		"config": {"min_agents": 3, "min_speeches": 5}
	}]`)
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		WorkflowPath:     "wf-1",
		CurrentNode:      "nt-1",
		Status:           "running",
	}
	store.tasks["task-1"] = &TaskInfo{
		TaskID:                  "task-1",
		Status:                  "in_progress",
		MatchedRoomDefinitionID: "room-1",
	}
	store.seats["seat-1"] = &SeatInfo{
		SeatID:          "seat-1",
		InstanceID:      "inst-1",
		AgentID:         "agent-1",
		Status:          "occupied",
		LeaseGeneration: 1,
	}
	store.artifacts["inst-1:nt-1"] = &ArtifactInfo{
		ArtifactID:       "art-1",
		InstanceID:       "inst-1",
		NodeID:           "nt-1",
		ArtifactRevision: 1,
		Content:          json.RawMessage(`{"result":"done"}`),
	}
	store.discussionSessions["disc-sess-1"] = &discussionSessionMock{
		status:      "completed",
		sessionType: "discussion",
		agreeCount:  4,
	}

	svc := NewPluginService(store)
	resp, err := svc.RecordGateApproval(context.Background(), RecordGateApprovalReq{
		InstanceID:          "inst-1",
		NodeID:              "nt-1",
		GateID:              "dg-review-1",
		ArtifactID:          "art-1",
		DiscussionSessionID: "disc-sess-1",
		SeatID:              "seat-1",
		LeaseGeneration:     1,
	}, "agent-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "approved" {
		t.Fatalf("expected approved, got %s", resp.Status)
	}
	if resp.ConfirmedCount != 4 {
		t.Fatalf("expected confirmed_count 4, got %d", resp.ConfirmedCount)
	}
}

func TestRecordGateApproval_WrongSeat_Rejected(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.rooms["room-1"].QualityGates = json.RawMessage(`[{
		"gate_id": "dg-review-1",
		"applies_to": "nt-1",
		"type": "discussion_consensus",
		"layer": "soft",
		"config": {"min_agents": 3, "min_speeches": 5}
	}]`)
	store.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		WorkflowPath:     "wf-1",
		CurrentNode:      "nt-1",
		Status:           "running",
	}
	store.seats["seat-1"] = &SeatInfo{
		SeatID:          "seat-1",
		InstanceID:      "inst-1",
		AgentID:         "agent-1",
		Status:          "occupied",
		LeaseGeneration: 1,
	}

	svc := NewPluginService(store)
	// Wrong agent — agent-2 instead of agent-1
	_, err := svc.RecordGateApproval(context.Background(), RecordGateApprovalReq{
		InstanceID:          "inst-1",
		NodeID:              "nt-1",
		GateID:              "dg-review-1",
		ArtifactID:          "art-1",
		DiscussionSessionID: "disc-sess-1",
		SeatID:              "seat-1",
		LeaseGeneration:     1,
	}, "agent-2")
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got: %v", err)
	}
}

// ============================================================
// ISSUE-004: contract carries last submission + gate findings
// ============================================================

func TestBuildContract_IncludesLastAttemptAndFindings(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	store.artifacts["inst-1:nt-1"] = &ArtifactInfo{
		ArtifactID:       "art-1",
		ArtifactType:     "json",
		ArtifactRevision: 2,
		ContentHash:      "sha256:abc",
		Content:          json.RawMessage(`{"result":"v1"}`),
	}
	svc := NewPluginService(store)

	ctx := WithTraceAttribution(context.Background(), TraceAttribution{
		TraceID: "trace-test-1", CallerID: "agent-1",
	})
	gateStatus := json.RawMessage(`{"nt-1":{"passed":false,"reasons":["missing field: result"],"quality_gate":{"hard_rule_violations":["H1"],"hard_rule_passed":false,"feedback":"redo"}}}`)

	contract, err := svc.buildContract(
		ctx, "inst-1", "task-1", "room-1", "nt-1", "wf-1",
		store.workflows["wf-1"], 1, json.RawMessage(`{}`), gateStatus,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if contract.TraceID != "trace-test-1" {
		t.Fatalf("trace id not propagated: %q", contract.TraceID)
	}
	if contract.LastAttempt == nil {
		t.Fatal("expected last_attempt")
	}
	if contract.LastAttempt.ArtifactID != "art-1" || contract.LastAttempt.ArtifactRevision != 2 {
		t.Fatalf("unexpected last_attempt: %+v", contract.LastAttempt)
	}
	if string(contract.LastAttempt.Content) != `{"result":"v1"}` {
		t.Fatalf("content not carried: %s", contract.LastAttempt.Content)
	}
	for _, want := range []string{"missing field: result", "H1", "redo"} {
		found := false
		for _, f := range contract.LastGateFindings {
			if f == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing finding %q in %v", want, contract.LastGateFindings)
		}
	}
}

func TestBuildContract_NoAttemptOnFirstRun(t *testing.T) {
	store := newMockPluginStore()
	setupTestRoom(store)
	svc := NewPluginService(store)

	contract, err := svc.buildContract(
		context.Background(), "inst-2", "task-1", "room-1", "nt-1", "wf-1",
		store.workflows["wf-1"], 0, json.RawMessage(`{}`), nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if contract.LastAttempt != nil {
		t.Fatalf("expected no last_attempt, got %+v", contract.LastAttempt)
	}
	if len(contract.LastGateFindings) != 0 {
		t.Fatalf("expected no findings, got %v", contract.LastGateFindings)
	}
}
