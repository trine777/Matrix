package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// --- Combined mock that implements both AdminStore and PublishStore ---

type mockPublishEnv struct {
	skills    map[string]RegisterSkillReq
	cells     map[string]RegisterCellReq
	nodes     map[string]RegisterNodeTemplateReq
	workflows map[string]RegisterWorkflowReq
	rooms     map[string]RegisterRoomReq

	releases map[string]CreateReleaseParams
	statuses map[string]string
	results  []RecordPublishResultParams
}

func newMockPublishEnv() *mockPublishEnv {
	return &mockPublishEnv{
		skills:    make(map[string]RegisterSkillReq),
		cells:     make(map[string]RegisterCellReq),
		nodes:     make(map[string]RegisterNodeTemplateReq),
		workflows: make(map[string]RegisterWorkflowReq),
		rooms:     make(map[string]RegisterRoomReq),
		releases:  make(map[string]CreateReleaseParams),
		statuses:  make(map[string]string),
	}
}

// --- AdminStore interface ---

func (m *mockPublishEnv) SkillExists(_ context.Context, id string) error {
	if _, ok := m.skills[id]; !ok {
		return ErrNotFound
	}
	return nil
}

func (m *mockPublishEnv) CellExists(_ context.Context, id string) error {
	if _, ok := m.cells[id]; !ok {
		return ErrNotFound
	}
	return nil
}

func (m *mockPublishEnv) NodeTemplateExists(_ context.Context, id string) error {
	if _, ok := m.nodes[id]; !ok {
		return ErrNotFound
	}
	return nil
}

func (m *mockPublishEnv) WorkflowExists(_ context.Context, id string) error {
	if _, ok := m.workflows[id]; !ok {
		return ErrNotFound
	}
	return nil
}

func (m *mockPublishEnv) RoomExists(_ context.Context, id string) error {
	if _, ok := m.rooms[id]; !ok {
		return ErrNotFound
	}
	return nil
}

func (m *mockPublishEnv) CreateSkill(_ context.Context, req RegisterSkillReq) error {
	if _, ok := m.skills[req.SkillSpecID]; ok {
		return ErrAlreadyExists
	}
	m.skills[req.SkillSpecID] = req
	return nil
}

func (m *mockPublishEnv) CreateCell(_ context.Context, req RegisterCellReq) error {
	if _, ok := m.cells[req.CellSpecID]; ok {
		return ErrAlreadyExists
	}
	m.cells[req.CellSpecID] = req
	return nil
}

func (m *mockPublishEnv) CreateNodeTemplate(_ context.Context, req RegisterNodeTemplateReq) error {
	if _, ok := m.nodes[req.NodeTemplateID]; ok {
		return ErrAlreadyExists
	}
	m.nodes[req.NodeTemplateID] = req
	return nil
}

func (m *mockPublishEnv) CreateWorkflow(_ context.Context, req RegisterWorkflowReq) error {
	if _, ok := m.workflows[req.WorkflowTemplateID]; ok {
		return ErrAlreadyExists
	}
	m.workflows[req.WorkflowTemplateID] = req
	return nil
}

func (m *mockPublishEnv) RegisterRoom(_ context.Context, req RegisterRoomReq, _ []AuthEntry, _ []ReviewACLEntry) error {
	if _, ok := m.rooms[req.RoomDefinitionID]; ok {
		return ErrAlreadyExists
	}
	m.rooms[req.RoomDefinitionID] = req
	return nil
}

func (m *mockPublishEnv) UpdateRoom(_ context.Context, _ UpdateRoomParams) error { return nil }

// --- Task lifecycle stubs (AdminStore) ---

