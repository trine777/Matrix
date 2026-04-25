package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	handler "github.com/windborneos/matrix/internal/api/http"
	"github.com/windborneos/matrix/internal/service"
)

// --- minimalStore implements service.AdminStore for HTTP handler tests ---

type minimalStore struct {
	skills    map[string]bool
	cells     map[string]bool
	nodes     map[string]bool
	workflows map[string]bool
	rooms     map[string]bool
}

func (s *minimalStore) SkillExists(_ context.Context, id string) error {
	if s.skills != nil && s.skills[id] {
		return nil
	}
	return service.ErrNotFound
}

func (s *minimalStore) CellExists(_ context.Context, id string) error {
	if s.cells != nil && s.cells[id] {
		return nil
	}
	return service.ErrNotFound
}

func (s *minimalStore) NodeTemplateExists(_ context.Context, id string) error {
	if s.nodes != nil && s.nodes[id] {
		return nil
	}
	return service.ErrNotFound
}

func (s *minimalStore) WorkflowExists(_ context.Context, id string) error {
	if s.workflows != nil && s.workflows[id] {
		return nil
	}
	return service.ErrNotFound
}

func (s *minimalStore) RoomExists(_ context.Context, id string) error {
	if s.rooms != nil && s.rooms[id] {
		return nil
	}
	return service.ErrNotFound
}

func (s *minimalStore) CreateSkill(_ context.Context, req service.RegisterSkillReq) error {
	if s.skills != nil && s.skills[req.SkillSpecID] {
		return service.ErrAlreadyExists
	}
	if s.skills != nil {
		s.skills[req.SkillSpecID] = true
	}
	return nil
}

func (s *minimalStore) CreateCell(_ context.Context, req service.RegisterCellReq) error {
	if s.cells != nil && s.cells[req.CellSpecID] {
		return service.ErrAlreadyExists
	}
	if s.cells != nil {
		s.cells[req.CellSpecID] = true
	}
	return nil
}

func (s *minimalStore) CreateNodeTemplate(_ context.Context, req service.RegisterNodeTemplateReq) error {
	if s.nodes != nil && s.nodes[req.NodeTemplateID] {
		return service.ErrAlreadyExists
	}
	if s.nodes != nil {
		s.nodes[req.NodeTemplateID] = true
	}
	return nil
}

func (s *minimalStore) CreateWorkflow(_ context.Context, req service.RegisterWorkflowReq) error {
	if s.workflows != nil && s.workflows[req.WorkflowTemplateID] {
		return service.ErrAlreadyExists
	}
	if s.workflows != nil {
		s.workflows[req.WorkflowTemplateID] = true
	}
	return nil
}

func (s *minimalStore) RegisterRoom(_ context.Context, req service.RegisterRoomReq, _ []service.AuthEntry, _ []service.ReviewACLEntry) error {
	if s.rooms != nil && s.rooms[req.RoomDefinitionID] {
		return service.ErrAlreadyExists
	}
	if s.rooms != nil {
		s.rooms[req.RoomDefinitionID] = true
	}
	return nil
}

// --- Task lifecycle stubs ---

func (s *minimalStore) CreateTask(_ context.Context, _ service.CreateTaskReq) error {
	return nil
}

func (s *minimalStore) GetTask(_ context.Context, taskID string) (*service.TaskSummary, error) {
	return &service.TaskSummary{TaskID: taskID, TaskType: "test", Status: "created"}, nil
}

func (s *minimalStore) GetTaskByIdempotencyKey(_ context.Context, _ string) (*service.TaskSummary, error) {
	return nil, service.ErrNotFound
}

func (s *minimalStore) GetRoomAcceptedTaskTypes(_ context.Context, _ string) ([]string, error) {
	return []string{"test"}, nil
}

func (s *minimalStore) AcceptTask(_ context.Context, _, _ string) error {
	return nil
}

