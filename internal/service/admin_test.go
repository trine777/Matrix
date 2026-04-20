package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// --- Mock Store ---

type mockStore struct {
	skills    map[string]bool
	cells     map[string]bool
	nodes     map[string]bool
	workflows map[string]bool
	rooms     map[string]bool

	tasks         map[string]*TaskSummary
	taskDetails   map[string]*TaskDetail
	roomTaskTypes map[string][]string // roomDefID → accepted_task_types

	createErr error // injectable error

	lastAuth []AuthEntry
	lastACL  []ReviewACLEntry
}

func newMockStore() *mockStore {
	return &mockStore{
		skills:    make(map[string]bool),
		cells:     make(map[string]bool),
		nodes:     make(map[string]bool),
		workflows: make(map[string]bool),
		rooms:     make(map[string]bool),
	}
}

func (m *mockStore) SkillExists(_ context.Context, id string) error {
	if !m.skills[id] {
		return ErrNotFound
	}
	return nil
}

func (m *mockStore) CellExists(_ context.Context, id string) error {
	if !m.cells[id] {
		return ErrNotFound
	}
	return nil
}

func (m *mockStore) NodeTemplateExists(_ context.Context, id string) error {
	if !m.nodes[id] {
		return ErrNotFound
	}
	return nil
}

func (m *mockStore) WorkflowExists(_ context.Context, id string) error {
	if !m.workflows[id] {
		return ErrNotFound
	}
	return nil
}

func (m *mockStore) RoomExists(_ context.Context, id string) error {
	if !m.rooms[id] {
		return ErrNotFound
	}
	return nil
}

func (m *mockStore) CreateSkill(_ context.Context, req RegisterSkillReq) error {
	if m.createErr != nil {
		return m.createErr
	}
	if m.skills[req.SkillSpecID] {
		return ErrAlreadyExists
	}
	m.skills[req.SkillSpecID] = true
	return nil
}

func (m *mockStore) CreateCell(_ context.Context, req RegisterCellReq) error {
	if m.createErr != nil {
		return m.createErr
	}
	if m.cells[req.CellSpecID] {
		return ErrAlreadyExists
	}
	m.cells[req.CellSpecID] = true
	return nil
}

func (m *mockStore) CreateNodeTemplate(_ context.Context, req RegisterNodeTemplateReq) error {
	if m.createErr != nil {
		return m.createErr
	}
	if m.nodes[req.NodeTemplateID] {
		return ErrAlreadyExists
	}
	m.nodes[req.NodeTemplateID] = true
	return nil
}

func (m *mockStore) CreateWorkflow(_ context.Context, req RegisterWorkflowReq) error {
	if m.createErr != nil {
		return m.createErr
	}
	if m.workflows[req.WorkflowTemplateID] {
		return ErrAlreadyExists
	}
	m.workflows[req.WorkflowTemplateID] = true
	return nil
}

func (m *mockStore) RegisterRoom(_ context.Context, req RegisterRoomReq, auth []AuthEntry, acl []ReviewACLEntry) error {
	if m.createErr != nil {
		return m.createErr
	}
	if m.rooms[req.RoomDefinitionID] {
		return ErrAlreadyExists
	}
	m.rooms[req.RoomDefinitionID] = true
	m.lastAuth = auth
	m.lastACL = acl
	return nil
}

// --- Task lifecycle mock support ---

func (m *mockStore) CreateTask(_ context.Context, req CreateTaskReq) error {
	if m.createErr != nil {
		return m.createErr
	}
	if m.tasks == nil {
		m.tasks = make(map[string]*TaskSummary)
	}
	// Check idempotency_key conflict (simulates ON CONFLICT DO NOTHING).
	for _, t := range m.tasks {
		if t.IdempotencyKey == req.IdempotencyKey {
			return ErrAlreadyExists
		}
	}
	// Check task_id PK conflict (distinct from idempotency_key replay).
	if _, ok := m.tasks[req.TaskID]; ok {
		return ErrTaskIDConflict
	}
	m.tasks[req.TaskID] = &TaskSummary{
		TaskID:           req.TaskID,
		TaskType:         req.TaskType,
		Status:           "created",
		IdempotencyKey:   req.IdempotencyKey,
		RequesterID:      req.RequesterID,
		IntentHint:       req.IntentHint,
		RequestedRoomKey: req.RequestedRoomKey,
		InputPayload:     req.InputPayload,
		Executor:         req.Executor,
		ExecutorMode:     req.ExecutorMode,
	}
	return nil
}

func (m *mockStore) GetTask(_ context.Context, taskID string) (*TaskSummary, error) {
	if m.tasks != nil {
		if t, ok := m.tasks[taskID]; ok {
			return t, nil
		}
	}
	return nil, ErrNotFound
}

func (m *mockStore) GetTaskByIdempotencyKey(_ context.Context, key string) (*TaskSummary, error) {
	if m.tasks != nil {
		for _, t := range m.tasks {
			if t.IdempotencyKey == key {
				return t, nil
			}
		}
	}
	return nil, ErrNotFound
}

func (m *mockStore) GetRoomAcceptedTaskTypes(_ context.Context, roomDefID string) ([]string, error) {
	if m.roomTaskTypes != nil {
		if types, ok := m.roomTaskTypes[roomDefID]; ok {
			return types, nil
		}
	}
	return nil, ErrNotFound
}