func (m *mockPublishEnv) CreateTask(_ context.Context, _ CreateTaskReq) error            { return nil }
func (m *mockPublishEnv) GetTask(_ context.Context, id string) (*TaskSummary, error)     { return &TaskSummary{TaskID: id, Status: "created"}, nil }
func (m *mockPublishEnv) GetTaskByIdempotencyKey(_ context.Context, _ string) (*TaskSummary, error) { return nil, ErrNotFound }
func (m *mockPublishEnv) GetRoomAcceptedTaskTypes(_ context.Context, _ string) ([]string, error) { return nil, nil }
func (m *mockPublishEnv) AcceptTask(_ context.Context, _, _ string) error                { return nil }
func (m *mockPublishEnv) ResetTask(_ context.Context, _ ResetTaskParams) (*ResetTaskResult, error) { return &ResetTaskResult{}, nil }
func (m *mockPublishEnv) ListRooms(_ context.Context, _, _ int) ([]RoomSummary, error) { return nil, nil }
func (m *mockPublishEnv) ListTasks(_ context.Context, _ string, _, _ int) ([]TaskListItem, error) { return nil, nil }
func (m *mockPublishEnv) ListTasksByExecutor(_ context.Context, _, _ string, _, _ int) ([]TaskListItem, error) { return nil, nil }
func (m *mockPublishEnv) GetTaskDetail(_ context.Context, _ string) (*TaskDetail, error) { return nil, ErrNotFound }

// --- PublishStore interface ---

func (m *mockPublishEnv) CreateRelease(_ context.Context, p CreateReleaseParams) error {
	m.releases[p.ReleaseID] = p
	m.statuses[p.ReleaseID] = p.Status
	return nil
}

func (m *mockPublishEnv) UpdateReleaseStatus(_ context.Context, releaseID, status, _ string) error {
	m.statuses[releaseID] = status
	return nil
}

func (m *mockPublishEnv) RecordPublishResult(_ context.Context, p RecordPublishResultParams) error {
	m.results = append(m.results, p)
	return nil
}

func (m *mockPublishEnv) GetSkillContent(_ context.Context, id string) (RegisterSkillReq, error) {
	req, ok := m.skills[id]
	if !ok {
		return RegisterSkillReq{}, ErrNotFound
	}
	return req, nil
}

func (m *mockPublishEnv) GetCellContent(_ context.Context, id string) (RegisterCellReq, error) {
	req, ok := m.cells[id]
	if !ok {
		return RegisterCellReq{}, ErrNotFound
	}
	return req, nil
}

func (m *mockPublishEnv) GetNodeTemplateContent(_ context.Context, id string) (RegisterNodeTemplateReq, error) {
	req, ok := m.nodes[id]
	if !ok {
		return RegisterNodeTemplateReq{}, ErrNotFound
	}
	return req, nil
}

func (m *mockPublishEnv) GetWorkflowContent(_ context.Context, id string) (RegisterWorkflowReq, error) {
	req, ok := m.workflows[id]
	if !ok {
		return RegisterWorkflowReq{}, ErrNotFound
	}
	return req, nil
}

func (m *mockPublishEnv) GetRoomContent(_ context.Context, id string) (RegisterRoomReq, error) {
	req, ok := m.rooms[id]
	if !ok {
		return RegisterRoomReq{}, ErrNotFound
	}
	return req, nil
}

// --- Test bundle helpers ---

