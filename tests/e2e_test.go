// Package tests — end-to-end chain tests for M7.
//
// These tests exercise the full service-layer chains using mock stores,
// verifying that the four primary flows (normal, retry, rejection, disconnect recovery)
// work end-to-end as specified in the contracts.
package tests

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/windborneos/matrix/internal/service"
	"github.com/windborneos/matrix/internal/worker"
)

// ─── Unified mock store ───────────────────────────────────────────────────────
// Implements both PluginStore and ReviewStore for full chain testing.

type e2eStore struct {
	agents         map[string]bool
	verifiedAgents map[string]bool
	rooms          map[string]*service.RoomDefInfo
	tasks          map[string]*service.TaskInfo
	instances      map[string]*service.InstanceInfo
	seats          map[string]*service.SeatInfo
	workflows      map[string][]service.WorkflowStep
	nodes          map[string]*service.NodeInfo
	cells          map[string]*service.CellInfo
	artifacts      map[string]*service.ArtifactInfo // "inst:node" → latest
	artSummaries   map[string][]service.ArtifactSummary
	reviews        map[string][]service.ReviewInfo
	reviewACL      map[string]bool
	idemKeys       map[string]*service.IdempotencyHit
	idemBodies     map[string]string

	contextFetchResult *service.ContextFetchResult

	// Capture
	lastFinish  *service.FinishNodePersist
	lastResume  *service.ResumeParams
	lastReview  *service.ReviewSubmitPersist
	lastClose   *service.CloseTaskPersist
	lastAbandon *service.AbandonTaskPersist
}

func newE2EStore() *e2eStore {
	return &e2eStore{
		agents:         make(map[string]bool),
		verifiedAgents: make(map[string]bool),
		rooms:          make(map[string]*service.RoomDefInfo),
		tasks:          make(map[string]*service.TaskInfo),
		instances:      make(map[string]*service.InstanceInfo),
		seats:          make(map[string]*service.SeatInfo),
		workflows:      make(map[string][]service.WorkflowStep),
		nodes:          make(map[string]*service.NodeInfo),
		cells:          make(map[string]*service.CellInfo),
		artifacts:      make(map[string]*service.ArtifactInfo),
		artSummaries:   make(map[string][]service.ArtifactSummary),
		reviews:        make(map[string][]service.ReviewInfo),
		reviewACL:      make(map[string]bool),
		idemKeys:       make(map[string]*service.IdempotencyHit),
		idemBodies:     make(map[string]string),
	}
}

// ── PluginStore interface ────────────────────────────────────────────────────

func (s *e2eStore) GetSkillSpec(_ context.Context, skillSpecID string) (*service.SkillInfo, error) {
	return &service.SkillInfo{
		SkillSpecID: skillSpecID,
		Name:        "mock-skill",
		Version:     1,
		Expression:  json.RawMessage(`{"type":"direct"}`),
	}, nil
}

func (s *e2eStore) VerifyAgent(_ context.Context, agentID, roomDefID, _ string) error {
	if !s.agents[agentID+":"+roomDefID] {
		return service.ErrNotFound
	}
	return nil
}

func (s *e2eStore) RegisterVerifiedAgent(_ context.Context, agentID, roomDefID string) error {
	s.verifiedAgents[agentID+":"+roomDefID] = true
	return nil
}

func (s *e2eStore) IsAgentVerified(_ context.Context, agentID, roomDefID string) (bool, error) {
	return s.verifiedAgents[agentID+":"+roomDefID], nil
}

func (s *e2eStore) FetchNodeContext(_ context.Context, _, _ string) (*service.ContextFetchResult, error) {
	if s.contextFetchResult != nil {
		return s.contextFetchResult, nil
	}
	return &service.ContextFetchResult{Status: "success"}, nil
}

func (s *e2eStore) GetRoomDefinition(_ context.Context, id string) (*service.RoomDefInfo, error) {
	r, ok := s.rooms[id]
	if !ok {
		return nil, service.ErrNotFound
	}
	return r, nil
}

func (s *e2eStore) GetTask(_ context.Context, taskID string) (*service.TaskInfo, error) {
	t, ok := s.tasks[taskID]
	if !ok {
		return nil, service.ErrNotFound
	}
	return t, nil
}

func (s *e2eStore) GetInstance(_ context.Context, id string) (*service.InstanceInfo, error) {
	inst, ok := s.instances[id]
	if !ok {
		return nil, service.ErrNotFound
	}
	return inst, nil
}

func (s *e2eStore) GetActiveSeat(_ context.Context, instanceID string) (*service.SeatInfo, error) {
	for _, seat := range s.seats {
		if seat.InstanceID == instanceID && seat.Status != "released" && seat.Status != "recycled" {
			return seat, nil
		}
	}
	return nil, service.ErrNotFound
}