func (m *mockStore) AcceptTask(_ context.Context, taskID, roomDefID string) error {
	if m.tasks != nil {
		if t, ok := m.tasks[taskID]; ok {
			// Mirror real store: status guard inside "transaction".
			if t.Status != "created" {
				return ErrConflict
			}
			t.Status = "accepted"
			t.MatchedRoomDefinitionID = roomDefID
			return nil
		}
	}
	return ErrNotFound
}

func (m *mockStore) ResetTask(_ context.Context, params ResetTaskParams) (*ResetTaskResult, error) {
	if m.tasks != nil {
		if t, ok := m.tasks[params.TaskID]; ok {
			if t.Status != "failed" && t.Status != "in_progress" {
				return nil, ErrConflict
			}
			prev := t.Status
			t.Status = "accepted"
			return &ResetTaskResult{PreviousStatus: prev, InstancesCleaned: 0, SeatsReleased: 0}, nil
		}
	}
	return nil, ErrNotFound
}

func (m *mockStore) ListRooms(_ context.Context, _, _ int) ([]RoomSummary, error) {
	return nil, nil
}
func (m *mockStore) ListTasks(_ context.Context, _ string, _, _ int) ([]TaskListItem, error) {
	return nil, nil
}
func (m *mockStore) ListTasksByExecutor(_ context.Context, executor, status string, _, _ int) ([]TaskListItem, error) {
	var out []TaskListItem
	for _, t := range m.tasks {
		if t == nil {
			continue
		}
		// simulate SQL: executor matches OR is NULL/any
		if t.Executor != "" && t.Executor != "any" && t.Executor != executor {
			continue
		}
		if status != "" && t.Status != status {
			continue
		}
		out = append(out, TaskListItem{
			TaskID:       t.TaskID,
			TaskType:     t.TaskType,
			Status:       t.Status,
			Executor:     t.Executor,
			ExecutorMode: t.ExecutorMode,
		})
	}
	return out, nil
}
func (m *mockStore) GetTaskDetail(_ context.Context, taskID string) (*TaskDetail, error) {
	if m.taskDetails != nil {
		if d, ok := m.taskDetails[taskID]; ok {
			return d, nil
		}
	}
	return nil, ErrNotFound
}
func (m *mockStore) UpdateRoom(_ context.Context, _ UpdateRoomParams) error { return nil }

// --- Helpers ---

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func assertValidationErr(t *testing.T, err error, field string) {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got: %v", err)
	}
	if ve.Field != field {
		t.Fatalf("expected field %q, got %q (msg: %s)", field, ve.Field, ve.Message)
	}
}

// ============================================================
// Skill Tests
// ============================================================

func TestRegisterSkill_Happy(t *testing.T) {
	store := newMockStore()
	svc := NewAdminService(store)

	err := svc.RegisterSkill(context.Background(), RegisterSkillReq{
		SkillSpecID: "sk-1", SkillKey: "translate", Version: 1, Name: "Translate",
		Skeleton: raw(`{}`), Expression: raw(`{}`), Constraints: raw(`{}`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !store.skills["sk-1"] {
		t.Fatal("skill not persisted")
	}
}

func TestRegisterSkill_DuplicateID(t *testing.T) {
	store := newMockStore()
	store.skills["sk-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterSkill(context.Background(), RegisterSkillReq{
		SkillSpecID: "sk-1", SkillKey: "translate", Version: 1, Name: "Translate",
		Skeleton: raw(`{}`), Expression: raw(`{}`), Constraints: raw(`{}`),
	})
	if !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got: %v", err)
	}
}

func TestRegisterSkill_MissingFields(t *testing.T) {
	svc := NewAdminService(newMockStore())
	cases := []struct {
		name  string
		req   RegisterSkillReq
		field string
	}{
		{"no id", RegisterSkillReq{SkillKey: "k", Version: 1, Name: "n"}, "skill_spec_id"},
		{"no key", RegisterSkillReq{SkillSpecID: "s", Version: 1, Name: "n"}, "skill_key"},
		{"bad version", RegisterSkillReq{SkillSpecID: "s", SkillKey: "k", Version: 0, Name: "n"}, "version"},
		{"no name", RegisterSkillReq{SkillSpecID: "s", SkillKey: "k", Version: 1}, "name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertValidationErr(t, svc.RegisterSkill(context.Background(), tc.req), tc.field)
		})
	}
}

func TestRegisterSkill_SupersedesNotFound(t *testing.T) {
	svc := NewAdminService(newMockStore())
	err := svc.RegisterSkill(context.Background(), RegisterSkillReq{
		SkillSpecID: "sk-2", SkillKey: "k", Version: 2, Name: "n",
		SupersedesID: "sk-1",
		Skeleton: raw(`{}`), Expression: raw(`{}`), Constraints: raw(`{}`),
	})
	assertValidationErr(t, err, "supersedes_id")
}

// ============================================================
// Cell Tests
// ============================================================

