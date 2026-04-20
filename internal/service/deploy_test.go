package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// mockValidator implements BundleValidator for tests.
type mockValidator struct {
	result *BundleValidationResult
	err    error
}

func (v *mockValidator) Validate(_ context.Context, _ string) (*BundleValidationResult, error) {
	if v.err != nil {
		return nil, v.err
	}
	return v.result, nil
}

// deployMock implements all store/plugin interfaces needed for the full deploy chain.
type deployMock struct {
	// Asset registry (populated by W4 AdminService.Register*)
	skills    map[string]RegisterSkillReq
	cells     map[string]RegisterCellReq
	nodes     map[string]RegisterNodeTemplateReq
	workflows map[string]RegisterWorkflowReq
	rooms     map[string]RegisterRoomReq

	// Release ledger
	releases       map[string]*deployRelease
	publishResults []RecordPublishResultParams

	// Smoke runtime state
	smokeAgents    map[string]bool // "agentID:roomDefID"
	smokeTasks     map[string]*TaskInfo
	smokeInsts     map[string]*InstanceInfo
	smokeSeats     map[string]*SeatInfo
	smokeArtifacts map[string]*ArtifactInfo
	smokeVerified  map[string]bool

	// Promote tracking
	promoteCreated []CreateReleaseParams
}

type deployRelease struct {
	ReleaseView
	FailureReason string
}

func newDeployMock() *deployMock {
	return &deployMock{
		skills:         make(map[string]RegisterSkillReq),
		cells:          make(map[string]RegisterCellReq),
		nodes:          make(map[string]RegisterNodeTemplateReq),
		workflows:      make(map[string]RegisterWorkflowReq),
		rooms:          make(map[string]RegisterRoomReq),
		releases:       make(map[string]*deployRelease),
		smokeAgents:    make(map[string]bool),
		smokeTasks:     make(map[string]*TaskInfo),
		smokeInsts:     make(map[string]*InstanceInfo),
		smokeSeats:     make(map[string]*SeatInfo),
		smokeArtifacts: make(map[string]*ArtifactInfo),
		smokeVerified:  make(map[string]bool),
	}
}

// === AdminStore ===

func (m *deployMock) SkillExists(_ context.Context, id string) error {
	if _, ok := m.skills[id]; ok {
		return nil
	}
	return ErrNotFound
}

func (m *deployMock) CellExists(_ context.Context, id string) error {
	if _, ok := m.cells[id]; ok {
		return nil
	}
	return ErrNotFound
}

func (m *deployMock) NodeTemplateExists(_ context.Context, id string) error {
	if _, ok := m.nodes[id]; ok {
		return nil
	}
	return ErrNotFound
}

func (m *deployMock) WorkflowExists(_ context.Context, id string) error {
	if _, ok := m.workflows[id]; ok {
		return nil
	}
	return ErrNotFound
}

func (m *deployMock) RoomExists(_ context.Context, id string) error {
	if _, ok := m.rooms[id]; ok {
		return nil
	}
	return ErrNotFound
}

func (m *deployMock) CreateSkill(_ context.Context, req RegisterSkillReq) error {
	if _, ok := m.skills[req.SkillSpecID]; ok {
		return ErrAlreadyExists
	}
	m.skills[req.SkillSpecID] = req
	return nil
}

func (m *deployMock) CreateCell(_ context.Context, req RegisterCellReq) error {
	if _, ok := m.cells[req.CellSpecID]; ok {
		return ErrAlreadyExists
	}
	m.cells[req.CellSpecID] = req
	return nil
}

func (m *deployMock) CreateNodeTemplate(_ context.Context, req RegisterNodeTemplateReq) error {
	if _, ok := m.nodes[req.NodeTemplateID]; ok {
		return ErrAlreadyExists
	}
	m.nodes[req.NodeTemplateID] = req
	return nil
}

func (m *deployMock) CreateWorkflow(_ context.Context, req RegisterWorkflowReq) error {
	if _, ok := m.workflows[req.WorkflowTemplateID]; ok {
		return ErrAlreadyExists
	}
	m.workflows[req.WorkflowTemplateID] = req
	return nil
}