func writeYAML(t *testing.T, dir, relPath, content string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeTestBundle(t *testing.T, dir string) {
	t.Helper()

	writeYAML(t, dir, "manifest.yaml", `
bundle:
  bundle_key: test-room
  bundle_version: "1.0.0"
  bundle_id: test-room-1.0.0
assets:
  skills:
    - skills/skill-a.yaml
  cells:
    - cells/cell-a.yaml
  nodes:
    - nodes/node-a.yaml
  workflows:
    - workflows/wf-a.yaml
  room:
    - room/room-a.yaml
publish:
  publish_profile: default
  registration_order:
    - skills
    - cells
    - nodes
    - workflows
    - room
`)

	writeYAML(t, dir, "skills/skill-a.yaml", `
skill_spec_id: skill-a-v1
skill_key: skill-a
version: 1
name: Test Skill A
skeleton: {"type": "object"}
expression: {"type": "direct", "mode": "passthrough"}
constraints: {"max_tokens": 1000}
`)

	writeYAML(t, dir, "cells/cell-a.yaml", `
cell_spec_id: cell-a-v1
cell_key: cell-a
version: 1
goal: do A
input_schema: {"type": "object"}
output_schema: {"type": "object"}
skill_refs:
  - skill-a-v1
plan: {"steps": ["step1"]}
retry_policy: {"max_retries": 3}
exit_conditions: {"mode": "artifact_emitted"}
`)

	writeYAML(t, dir, "nodes/node-a.yaml", `
node_template_id: node-a-v1
node_key: node-a
version: 1
name: Test Node A
node_type: production
main_cell_id: cell-a-v1
output_required_fields:
  - result
`)

	writeYAML(t, dir, "workflows/wf-a.yaml", `
workflow_template_id: wf-a-v1
workflow_key: wf-a
version: 1
name: Test Workflow A
steps:
  - position: 0
    node_template_id: node-a-v1
    is_final: true
`)

	writeYAML(t, dir, "room/room-a.yaml", `
room_definition_id: room-a-v1
room_key: room-a
version: 1
accepted_task_types:
  - test
input_schema: {"type": "object"}
workflow_paths:
  - workflow_template_id: wf-a-v1
capability_bindings: {}
memory_slots: []
quality_gates: []
output_schema: {"type": "object"}
seat_policy: {"max_seats": 1}
instance_policy: {"max_retries": 3}
dispatch_rules: []
xingji_specs: []
`)
}

// --- Tests ---

func TestStagedPublish_AllNew(t *testing.T) {
	env := newMockPublishEnv()
	admin := NewAdminService(env)
	pub := NewPublishService(admin, env)

	dir := t.TempDir()
	makeTestBundle(t, dir)

	result, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir,
		TargetEnv: "staging",
		ReleaseID: "rel-001",
	})
	if err != nil {
		t.Fatalf("StagedPublish: %v", err)
	}

	if result.Status != "staged" {
		t.Errorf("status = %q, want staged", result.Status)
	}
	if len(result.Results) != 5 {
		t.Fatalf("got %d results, want 5", len(result.Results))
	}

	// All should be created
	for _, r := range result.Results {
		if r.Result != "created" {
			t.Errorf("%s %s: result = %q, want created", r.AssetType, r.AssetID, r.Result)
		}
		if r.Action != "create" {
			t.Errorf("%s %s: action = %q, want create", r.AssetType, r.AssetID, r.Action)
		}
	}

	// Verify registration order
	expected := []string{"skill", "cell", "node", "workflow", "room"}
	for i, r := range result.Results {
		if r.AssetType != expected[i] {
			t.Errorf("result[%d].AssetType = %q, want %q", i, r.AssetType, expected[i])
		}
	}

	// Verify release ledger
	if env.statuses["rel-001"] != "staged" {
		t.Errorf("release status = %q, want staged", env.statuses["rel-001"])
	}
	if len(env.results) != 5 {
		t.Errorf("recorded %d publish results, want 5", len(env.results))
	}
}

func TestStagedPublish_Replay(t *testing.T) {
	env := newMockPublishEnv()
	admin := NewAdminService(env)
	pub := NewPublishService(admin, env)

	dir := t.TempDir()
	makeTestBundle(t, dir)

	// First publish — all new
	_, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir,
		TargetEnv: "staging",
		ReleaseID: "rel-001",
	})
	if err != nil {
		t.Fatalf("first publish: %v", err)
	}

	// Reset results tracking
	env.results = nil

	// Second publish — same bundle, everything should replay
	result, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir,
		TargetEnv: "staging",
		ReleaseID: "rel-002",
	})
	if err != nil {
		t.Fatalf("second publish: %v", err)
	}

	if result.Status != "staged" {
		t.Errorf("status = %q, want staged", result.Status)
	}

	for _, r := range result.Results {
		if r.Action != "replay" {
			t.Errorf("%s %s: action = %q, want replay", r.AssetType, r.AssetID, r.Action)
		}
		if r.Result != "replayed" {
			t.Errorf("%s %s: result = %q, want replayed", r.AssetType, r.AssetID, r.Result)
		}
	}
}