func TestRegisterCell_Happy(t *testing.T) {
	store := newMockStore()
	store.skills["sk-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterCell(context.Background(), RegisterCellReq{
		CellSpecID: "cell-1", CellKey: "translate-cell", Version: 1, Goal: "translate text",
		SkillRefs:      []string{"sk-1"},
		InputSchema:    raw(`{}`), OutputSchema: raw(`{}`),
		Plan:           raw(`{}`), RetryPolicy: raw(`{}`), ExitConditions: raw(`{}`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegisterCell_SkillRefNotFound(t *testing.T) {
	svc := NewAdminService(newMockStore())
	err := svc.RegisterCell(context.Background(), RegisterCellReq{
		CellSpecID: "cell-1", CellKey: "k", Version: 1, Goal: "g",
		SkillRefs:      []string{"nonexistent"},
		InputSchema:    raw(`{}`), OutputSchema: raw(`{}`),
		Plan:           raw(`{}`), RetryPolicy: raw(`{}`), ExitConditions: raw(`{}`),
	})
	assertValidationErr(t, err, "skill_refs")
}

func TestRegisterCell_DuplicateID(t *testing.T) {
	store := newMockStore()
	store.cells["cell-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterCell(context.Background(), RegisterCellReq{
		CellSpecID: "cell-1", CellKey: "k", Version: 1, Goal: "g",
		InputSchema: raw(`{}`), OutputSchema: raw(`{}`),
		Plan: raw(`{}`), RetryPolicy: raw(`{}`), ExitConditions: raw(`{}`),
	})
	if !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got: %v", err)
	}
}

// ============================================================
// NodeTemplate Tests
// ============================================================

func TestRegisterNodeTemplate_Happy(t *testing.T) {
	store := newMockStore()
	store.cells["cell-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterNodeTemplate(context.Background(), RegisterNodeTemplateReq{
		NodeTemplateID: "nt-1", NodeKey: "node-k", Version: 1, Name: "Node",
		NodeType: "production", MainCellID: "cell-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegisterNodeTemplate_MainCellNotFound(t *testing.T) {
	svc := NewAdminService(newMockStore())
	err := svc.RegisterNodeTemplate(context.Background(), RegisterNodeTemplateReq{
		NodeTemplateID: "nt-1", NodeKey: "k", Version: 1, Name: "n",
		NodeType: "production", MainCellID: "nonexistent",
	})
	assertValidationErr(t, err, "main_cell_id")
}

func TestRegisterNodeTemplate_FallbackCellNotFound(t *testing.T) {
	store := newMockStore()
	store.cells["cell-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterNodeTemplate(context.Background(), RegisterNodeTemplateReq{
		NodeTemplateID: "nt-1", NodeKey: "k", Version: 1, Name: "n",
		NodeType: "production", MainCellID: "cell-1", FallbackCellID: "nonexistent",
	})
	assertValidationErr(t, err, "fallback_cell_id")
}

func TestRegisterNodeTemplate_InvalidNodeType(t *testing.T) {
	store := newMockStore()
	store.cells["cell-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterNodeTemplate(context.Background(), RegisterNodeTemplateReq{
		NodeTemplateID: "nt-1", NodeKey: "k", Version: 1, Name: "n",
		NodeType: "unknown", MainCellID: "cell-1",
	})
	assertValidationErr(t, err, "node_type")
}

// ============================================================
// Workflow Tests
// ============================================================

func TestRegisterWorkflow_Happy(t *testing.T) {
	store := newMockStore()
	store.nodes["n-1"] = true
	store.nodes["n-2"] = true
	svc := NewAdminService(store)

	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "default", Version: 1, Name: "Default",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "n-1", IsFinal: false},
			{Position: 1, NodeTemplateID: "n-2", IsFinal: true},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegisterWorkflow_NoSteps(t *testing.T) {
	svc := NewAdminService(newMockStore())
	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "k", Version: 1, Name: "n",
		Steps: nil,
	})
	assertValidationErr(t, err, "steps")
}

func TestRegisterWorkflow_NoFinal(t *testing.T) {
	store := newMockStore()
	store.nodes["n-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "k", Version: 1, Name: "n",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "n-1", IsFinal: false},
		},
	})
	assertValidationErr(t, err, "steps")
}

func TestRegisterWorkflow_MultipleFinal(t *testing.T) {
	store := newMockStore()
	store.nodes["n-1"] = true
	store.nodes["n-2"] = true
	svc := NewAdminService(store)

	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "k", Version: 1, Name: "n",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "n-1", IsFinal: true},
			{Position: 1, NodeTemplateID: "n-2", IsFinal: true},
		},
	})
	assertValidationErr(t, err, "steps")
}

func TestRegisterWorkflow_FinalNotLast(t *testing.T) {
	store := newMockStore()
	store.nodes["n-1"] = true
	store.nodes["n-2"] = true
	svc := NewAdminService(store)

	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "k", Version: 1, Name: "n",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "n-1", IsFinal: true},
			{Position: 1, NodeTemplateID: "n-2", IsFinal: false},
		},
	})
	assertValidationErr(t, err, "steps")
}

func TestRegisterWorkflow_DuplicatePosition(t *testing.T) {
	store := newMockStore()
	store.nodes["n-1"] = true
	store.nodes["n-2"] = true
	svc := NewAdminService(store)

	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "k", Version: 1, Name: "n",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "n-1", IsFinal: false},
			{Position: 0, NodeTemplateID: "n-2", IsFinal: true},
		},
	})
	assertValidationErr(t, err, "steps")
}

func TestRegisterWorkflow_NonSequentialPositions(t *testing.T) {
	store := newMockStore()
	store.nodes["n-1"] = true
	store.nodes["n-2"] = true
	svc := NewAdminService(store)

	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "k", Version: 1, Name: "n",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "n-1", IsFinal: false},
			{Position: 5, NodeTemplateID: "n-2", IsFinal: true},
		},
	})
	assertValidationErr(t, err, "steps")
}

