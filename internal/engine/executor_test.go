package engine

import (
	"context"
	"errors"
	"testing"
)

// ═══════════════════════════════════════════════════════════════════════════════
// Mock Store
// ═══════════════════════════════════════════════════════════════════════════════

type mockStore struct {
	taskStates    map[string]string
	instStates    map[string]string
	seatStates    map[string]string
	seatInst      map[string]string   // seat_id → instance_id
	instTask      map[string]string   // instance_id → task_id
	instSeats     map[string][]string // instance_id → seat_ids
	taskActiveInst map[string]string  // task_id → active instance_id
	humanReview   map[string]bool     // instance_id → human_review_required
	written       []WriteTransitionParams
}

func newMockStore() *mockStore {
	return &mockStore{
		taskStates:     make(map[string]string),
		instStates:     make(map[string]string),
		seatStates:     make(map[string]string),
		seatInst:       make(map[string]string),
		instTask:       make(map[string]string),
		instSeats:      make(map[string][]string),
		taskActiveInst: make(map[string]string),
		humanReview:    make(map[string]bool),
	}
}

func (m *mockStore) GetTaskStatus(_ context.Context, id string) (string, error) {
	s, ok := m.taskStates[id]
	if !ok {
		return "", errors.New("task not found")
	}
	return s, nil
}

func (m *mockStore) GetInstanceStatus(_ context.Context, id string) (string, error) {
	s, ok := m.instStates[id]
	if !ok {
		return "", errors.New("instance not found")
	}
	return s, nil
}

func (m *mockStore) GetSeatStatus(_ context.Context, id string) (string, error) {
	s, ok := m.seatStates[id]
	if !ok {
		return "", errors.New("seat not found")
	}
	return s, nil
}

func (m *mockStore) WriteTransition(_ context.Context, p WriteTransitionParams) error {
	m.written = append(m.written, p)
	// Update internal state so cascades see the new status.
	switch p.Entity {
	case "task":
		m.taskStates[p.EntityID] = p.ToState
	case "room_instance":
		m.instStates[p.EntityID] = p.ToState
	case "seat":
		m.seatStates[p.EntityID] = p.ToState
	}
	return nil
}

func (m *mockStore) SeatInstanceID(_ context.Context, seatID string) (string, error) {
	id, ok := m.seatInst[seatID]
	if !ok {
		return "", errors.New("seat not found")
	}
	return id, nil
}

func (m *mockStore) InstanceTaskID(_ context.Context, instID string) (string, error) {
	id, ok := m.instTask[instID]
	if !ok {
		return "", errors.New("instance not found")
	}
	return id, nil
}

func (m *mockStore) InstanceSeatIDs(_ context.Context, instID string) ([]string, error) {
	ids := m.instSeats[instID]
	return ids, nil
}

func (m *mockStore) ActiveInstanceID(_ context.Context, taskID string) (string, error) {
	id, ok := m.taskActiveInst[taskID]
	if !ok {
		return "", errors.New("no active instance")
	}
	return id, nil
}

func (m *mockStore) HumanReviewRequired(_ context.Context, instID string) (bool, error) {
	hr, ok := m.humanReview[instID]
	if !ok {
		return false, nil
	}
	return hr, nil
}

func (m *mockStore) findWritten(transitionID string) *WriteTransitionParams {
	for i := range m.written {
		if m.written[i].TransitionID == transitionID {
			return &m.written[i]
		}
	}
	return nil
}

func (m *mockStore) countWritten(transitionID string) int {
	n := 0
	for _, w := range m.written {
		if w.TransitionID == transitionID {
			n++
		}
	}
	return n
}