func (s *e2eStore) GetSeat(_ context.Context, seatID string) (*service.SeatInfo, error) {
	seat, ok := s.seats[seatID]
	if !ok {
		return nil, service.ErrNotFound
	}
	return seat, nil
}

func (s *e2eStore) GetWorkflowSteps(_ context.Context, wfID string) ([]service.WorkflowStep, error) {
	steps, ok := s.workflows[wfID]
	if !ok {
		return nil, service.ErrNotFound
	}
	return steps, nil
}

func (s *e2eStore) GetNodeTemplate(_ context.Context, nodeID string) (*service.NodeInfo, error) {
	n, ok := s.nodes[nodeID]
	if !ok {
		return nil, service.ErrNotFound
	}
	return n, nil
}

func (s *e2eStore) GetCellSpec(_ context.Context, cellID string) (*service.CellInfo, error) {
	c, ok := s.cells[cellID]
	if !ok {
		return nil, service.ErrNotFound
	}
	return c, nil
}

func (s *e2eStore) GetLatestArtifact(_ context.Context, instanceID, nodeID string) (*service.ArtifactInfo, error) {
	a, ok := s.artifacts[instanceID+":"+nodeID]
	if !ok {
		return nil, service.ErrNotFound
	}
	return a, nil
}

func (s *e2eStore) HasArtifact(_ context.Context, instanceID, nodeID string) (bool, error) {
	_, ok := s.artifacts[instanceID+":"+nodeID]
	return ok, nil
}

func (s *e2eStore) MaxRevision(_ context.Context, taskID string) (int, error) {
	maxRev := 0
	for _, inst := range s.instances {
		if inst.TaskID == taskID && inst.Revision > maxRev {
			maxRev = inst.Revision
		}
	}
	return maxRev, nil
}

func (s *e2eStore) CheckIdempotency(_ context.Context, key, bodyHash string) (*service.IdempotencyHit, error) {
	if existing, ok := s.idemBodies[key]; ok {
		if existing != bodyHash {
			return nil, service.ErrIdempotencyMiss
		}
		return s.idemKeys[key], nil
	}
	return nil, nil
}

func (s *e2eStore) RecordIdempotency(_ context.Context, key, _, bodyHash string, response json.RawMessage, statusCode int) error {
	s.idemBodies[key] = bodyHash
	s.idemKeys[key] = &service.IdempotencyHit{Response: response, StatusCode: statusCode}
	return nil
}

func (s *e2eStore) EnterRoom(_ context.Context, p service.EnterRoomParams) (*service.EnterRoomResult, error) {
	inst := &service.InstanceInfo{
		InstanceID:       p.InstanceID,
		RoomDefinitionID: p.RoomDefinitionID,
		TaskID:           p.TaskID,
		Revision:         p.Revision,
		Status:           "running",
		CurrentNode:      p.FirstNode,
		WorkflowPath:     p.WorkflowPath,
	}
	s.instances[p.InstanceID] = inst
	s.tasks[p.TaskID].Status = "in_progress"
	s.tasks[p.TaskID].CurrentRevision = p.Revision
	seat := &service.SeatInfo{
		SeatID:          p.SeatID,
		InstanceID:      p.InstanceID,
		AgentID:         p.AgentID,
		Status:          "occupied",
		LeaseGeneration: 1,
	}
	s.seats[p.SeatID] = seat
	return &service.EnterRoomResult{
		InstanceID:      p.InstanceID,
		SeatID:          p.SeatID,
		LeaseGeneration: 1,
	}, nil
}

func (s *e2eStore) CreateArtifact(_ context.Context, p service.CreateArtifactParams) (*service.ArtifactResult, error) {
	s.artifacts[p.InstanceID+":"+p.NodeID] = &service.ArtifactInfo{
		ArtifactID:       p.ArtifactID,
		InstanceID:       p.InstanceID,
		NodeID:           p.NodeID,
		ArtifactRevision: p.ArtifactRevision,
		Content:          p.Content,
		ContentHash:      p.ContentHash,
	}
	return &service.ArtifactResult{
		ArtifactID:       p.ArtifactID,
		ArtifactRevision: p.ArtifactRevision,
		ContentHash:      p.ContentHash,
	}, nil
}

func (s *e2eStore) PersistFinishNode(_ context.Context, p service.FinishNodePersist) error {
	s.lastFinish = &p
	inst := s.instances[p.InstanceID]
	if inst == nil {
		return nil
	}
	switch p.Branch {
	case "advance":
		inst.CurrentNode = p.NextNode
		inst.CompletedNodes = p.CompletedNodes
	case "complete_review":
		inst.Status = "completed"
		s.tasks[p.TaskID].Status = "pending_review"
	case "complete_auto":
		inst.Status = "completed"
		s.tasks[p.TaskID].Status = "approved"
	case "retry":
		// R4 (running→retrying) then R10 (retrying→running, context_fetch success).
		// In v1 context fetch always succeeds, so instance goes back to running.
		inst.Status = "running"
		inst.RetryCount = p.RetryCount
	case "retry_blocked":
		inst.Status = "blocked"
		inst.Resumable = true
	case "retry_failed":
		inst.Status = "failed"
		s.tasks[p.TaskID].Status = "failed"
	case "fail":
		inst.Status = "failed"
		s.tasks[p.TaskID].Status = "failed"
	}
	return nil
}