func (m *deployMock) RegisterRoom(_ context.Context, req RegisterRoomReq, _ []AuthEntry, _ []ReviewACLEntry) error {
	if _, ok := m.rooms[req.RoomDefinitionID]; ok {
		return ErrAlreadyExists
	}
	m.rooms[req.RoomDefinitionID] = req
	return nil
}

func (m *deployMock) UpdateRoom(_ context.Context, _ UpdateRoomParams) error { return nil }

// === Task lifecycle stubs (AdminStore) ===

func (m *deployMock) CreateTask(_ context.Context, _ CreateTaskReq) error            { return nil }
func (m *deployMock) GetTask(_ context.Context, id string) (*TaskSummary, error)     { return &TaskSummary{TaskID: id, Status: "created"}, nil }
func (m *deployMock) GetTaskByIdempotencyKey(_ context.Context, _ string) (*TaskSummary, error) { return nil, ErrNotFound }
func (m *deployMock) GetRoomAcceptedTaskTypes(_ context.Context, _ string) ([]string, error) { return nil, nil }
func (m *deployMock) AcceptTask(_ context.Context, _, _ string) error                { return nil }
func (m *deployMock) ResetTask(_ context.Context, _ ResetTaskParams) (*ResetTaskResult, error) { return &ResetTaskResult{}, nil }
func (m *deployMock) ListRooms(_ context.Context, _, _ int) ([]RoomSummary, error) { return nil, nil }
func (m *deployMock) ListTasks(_ context.Context, _ string, _, _ int) ([]TaskListItem, error) { return nil, nil }
func (m *deployMock) ListTasksByExecutor(_ context.Context, _, _ string, _, _ int) ([]TaskListItem, error) { return nil, nil }
func (m *deployMock) GetTaskDetail(_ context.Context, _ string) (*TaskDetail, error) { return nil, ErrNotFound }

// === PublishStore ===

func (m *deployMock) CreateRelease(_ context.Context, p CreateReleaseParams) error {
	m.releases[p.ReleaseID] = &deployRelease{
		ReleaseView: ReleaseView{
			ReleaseID:       p.ReleaseID,
			TargetEnv:       p.TargetEnv,
			BundleID:        p.BundleID,
			BundleKey:       p.BundleKey,
			BundleVersion:   p.BundleVersion,
			Status:          p.Status,
			LifecycleAction: p.LifecycleAction,
			PublishProfile:  p.PublishProfile,
		},
	}
	m.promoteCreated = append(m.promoteCreated, p)
	return nil
}

func (m *deployMock) UpdateReleaseStatus(_ context.Context, releaseID, status, failureReason string) error {
	r, ok := m.releases[releaseID]
	if !ok {
		return ErrNotFound
	}
	r.Status = status
	r.FailureReason = failureReason
	return nil
}

func (m *deployMock) RecordPublishResult(_ context.Context, p RecordPublishResultParams) error {
	m.publishResults = append(m.publishResults, p)
	return nil
}

func (m *deployMock) GetSkillContent(_ context.Context, id string) (RegisterSkillReq, error) {
	s, ok := m.skills[id]
	if !ok {
		return RegisterSkillReq{}, ErrNotFound
	}
	return s, nil
}

func (m *deployMock) GetCellContent(_ context.Context, id string) (RegisterCellReq, error) {
	c, ok := m.cells[id]
	if !ok {
		return RegisterCellReq{}, ErrNotFound
	}
	return c, nil
}

func (m *deployMock) GetNodeTemplateContent(_ context.Context, id string) (RegisterNodeTemplateReq, error) {
	n, ok := m.nodes[id]
	if !ok {
		return RegisterNodeTemplateReq{}, ErrNotFound
	}
	return n, nil
}

func (m *deployMock) GetWorkflowContent(_ context.Context, id string) (RegisterWorkflowReq, error) {
	w, ok := m.workflows[id]
	if !ok {
		return RegisterWorkflowReq{}, ErrNotFound
	}
	return w, nil
}

