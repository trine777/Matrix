package service

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

// --- Mock SmokePlugin ---

type mockSmokePlugin struct {
	room          *RoomDefInfo
	workflows     map[string][]WorkflowStep
	nodes         map[string]*NodeInfo
	cells         map[string]*CellInfo
	agents        map[string]bool // "agentID:roomDefID" → verified
	verifiedCache map[string]bool
	tasks         map[string]*TaskInfo
	instances     map[string]*InstanceInfo
	seats         map[string]*SeatInfo
	artifacts     map[string]*ArtifactInfo // "instanceID:nodeID"

	enterRoomCalled bool
	heartbeatCalled bool
	resumeCalled    bool
}

func newMockSmokePlugin() *mockSmokePlugin {
	return &mockSmokePlugin{
		workflows:     make(map[string][]WorkflowStep),
		nodes:         make(map[string]*NodeInfo),
		cells:         make(map[string]*CellInfo),
		agents:        make(map[string]bool),
		verifiedCache: make(map[string]bool),
		tasks:         make(map[string]*TaskInfo),
		instances:     make(map[string]*InstanceInfo),
		seats:         make(map[string]*SeatInfo),
		artifacts:     make(map[string]*ArtifactInfo),
	}
}

func (m *mockSmokePlugin) RequestPlugin(_ context.Context, req RequestPluginReq) (*RequestPluginResp, error) {
	if m.room == nil {
		return nil, ErrNotFound
	}
	key := req.AgentID + ":" + req.RoomDefinitionID
	if !m.agents[key] {
		return nil, ErrUnauthorized
	}
	m.verifiedCache[key] = true
	return &RequestPluginResp{Verified: true, AgentID: req.AgentID, RoomDefinitionID: req.RoomDefinitionID}, nil
}