func (s *e2eStore) ResumeInstance(_ context.Context, p service.ResumeParams) (*service.ResumeResult, error) {
	s.lastResume = &p
	inst := s.instances[p.InstanceID]
	if inst == nil {
		return nil, service.ErrNotFound
	}
	seat := &service.SeatInfo{
		SeatID:          p.SeatID,
		InstanceID:      p.InstanceID,
		AgentID:         p.AgentID,
		Status:          "occupied",
		LeaseGeneration: 1,
	}
	s.seats[p.SeatID] = seat
	switch p.Branch {
	case "success":
		inst.Status = "running"
	case "soft_failure":
		// stays blocked, seat released
		seat.Status = "released"
	case "hard_failure":
		inst.Status = "failed"
		s.tasks[p.TaskID].Status = "failed"
		seat.Status = "released"
	}
	return &service.ResumeResult{SeatID: p.SeatID, LeaseGeneration: 1}, nil
}

func (s *e2eStore) ForceReleaseSeat(_ context.Context, _ service.ForceReleaseParams) error {
	return nil
}

func (s *e2eStore) RenewHeartbeat(_ context.Context, seatID, _ string, _ int) (*service.HeartbeatResult, error) {
	return &service.HeartbeatResult{TTLRemaining: 300, LeaseGeneration: 1}, nil
}

func (s *e2eStore) RecoverHeartbeat(_ context.Context, seatID, _ string, _ int) (*service.HeartbeatResult, error) {
	if seat := s.seats[seatID]; seat != nil {
		seat.Status = "occupied"
	}
	return &service.HeartbeatResult{TTLRemaining: 300, LeaseGeneration: 1}, nil
}

func (s *e2eStore) HasPassedGateRecord(_ context.Context) (bool, error) {
	return true, nil
}

// ── ReviewStore interface ────────────────────────────────────────────────────

func (s *e2eStore) CheckReviewerACL(_ context.Context, reviewerID, roomDefID string) error {
	if !s.reviewACL[reviewerID+":"+roomDefID] {
		return service.ErrNotFound
	}
	return nil
}

func (s *e2eStore) GetLatestCompletedInstance(_ context.Context, taskID string) (*service.InstanceInfo, error) {
	var best *service.InstanceInfo
	for _, inst := range s.instances {
		if inst.TaskID == taskID && inst.Status == "completed" {
			if best == nil || inst.Revision > best.Revision {
				best = inst
			}
		}
	}
	if best == nil {
		return nil, service.ErrNotFound
	}
	return best, nil
}

func (s *e2eStore) ListArtifactsByInstance(_ context.Context, instanceID string) ([]service.ArtifactSummary, error) {
	return s.artSummaries[instanceID], nil
}

func (s *e2eStore) ListReviewsByTask(_ context.Context, taskID string) ([]service.ReviewInfo, error) {
	return s.reviews[taskID], nil
}

func (s *e2eStore) HasReviewRecord(_ context.Context, taskID string) (bool, error) {
	return len(s.reviews[taskID]) > 0, nil
}

func (s *e2eStore) PersistReviewSubmit(_ context.Context, p service.ReviewSubmitPersist) error {
	s.lastReview = &p
	task := s.tasks[p.TaskID]
	if task == nil {
		return nil
	}
	switch p.Branch {
	case "approved", "force_select":
		task.Status = "approved"
	case "rejected":
		task.Status = "accepted"
	}
	s.reviews[p.TaskID] = append(s.reviews[p.TaskID], service.ReviewInfo{
		ReviewID: p.ReviewID, Round: p.Round, Decision: p.Decision, ReviewerID: p.ReviewerID, CreatedAt: time.Now(),
	})
	return nil
}

func (s *e2eStore) PersistCloseTask(_ context.Context, p service.CloseTaskPersist) error {
	s.lastClose = &p
	if t := s.tasks[p.TaskID]; t != nil {
		t.Status = "closed"
	}
	return nil
}

func (s *e2eStore) PersistAbandonTask(_ context.Context, p service.AbandonTaskPersist) error {
	s.lastAbandon = &p
	if t := s.tasks[p.TaskID]; t != nil {
		t.Status = "failed"
	}
	return nil
}

func (s *e2eStore) GetLatestReviewFull(_ context.Context, taskID string) (*service.ReviewRecordFull, error) {
	return nil, service.ErrNotFound
}

func (s *e2eStore) GetArtifactByID(_ context.Context, artifactID string) (*service.ArtifactFull, error) {
	return nil, service.ErrNotFound
}