func (s *minimalStore) ResetTask(_ context.Context, _ service.ResetTaskParams) (*service.ResetTaskResult, error) {
	return &service.ResetTaskResult{PreviousStatus: "failed", InstancesCleaned: 0, SeatsReleased: 0}, nil
}

func (s *minimalStore) ListRooms(_ context.Context, _, _ int) ([]service.RoomSummary, error) {
	return nil, nil
}
func (s *minimalStore) ListTasks(_ context.Context, _ string, _, _ int) ([]service.TaskListItem, error) {
	return nil, nil
}
func (s *minimalStore) ListTasksByExecutor(_ context.Context, _, _ string, _, _ int) ([]service.TaskListItem, error) {
	return nil, nil
}
func (s *minimalStore) GetTaskDetail(_ context.Context, taskID string) (*service.TaskDetail, error) {
	return nil, service.ErrNotFound
}
func (s *minimalStore) UpdateRoom(_ context.Context, _ service.UpdateRoomParams) error {
	return nil
}

// --- Setup ---

func setupAdminMux(svc *service.AdminService) *http.ServeMux {
	mux := http.NewServeMux()
	// Passthrough middleware: tests focus on handler behavior, not auth.
	// Auth middleware is exercised in admin_auth_test.go.
	passthrough := func(h http.Handler) http.Handler { return h }
	handler.RegisterAdminRoutes(mux, svc, passthrough)
	return mux
}

// --- Tests ---

func TestAdmin_NilService_Returns501(t *testing.T) {
	mux := setupAdminMux(nil)
	paths := []string{
		"/api/admin/register-skill",
		"/api/admin/register-cell",
		"/api/admin/register-node-template",
		"/api/admin/register-workflow",
		"/api/admin/register-room",
		"/api/admin/create-task",
		"/api/admin/accept-task",
	}
	for _, path := range paths {
		r := httptest.NewRequest("POST", path, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusNotImplemented {
			t.Errorf("%s: expected 501, got %d", path, w.Code)
		}
	}
}

func TestAdmin_InvalidJSON_Returns400(t *testing.T) {
	svc := service.NewAdminService(&minimalStore{})
	mux := setupAdminMux(svc)

	paths := []string{
		"/api/admin/register-skill",
		"/api/admin/register-cell",
		"/api/admin/register-node-template",
		"/api/admin/register-workflow",
		"/api/admin/register-room",
	}
	for _, path := range paths {
		r := httptest.NewRequest("POST", path, bytes.NewBufferString("not json"))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", path, w.Code)
		}
	}
}