func (m *deployMock) GetRoomContent(_ context.Context, id string) (RegisterRoomReq, error) {
	r, ok := m.rooms[id]
	if !ok {
		return RegisterRoomReq{}, ErrNotFound
	}
	return r, nil
}

// === SmokeStore ===

func (m *deployMock) GetReleaseInfo(_ context.Context, releaseID string) (*SmokeRelease, error) {
	r, ok := m.releases[releaseID]
	if !ok {
		return nil, ErrNotFound
	}
	return &SmokeRelease{
		ReleaseID:      r.ReleaseID,
		BundleKey:      r.BundleKey,
		Status:         r.Status,
		PublishProfile: r.PublishProfile,
	}, nil
}

func (m *deployMock) CreateSmokeTask(_ context.Context, p CreateSmokeTaskParams) error {
	m.smokeTasks[p.TaskID] = &TaskInfo{
		TaskID:                  p.TaskID,
		TaskType:                p.TaskType,
		RequesterID:             p.RequesterID,
		Status:                  p.Status,
		MatchedRoomDefinitionID: p.MatchedRoomDefinitionID,
		InputPayload:            p.InputPayload,
	}
	return nil
}

func (m *deployMock) RegisterSmokeAgent(_ context.Context, agentID, roomDefID, _ string) error {
	m.smokeAgents[agentID+":"+roomDefID] = true
	return nil
}

func (m *deployMock) DeleteSmokeResources(_ context.Context, _ string) error {
	return nil
}

// === SmokePlugin ===

func (m *deployMock) RequestPlugin(_ context.Context, req RequestPluginReq) (*RequestPluginResp, error) {
	key := req.AgentID + ":" + req.RoomDefinitionID
	if !m.smokeAgents[key] {
		return nil, ErrUnauthorized
	}
	m.smokeVerified[key] = true
	return &RequestPluginResp{Verified: true, AgentID: req.AgentID, RoomDefinitionID: req.RoomDefinitionID}, nil
}

func (m *deployMock) EnterRoom(_ context.Context, req EnterRoomReq) (*EnterRoomResp, error) {
	key := req.AgentID + ":" + req.RoomDefinitionID
	if !m.smokeVerified[key] {
		return nil, ErrUnauthorized
	}
	task, ok := m.smokeTasks[req.TaskID]
	if !ok {
		return nil, ErrNotFound
	}

	// Resolve first workflow from registered room.
	room, ok := m.rooms[req.RoomDefinitionID]
	if !ok {
		return nil, ErrNotFound
	}
	var paths []WorkflowPathRef
	_ = json.Unmarshal(room.WorkflowPaths, &paths)
	if len(paths) == 0 {
		return nil, fmt.Errorf("no workflow paths")
	}
	wfID := paths[0].WorkflowTemplateID

	wf, ok := m.workflows[wfID]
	if !ok {
		return nil, fmt.Errorf("workflow %s not found", wfID)
	}
	if len(wf.Steps) == 0 {
		return nil, fmt.Errorf("workflow %s has no steps", wfID)
	}
	firstNode := wf.Steps[0].NodeTemplateID

	instID := req.EnterRoomRequestID + "-inst"
	seatID := req.EnterRoomRequestID + "-seat"

	m.smokeInsts[instID] = &InstanceInfo{
		InstanceID:       instID,
		RoomDefinitionID: req.RoomDefinitionID,
		TaskID:           req.TaskID,
		WorkflowPath:     wfID,
		CurrentNode:      firstNode,
		Status:           "running",
	}
	m.smokeSeats[seatID] = &SeatInfo{
		SeatID:          seatID,
		InstanceID:      instID,
		AgentID:         req.AgentID,
		Status:          "occupied",
		LeaseGeneration: 1,
		TTL:             300,
		GracePeriod:     30,
	}
	task.Status = "in_progress"

	contract := m.buildContract(instID, task, firstNode, wfID)

	return &EnterRoomResp{
		InstanceID:       instID,
		TaskID:           req.TaskID,
		RoomDefinitionID: req.RoomDefinitionID,
		WorkflowPath:     wfID,
		SeatID:           seatID,
		LeaseGeneration:  1,
		Contract:         contract,
	}, nil
}