func (s *e2eStore) GetArtifactContent(_ context.Context, artifactID string) (*service.ArtifactInfo, error) {
	return nil, service.ErrNotFound
}

func (s *e2eStore) UpdateFlowHints(_ context.Context, _ string, _ json.RawMessage) error {
	return nil
}

func (s *e2eStore) GetFlowHints(_ context.Context, _ string) (json.RawMessage, error) {
	return nil, service.ErrNotFound
}

func (s *e2eStore) GetFinalArtifact(_ context.Context, instanceID, nodeID string) (*service.ArtifactFull, error) {
	return nil, service.ErrNotFound
}

func (s *e2eStore) GetWorkflowStepsRaw(_ context.Context, workflowTemplateID string) (json.RawMessage, error) {
	return nil, service.ErrNotFound
}

func (s *e2eStore) ListCompletedInstances(_ context.Context, taskID string) ([]service.InstanceInfo, error) {
	return []service.InstanceInfo{}, nil
}

func (s *e2eStore) GetRunningInstanceByTask(_ context.Context, taskID string) (*service.RunningInstanceInfo, error) {
	for _, inst := range s.instances {
		if inst.TaskID == taskID && inst.Status == "running" {
			for _, seat := range s.seats {
				if seat.InstanceID == inst.InstanceID && (seat.Status == "occupied" || seat.Status == "heartbeat_lost") {
					return &service.RunningInstanceInfo{
						InstanceID:       inst.InstanceID,
						AgentID:          seat.AgentID,
						CurrentNode:      inst.CurrentNode,
						RoomDefinitionID: inst.RoomDefinitionID,
						SeatID:           seat.SeatID,
						LeaseGeneration:  seat.LeaseGeneration,
						SeatStatus:       seat.Status,
					}, nil
				}
			}
			return nil, service.ErrNotFound
		}
	}
	return nil, service.ErrNotFound
}

func (s *e2eStore) RenewSeatOnRecovery(_ context.Context, seatID string, leaseGen int) error {
	for _, seat := range s.seats {
		if seat.SeatID == seatID && seat.LeaseGeneration == leaseGen {
			seat.Status = "occupied"
			return nil
		}
	}
	return nil
}

func (s *e2eStore) BlockInstance(_ context.Context, p service.BlockInstanceParams) error {
	inst := s.instances[p.InstanceID]
	if inst == nil {
		return service.ErrNotFound
	}
	inst.Status = "blocked"
	inst.Resumable = true
	if seat, ok := s.seats[p.SeatID]; ok {
		seat.Status = "released"
	}
	if t, ok := s.tasks[p.TaskID]; ok && t.Status == "in_progress" {
		t.Status = "accepted"
	}
	return nil
}

func (s *e2eStore) TouchHeartbeat(_ context.Context, seatID string) error {
	return nil
}

// D26: Discussion Gate mock methods
func (s *e2eStore) GetActiveGateApproval(_ context.Context, instanceID, nodeID, gateID string) (*service.GateApproval, error) {
	return nil, service.ErrNotFound
}
func (s *e2eStore) SupersedeGateApproval(_ context.Context, instanceID, nodeID, gateID string) error {
	return nil
}
func (s *e2eStore) CreateGateApproval(_ context.Context, p service.CreateGateApprovalParams) (*service.GateApproval, error) {
	return &service.GateApproval{
		ApprovalID:          "gappr-e2e-001",
		InstanceID:          p.InstanceID,
		NodeID:              p.NodeID,
		GateID:              p.GateID,
		ArtifactID:          p.ArtifactID,
		DiscussionSessionID: p.DiscussionSessionID,
		ConfirmedCount:      p.ConfirmedCount,
		ResolutionType:      p.ResolutionType,
		Status:              "approved",
	}, nil
}
func (s *e2eStore) GetDiscussionSessionStatus(_ context.Context, sessionID string) (string, string, error) {
	return "", "", service.ErrNotFound
}
func (s *e2eStore) GetDiscussionSessionSourceTaskID(_ context.Context, sessionID string) (string, error) {
	return "", nil
}
func (s *e2eStore) CountAgreeConfirmations(_ context.Context, sessionID string) (int, error) {
	return 0, nil
}
func (s *e2eStore) ReplaceGateApproval(_ context.Context, instanceID, nodeID, gateID string, p service.CreateGateApprovalParams) (*service.GateApproval, error) {
	return &service.GateApproval{
		ApprovalID:          "gappr-e2e-001",
		InstanceID:          p.InstanceID,
		NodeID:              p.NodeID,
		GateID:              p.GateID,
		ArtifactID:          p.ArtifactID,
		DiscussionSessionID: p.DiscussionSessionID,
		ConfirmedCount:      p.ConfirmedCount,
		ResolutionType:      p.ResolutionType,
		Status:              "approved",
	}, nil
}

// ─── Fixtures ─────────────────────────────────────────────────────────────────