func TestAdmin_RegisterSkill_ValidationError_Returns422(t *testing.T) {
	svc := service.NewAdminService(&minimalStore{})
	mux := setupAdminMux(svc)

	body, _ := json.Marshal(service.RegisterSkillReq{
		SkillKey: "test", Version: 1, Name: "Test",
	})
	r := httptest.NewRequest("POST", "/api/admin/register-skill", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestAdmin_RegisterSkill_Duplicate_Returns409(t *testing.T) {
	store := &minimalStore{skills: map[string]bool{"sk-1": true}}
	svc := service.NewAdminService(store)
	mux := setupAdminMux(svc)

	body, _ := json.Marshal(service.RegisterSkillReq{
		SkillSpecID: "sk-1", SkillKey: "test", Version: 1, Name: "Test",
	})
	r := httptest.NewRequest("POST", "/api/admin/register-skill", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestAdmin_RegisterSkill_Success_Returns201(t *testing.T) {
	svc := service.NewAdminService(&minimalStore{skills: make(map[string]bool)})
	mux := setupAdminMux(svc)

	body, _ := json.Marshal(service.RegisterSkillReq{
		SkillSpecID: "sk-1", SkillKey: "test", Version: 1, Name: "Test",
	})
	r := httptest.NewRequest("POST", "/api/admin/register-skill", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d; body: %s", w.Code, w.Body.String())
	}

	var resp map[string]string
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["skill_spec_id"] != "sk-1" {
		t.Fatalf("expected sk-1, got %s", resp["skill_spec_id"])
	}
}

func TestAdmin_RegisterWorkflow_422_FinalNotLast(t *testing.T) {
	store := &minimalStore{nodes: map[string]bool{"n-1": true, "n-2": true}}
	svc := service.NewAdminService(store)
	mux := setupAdminMux(svc)

	body, _ := json.Marshal(service.RegisterWorkflowReq{
		WorkflowTemplateID: "wf-1", WorkflowKey: "default", Version: 1, Name: "WF",
		Steps: []service.WorkflowStepReq{
			{Position: 0, NodeTemplateID: "n-1", IsFinal: true},
			{Position: 1, NodeTemplateID: "n-2", IsFinal: false},
		},
	})
	r := httptest.NewRequest("POST", "/api/admin/register-workflow", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestAdmin_RegisterRoom_422_HumanReviewNoReviewers(t *testing.T) {
	store := &minimalStore{
		workflows: map[string]bool{"wf-1": true},
		rooms:     make(map[string]bool),
	}
	svc := service.NewAdminService(store)
	mux := setupAdminMux(svc)

	body, _ := json.Marshal(service.RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "room",
		Version:           1,
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     json.RawMessage(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        json.RawMessage(`{"max_seats":1}`),
		InstancePolicy:    json.RawMessage(`{"human_review_required":true}`),
	})
	r := httptest.NewRequest("POST", "/api/admin/register-room", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestAdmin_RegisterRoom_Success_Returns201(t *testing.T) {
	store := &minimalStore{
		workflows: map[string]bool{"wf-1": true},
		rooms:     make(map[string]bool),
	}
	svc := service.NewAdminService(store)
	mux := setupAdminMux(svc)

	body, _ := json.Marshal(service.RegisterRoomReq{
		RoomDefinitionID:  "room-1",
		RoomKey:           "auto-room",
		Version:           1,
		AcceptedTaskTypes: []string{"translate"},
		WorkflowPaths:     json.RawMessage(`[{"workflow_template_id":"wf-1"}]`),
		SeatPolicy:        json.RawMessage(`{"max_seats":1}`),
		InstancePolicy:    json.RawMessage(`{"human_review_required":false}`),
	})
	r := httptest.NewRequest("POST", "/api/admin/register-room", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestAdmin_CreateTask_Success_Returns201(t *testing.T) {
	svc := service.NewAdminService(&minimalStore{})
	mux := setupAdminMux(svc)

	body, _ := json.Marshal(service.CreateTaskReq{
		TaskID: "t-1", TaskType: "seo", RequesterID: "req-1",
		IdempotencyKey: "idem-1", InputPayload: json.RawMessage(`{"url":"x"}`),
	})
	r := httptest.NewRequest("POST", "/api/admin/create-task", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d; body: %s", w.Code, w.Body.String())
	}
	var resp map[string]string
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["task_id"] != "t-1" {
		t.Fatalf("expected t-1, got %s", resp["task_id"])
	}
}

func TestAdmin_CreateTask_ValidationError_Returns422(t *testing.T) {
	svc := service.NewAdminService(&minimalStore{})
	mux := setupAdminMux(svc)

	body, _ := json.Marshal(service.CreateTaskReq{TaskType: "seo"}) // missing task_id
	r := httptest.NewRequest("POST", "/api/admin/create-task", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d; body: %s", w.Code, w.Body.String())
	}
}

func TestAdmin_AcceptTask_Success_Returns200(t *testing.T) {
	svc := service.NewAdminService(&minimalStore{})
	mux := setupAdminMux(svc)

	body, _ := json.Marshal(service.AcceptTaskReq{
		TaskID: "t-1", RoomDefinitionID: "room-1",
	})
	r := httptest.NewRequest("POST", "/api/admin/accept-task", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body: %s", w.Code, w.Body.String())
	}
}