func TestRegisterWorkflow_NodeRefNotFound(t *testing.T) {
	store := newMockStore()
	store.nodes["n-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "k", Version: 1, Name: "n",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "n-1", IsFinal: false},
			{Position: 1, NodeTemplateID: "nonexistent", IsFinal: true},
		},
	})
	assertValidationErr(t, err, "steps")
}

func TestRegisterWorkflow_DuplicateID(t *testing.T) {
	store := newMockStore()
	store.nodes["n-1"] = true
	store.workflows["wf-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "k", Version: 1, Name: "n",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "n-1", IsFinal: true},
		},
	})
	if !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got: %v", err)
	}
}

// ============================================================
// Room Tests
// ============================================================

func TestRegisterRoom_Happy_AutoWriteACL(t *testing.T) {
	store := newMockStore()
	store.workflows["wf-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterRoom(context.Background(), RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "translate-room",
		Version:           1,
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     raw(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        raw(`{"max_seats":1}`),
		InstancePolicy:    raw(`{"human_review_required":true}`),
		ReviewPolicy:      raw(`{"allowed_reviewers":["rev-1","rev-2"]}`),
		AuthorizedAgents: []AuthorizedAgentReq{
			{AgentID: "agent-1", CredentialHash: "hash1"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(store.lastACL) != 2 {
		t.Fatalf("expected 2 ACL entries, got %d", len(store.lastACL))
	}
	if store.lastACL[0].ReviewerID != "rev-1" || store.lastACL[1].ReviewerID != "rev-2" {
		t.Fatalf("unexpected ACL: %+v", store.lastACL)
	}

	if len(store.lastAuth) != 1 {
		t.Fatalf("expected 1 auth entry, got %d", len(store.lastAuth))
	}
	if store.lastAuth[0].AgentID != "agent-1" {
		t.Fatalf("expected agent-1, got %s", store.lastAuth[0].AgentID)
	}
}

func TestRegisterRoom_NoHumanReview_NoReviewersOK(t *testing.T) {
	store := newMockStore()
	store.workflows["wf-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterRoom(context.Background(), RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "auto-room",
		Version:           1,
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     raw(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        raw(`{"max_seats":1}`),
		InstancePolicy:    raw(`{"human_review_required":false}`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegisterRoom_HumanReviewNoReviewers(t *testing.T) {
	store := newMockStore()
	store.workflows["wf-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterRoom(context.Background(), RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "room",
		Version:           1,
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     raw(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        raw(`{"max_seats":1}`),
		InstancePolicy:    raw(`{"human_review_required":true}`),
	})
	assertValidationErr(t, err, "review_policy")
}

func TestRegisterRoom_HumanReviewEmptyReviewers(t *testing.T) {
	store := newMockStore()
	store.workflows["wf-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterRoom(context.Background(), RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "room",
		Version:           1,
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     raw(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        raw(`{"max_seats":1}`),
		InstancePolicy:    raw(`{"human_review_required":true}`),
		ReviewPolicy:      raw(`{"allowed_reviewers":[]}`),
	})
	assertValidationErr(t, err, "review_policy")
}

func TestRegisterRoom_WorkflowRefNotFound(t *testing.T) {
	svc := NewAdminService(newMockStore())
	err := svc.RegisterRoom(context.Background(), RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "room",
		Version:           1,
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     raw(`[{"workflow_template_id":"nonexistent"}]`),
		SeatPolicy:        raw(`{"max_seats":1}`),
		InstancePolicy:    raw(`{}`),
	})
	assertValidationErr(t, err, "workflow_paths")
}

func TestRegisterRoom_DuplicateID(t *testing.T) {
	store := newMockStore()
	store.workflows["wf-1"] = true
	store.rooms["room-1"] = true
	svc := NewAdminService(store)

	err := svc.RegisterRoom(context.Background(), RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "room",
		Version:           1,
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     raw(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        raw(`{"max_seats":1}`),
		InstancePolicy:    raw(`{}`),
	})
	if !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got: %v", err)
	}
}

func TestRegisterRoom_MissingFields(t *testing.T) {
	svc := NewAdminService(newMockStore())
	cases := []struct {
		name  string
		req   RegisterRoomReq
		field string
	}{
		{"no id", RegisterRoomReq{RoomKey: "k", Version: 1, AcceptedTaskTypes: []string{"t"},
			WorkflowPaths: raw(`[{"workflow_template_id":"wf"}]`)}, "room_definition_id"},
		{"no key", RegisterRoomReq{RoomDefinitionID: "r", Version: 1, AcceptedTaskTypes: []string{"t"},
			WorkflowPaths: raw(`[{"workflow_template_id":"wf"}]`)}, "room_key"},
		{"bad version", RegisterRoomReq{RoomDefinitionID: "r", RoomKey: "k", Version: 0,
			AcceptedTaskTypes: []string{"t"}, WorkflowPaths: raw(`[{"workflow_template_id":"wf"}]`)}, "version"},
		{"no task types", RegisterRoomReq{RoomDefinitionID: "r", RoomKey: "k", Version: 1,
			WorkflowPaths: raw(`[{"workflow_template_id":"wf"}]`)}, "accepted_task_types"},
		{"no workflow_paths", RegisterRoomReq{RoomDefinitionID: "r", RoomKey: "k", Version: 1,
			AcceptedTaskTypes: []string{"t"}}, "workflow_paths"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertValidationErr(t, svc.RegisterRoom(context.Background(), tc.req), tc.field)
		})
	}
}

// ============================================================
// Full Registration Chain: skill → cell → node → workflow → room
// ============================================================

func TestFullRegistrationChain(t *testing.T) {
	store := newMockStore()
	svc := NewAdminService(store)
	ctx := context.Background()

	// 1. Register skill
	if err := svc.RegisterSkill(ctx, RegisterSkillReq{
		SkillSpecID: "sk-1", SkillKey: "translate", Version: 1, Name: "Translate",
		Skeleton: raw(`{}`), Expression: raw(`{}`), Constraints: raw(`{}`),
	}); err != nil {
		t.Fatalf("register skill: %v", err)
	}

	// 2. Register cell referencing skill
	if err := svc.RegisterCell(ctx, RegisterCellReq{
		CellSpecID: "cell-1", CellKey: "translate-cell", Version: 1, Goal: "translate",
		SkillRefs:      []string{"sk-1"},
		InputSchema:    raw(`{}`), OutputSchema: raw(`{}`),
		Plan:           raw(`{}`), RetryPolicy: raw(`{}`), ExitConditions: raw(`{}`),
	}); err != nil {
		t.Fatalf("register cell: %v", err)
	}

	// 3. Register node template referencing cell
	if err := svc.RegisterNodeTemplate(ctx, RegisterNodeTemplateReq{
		NodeTemplateID: "nt-1", NodeKey: "translate-node", Version: 1, Name: "Translate Node",
		NodeType: "production", MainCellID: "cell-1",
	}); err != nil {
		t.Fatalf("register node template: %v", err)
	}

	// 4. Register workflow referencing node template
	if err := svc.RegisterWorkflow(ctx, RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "default", Version: 1, Name: "Default Workflow",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "nt-1", IsFinal: true},
		},
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}

	// 5. Register room referencing workflow
	if err := svc.RegisterRoom(ctx, RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "translate-room",
		Version:           1,
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     raw(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        raw(`{"max_seats":1}`),
		InstancePolicy:    raw(`{"human_review_required":false}`),
	}); err != nil {
		t.Fatalf("register room: %v", err)
	}

	// Verify all assets exist
	for id := range store.skills {
		if id != "sk-1" {
			t.Errorf("unexpected skill: %s", id)
		}
	}
	if !store.rooms["room-1"] {
		t.Fatal("room not persisted")
	}
}

// ============================================================
// Registration Order Enforcement
// ============================================================

func TestRegistrationOrder_CellBeforeSkill(t *testing.T) {
	svc := NewAdminService(newMockStore()) // empty store — no skills
	err := svc.RegisterCell(context.Background(), RegisterCellReq{
		CellSpecID: "cell-1", CellKey: "k", Version: 1, Goal: "g",
		SkillRefs:      []string{"sk-not-registered"},
		InputSchema:    raw(`{}`), OutputSchema: raw(`{}`),
		Plan:           raw(`{}`), RetryPolicy: raw(`{}`), ExitConditions: raw(`{}`),
	})
	assertValidationErr(t, err, "skill_refs")
}

func TestRegistrationOrder_NodeBeforeCell(t *testing.T) {
	svc := NewAdminService(newMockStore())
	err := svc.RegisterNodeTemplate(context.Background(), RegisterNodeTemplateReq{
		NodeTemplateID: "nt-1", NodeKey: "k", Version: 1, Name: "n",
		NodeType: "production", MainCellID: "cell-not-registered",
	})
	assertValidationErr(t, err, "main_cell_id")
}

func TestRegistrationOrder_WorkflowBeforeNode(t *testing.T) {
	svc := NewAdminService(newMockStore())
	err := svc.RegisterWorkflow(context.Background(), RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "k", Version: 1, Name: "n",
		Steps: []WorkflowStepReq{
			{Position: 0, NodeTemplateID: "nt-not-registered", IsFinal: true},
		},
	})
	assertValidationErr(t, err, "steps")
}

func TestRegistrationOrder_RoomBeforeWorkflow(t *testing.T) {
	svc := NewAdminService(newMockStore())
	err := svc.RegisterRoom(context.Background(), RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "room",
		Version:           1,
		AcceptedTaskTypes: []string{"t"},
		WorkflowPaths:     raw(`[{"workflow_template_id":"wf-not-registered"}]`),
		SeatPolicy:        raw(`{"max_seats":1}`),
		InstancePolicy:    raw(`{}`),
	})
	assertValidationErr(t, err, "workflow_paths")
}

// ============================================================
// CreateTask Tests
// ============================================================

func TestCreateTask_Happy(t *testing.T) {
	store := newMockStore()
	store.tasks = make(map[string]*TaskSummary)
	svc := NewAdminService(store)

	resp, err := svc.CreateTask(context.Background(), CreateTaskReq{
		TaskID: "t-1", TaskType: "seo", RequesterID: "req-1",
		IdempotencyKey: "idem-1", InputPayload: raw(`{"url":"example.com"}`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.TaskID != "t-1" || resp.Status != "created" {
		t.Fatalf("unexpected resp: %+v", resp)
	}
}

func TestCreateTask_MissingFields(t *testing.T) {
	svc := NewAdminService(newMockStore())
	cases := []struct {
		name  string
		req   CreateTaskReq
		field string
	}{
		{"no task_id", CreateTaskReq{TaskType: "t", RequesterID: "r", IdempotencyKey: "k", InputPayload: raw(`{}`)}, "task_id"},
		{"no task_type", CreateTaskReq{TaskID: "t", RequesterID: "r", IdempotencyKey: "k", InputPayload: raw(`{}`)}, "task_type"},
		{"no requester_id", CreateTaskReq{TaskID: "t", TaskType: "t", IdempotencyKey: "k", InputPayload: raw(`{}`)}, "requester_id"},
		{"no idempotency_key", CreateTaskReq{TaskID: "t", TaskType: "t", RequesterID: "r", InputPayload: raw(`{}`)}, "idempotency_key"},
		{"no input_payload", CreateTaskReq{TaskID: "t", TaskType: "t", RequesterID: "r", IdempotencyKey: "k"}, "input_payload"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.CreateTask(context.Background(), tc.req)
			assertValidationErr(t, err, tc.field)
		})
	}
}

func TestCreateTask_IdempotentReplay_SameBody(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", RequesterID: "r",
			Status: "created", IdempotencyKey: "k",
			InputPayload: raw(`{"topic":"hello"}`)},
	}
	svc := NewAdminService(store)

	// Same idempotency_key + identical full request body → returns existing task.
	resp, err := svc.CreateTask(context.Background(), CreateTaskReq{
		TaskID: "t-new", TaskType: "seo", RequesterID: "r",
		IdempotencyKey: "k", InputPayload: raw(`{"topic":"hello"}`),
	})
	if err != nil {
		t.Fatalf("expected idempotent replay, got error: %v", err)
	}
	if resp.TaskID != "t-1" {
		t.Fatalf("expected original task_id t-1, got: %s", resp.TaskID)
	}
}

func TestCreateTask_IdempotentReplay_DifferentPayload(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", RequesterID: "r",
			Status: "created", IdempotencyKey: "k",
			InputPayload: raw(`{"topic":"hello"}`)},
	}
	svc := NewAdminService(store)

	// Same idempotency_key + different input_payload → ErrPayloadMismatch.
	_, err := svc.CreateTask(context.Background(), CreateTaskReq{
		TaskID: "t-new", TaskType: "seo", RequesterID: "r",
		IdempotencyKey: "k", InputPayload: raw(`{"topic":"different"}`),
	})
	if !errors.Is(err, ErrPayloadMismatch) {
		t.Fatalf("expected ErrPayloadMismatch, got: %v", err)
	}
}