func setupE2ERoom(s *e2eStore) {
	s.rooms["room-1"] = &service.RoomDefInfo{
		RoomDefinitionID:  "room-1",
		RoomKey:           "test-room",
		Status:            "stable",
		AcceptedTaskTypes: []string{"test"},
		WorkflowPaths:     json.RawMessage(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        json.RawMessage(`{"ttl":300,"grace_period":30}`),
		InstancePolicy:    json.RawMessage(`{"human_review_required":true,"max_revision_rounds":3,"max_blocked_duration":1800}`),
		DispatchRules:     json.RawMessage(`{}`),
	}
	s.agents["agent-1:room-1"] = true
	s.reviewACL["reviewer-1:room-1"] = true

	s.workflows["wf-1"] = []service.WorkflowStep{
		{NodeTemplateID: "node-prod", Position: 0, IsFinal: false},
		{NodeTemplateID: "node-val", Position: 1, IsFinal: true},
	}
	s.nodes["node-prod"] = &service.NodeInfo{
		NodeTemplateID:       "node-prod",
		Name:                 "production",
		NodeType:             "production",
		MainCellID:           "cell-1",
		OutputRequiredFields: []string{"title"},
	}
	s.nodes["node-val"] = &service.NodeInfo{
		NodeTemplateID:       "node-val",
		Name:                 "validation",
		NodeType:             "validation",
		MainCellID:           "cell-2",
		OutputRequiredFields: []string{"result"},
	}
	s.cells["cell-1"] = &service.CellInfo{
		CellSpecID:   "cell-1",
		Goal:         "produce content",
		SkillRefs:    []string{"skill-1"},
		RetryPolicy:  json.RawMessage(`{"max_retries":2}`),
		InputSchema:  json.RawMessage(`{}`),
		OutputSchema: json.RawMessage(`{}`),
	}
	s.cells["cell-2"] = &service.CellInfo{
		CellSpecID:   "cell-2",
		Goal:         "validate content",
		SkillRefs:    []string{"skill-2"},
		RetryPolicy:  json.RawMessage(`{"max_retries":2}`),
		InputSchema:  json.RawMessage(`{}`),
		OutputSchema: json.RawMessage(`{}`),
	}
	s.tasks["task-1"] = &service.TaskInfo{
		TaskID:                  "task-1",
		TaskType:                "test",
		RequesterID:             "req-1",
		Status:                  "assigned",
		MatchedRoomDefinitionID: "room-1",
		InputPayload:            json.RawMessage(`{"prompt":"hello"}`),
		CurrentRevision:         0,
	}
}

// ─── Chain 1: Normal flow ─────────────────────────────────────────────────────
// request-plugin → enter-room → submit → finish(advance) → submit → finish(complete) → review(approved) → close

func TestE2E_NormalChain(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)
	reviewSvc := service.NewReviewService(store)

	// 1. request-plugin
	rp, err := pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	assertNoErr(t, "request-plugin", err)
	if !rp.Verified {
		t.Fatal("agent should be verified")
	}

	// 2. enter-room
	er, err := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-1",
	})
	assertNoErr(t, "enter-room", err)
	if er.Contract == nil {
		t.Fatal("expected contract")
	}
	instID := er.InstanceID
	if store.tasks["task-1"].Status != "in_progress" {
		t.Fatalf("task should be in_progress, got %s", store.tasks["task-1"].Status)
	}

	// 3. submit-artifact for node 1
	_, err = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"hello world"}`), SubmitRequestID: "sa-1",
	})
	assertNoErr(t, "submit-artifact-1", err)

	// 4. finish-node 1 (advance to node 2)
	fn1, err := pluginSvc.FinishNode(ctx, service.FinishNodeReq{
		InstanceID: instID, FinishRequestID: "fn-1",
	})
	assertNoErr(t, "finish-node-1", err)
	if fn1.Result != "next_node" {
		t.Fatalf("expected next_node, got %s", fn1.Result)
	}

	// 5. submit-artifact for node 2 (final)
	_, err = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-val", ArtifactType: "content",
		Content: json.RawMessage(`{"result":"pass"}`), SubmitRequestID: "sa-2",
	})
	assertNoErr(t, "submit-artifact-2", err)

	// 6. finish-node 2 (complete → pending_review)
	fn2, err := pluginSvc.FinishNode(ctx, service.FinishNodeReq{
		InstanceID: instID, FinishRequestID: "fn-2",
	})
	assertNoErr(t, "finish-node-2", err)
	if fn2.Result != "pending_review" {
		t.Fatalf("expected pending_review, got %s", fn2.Result)
	}
	if store.tasks["task-1"].Status != "pending_review" {
		t.Fatalf("task should be pending_review, got %s", store.tasks["task-1"].Status)
	}

	// 7. review-submit approved (T8)
	store.artSummaries[instID] = []service.ArtifactSummary{{ArtifactID: "art-final"}}
	rs, err := reviewSvc.ReviewSubmit(ctx, service.ReviewSubmitReq{
		TaskID: "task-1", InstanceID: instID, Decision: "approved",
		ReviewerID: "reviewer-1", ReviewRequestID: "rr-1",
	})
	assertNoErr(t, "review-submit", err)
	if rs.TaskStatus != "approved" {
		t.Fatalf("expected approved, got %s", rs.TaskStatus)
	}

	// 8. close-task (T13)
	ct, err := reviewSvc.CloseTask(ctx, service.CloseTaskReq{
		TaskID: "task-1", CloseRequestID: "cr-1",
	})
	assertNoErr(t, "close-task", err)
	if ct.Status != "closed" {
		t.Fatalf("expected closed, got %s", ct.Status)
	}
	if store.tasks["task-1"].Status != "closed" {
		t.Fatalf("task should be closed, got %s", store.tasks["task-1"].Status)
	}
}

// ─── Chain 2: Retry flow ──────────────────────────────────────────────────────
// ... → finish-node (gate_failed, retry) → submit → finish (advance) → ...

func TestE2E_RetryChain(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)

	// Setup: request-plugin + enter-room
	_, _ = pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-retry",
	})
	instID := er.InstanceID

	// Submit artifact missing required field → gate fails → retry
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"body":"no title field"}`), SubmitRequestID: "sa-retry-1",
	})

	fn, err := pluginSvc.FinishNode(ctx, service.FinishNodeReq{
		InstanceID: instID, FinishRequestID: "fn-retry-1",
	})
	assertNoErr(t, "finish-node-retry", err)
	if fn.Result != "retry" {
		t.Fatalf("expected retry, got %s", fn.Result)
	}
	if fn.RetryCount != 1 {
		t.Fatalf("expected retry_count=1, got %d", fn.RetryCount)
	}

	// Fix: submit correct artifact and finish again
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"fixed"}`), SubmitRequestID: "sa-retry-2",
	})

	fn2, err := pluginSvc.FinishNode(ctx, service.FinishNodeReq{
		InstanceID: instID, FinishRequestID: "fn-retry-2",
	})
	assertNoErr(t, "finish-node-after-retry", err)
	if fn2.Result != "next_node" {
		t.Fatalf("expected next_node after retry fix, got %s", fn2.Result)
	}
}

// ─── Chain 3: Rejection flow ──────────────────────────────────────────────────
// ... → pending_review → review-submit(rejected) → T10→T12 → task accepted → enter-room (revision 2)

func TestE2E_RejectionChain(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)
	reviewSvc := service.NewReviewService(store)

	// Setup: run through to pending_review
	_, _ = pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-rej",
	})
	instID := er.InstanceID
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"draft"}`), SubmitRequestID: "sa-rej-1",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: instID, FinishRequestID: "fn-rej-1"})
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-val", ArtifactType: "content",
		Content: json.RawMessage(`{"result":"ok"}`), SubmitRequestID: "sa-rej-2",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: instID, FinishRequestID: "fn-rej-2"})

	if store.tasks["task-1"].Status != "pending_review" {
		t.Fatalf("expected pending_review, got %s", store.tasks["task-1"].Status)
	}

	// Reject → T10 → T12 → accepted
	store.artSummaries[instID] = []service.ArtifactSummary{{ArtifactID: "art-rej"}}
	rs, err := reviewSvc.ReviewSubmit(ctx, service.ReviewSubmitReq{
		TaskID: "task-1", InstanceID: instID, Decision: "rejected",
		ReviewerID: "reviewer-1", ReviewRequestID: "rr-rej",
	})
	assertNoErr(t, "review-submit-rejected", err)
	if rs.TaskStatus != "accepted" {
		t.Fatalf("expected accepted (T10→T12), got %s", rs.TaskStatus)
	}

	// Agent re-enters room (revision 2)
	store.tasks["task-1"].Status = "assigned"
	er2, err := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-rej-2",
	})
	assertNoErr(t, "enter-room-rev2", err)
	if er2.InstanceID == instID {
		t.Fatal("new instance should have different ID")
	}
	if store.tasks["task-1"].CurrentRevision != 2 {
		t.Fatalf("expected revision 2, got %d", store.tasks["task-1"].CurrentRevision)
	}
}