func (m *deployMock) GetContract(_ context.Context, instanceID string) (*TaskContract, error) {
	inst, ok := m.smokeInsts[instanceID]
	if !ok {
		return nil, ErrNotFound
	}
	task := m.smokeTasks[inst.TaskID]
	return m.buildContract(instanceID, task, inst.CurrentNode, inst.WorkflowPath), nil
}

func (m *deployMock) SubmitArtifact(_ context.Context, req SubmitArtifactReq) (*SubmitArtifactResp, error) {
	inst, ok := m.smokeInsts[req.InstanceID]
	if !ok {
		return nil, ErrNotFound
	}
	artID := req.SubmitRequestID + "-art"
	m.smokeArtifacts[req.InstanceID+":"+req.NodeID] = &ArtifactInfo{
		ArtifactID:       artID,
		InstanceID:       req.InstanceID,
		NodeID:           req.NodeID,
		ArtifactType:     req.ArtifactType,
		ArtifactRevision: 1,
		Content:          req.Content,
	}
	return &SubmitArtifactResp{
		ArtifactID:       artID,
		ArtifactRevision: 1,
		InstanceID:       req.InstanceID,
		TaskID:           inst.TaskID,
		RoomDefinitionID: inst.RoomDefinitionID,
	}, nil
}

func (m *deployMock) FinishNode(_ context.Context, req FinishNodeReq) (*FinishNodeResp, error) {
	inst, ok := m.smokeInsts[req.InstanceID]
	if !ok {
		return nil, ErrNotFound
	}

	// Verify artifact exists.
	if m.smokeArtifacts[req.InstanceID+":"+inst.CurrentNode] == nil {
		return nil, &ValidationError{Field: "artifact", Message: "no artifact"}
	}

	wf := m.workflows[inst.WorkflowPath]
	var currentIdx int
	for i, s := range wf.Steps {
		if s.NodeTemplateID == inst.CurrentNode {
			currentIdx = i
			break
		}
	}

	if wf.Steps[currentIdx].IsFinal {
		inst.Status = "completed"
		// Check human_review_required from room.
		room := m.rooms[inst.RoomDefinitionID]
		var instPolicy instancePolicyParsed
		if len(room.InstancePolicy) > 0 {
			_ = json.Unmarshal(room.InstancePolicy, &instPolicy)
		}
		result := "approved"
		if instPolicy.HumanReviewRequired {
			result = "pending_review"
		}
		return &FinishNodeResp{
			Result:           result,
			InstanceID:       req.InstanceID,
			TaskID:           inst.TaskID,
			RoomDefinitionID: inst.RoomDefinitionID,
		}, nil
	}

	// Advance to next node.
	nextNode := wf.Steps[currentIdx+1].NodeTemplateID
	inst.CurrentNode = nextNode
	inst.CompletedNodes = append(inst.CompletedNodes, wf.Steps[currentIdx].NodeTemplateID)
	task := m.smokeTasks[inst.TaskID]
	nextContract := m.buildContract(req.InstanceID, task, nextNode, inst.WorkflowPath)

	return &FinishNodeResp{
		Result:           "next_node",
		InstanceID:       req.InstanceID,
		TaskID:           inst.TaskID,
		RoomDefinitionID: inst.RoomDefinitionID,
		NextContract:     nextContract,
	}, nil
}

func (m *deployMock) Heartbeat(_ context.Context, req HeartbeatReq) (*HeartbeatResp, error) {
	seat, ok := m.smokeSeats[req.SeatID]
	if !ok {
		return nil, ErrNotFound
	}
	return &HeartbeatResp{
		Renewed:         true,
		TTLRemaining:    seat.TTL,
		LeaseGeneration: seat.LeaseGeneration,
		InstanceID:      seat.InstanceID,
	}, nil
}

func (m *deployMock) ResumeInstance(_ context.Context, _ ResumeInstanceReq) (*ResumeInstanceResp, error) {
	return &ResumeInstanceResp{}, nil
}

// === SmokeReviewer ===