func TestCreateTask_IdempotentReplay_DifferentTaskType(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", RequesterID: "r",
			Status: "created", IdempotencyKey: "k",
			InputPayload: raw(`{}`)},
	}
	svc := NewAdminService(store)

	// Same idempotency_key + same payload but different task_type → mismatch.
	_, err := svc.CreateTask(context.Background(), CreateTaskReq{
		TaskID: "t-new", TaskType: "translate", RequesterID: "r",
		IdempotencyKey: "k", InputPayload: raw(`{}`),
	})
	if !errors.Is(err, ErrPayloadMismatch) {
		t.Fatalf("expected ErrPayloadMismatch for different task_type, got: %v", err)
	}
}

func TestCreateTask_IdempotentReplay_DifferentRequester(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", RequesterID: "r1",
			Status: "created", IdempotencyKey: "k",
			InputPayload: raw(`{}`)},
	}
	svc := NewAdminService(store)

	// Same idempotency_key + same payload but different requester_id → mismatch.
	_, err := svc.CreateTask(context.Background(), CreateTaskReq{
		TaskID: "t-new", TaskType: "seo", RequesterID: "r2",
		IdempotencyKey: "k", InputPayload: raw(`{}`),
	})
	if !errors.Is(err, ErrPayloadMismatch) {
		t.Fatalf("expected ErrPayloadMismatch for different requester_id, got: %v", err)
	}
}