// ─── Chain 4: Disconnect recovery ─────────────────────────────────────────────
// ... → heartbeat lost → grace expired → blocked → resume-instance → running

func TestE2E_DisconnectRecoveryChain(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)

	// Setup: request-plugin + enter-room
	_, _ = pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-dc",
	})
	instID := er.InstanceID

	// Simulate: agent disconnects → S5 → S7 → R18 (done by reaper in production).
	// In mock, directly set instance to blocked.
	store.instances[instID].Status = "blocked"
	store.instances[instID].Resumable = true
	// Release old seat.
	for _, seat := range store.seats {
		if seat.InstanceID == instID {
			seat.Status = "released"
		}
	}
	// Task stays in_progress (M6 AC3).
	if store.tasks["task-1"].Status != "in_progress" {
		t.Fatalf("task should stay in_progress during blocked, got %s", store.tasks["task-1"].Status)
	}

	// Resume
	resumeResp, err := pluginSvc.ResumeInstance(ctx, service.ResumeInstanceReq{
		InstanceID: instID, AgentID: "agent-1", ResumeRequestID: "res-1",
	})
	assertNoErr(t, "resume-instance", err)
	if resumeResp.Contract == nil {
		t.Fatal("expected contract after resume")
	}
	if store.instances[instID].Status != "running" {
		t.Fatalf("instance should be running after resume, got %s", store.instances[instID].Status)
	}
}