func (m *mockSmokePlugin) EnterRoom(_ context.Context, req EnterRoomReq) (*EnterRoomResp, error) {
	m.enterRoomCalled = true
	key := req.AgentID + ":" + req.RoomDefinitionID
	if !m.verifiedCache[key] {
		return nil, ErrUnauthorized
	}
	task, ok := m.tasks[req.TaskID]
	if !ok {
		return nil, ErrNotFound
	}
	if task.Status != "accepted" {
		return nil, ErrConflict
	}

	// Get first workflow + node.
	var wfID string
	var paths []WorkflowPathRef
	_ = json.Unmarshal(m.room.WorkflowPaths, &paths)
	if len(paths) > 0 {
		wfID = paths[0].WorkflowTemplateID
	}
	steps := m.workflows[wfID]
	if len(steps) == 0 {
		return nil, fmt.Errorf("no workflow steps")
	}
	firstNode := steps[0].NodeTemplateID

	instID := req.EnterRoomRequestID + "-inst"
	seatID := req.EnterRoomRequestID + "-seat"

	m.instances[instID] = &InstanceInfo{
		InstanceID:       instID,
		RoomDefinitionID: req.RoomDefinitionID,
		TaskID:           req.TaskID,
		WorkflowPath:     wfID,
		CurrentNode:      firstNode,
		Status:           "running",
	}
	m.seats[seatID] = &SeatInfo{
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

func (m *mockSmokePlugin) GetContract(_ context.Context, instanceID string) (*TaskContract, error) {
	inst, ok := m.instances[instanceID]
	if !ok {
		return nil, ErrNotFound
	}
	task := m.tasks[inst.TaskID]
	return m.buildContract(instanceID, task, inst.CurrentNode, inst.WorkflowPath), nil
}

func (m *mockSmokePlugin) SubmitArtifact(_ context.Context, req SubmitArtifactReq) (*SubmitArtifactResp, error) {
	inst, ok := m.instances[req.InstanceID]
	if !ok {
		return nil, ErrNotFound
	}
	artID := req.SubmitRequestID + "-art"
	m.artifacts[req.InstanceID+":"+req.NodeID] = &ArtifactInfo{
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

func (m *mockSmokePlugin) FinishNode(_ context.Context, req FinishNodeReq) (*FinishNodeResp, error) {
	inst, ok := m.instances[req.InstanceID]
	if !ok {
		return nil, ErrNotFound
	}

	// Check artifact exists.
	art := m.artifacts[req.InstanceID+":"+inst.CurrentNode]
	if art == nil {
		return nil, &ValidationError{Field: "artifact", Message: "no artifact"}
	}

	// Check quality gate.
	node := m.nodes[inst.CurrentNode]
	if node != nil {
		passed, reasons := runStructureGate(art, node.OutputRequiredFields)
		if !passed {
			return &FinishNodeResp{
				Result:         "failed",
				InstanceID:     req.InstanceID,
				TaskID:         inst.TaskID,
				FailureReasons: reasons,
			}, nil
		}
	}

	// Find next step.
	steps := m.workflows[inst.WorkflowPath]
	var currentIdx int
	for i, s := range steps {
		if s.NodeTemplateID == inst.CurrentNode {
			currentIdx = i
			break
		}
	}

	if steps[currentIdx].IsFinal {
		// Workflow complete.
		inst.Status = "completed"
		// Check if human review required.
		var instPolicy instancePolicyParsed
		if m.room != nil && len(m.room.InstancePolicy) > 0 {
			_ = json.Unmarshal(m.room.InstancePolicy, &instPolicy)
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
	nextNode := steps[currentIdx+1].NodeTemplateID
	inst.CurrentNode = nextNode
	inst.CompletedNodes = append(inst.CompletedNodes, steps[currentIdx].NodeTemplateID)

	nextContract := m.buildContract(req.InstanceID, m.tasks[inst.TaskID], nextNode, inst.WorkflowPath)

	return &FinishNodeResp{
		Result:           "next_node",
		InstanceID:       req.InstanceID,
		TaskID:           inst.TaskID,
		RoomDefinitionID: inst.RoomDefinitionID,
		NextContract:     nextContract,
	}, nil
}

func (m *mockSmokePlugin) Heartbeat(_ context.Context, req HeartbeatReq) (*HeartbeatResp, error) {
	m.heartbeatCalled = true
	seat, ok := m.seats[req.SeatID]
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

func (m *mockSmokePlugin) ResumeInstance(_ context.Context, _ ResumeInstanceReq) (*ResumeInstanceResp, error) {
	m.resumeCalled = true
	return &ResumeInstanceResp{}, nil
}

func (m *mockSmokePlugin) buildContract(instanceID string, task *TaskInfo, nodeID, wfID string) *TaskContract {
	node := m.nodes[nodeID]
	if node == nil {
		return nil
	}
	cell := m.cells[node.MainCellID]

	steps := m.workflows[wfID]
	var pos int
	var isFinal bool
	for _, s := range steps {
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
			NodeType: node.NodeType,
			Position: pos,
			IsFinal:  isFinal,
		},
		Constraints: TaskContractConstr{
			OutputRequiredFields: node.OutputRequiredFields,
		},
	}
	if cell != nil {
		tc.Cell = TaskContractCell{
			CellID: cell.CellSpecID,
			Goal:   cell.Goal,
		}
	}
	return tc
}

// --- Mock SmokeReviewer ---

type mockSmokeReviewer struct {
	reviewSubmitted bool
	taskClosed      bool
}

func (m *mockSmokeReviewer) ReviewSubmit(_ context.Context, _ ReviewSubmitReq) (*ReviewSubmitResp, error) {
	m.reviewSubmitted = true
	return &ReviewSubmitResp{Decision: "approved"}, nil
}

func (m *mockSmokeReviewer) CloseTask(_ context.Context, _ CloseTaskReq) (*CloseTaskResp, error) {
	m.taskClosed = true
	return &CloseTaskResp{Status: "closed"}, nil
}

// --- Mock SmokeStore ---

type mockSmokeStore struct {
	releases map[string]*SmokeRelease
	statuses map[string]string
	tasks    map[string]bool
	agents   map[string]bool // shared reference with plugin mock

	// Reference to plugin mock for task/agent injection.
	pluginMock *mockSmokePlugin
}

func newMockSmokeStore(pm *mockSmokePlugin) *mockSmokeStore {
	return &mockSmokeStore{
		releases:   make(map[string]*SmokeRelease),
		statuses:   make(map[string]string),
		tasks:      make(map[string]bool),
		agents:     make(map[string]bool),
		pluginMock: pm,
	}
}

func (m *mockSmokeStore) GetReleaseInfo(_ context.Context, releaseID string) (*SmokeRelease, error) {
	rel, ok := m.releases[releaseID]
	if !ok {
		return nil, ErrNotFound
	}
	return rel, nil
}

func (m *mockSmokeStore) UpdateReleaseStatus(_ context.Context, releaseID, status, _ string) error {
	m.statuses[releaseID] = status
	return nil
}

func (m *mockSmokeStore) CreateSmokeTask(_ context.Context, p CreateSmokeTaskParams) error {
	m.tasks[p.TaskID] = true
	// Inject task into plugin mock so EnterRoom can find it.
	m.pluginMock.tasks[p.TaskID] = &TaskInfo{
		TaskID:                  p.TaskID,
		TaskType:                p.TaskType,
		RequesterID:             p.RequesterID,
		Status:                  p.Status,
		MatchedRoomDefinitionID: p.MatchedRoomDefinitionID,
		InputPayload:            p.InputPayload,
	}
	return nil
}

func (m *mockSmokeStore) RegisterSmokeAgent(_ context.Context, agentID, roomDefID, _ string) error {
	key := agentID + ":" + roomDefID
	m.agents[key] = true
	m.pluginMock.agents[key] = true
	return nil
}

func (m *mockSmokeStore) DeleteSmokeResources(_ context.Context, _ string) error {
	return nil
}

// --- Test setup helpers ---

func setupSmokeRoom(pm *mockSmokePlugin, humanReview bool) {
	reviewJSON := `false`
	if humanReview {
		reviewJSON = `true`
	}
	pm.room = &RoomDefInfo{
		RoomDefinitionID:  "room-smoke",
		RoomKey:           "smoke-room",
		Status:            "stable",
		AcceptedTaskTypes: []string{"smoke_test"},
		WorkflowPaths:     json.RawMessage(`[{"workflow_template_id":"wf-smoke"}]`),
		SeatPolicy:        json.RawMessage(`{"max_seats":1,"ttl":300,"grace_period":30}`),
		InstancePolicy:    json.RawMessage(fmt.Sprintf(`{"human_review_required":%s,"max_retries":3}`, reviewJSON)),
		DispatchRules:     json.RawMessage(`[]`),
	}
	pm.workflows["wf-smoke"] = []WorkflowStep{
		{Position: 0, NodeTemplateID: "nt-smoke-1", IsFinal: false},
		{Position: 1, NodeTemplateID: "nt-smoke-2", IsFinal: true},
	}
	pm.nodes["nt-smoke-1"] = &NodeInfo{
		NodeTemplateID:       "nt-smoke-1",
		Name:                 "Smoke Node 1",
		NodeType:             "production",
		MainCellID:           "cell-smoke",
		OutputRequiredFields: []string{"result"},
	}
	pm.nodes["nt-smoke-2"] = &NodeInfo{
		NodeTemplateID:       "nt-smoke-2",
		Name:                 "Smoke Node 2",
		NodeType:             "production",
		MainCellID:           "cell-smoke",
		OutputRequiredFields: []string{"output"},
	}
	pm.cells["cell-smoke"] = &CellInfo{
		CellSpecID:     "cell-smoke",
		Goal:           "smoke test",
		InputSchema:    json.RawMessage(`{}`),
		OutputSchema:   json.RawMessage(`{}`),
		Plan:           json.RawMessage(`{}`),
		RetryPolicy:    json.RawMessage(`{"max_retries":3}`),
		ExitConditions: json.RawMessage(`{}`),
	}
}

// --- Tests ---

func TestSmokeTest_ContentProfile(t *testing.T) {
	pm := newMockSmokePlugin()
	setupSmokeRoom(pm, false)

	rv := &mockSmokeReviewer{}
	st := newMockSmokeStore(pm)
	st.releases["rel-1"] = &SmokeRelease{
		ReleaseID:      "rel-1",
		BundleKey:      "test",
		Status:         "staged",
		PublishProfile: "content_room_profile",
	}

	svc := NewSmokeTestService(pm, rv, st)
	result, err := svc.RunSmokeTest(context.Background(), SmokeTestReq{
		ReleaseID:        "rel-1",
		RoomDefinitionID: "room-smoke",
		TaskType:         "smoke_test",
	})
	if err != nil {
		t.Fatalf("RunSmokeTest: %v", err)
	}
	if !result.Passed {
		for _, s := range result.Steps {
			if !s.Passed {
				t.Errorf("step %q failed: %s", s.Name, s.Detail)
			}
		}
		t.Fatalf("smoke test failed")
	}

	// Verify all expected steps were called.
	expectedSteps := []string{
		"request-plugin", "enter-room", "get-contract",
		"submit-artifact:node-1(nt-smoke-1)", "finish-node:node-1(nt-smoke-1)",
		"submit-artifact:node-2(nt-smoke-2)", "finish-node:node-2(nt-smoke-2)",
	}
	if len(result.Steps) != len(expectedSteps) {
		t.Fatalf("got %d steps, want %d: %v", len(result.Steps), len(expectedSteps), stepNames(result.Steps))
	}
	for i, exp := range expectedSteps {
		if result.Steps[i].Name != exp {
			t.Errorf("step[%d] = %q, want %q", i, result.Steps[i].Name, exp)
		}
	}

	// Release status should NOT be updated (stays staged).
	if _, changed := st.statuses["rel-1"]; changed {
		t.Errorf("release status changed to %q, expected no change", st.statuses["rel-1"])
	}
}

func TestSmokeTest_ReviewProfile(t *testing.T) {
	pm := newMockSmokePlugin()
	setupSmokeRoom(pm, true) // human review required

	rv := &mockSmokeReviewer{}
	st := newMockSmokeStore(pm)
	st.releases["rel-2"] = &SmokeRelease{
		ReleaseID:      "rel-2",
		BundleKey:      "test",
		Status:         "staged",
		PublishProfile: "review_room_profile",
	}

	svc := NewSmokeTestService(pm, rv, st)
	result, err := svc.RunSmokeTest(context.Background(), SmokeTestReq{
		ReleaseID:        "rel-2",
		RoomDefinitionID: "room-smoke",
		TaskType:         "smoke_test",
		PublishProfile:   "review_room_profile",
	})
	if err != nil {
		t.Fatalf("RunSmokeTest: %v", err)
	}
	if !result.Passed {
		for _, s := range result.Steps {
			if !s.Passed {
				t.Errorf("step %q failed: %s", s.Name, s.Detail)
			}
		}
		t.Fatalf("smoke test failed")
	}

	if !rv.reviewSubmitted {
		t.Error("review-submit was not called")
	}
	if !rv.taskClosed {
		t.Error("close-task was not called")
	}
}

func TestSmokeTest_ResumableProfile(t *testing.T) {
	pm := newMockSmokePlugin()
	setupSmokeRoom(pm, false)

	rv := &mockSmokeReviewer{}
	st := newMockSmokeStore(pm)
	st.releases["rel-3"] = &SmokeRelease{
		ReleaseID:      "rel-3",
		BundleKey:      "test",
		Status:         "staged",
		PublishProfile: "resumable_room_profile",
	}

	svc := NewSmokeTestService(pm, rv, st)
	result, err := svc.RunSmokeTest(context.Background(), SmokeTestReq{
		ReleaseID:        "rel-3",
		RoomDefinitionID: "room-smoke",
		TaskType:         "smoke_test",
		PublishProfile:   "resumable_room_profile",
	})
	if err != nil {
		t.Fatalf("RunSmokeTest: %v", err)
	}
	if !result.Passed {
		for _, s := range result.Steps {
			if !s.Passed {
				t.Errorf("step %q failed: %s", s.Name, s.Detail)
			}
		}
		t.Fatalf("smoke test failed")
	}

	if !pm.heartbeatCalled {
		t.Error("heartbeat was not called")
	}
}

func TestSmokeTest_FailUpdatesRelease(t *testing.T) {
	pm := newMockSmokePlugin()
	// Don't setup room — request-plugin will fail with ErrNotFound.

	rv := &mockSmokeReviewer{}
	st := newMockSmokeStore(pm)
	st.releases["rel-4"] = &SmokeRelease{
		ReleaseID: "rel-4",
		Status:    "staged",
	}

	svc := NewSmokeTestService(pm, rv, st)
	result, err := svc.RunSmokeTest(context.Background(), SmokeTestReq{
		ReleaseID:        "rel-4",
		RoomDefinitionID: "room-missing",
		TaskType:         "smoke_test",
	})
	if err != nil {
		t.Fatalf("RunSmokeTest: %v", err)
	}
	if result.Passed {
		t.Fatal("expected failure")
	}

	// Verify release status updated to smoke_failed.
	if st.statuses["rel-4"] != "smoke_failed" {
		t.Errorf("release status = %q, want smoke_failed", st.statuses["rel-4"])
	}
}

func TestSmokeTest_NotStagedRejects(t *testing.T) {
	pm := newMockSmokePlugin()
	rv := &mockSmokeReviewer{}
	st := newMockSmokeStore(pm)
	st.releases["rel-5"] = &SmokeRelease{
		ReleaseID: "rel-5",
		Status:    "built", // not staged
	}

	svc := NewSmokeTestService(pm, rv, st)
	_, err := svc.RunSmokeTest(context.Background(), SmokeTestReq{
		ReleaseID:        "rel-5",
		RoomDefinitionID: "room-smoke",
		TaskType:         "smoke_test",
	})
	if err == nil {
		t.Fatal("expected error for non-staged release")
	}
}

func stepNames(steps []SmokeStep) []string {
	names := make([]string, len(steps))
	for i, s := range steps {
		names[i] = s.Name
	}
	return names
}