func TestCreateTask_TaskIDConflict(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", RequesterID: "r",
			Status: "created", IdempotencyKey: "k1",
			InputPayload: raw(`{}`)},
	}
	svc := NewAdminService(store)

	// Same task_id but different idempotency_key → ErrConflict.
	_, err := svc.CreateTask(context.Background(), CreateTaskReq{
		TaskID: "t-1", TaskType: "seo", RequesterID: "r",
		IdempotencyKey: "k2", InputPayload: raw(`{}`),
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for task_id collision, got: %v", err)
	}
}

func TestCreateTask_InputPayloadMustBeObject(t *testing.T) {
	store := newMockStore()
	svc := NewAdminService(store)

	cases := []struct {
		name    string
		payload string
	}{
		{"string", `"hello"`},
		{"array", `[1,2]`},
		{"number", `42`},
		{"null", `null`},
		{"invalid json", `{broken`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.CreateTask(context.Background(), CreateTaskReq{
				TaskID: "t-1", TaskType: "seo", RequesterID: "r",
				IdempotencyKey: "k", InputPayload: raw(tc.payload),
			})
			assertValidationErr(t, err, "input_payload")
		})
	}
}

// ============================================================
// AcceptTask Tests
// ============================================================

func TestAcceptTask_Happy(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", Status: "created"},
	}
	store.roomTaskTypes = map[string][]string{
		"room-1": {"seo", "translate"},
	}
	svc := NewAdminService(store)

	resp, err := svc.AcceptTask(context.Background(), AcceptTaskReq{
		TaskID: "t-1", RoomDefinitionID: "room-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.TaskID != "t-1" || resp.Status != "accepted" {
		t.Fatalf("unexpected resp: %+v", resp)
	}
	if store.tasks["t-1"].Status != "accepted" {
		t.Fatalf("task should be accepted, got %s", store.tasks["t-1"].Status)
	}
}