func TestStagedPublish_RejectAndSkip(t *testing.T) {
	env := newMockPublishEnv()
	admin := NewAdminService(env)
	pub := NewPublishService(admin, env)

	// Pre-register a skill with different content
	env.skills["skill-a-v1"] = RegisterSkillReq{
		SkillSpecID: "skill-a-v1",
		SkillKey:    "skill-a",
		Version:     1,
		Name:        "DIFFERENT NAME",
		Skeleton:    json.RawMessage(`{"type":"different"}`),
		Expression:  json.RawMessage(`{}`),
		Constraints: json.RawMessage(`{}`),
	}

	dir := t.TempDir()
	makeTestBundle(t, dir)

	result, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir,
		TargetEnv: "staging",
		ReleaseID: "rel-003",
	})
	if err != nil {
		t.Fatalf("StagedPublish: %v", err)
	}

	if result.Status != "failed" {
		t.Errorf("status = %q, want failed", result.Status)
	}

	// First asset (skill) should be rejected
	if result.Results[0].Action != "reject" {
		t.Errorf("skill action = %q, want reject", result.Results[0].Action)
	}
	if result.Results[0].Result != "failed" {
		t.Errorf("skill result = %q, want failed", result.Results[0].Result)
	}

	// Remaining assets should be skipped
	for i := 1; i < len(result.Results); i++ {
		r := result.Results[i]
		if r.Action != "skip" {
			t.Errorf("result[%d] action = %q, want skip", i, r.Action)
		}
		if r.Result != "skipped" {
			t.Errorf("result[%d] result = %q, want skipped", i, r.Result)
		}
	}

	// Verify all 5 results were recorded in ledger
	if len(env.results) != 5 {
		t.Errorf("recorded %d results, want 5", len(env.results))
	}
}

func TestStagedPublish_Supersede(t *testing.T) {
	env := newMockPublishEnv()
	admin := NewAdminService(env)
	pub := NewPublishService(admin, env)

	// Pre-register skill-a-v1
	env.skills["skill-a-v1"] = RegisterSkillReq{
		SkillSpecID: "skill-a-v1",
		SkillKey:    "skill-a",
		Version:     1,
		Name:        "Old Skill",
	}

	dir := t.TempDir()

	// Bundle with skill-a-v2 that supersedes skill-a-v1
	writeYAML(t, dir, "manifest.yaml", `
bundle:
  bundle_key: test-room
  bundle_version: "2.0.0"
  bundle_id: test-room-2.0.0
assets:
  skills:
    - skills/skill-a-v2.yaml
publish:
  registration_order:
    - skills
`)

	writeYAML(t, dir, "skills/skill-a-v2.yaml", `
skill_spec_id: skill-a-v2
skill_key: skill-a
version: 2
supersedes_id: skill-a-v1
name: New Skill A
skeleton: {"type": "object"}
expression: {"type": "direct", "mode": "passthrough"}
constraints: {"max_tokens": 2000}
`)

	result, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir,
		TargetEnv: "staging",
		ReleaseID: "rel-004",
	})
	if err != nil {
		t.Fatalf("StagedPublish: %v", err)
	}

	if result.Status != "staged" {
		t.Errorf("status = %q, want staged", result.Status)
	}
	if len(result.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(result.Results))
	}
	if result.Results[0].Action != "supersede" {
		t.Errorf("action = %q, want supersede", result.Results[0].Action)
	}
	if result.Results[0].Result != "created" {
		t.Errorf("result = %q, want created", result.Results[0].Result)
	}
}

func TestStagedPublish_ClosureValid(t *testing.T) {
	env := newMockPublishEnv()
	admin := NewAdminService(env)
	pub := NewPublishService(admin, env)

	dir := t.TempDir()
	makeTestBundle(t, dir)

	result, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir, TargetEnv: "staging", ReleaseID: "rel-closure-ok",
	})
	if err != nil {
		t.Fatalf("StagedPublish: %v", err)
	}
	if result.Status != "staged" {
		t.Errorf("status = %q, want staged (complete closure should pass)", result.Status)
	}
}