// ─── Reaper integration: discussion lease cleanup ───────────────────────────
// D21: reaper only manages discussion room leases, not execution rooms.

func TestE2E_ReaperDiscussionLease(t *testing.T) {
	store := newMockReaperStoreE2E()
	reaper := worker.NewReaper(store, time.Minute)
	reaper.RunOnce(context.Background())

	// With no expired leases, reaper completes without error (smoke test).
	// The sweep only touches discussion leases per D21 protocol.
}

// ─── Idempotency: repeat = cached, conflict = 422 ────────────────────────────

func TestE2E_Idempotency_Repeat(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)
	reviewSvc := service.NewReviewService(store)

	// Setup to pending_review.
	_, _ = pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-idem",
	})
	instID := er.InstanceID
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"x"}`), SubmitRequestID: "sa-idem-1",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: instID, FinishRequestID: "fn-idem-1"})
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-val", ArtifactType: "content",
		Content: json.RawMessage(`{"result":"y"}`), SubmitRequestID: "sa-idem-2",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: instID, FinishRequestID: "fn-idem-2"})

	// review-submit: first call
	store.artSummaries[instID] = []service.ArtifactSummary{{ArtifactID: "art-idem"}}
	req := service.ReviewSubmitReq{
		TaskID: "task-1", InstanceID: instID, Decision: "approved",
		ReviewerID: "reviewer-1", ReviewRequestID: "rr-idem",
	}
	resp1, err := reviewSvc.ReviewSubmit(ctx, req)
	assertNoErr(t, "review-submit-1", err)

	// Repeat: same key + same body → cached
	resp2, err := reviewSvc.ReviewSubmit(ctx, req)
	assertNoErr(t, "review-submit-repeat", err)
	if resp1.ReviewID != resp2.ReviewID {
		t.Errorf("repeat should return same review_id: %s vs %s", resp1.ReviewID, resp2.ReviewID)
	}
}

func TestE2E_Idempotency_Conflict(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)
	reviewSvc := service.NewReviewService(store)

	// Setup to pending_review.
	_, _ = pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-idem-c",
	})
	instID := er.InstanceID
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"x"}`), SubmitRequestID: "sa-c-1",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: instID, FinishRequestID: "fn-c-1"})
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-val", ArtifactType: "content",
		Content: json.RawMessage(`{"result":"y"}`), SubmitRequestID: "sa-c-2",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: instID, FinishRequestID: "fn-c-2"})

	store.artSummaries[instID] = []service.ArtifactSummary{{ArtifactID: "art-c"}}
	_, err := reviewSvc.ReviewSubmit(ctx, service.ReviewSubmitReq{
		TaskID: "task-1", InstanceID: instID, Decision: "approved",
		ReviewerID: "reviewer-1", ReviewRequestID: "rr-conflict",
	})
	assertNoErr(t, "review-first", err)

	// Conflict: same key, different body (different decision)
	_, err = reviewSvc.ReviewSubmit(ctx, service.ReviewSubmitReq{
		TaskID: "task-1", InstanceID: instID, Decision: "rejected",
		ReviewerID: "reviewer-1", ReviewRequestID: "rr-conflict",
	})
	var ve *service.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for idempotency conflict, got %v", err)
	}
}

// ─── Chain: Block → Resume ──────────────────────────────────────────────────
// enter-room → submit → block-instance → (verify states) → resume → submit → finish → complete