// ═══════════════════════════════════════════════════════════════════════════════
// Executor: Direct Transition Tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestExecutor_TaskTransition_PersistsAndLogs(t *testing.T) {
	ms := newMockStore()
	ms.taskStates["task-1"] = "created"
	ex := NewExecutor(ms)

	result, err := ex.ApplyTaskTransition(context.Background(), "task-1", TriggerAcceptTask,
		GuardInput{TaskType: "translate", AcceptedTaskTypes: []string{"translate"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.TransitionID != "T1" {
		t.Errorf("want T1, got %s", result.TransitionID)
	}
	if result.From != "created" || result.To != "accepted" {
		t.Errorf("want created→accepted, got %s→%s", result.From, result.To)
	}
	// Verify persistence was called.
	w := ms.findWritten("T1")
	if w == nil {
		t.Fatal("T1 transition not written")
	}
	if w.Entity != "task" || w.EntityID != "task-1" {
		t.Errorf("written entity: want task/task-1, got %s/%s", w.Entity, w.EntityID)
	}
	// Verify state was updated.
	if ms.taskStates["task-1"] != "accepted" {
		t.Errorf("task state not updated: %s", ms.taskStates["task-1"])
	}
}

func TestExecutor_GuardRejectsDoesNotPersist(t *testing.T) {
	ms := newMockStore()
	ms.taskStates["task-1"] = "created"
	ex := NewExecutor(ms)

	_, err := ex.ApplyTaskTransition(context.Background(), "task-1", TriggerAcceptTask,
		GuardInput{TaskType: "translate", AcceptedTaskTypes: []string{"summarize"}})
	if !errors.Is(err, ErrGuardRejected) {
		t.Fatalf("want ErrGuardRejected, got %v", err)
	}
	if len(ms.written) != 0 {
		t.Error("guard rejection should not write any transition")
	}
	if ms.taskStates["task-1"] != "created" {
		t.Error("state should not change on guard rejection")
	}
}

func TestExecutor_InstanceTransition_PersistsAndLogs(t *testing.T) {
	ms := newMockStore()
	ms.instStates["inst-1"] = "created"
	ms.instTask["inst-1"] = "task-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplyInstanceTransition(context.Background(), "inst-1", TriggerStart,
		GuardInput{ChainAssemblyOk: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.TransitionID != "R1" {
		t.Errorf("want R1, got %s", result.TransitionID)
	}
	w := ms.findWritten("R1")
	if w == nil {
		t.Fatal("R1 not written")
	}
	if w.TaskID != "task-1" || w.InstanceID != "inst-1" {
		t.Errorf("event context: want task-1/inst-1, got %s/%s", w.TaskID, w.InstanceID)
	}
}

func TestExecutor_SeatTransition_PersistsAndLogs(t *testing.T) {
	ms := newMockStore()
	ms.seatStates["seat-1"] = "idle"
	ms.seatInst["seat-1"] = "inst-1"
	ms.instTask["inst-1"] = "task-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplySeatTransition(context.Background(), "seat-1", TriggerReserve,
		GuardInput{AgentIDValid: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.TransitionID != "S1" {
		t.Errorf("want S1, got %s", result.TransitionID)
	}
	w := ms.findWritten("S1")
	if w == nil {
		t.Fatal("S1 not written")
	}
	if w.TaskID != "task-1" {
		t.Errorf("event context task: want task-1, got %s", w.TaskID)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Executor: Cascade Tests — S7 → R18
// ═══════════════════════════════════════════════════════════════════════════════

func TestExecutor_S7_AutoCascades_R18(t *testing.T) {
	ms := newMockStore()
	ms.seatStates["seat-1"] = "heartbeat_lost"
	ms.seatInst["seat-1"] = "inst-1"
	ms.instStates["inst-1"] = "running"
	ms.instTask["inst-1"] = "task-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplySeatTransition(context.Background(), "seat-1", TriggerGraceTimeout, GuardInput{})
	if err != nil {
		t.Fatal(err)
	}

	// S7: seat → released
	if result.TransitionID != "S7" || result.To != "released" {
		t.Fatalf("want S7→released, got %s→%s", result.TransitionID, result.To)
	}

	// Cascade: R18 should have fired automatically.
	if len(result.Cascaded) != 1 {
		t.Fatalf("want 1 cascade, got %d", len(result.Cascaded))
	}
	c := result.Cascaded[0]
	if c.TransitionID != "R18" {
		t.Errorf("cascade: want R18, got %s", c.TransitionID)
	}
	if c.From != "running" || c.To != "blocked" {
		t.Errorf("R18: want running→blocked, got %s→%s", c.From, c.To)
	}

	// Verify both transitions were persisted.
	if ms.findWritten("S7") == nil {
		t.Error("S7 not persisted")
	}
	if ms.findWritten("R18") == nil {
		t.Error("R18 not persisted")
	}

	// Verify final states.
	if ms.seatStates["seat-1"] != "released" {
		t.Errorf("seat: want released, got %s", ms.seatStates["seat-1"])
	}
	if ms.instStates["inst-1"] != "blocked" {
		t.Errorf("instance: want blocked, got %s", ms.instStates["inst-1"])
	}
}

func TestExecutor_S7_R18_FromRetrying(t *testing.T) {
	ms := newMockStore()
	ms.seatStates["seat-1"] = "heartbeat_lost"
	ms.seatInst["seat-1"] = "inst-1"
	ms.instStates["inst-1"] = "retrying"
	ms.instTask["inst-1"] = "task-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplySeatTransition(context.Background(), "seat-1", TriggerGraceTimeout, GuardInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Cascaded) != 1 || result.Cascaded[0].TransitionID != "R18" {
		t.Fatal("R18 should fire from retrying too")
	}
	if ms.instStates["inst-1"] != "blocked" {
		t.Errorf("instance: want blocked, got %s", ms.instStates["inst-1"])
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Executor: Cascade Tests — R3 → T5a/T5b + S9
// ═══════════════════════════════════════════════════════════════════════════════

func TestExecutor_R3_Cascades_T5a_And_S9(t *testing.T) {
	ms := newMockStore()
	ms.instStates["inst-1"] = "running"
	ms.instTask["inst-1"] = "task-1"
	ms.taskStates["task-1"] = "in_progress"
	ms.instSeats["inst-1"] = []string{"seat-1"}
	ms.seatStates["seat-1"] = "occupied"
	ms.seatInst["seat-1"] = "inst-1"
	ms.humanReview["inst-1"] = true
	ms.taskActiveInst["task-1"] = "inst-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplyInstanceTransition(context.Background(), "inst-1", TriggerGatePassed,
		GuardInput{IsFinalNode: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.TransitionID != "R3" || result.To != "completed" {
		t.Fatalf("want R3→completed, got %s→%s", result.TransitionID, result.To)
	}

	// Should cascade: T5a (task → pending_review) + S9 (seat → released)
	var gotTask, gotSeat bool
	for _, c := range result.Cascaded {
		if c.TransitionID == "T5a" && c.To == "pending_review" {
			gotTask = true
		}
		if c.TransitionID == "S9" && c.To == "released" {
			gotSeat = true
		}
	}
	if !gotTask {
		t.Error("R3 should cascade to T5a (human_review=true)")
	}
	if !gotSeat {
		t.Error("R3 should cascade to S9 (seat release)")
	}
	if ms.taskStates["task-1"] != "pending_review" {
		t.Errorf("task: want pending_review, got %s", ms.taskStates["task-1"])
	}
	if ms.seatStates["seat-1"] != "released" {
		t.Errorf("seat: want released, got %s", ms.seatStates["seat-1"])
	}
}

func TestExecutor_R3_Cascades_T5b_AutoApproved(t *testing.T) {
	ms := newMockStore()
	ms.instStates["inst-1"] = "running"
	ms.instTask["inst-1"] = "task-1"
	ms.taskStates["task-1"] = "in_progress"
	ms.instSeats["inst-1"] = []string{"seat-1"}
	ms.seatStates["seat-1"] = "occupied"
	ms.seatInst["seat-1"] = "inst-1"
	ms.humanReview["inst-1"] = false
	ms.taskActiveInst["task-1"] = "inst-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplyInstanceTransition(context.Background(), "inst-1", TriggerGatePassed,
		GuardInput{IsFinalNode: true})
	if err != nil {
		t.Fatal(err)
	}

	var gotT5b bool
	for _, c := range result.Cascaded {
		if c.TransitionID == "T5b" && c.To == "approved" {
			gotT5b = true
		}
	}
	if !gotT5b {
		t.Error("R3 should cascade to T5b (human_review=false)")
	}
	if ms.taskStates["task-1"] != "approved" {
		t.Errorf("task: want approved, got %s", ms.taskStates["task-1"])
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Executor: Cascade Tests — R5/R19/R20 → T6 + S9
// ═══════════════════════════════════════════════════════════════════════════════

func TestExecutor_R5_Cascades_T6_And_S9(t *testing.T) {
	ms := newMockStore()
	ms.instStates["inst-1"] = "running"
	ms.instTask["inst-1"] = "task-1"
	ms.taskStates["task-1"] = "in_progress"
	ms.instSeats["inst-1"] = []string{"seat-1"}
	ms.seatStates["seat-1"] = "occupied"
	ms.seatInst["seat-1"] = "inst-1"
	ms.taskActiveInst["task-1"] = "inst-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplyInstanceTransition(context.Background(), "inst-1", TriggerGateFailed,
		GuardInput{RetryCount: 3, MaxRetries: 3})
	if err != nil {
		t.Fatal(err)
	}
	if result.TransitionID != "R5" {
		t.Fatalf("want R5, got %s", result.TransitionID)
	}

	var gotT6, gotS9 bool
	for _, c := range result.Cascaded {
		if c.TransitionID == "T6" && c.To == "failed" {
			gotT6 = true
		}
		if c.TransitionID == "S9" && c.To == "released" {
			gotS9 = true
		}
	}
	if !gotT6 {
		t.Error("R5 should cascade to T6 (task → failed)")
	}
	if !gotS9 {
		t.Error("R5 should cascade to S9 (seat → released)")
	}
}

func TestExecutor_R19_Cascades_T6_And_S9(t *testing.T) {
	ms := newMockStore()
	ms.instStates["inst-1"] = "blocked"
	ms.instTask["inst-1"] = "task-1"
	ms.taskStates["task-1"] = "in_progress"
	ms.instSeats["inst-1"] = []string{"seat-1"}
	ms.seatStates["seat-1"] = "released" // already released from S7
	ms.seatInst["seat-1"] = "inst-1"
	ms.taskActiveInst["task-1"] = "inst-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplyInstanceTransition(context.Background(), "inst-1", TriggerBlockedTimeout,
		GuardInput{BlockedDuration: 3600, MaxBlockedDuration: 3600})
	if err != nil {
		t.Fatal(err)
	}
	if result.TransitionID != "R19" {
		t.Fatalf("want R19, got %s", result.TransitionID)
	}

	var gotT6 bool
	for _, c := range result.Cascaded {
		if c.TransitionID == "T6" {
			gotT6 = true
		}
	}
	if !gotT6 {
		t.Error("R19 should cascade to T6")
	}
	if ms.taskStates["task-1"] != "failed" {
		t.Errorf("task: want failed, got %s", ms.taskStates["task-1"])
	}
}

func TestExecutor_R20_Cascades_T6_And_S9(t *testing.T) {
	ms := newMockStore()
	ms.instStates["inst-1"] = "blocked"
	ms.instTask["inst-1"] = "task-1"
	ms.taskStates["task-1"] = "in_progress"
	ms.instSeats["inst-1"] = []string{}
	ms.taskActiveInst["task-1"] = "inst-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplyInstanceTransition(context.Background(), "inst-1", TriggerResumeHardFailure,
		GuardInput{})
	if err != nil {
		t.Fatal(err)
	}
	if result.TransitionID != "R20" {
		t.Fatalf("want R20, got %s", result.TransitionID)
	}
	var gotT6 bool
	for _, c := range result.Cascaded {
		if c.TransitionID == "T6" {
			gotT6 = true
		}
	}
	if !gotT6 {
		t.Error("R20 should cascade to T6")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Executor: Cascade Tests — T7 → R7 → S9
// ═══════════════════════════════════════════════════════════════════════════════

func TestExecutor_T7_Cascades_R7_Then_S9(t *testing.T) {
	ms := newMockStore()
	ms.taskStates["task-1"] = "in_progress"
	ms.taskActiveInst["task-1"] = "inst-1"
	ms.instStates["inst-1"] = "running"
	ms.instTask["inst-1"] = "task-1"
	ms.instSeats["inst-1"] = []string{"seat-1"}
	ms.seatStates["seat-1"] = "occupied"
	ms.seatInst["seat-1"] = "inst-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplyTaskTransition(context.Background(), "task-1", TriggerAbandon, GuardInput{})
	if err != nil {
		t.Fatal(err)
	}
	if result.TransitionID != "T7" {
		t.Fatalf("want T7, got %s", result.TransitionID)
	}

	// T7 → R7 cascade
	if len(result.Cascaded) < 1 {
		t.Fatal("T7 should cascade to R7")
	}
	r7 := result.Cascaded[0]
	if r7.TransitionID != "R7" || r7.To != "failed" {
		t.Errorf("cascade: want R7→failed, got %s→%s", r7.TransitionID, r7.To)
	}

	// R7 → S9 cascade (nested)
	var gotS9 bool
	for _, c := range r7.Cascaded {
		if c.TransitionID == "S9" && c.To == "released" {
			gotS9 = true
		}
	}
	if !gotS9 {
		t.Error("R7 should cascade to S9 (seat release)")
	}

	// Verify all final states.
	if ms.taskStates["task-1"] != "failed" {
		t.Errorf("task: want failed, got %s", ms.taskStates["task-1"])
	}
	if ms.instStates["inst-1"] != "failed" {
		t.Errorf("instance: want failed, got %s", ms.instStates["inst-1"])
	}
	if ms.seatStates["seat-1"] != "released" {
		t.Errorf("seat: want released, got %s", ms.seatStates["seat-1"])
	}

	// Verify write count: T7 + R7 + S9 = 3.
	if len(ms.written) != 3 {
		t.Errorf("want 3 writes (T7+R7+S9), got %d", len(ms.written))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Executor: Abandon does NOT cascade back to Task
// ═══════════════════════════════════════════════════════════════════════════════

func TestExecutor_R7_DoesNot_CascadeToTask(t *testing.T) {
	// R7 is triggered by Task abandon (T7). It should cascade to S9 but NOT back to Task.
	ms := newMockStore()
	ms.instStates["inst-1"] = "running"
	ms.instTask["inst-1"] = "task-1"
	ms.taskStates["task-1"] = "failed" // already failed from T7
	ms.instSeats["inst-1"] = []string{"seat-1"}
	ms.seatStates["seat-1"] = "occupied"
	ms.seatInst["seat-1"] = "inst-1"
	ex := NewExecutor(ms)

	result, err := ex.ApplyInstanceTransition(context.Background(), "inst-1", TriggerAbandon, GuardInput{})
	if err != nil {
		t.Fatal(err)
	}
	// R7 should only cascade to S9, not back to Task.
	for _, c := range result.Cascaded {
		if c.Entity == "task" {
			t.Error("R7 should NOT cascade to task (abandon comes from task)")
		}
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Executor: Transition count matches spec (R1-R20, no R18b)
// ═══════════════════════════════════════════════════════════════════════════════

func TestInstance_TransitionIDs_MatchSpec(t *testing.T) {
	// Spec defines R1-R20. Verify every ID in the table is in {R1..R20}.
	validIDs := map[string]bool{
		"R1": true, "R2": true, "R3": true, "R4": true, "R5": true,
		"R6": true, "R7": true, "R8": true, "R9": true, "R10": true,
		"R11": true, "R12": true, "R13": true, "R14": true, "R15": true,
		"R16": true, "R17": true, "R18": true, "R19": true, "R20": true,
	}
	for _, tr := range InstanceTransitions {
		if !validIDs[tr.ID] {
			t.Errorf("unexpected transition ID %q (spec defines R1-R20 only)", tr.ID)
		}
	}
}