func TestStagedPublish_ClosureMissingSkill(t *testing.T) {
	env := newMockPublishEnv()
	admin := NewAdminService(env)
	pub := NewPublishService(admin, env)

	dir := t.TempDir()

	// Bundle where cell references a skill that doesn't exist in the bundle
	writeYAML(t, dir, "manifest.yaml", `
bundle:
  bundle_key: test-room
  bundle_version: "1.0.0"
  bundle_id: test-room-1.0.0
assets:
  skills:
    - skills/skill-a.yaml
  cells:
    - cells/cell-a.yaml
  nodes:
    - nodes/node-a.yaml
  workflows:
    - workflows/wf-a.yaml
publish:
  registration_order:
    - skills
    - cells
    - nodes
    - workflows
`)

	writeYAML(t, dir, "skills/skill-a.yaml", `
skill_spec_id: skill-a-v1
skill_key: skill-a
version: 1
name: Skill A
skeleton: {"type": "object"}
expression: {"type": "direct", "mode": "passthrough"}
constraints: {}
`)

	// Cell references skill-a-v1 AND skill-b-v1 (which is not in bundle)
	writeYAML(t, dir, "cells/cell-a.yaml", `
cell_spec_id: cell-a-v1
cell_key: cell-a
version: 1
goal: do A
input_schema: {"type": "object"}
output_schema: {"type": "object"}
skill_refs:
  - skill-a-v1
  - skill-b-v1
plan: {}
retry_policy: {}
exit_conditions: {}
`)

	writeYAML(t, dir, "nodes/node-a.yaml", `
node_template_id: node-a-v1
node_key: node-a
version: 1
name: Node A
node_type: production
main_cell_id: cell-a-v1
output_required_fields: [result]
`)

	writeYAML(t, dir, "workflows/wf-a.yaml", `
workflow_template_id: wf-a-v1
workflow_key: wf-a
version: 1
name: WF A
steps:
  - position: 0
    node_template_id: node-a-v1
    is_final: true
`)

	result, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir, TargetEnv: "staging", ReleaseID: "rel-closure-skill",
	})
	if err != nil {
		t.Fatalf("StagedPublish: %v", err)
	}
	if result.Status != "failed" {
		t.Errorf("status = %q, want failed (missing skill-b-v1)", result.Status)
	}
	if env.statuses["rel-closure-skill"] != "failed" {
		t.Errorf("ledger status = %q, want failed", env.statuses["rel-closure-skill"])
	}
}

func TestStagedPublish_ClosureEmptyExpression(t *testing.T) {
	env := newMockPublishEnv()
	admin := NewAdminService(env)
	pub := NewPublishService(admin, env)

	dir := t.TempDir()

	writeYAML(t, dir, "manifest.yaml", `
bundle:
  bundle_key: test-room
  bundle_version: "1.0.0"
  bundle_id: test-room-1.0.0
assets:
  skills:
    - skills/skill-a.yaml
  cells:
    - cells/cell-a.yaml
  nodes:
    - nodes/node-a.yaml
  workflows:
    - workflows/wf-a.yaml
publish:
  registration_order:
    - skills
    - cells
    - nodes
    - workflows
`)

	// Skill with null expression
	writeYAML(t, dir, "skills/skill-a.yaml", `
skill_spec_id: skill-a-v1
skill_key: skill-a
version: 1
name: Skill A
skeleton: {"type": "object"}
expression: null
constraints: {}
`)

	writeYAML(t, dir, "cells/cell-a.yaml", `
cell_spec_id: cell-a-v1
cell_key: cell-a
version: 1
goal: do A
input_schema: {"type": "object"}
output_schema: {"type": "object"}
skill_refs:
  - skill-a-v1
plan: {}
retry_policy: {}
exit_conditions: {}
`)

	writeYAML(t, dir, "nodes/node-a.yaml", `
node_template_id: node-a-v1
node_key: node-a
version: 1
name: Node A
node_type: production
main_cell_id: cell-a-v1
output_required_fields: [result]
`)

	writeYAML(t, dir, "workflows/wf-a.yaml", `
workflow_template_id: wf-a-v1
workflow_key: wf-a
version: 1
name: WF A
steps:
  - position: 0
    node_template_id: node-a-v1
    is_final: true
`)

	result, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir, TargetEnv: "staging", ReleaseID: "rel-closure-expr",
	})
	if err != nil {
		t.Fatalf("StagedPublish: %v", err)
	}
	if result.Status != "failed" {
		t.Errorf("status = %q, want failed (null expression)", result.Status)
	}
}