func TestAcceptTask_WrongStatus(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", Status: "accepted"},
	}
	store.roomTaskTypes = map[string][]string{"room-1": {"seo"}}
	svc := NewAdminService(store)

	_, err := svc.AcceptTask(context.Background(), AcceptTaskReq{
		TaskID: "t-1", RoomDefinitionID: "room-1",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

func TestAcceptTask_TaskTypeNotAccepted(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", Status: "created"},
	}
	store.roomTaskTypes = map[string][]string{
		"room-1": {"translate"}, // seo not in list
	}
	svc := NewAdminService(store)

	_, err := svc.AcceptTask(context.Background(), AcceptTaskReq{
		TaskID: "t-1", RoomDefinitionID: "room-1",
	})
	assertValidationErr(t, err, "task_type")
}

func TestAcceptTask_TaskNotFound(t *testing.T) {
	store := newMockStore()
	store.tasks = make(map[string]*TaskSummary) // empty
	store.roomTaskTypes = map[string][]string{"room-1": {"seo"}}
	svc := NewAdminService(store)

	_, err := svc.AcceptTask(context.Background(), AcceptTaskReq{
		TaskID: "nonexistent", RoomDefinitionID: "room-1",
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got: %v", err)
	}
}

func TestAcceptTask_MissingFields(t *testing.T) {
	svc := NewAdminService(newMockStore())
	cases := []struct {
		name  string
		req   AcceptTaskReq
		field string
	}{
		{"no task_id", AcceptTaskReq{RoomDefinitionID: "r"}, "task_id"},
		{"no room_def_id", AcceptTaskReq{TaskID: "t"}, "room_definition_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.AcceptTask(context.Background(), tc.req)
			assertValidationErr(t, err, tc.field)
		})
	}
}

// ============================================================
// GetTaskDetail Tests
// ============================================================

func TestGetTaskDetail_Success(t *testing.T) {
	store := newMockStore()
	store.taskDetails = map[string]*TaskDetail{
		"t-1": {
			TaskID:    "t-1",
			TaskType:  "seo",
			Status:    "in_progress",
			CreatedAt: "2026-04-01T00:00:00Z",
			UpdatedAt: "2026-04-01T01:00:00Z",
			Instances: []TaskInstanceItem{
				{InstanceID: "inst-1", Status: "running", CurrentNode: "nt-1"},
			},
		},
	}
	svc := NewAdminService(store)

	detail, err := svc.GetTaskDetail(context.Background(), "t-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.TaskID != "t-1" {
		t.Fatalf("expected t-1, got %s", detail.TaskID)
	}
	if len(detail.Instances) != 1 {
		t.Fatalf("expected 1 instance, got %d", len(detail.Instances))
	}
}

func TestGetTaskDetail_MissingTaskID(t *testing.T) {
	svc := NewAdminService(newMockStore())
	_, err := svc.GetTaskDetail(context.Background(), "")
	assertValidationErr(t, err, "task_id")
}

// D29 P4: artifacts with audit_meta are surfaced via GetTaskDetail.
func TestGetTaskDetail_ArtifactsExposed(t *testing.T) {
	store := newMockStore()
	store.taskDetails = map[string]*TaskDetail{
		"t-art": {
			TaskID: "t-art",
			Artifacts: []TaskArtifactItem{
				{
					ArtifactID:   "art-1",
					InstanceID:   "inst-1",
					NodeID:       "n-fdes",
					ArtifactType: "artifact",
					Revision:     1,
					ContentHash:  "abc123",
					AuditMeta:    raw(`{"commit_sha":"c0ffee","changed_files":["x.go"]}`),
					CreatedAt:    "2026-04-17T00:00:00Z",
				},
			},
		},
	}
	svc := NewAdminService(store)

	detail, err := svc.GetTaskDetail(context.Background(), "t-art")
	if err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if len(detail.Artifacts) != 1 {
		t.Fatalf("want 1 artifact, got %d", len(detail.Artifacts))
	}
	got := detail.Artifacts[0]
	if got.ArtifactID != "art-1" || got.ContentHash != "abc123" {
		t.Fatalf("artifact fields mismatch: %+v", got)
	}
	if len(got.AuditMeta) == 0 {
		t.Fatal("expected audit_meta to be populated")
	}
}

func TestGetTaskDetail_NotFound(t *testing.T) {
	svc := NewAdminService(newMockStore())
	_, err := svc.GetTaskDetail(context.Background(), "nonexistent")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got: %v", err)
	}
}

func TestGetTaskDetail_WithWarnings(t *testing.T) {
	store := newMockStore()
	store.taskDetails = map[string]*TaskDetail{
		"t-warn": {
			TaskID:   "t-warn",
			TaskType: "seo",
			Status:   "in_progress",
			Warnings: []string{"instance inst-1 is blocked", "instance inst-2 has been running for >10m"},
			Instances: []TaskInstanceItem{
				{InstanceID: "inst-1", Status: "blocked", CurrentNode: "nt-1"},
				{InstanceID: "inst-2", Status: "running", CurrentNode: "nt-2"},
			},
		},
	}
	svc := NewAdminService(store)

	detail, err := svc.GetTaskDetail(context.Background(), "t-warn")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(detail.Warnings) != 2 {
		t.Fatalf("expected 2 warnings, got %d", len(detail.Warnings))
	}
}