func TestE2E_BlockResumeChain(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)

	// 1. request-plugin (verify agent)
	_, err := pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	assertNoErr(t, "request-plugin", err)

	// 2. enter-room
	er, err := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-block-1",
	})
	assertNoErr(t, "enter-room", err)
	instID := er.InstanceID

	// 3. submit first artifact
	_, err = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"partial"}`), SubmitRequestID: "sa-block-1",
	})
	assertNoErr(t, "submit-before-block", err)

	// 4. block-instance (needs_input)
	seatID := er.SeatID
	seat := store.seats[seatID]
	if seat == nil {
		t.Fatal("seat should exist")
	}
	err = pluginSvc.BlockInstance(ctx, service.BlockInstanceReq{
		InstanceID: instID, SeatID: seatID,
		LeaseGeneration: seat.LeaseGeneration, BlockReason: "needs_input",
	})
	assertNoErr(t, "block-instance", err)

	// Verify: instance blocked, task back to accepted, seat released
	if store.instances[instID].Status != "blocked" {
		t.Fatalf("instance should be blocked, got %s", store.instances[instID].Status)
	}
	if store.tasks["task-1"].Status != "accepted" {
		t.Fatalf("task should be accepted after block, got %s", store.tasks["task-1"].Status)
	}
	if store.seats[seatID].Status != "released" {
		t.Fatalf("seat should be released after block, got %s", store.seats[seatID].Status)
	}

	// 5. block on non-running instance → conflict
	err = pluginSvc.BlockInstance(ctx, service.BlockInstanceReq{
		InstanceID: instID, SeatID: seatID,
		LeaseGeneration: seat.LeaseGeneration, BlockReason: "needs_input",
	})
	if !errors.Is(err, service.ErrConflict) {
		t.Fatalf("block on non-running should return ErrConflict, got %v", err)
	}

	// 6. resume-instance
	rr, err := pluginSvc.ResumeInstance(ctx, service.ResumeInstanceReq{
		InstanceID: instID, AgentID: "agent-1", ResumeRequestID: "res-1",
	})
	assertNoErr(t, "resume-instance", err)
	if rr.Contract == nil {
		t.Fatal("resume should return contract")
	}
	if store.instances[instID].Status != "running" {
		t.Fatalf("instance should be running after resume, got %s", store.instances[instID].Status)
	}

	// 6. submit + finish remaining nodes to complete
	_, err = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"complete"}`), SubmitRequestID: "sa-block-2",
	})
	assertNoErr(t, "submit-after-resume", err)

	fn1, err := pluginSvc.FinishNode(ctx, service.FinishNodeReq{
		InstanceID: instID, FinishRequestID: "fn-block-1",
	})
	assertNoErr(t, "finish-node-1-after-resume", err)
	if fn1.Result != "next_node" {
		t.Fatalf("expected next_node, got %s", fn1.Result)
	}

	_, err = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: instID, NodeID: "node-val", ArtifactType: "content",
		Content: json.RawMessage(`{"result":"pass"}`), SubmitRequestID: "sa-block-3",
	})
	assertNoErr(t, "submit-final-after-resume", err)

	fn2, err := pluginSvc.FinishNode(ctx, service.FinishNodeReq{
		InstanceID: instID, FinishRequestID: "fn-block-2",
	})
	assertNoErr(t, "finish-node-2-after-resume", err)
	if fn2.Result != "pending_review" {
		t.Fatalf("expected pending_review, got %s", fn2.Result)
	}
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

func assertNoErr(t *testing.T, step string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: unexpected error: %v", step, err)
	}
}

// Minimal mock for reaper E2E test.
type mockReaperStoreE2E struct {
	timedOut  []worker.BlockedInstance
	failCalls []string
}

func newMockReaperStoreE2E() *mockReaperStoreE2E { return &mockReaperStoreE2E{} }

func (m *mockReaperStoreE2E) ListStaleSeats(_ context.Context) ([]worker.StaleSeat, error) {
	return nil, nil
}
func (m *mockReaperStoreE2E) MarkHeartbeatLost(_ context.Context, _ string) error { return nil }
func (m *mockReaperStoreE2E) ListGraceExpiredSeats(_ context.Context) ([]worker.GraceExpiredSeat, error) {
	return nil, nil
}
func (m *mockReaperStoreE2E) ReleaseSeatAndBlockInstance(_ context.Context, _, _ string) error {
	return nil
}
func (m *mockReaperStoreE2E) ListTimedOutBlockedInstances(_ context.Context) ([]worker.BlockedInstance, error) {
	return m.timedOut, nil
}
func (m *mockReaperStoreE2E) FailBlockedInstance(_ context.Context, instID, taskID string) error {
	m.failCalls = append(m.failCalls, instID+":"+taskID)
	return nil
}
func (m *mockReaperStoreE2E) ListLongRunningSeats(_ context.Context, _ time.Duration) ([]worker.StaleSeat, error) {
	return nil, nil
}
func (m *mockReaperStoreE2E) ListOrphanInProgressTasks(_ context.Context, _ time.Duration) ([]worker.OrphanTask, error) {
	return nil, nil
}
func (m *mockReaperStoreE2E) ResetOrphanTask(_ context.Context, _ string) error {
	return nil
}
func (m *mockReaperStoreE2E) ListExpiredDiscussionLeases(_ context.Context) ([]worker.ExpiredLease, error) {
	return nil, nil
}
func (m *mockReaperStoreE2E) ReleaseLeaseAndPauseIfChair(_ context.Context, _, _, _, _ string) error {
	return nil
}