func TestStagedPublish_ClosureMalformedExpression(t *testing.T) {
	env := newMockPublishEnv()
	admin := NewAdminService(env)
	pub := NewPublishService(admin, env)

	dir := t.TempDir()

	writeYAML(t, dir, "manifest.yaml", `
bundle:
  bundle_key: test-room
  bundle_version: "1.0.0"
  bundle_id: test-room-1.0.0
assets:
  skills:
    - skills/skill-a.yaml
  cells:
    - cells/cell-a.yaml
  nodes:
    - nodes/node-a.yaml
  workflows:
    - workflows/wf-a.yaml
publish:
  registration_order:
    - skills
    - cells
    - nodes
    - workflows
`)

	// Skill with {} expression — non-null but no "type" field, not executable
	writeYAML(t, dir, "skills/skill-a.yaml", `
skill_spec_id: skill-a-v1
skill_key: skill-a
version: 1
name: Skill A
skeleton: {"type": "object"}
expression: {}
constraints: {}
`)

	writeYAML(t, dir, "cells/cell-a.yaml", `
cell_spec_id: cell-a-v1
cell_key: cell-a
version: 1
goal: do A
input_schema: {"type": "object"}
output_schema: {"type": "object"}
skill_refs:
  - skill-a-v1
plan: {}
retry_policy: {}
exit_conditions: {}
`)

	writeYAML(t, dir, "nodes/node-a.yaml", `
node_template_id: node-a-v1
node_key: node-a
version: 1
name: Node A
node_type: production
main_cell_id: cell-a-v1
output_required_fields: [result]
`)

	writeYAML(t, dir, "workflows/wf-a.yaml", `
workflow_template_id: wf-a-v1
workflow_key: wf-a
version: 1
name: WF A
steps:
  - position: 0
    node_template_id: node-a-v1
    is_final: true
`)

	result, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir, TargetEnv: "staging", ReleaseID: "rel-closure-malformed",
	})
	if err != nil {
		t.Fatalf("StagedPublish: %v", err)
	}
	if result.Status != "failed" {
		t.Errorf("status = %q, want failed (expression {} has no type)", result.Status)
	}
}

func TestStagedPublish_DefaultOrder(t *testing.T) {
	env := newMockPublishEnv()
	admin := NewAdminService(env)
	pub := NewPublishService(admin, env)

	dir := t.TempDir()

	// Manifest without explicit registration_order
	writeYAML(t, dir, "manifest.yaml", `
bundle:
  bundle_key: test-room
  bundle_version: "1.0.0"
  bundle_id: test-room-1.0.0
assets:
  skills:
    - skills/skill-a.yaml
`)

	writeYAML(t, dir, "skills/skill-a.yaml", `
skill_spec_id: skill-a-v1
skill_key: skill-a
version: 1
name: Skill A
skeleton: {}
expression: {}
constraints: {}
`)

	result, err := pub.StagedPublish(context.Background(), StagedPublishReq{
		BundleDir: dir,
		TargetEnv: "staging",
		ReleaseID: "rel-005",
	})
	if err != nil {
		t.Fatalf("StagedPublish: %v", err)
	}

	if result.Status != "staged" {
		t.Errorf("status = %q, want staged", result.Status)
	}
	if len(result.Results) != 1 {
		t.Fatalf("got %d results, want 1", len(result.Results))
	}
}