// ============================================================
// ResetTask Tests
// ============================================================

func TestResetTask_Success_FromFailed(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", Status: "failed"},
	}
	svc := NewAdminService(store)

	resp, err := svc.ResetTask(context.Background(), ResetTaskReq{
		TaskID: "t-1", OperatorID: "admin-1", Reason: "retry after fix",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.TaskID != "t-1" {
		t.Fatalf("expected t-1, got %s", resp.TaskID)
	}
	if resp.PreviousStatus != "failed" {
		t.Fatalf("expected previous=failed, got %s", resp.PreviousStatus)
	}
	if resp.NewStatus != "accepted" {
		t.Fatalf("expected new=accepted, got %s", resp.NewStatus)
	}
	if store.tasks["t-1"].Status != "accepted" {
		t.Fatalf("task should be accepted, got %s", store.tasks["t-1"].Status)
	}
}

func TestResetTask_Success_FromInProgress(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", Status: "in_progress"},
	}
	svc := NewAdminService(store)

	resp, err := svc.ResetTask(context.Background(), ResetTaskReq{
		TaskID: "t-1", OperatorID: "admin-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.PreviousStatus != "in_progress" {
		t.Fatalf("expected previous=in_progress, got %s", resp.PreviousStatus)
	}
}

func TestResetTask_MissingFields(t *testing.T) {
	svc := NewAdminService(newMockStore())
	cases := []struct {
		name  string
		req   ResetTaskReq
		field string
	}{
		{"no task_id", ResetTaskReq{OperatorID: "op"}, "task_id"},
		{"no operator_id", ResetTaskReq{TaskID: "t"}, "operator_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.ResetTask(context.Background(), tc.req)
			assertValidationErr(t, err, tc.field)
		})
	}
}

func TestResetTask_TaskNotFound(t *testing.T) {
	store := newMockStore()
	store.tasks = make(map[string]*TaskSummary)
	svc := NewAdminService(store)

	_, err := svc.ResetTask(context.Background(), ResetTaskReq{
		TaskID: "nonexistent", OperatorID: "admin-1",
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got: %v", err)
	}
}

func TestResetTask_WrongStatus(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-1": {TaskID: "t-1", TaskType: "seo", Status: "created"},
	}
	svc := NewAdminService(store)

	_, err := svc.ResetTask(context.Background(), ResetTaskReq{
		TaskID: "t-1", OperatorID: "admin-1",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for status=created, got: %v", err)
	}
}

// --- Executor routing (task #25) ---

func baseCreateReq() CreateTaskReq {
	return CreateTaskReq{
		TaskID:         "t-exec-1",
		TaskType:       "frame_implement",
		RequesterID:    "trine",
		IdempotencyKey: "k-exec-1",
		InputPayload:   raw(`{"x":1}`),
	}
}

func TestCreateTask_Executor_ValidClaudeCode(t *testing.T) {
	svc := NewAdminService(newMockStore())
	req := baseCreateReq()
	req.Executor = "claude-code"
	req.ExecutorMode = "preferred"
	_, err := svc.CreateTask(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected: %v", err)
	}
}

func TestCreateTask_Executor_Unknown(t *testing.T) {
	svc := NewAdminService(newMockStore())
	req := baseCreateReq()
	req.Executor = "gpt-6-brains-in-a-jar"
	_, err := svc.CreateTask(context.Background(), req)
	assertValidationErr(t, err, "executor")
}

func TestCreateTask_ExecutorMode_UnknownRejected(t *testing.T) {
	svc := NewAdminService(newMockStore())
	req := baseCreateReq()
	req.Executor = "claude-code"
	req.ExecutorMode = "maybe-sorta"
	_, err := svc.CreateTask(context.Background(), req)
	assertValidationErr(t, err, "executor_mode")
}

func TestCreateTask_ExecutorMode_WithoutExecutorRejected(t *testing.T) {
	svc := NewAdminService(newMockStore())
	req := baseCreateReq()
	req.ExecutorMode = "required" // but Executor is empty
	_, err := svc.CreateTask(context.Background(), req)
	assertValidationErr(t, err, "executor_mode")
}

func TestListTasksByExecutor_IncludesUnpinned(t *testing.T) {
	store := newMockStore()
	store.tasks = map[string]*TaskSummary{
		"t-pinned":   {TaskID: "t-pinned", TaskType: "x", Status: "accepted", Executor: "claude-code"},
		"t-unpinned": {TaskID: "t-unpinned", TaskType: "x", Status: "accepted"},
		"t-other":    {TaskID: "t-other", TaskType: "x", Status: "accepted", Executor: "codex"},
	}
	svc := NewAdminService(store)

	items, err := svc.ListTasksByExecutor(context.Background(), "claude-code", "accepted", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, i := range items {
		seen[i.TaskID] = true
	}
	if !seen["t-pinned"] || !seen["t-unpinned"] {
		t.Fatalf("expected pinned + unpinned, got %v", seen)
	}
	if seen["t-other"] {
		t.Fatalf("should not see codex-pinned task, got %v", seen)
	}
}

func TestListTasksByExecutor_EmptyRejected(t *testing.T) {
	svc := NewAdminService(newMockStore())
	_, err := svc.ListTasksByExecutor(context.Background(), "", "", 50, 0)
	assertValidationErr(t, err, "executor")
}