func (m *deployMock) ReviewSubmit(_ context.Context, _ ReviewSubmitReq) (*ReviewSubmitResp, error) {
	return &ReviewSubmitResp{Decision: "approved"}, nil
}

func (m *deployMock) CloseTask(_ context.Context, _ CloseTaskReq) (*CloseTaskResp, error) {
	return &CloseTaskResp{Status: "closed"}, nil
}

// === PromoteStore ===

func (m *deployMock) GetRelease(_ context.Context, releaseID string) (*ReleaseView, error) {
	r, ok := m.releases[releaseID]
	if !ok {
		return nil, ErrNotFound
	}
	return &r.ReleaseView, nil
}

func (m *deployMock) GetActiveRelease(_ context.Context, targetEnv, bundleKey string) (*ReleaseView, error) {
	for _, r := range m.releases {
		if r.TargetEnv == targetEnv && r.BundleKey == bundleKey && r.Status == "active" {
			return &r.ReleaseView, nil
		}
	}
	return nil, ErrNotFound
}

func (m *deployMock) PromoteRelease(_ context.Context, stagedReleaseID, supersededReleaseID string) error {
	if supersededReleaseID != "" {
		r, ok := m.releases[supersededReleaseID]
		if !ok {
			return ErrNotFound
		}
		r.Status = "superseded"
	}
	r, ok := m.releases[stagedReleaseID]
	if !ok {
		return ErrNotFound
	}
	r.Status = "active"
	return nil
}

func (m *deployMock) RollbackRelease(_ context.Context, p CreateReleaseParams, rolledBackReleaseID, rollbackReason string) error {
	r, ok := m.releases[rolledBackReleaseID]
	if !ok {
		return ErrNotFound
	}
	r.Status = "rolled_back"
	r.FailureReason = rollbackReason
	m.releases[p.ReleaseID] = &deployRelease{
		ReleaseView: ReleaseView{
			ReleaseID: p.ReleaseID, TargetEnv: p.TargetEnv,
			BundleID: p.BundleID, BundleKey: p.BundleKey,
			BundleVersion: p.BundleVersion, Status: p.Status,
			LifecycleAction: p.LifecycleAction, PublishProfile: p.PublishProfile,
		},
	}
	return nil
}

// === Contract builder ===

func (m *deployMock) buildContract(instanceID string, task *TaskInfo, nodeID, wfID string) *TaskContract {
	nodeReq, ok := m.nodes[nodeID]
	if !ok {
		return nil
	}
	cellReq := m.cells[nodeReq.MainCellID]

	wf := m.workflows[wfID]
	var pos int
	var isFinal bool
	for _, s := range wf.Steps {
		if s.NodeTemplateID == nodeID {
			pos = s.Position
			isFinal = s.IsFinal
			break
		}
	}

	tc := &TaskContract{
		TaskID:           task.TaskID,
		InstanceID:       instanceID,
		RoomDefinitionID: task.MatchedRoomDefinitionID,
		CurrentNode: TaskContractNode{
			NodeID:   nodeID,
			NodeType: nodeReq.NodeType,
			Position: pos,
			IsFinal:  isFinal,
		},
		Constraints: TaskContractConstr{
			OutputRequiredFields: nodeReq.OutputRequiredFields,
		},
	}
	tc.Cell = TaskContractCell{
		CellID: cellReq.CellSpecID,
		Goal:   cellReq.Goal,
	}
	return tc
}

// === Helpers ===

func bundlePath() string {
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..", "build", "seo_engine")
}

func makeDeployService(mock *deployMock, validator BundleValidator) *DeployService {
	adminSvc := NewAdminService(mock)
	publishSvc := NewPublishService(adminSvc, mock)
	smokeSvc := NewSmokeTestService(mock, mock, mock)
	promoteSvc := NewPromoteService(mock)
	return NewDeployService(validator, publishSvc, smokeSvc, promoteSvc)
}

// === Integration Tests ===

func TestDeployRoom_SeoEngine(t *testing.T) {
	mock := newDeployMock()
	validator := &mockValidator{result: &BundleValidationResult{Passed: true}}
	deploySvc := makeDeployService(mock, validator)

	result, err := deploySvc.DeployRoom(context.Background(), DeployRoomReq{
		BundleDir: bundlePath(),
		TargetEnv: "staging",
		ReleaseID: "rel-seo-001",
	})
	if err != nil {
		t.Fatalf("DeployRoom returned error: %v", err)
	}

	// Result structure checks.
	if result.ReleaseID != "rel-seo-001" {
		t.Errorf("release_id = %s, want rel-seo-001", result.ReleaseID)
	}
	if !result.Active {
		t.Errorf("active = false, want true")
	}

	// All 4 steps should be present and passed.
	if len(result.Steps) != 4 {
		t.Fatalf("got %d steps, want 4: %v", len(result.Steps), stepSummary(result.Steps))
	}
	expectedSteps := []string{"validate", "publish", "smoke", "promote"}
	for i, exp := range expectedSteps {
		s := result.Steps[i]
		if s.Step != exp {
			t.Errorf("step[%d] = %q, want %q", i, s.Step, exp)
		}
		if !s.Passed {
			t.Errorf("step %q failed: %s", s.Step, s.Detail)
		}
		if s.Skipped {
			t.Errorf("step %q unexpectedly skipped", s.Step)
		}
	}

	// Verify assets registered.
	if len(mock.cells) != 9 {
		t.Errorf("registered %d cells, want 9", len(mock.cells))
	}
	if len(mock.nodes) != 9 {
		t.Errorf("registered %d nodes, want 9", len(mock.nodes))
	}
	if len(mock.workflows) != 3 {
		t.Errorf("registered %d workflows, want 3", len(mock.workflows))
	}
	if len(mock.rooms) != 1 {
		t.Errorf("registered %d rooms, want 1", len(mock.rooms))
	}

	// Final release state.
	rel := mock.releases["rel-seo-001"]
	if rel == nil || rel.Status != "active" {
		t.Errorf("final release status = %v, want active", rel)
	}

	t.Logf("deploy ok: %s", stepSummary(result.Steps))
}

func TestDeployRoom_ValidateFailSkipsRest(t *testing.T) {
	mock := newDeployMock()
	validator := &mockValidator{
		result: &BundleValidationResult{
			Passed: false,
			Errors: []BundleValidationError{
				{CheckID: "L2-10-compatibility", Detail: "section missing"},
			},
		},
	}
	deploySvc := makeDeployService(mock, validator)

	result, err := deploySvc.DeployRoom(context.Background(), DeployRoomReq{
		BundleDir: bundlePath(),
		TargetEnv: "staging",
		ReleaseID: "rel-fail-001",
	})

	// §6.4: step failure returns both result AND error (不吞错误).
	if err == nil {
		t.Fatal("DeployRoom should return error on validate failure")
	}
	if result == nil {
		t.Fatal("DeployRoom should return result even on failure")
	}
	if !strings.Contains(err.Error(), "validate") {
		t.Errorf("error should mention failed step, got: %v", err)
	}

	if result.Active {
		t.Error("active = true, want false")
	}

	// Should have 4 steps: validate=failed, publish/smoke/promote=skipped.
	if len(result.Steps) != 4 {
		t.Fatalf("got %d steps, want 4: %v", len(result.Steps), stepSummary(result.Steps))
	}
	if result.Steps[0].Step != "validate" || result.Steps[0].Passed {
		t.Errorf("validate step: passed=%v, want false", result.Steps[0].Passed)
	}
	if result.Steps[0].Detail == "" {
		t.Error("validate step should have error detail")
	}
	for _, s := range result.Steps[1:] {
		if !s.Skipped {
			t.Errorf("step %q should be skipped", s.Step)
		}
	}

	// No assets should have been registered.
	if len(mock.cells) != 0 {
		t.Errorf("registered %d cells, want 0", len(mock.cells))
	}
}

func TestDeployRoom_SmokeFailSkipsPromote(t *testing.T) {
	mock := newDeployMock()
	validator := &mockValidator{result: &BundleValidationResult{Passed: true}}

	adminSvc := NewAdminService(mock)
	publishSvc := NewPublishService(adminSvc, mock)

	// Create a sabotaged SmokeStore that returns "built" for release status.
	sabotagedSmoke := &sabotagedSmokeStore{deployMock: mock}
	smokeSvc := NewSmokeTestService(mock, mock, sabotagedSmoke)
	promoteSvc := NewPromoteService(mock)
	deploySvc := NewDeployService(validator, publishSvc, smokeSvc, promoteSvc)

	result, err := deploySvc.DeployRoom(context.Background(), DeployRoomReq{
		BundleDir: bundlePath(),
		TargetEnv: "staging",
		ReleaseID: "rel-smoke-fail",
	})

	// §6.4: step failure returns both result AND error (不吞错误).
	if err == nil {
		t.Fatal("DeployRoom should return error on smoke failure")
	}
	if result == nil {
		t.Fatal("DeployRoom should return result even on failure")
	}
	if !strings.Contains(err.Error(), "smoke") {
		t.Errorf("error should mention failed step, got: %v", err)
	}

	if result.Active {
		t.Error("active = true, want false (smoke failed)")
	}

	// validate=passed, publish=passed, smoke=failed, promote=skipped.
	if len(result.Steps) != 4 {
		t.Fatalf("got %d steps, want 4: %v", len(result.Steps), stepSummary(result.Steps))
	}
	if !result.Steps[0].Passed {
		t.Error("validate should pass")
	}
	if !result.Steps[1].Passed {
		t.Error("publish should pass")
	}
	if result.Steps[2].Passed || result.Steps[2].Step != "smoke" {
		t.Errorf("smoke step: passed=%v step=%s, want failed smoke", result.Steps[2].Passed, result.Steps[2].Step)
	}
	if !result.Steps[3].Skipped || result.Steps[3].Step != "promote" {
		t.Errorf("promote step: skipped=%v step=%s, want skipped promote", result.Steps[3].Skipped, result.Steps[3].Step)
	}
}

// sabotagedSmokeStore wraps deployMock but reports release status as "built"
// so the smoke test rejects it.
type sabotagedSmokeStore struct {
	*deployMock
}

func (s *sabotagedSmokeStore) GetReleaseInfo(_ context.Context, releaseID string) (*SmokeRelease, error) {
	r, ok := s.releases[releaseID]
	if !ok {
		return nil, ErrNotFound
	}
	return &SmokeRelease{
		ReleaseID:      r.ReleaseID,
		BundleKey:      r.BundleKey,
		Status:         "built", // sabotage: smoke expects "staged"
		PublishProfile: r.PublishProfile,
	}, nil
}

// TestW1Validator_SeoEngine calls the real Python W1 validator on the real
// seo_engine bundle, proving the full chain: W1Validator → validate_room_bundle.py
// → bundle-validation.yaml → structured result.
func TestW1Validator_SeoEngine(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}

	_, thisFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")
	scriptPath := filepath.Join(repoRoot, "scripts", "validate_room_bundle.py")

	v := &W1Validator{ScriptPath: scriptPath}
	result, err := v.Validate(context.Background(), bundlePath())
	if err != nil {
		t.Fatalf("W1Validator.Validate error: %v", err)
	}
	if !result.Passed {
		for _, e := range result.Errors {
			t.Errorf("W1 error: %s: %s", e.CheckID, e.Detail)
		}
		t.Fatalf("W1 validation failed with %d errors", len(result.Errors))
	}
	if len(result.Errors) != 0 {
		t.Errorf("expected 0 errors, got %d", len(result.Errors))
	}
	t.Logf("W1 real validation: passed=%v, errors=%d, warnings=%d",
		result.Passed, len(result.Errors), len(result.Warnings))
}

func stepSummary(steps []DeployStepResult) string {
	var parts []string
	for _, s := range steps {
		status := "pass"
		if s.Skipped {
			status = "skip"
		} else if !s.Passed {
			status = "FAIL"
		}
		parts = append(parts, fmt.Sprintf("%s=%s", s.Step, status))
	}
	return fmt.Sprintf("[%s]", strings.Join(parts, " "))
}
