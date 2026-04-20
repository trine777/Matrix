package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

func mustPool(t *testing.T) pgxmock.PgxPoolIface {
	t.Helper()
	mock, err := pgxmock.NewPool(pgxmock.QueryMatcherOption(pgxmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}
	return mock
}

// taskColumns lists every column in the tasks table, in SELECT * order.
var taskColumns = []string{
	"task_id", "task_type", "requester_id", "idempotency_key",
	"intent_hint", "input_payload", "requested_room_key",
	"matched_room_definition_id", "status", "current_review_ref",
	"created_at", "updated_at", "instance_refs", "current_revision", "score",
	"executor", "executor_mode", "dispatch",
}

func taskRow(id string, status TaskStatus) []any {
	now := time.Now()
	return []any{
		id, "test-type", "requester-1", "idem-key-1",
		pgtype.Text{}, json.RawMessage(`{}`), pgtype.Text{},
		pgtype.Text{String: "room-def-1", Valid: true}, status, pgtype.Text{},
		now, now, []string{}, int32(0), pgtype.Float8{},
		pgtype.Text{}, pgtype.Text{}, pgtype.Text{},
	}
}

// ─── SO Guard Tests ───────────────────────────────────────────────────────────

func TestSetTaskMatchedRoom_FirstSet_Succeeds(t *testing.T) {
	mock := mustPool(t)
	defer mock.Close()
	repo := NewRepository(mock)

	rows := pgxmock.NewRows(taskColumns).AddRow(taskRow("task-1", TaskStatusCreated)...)
	mock.ExpectQuery(setMatchedRoomDefinition).
		WithArgs("task-1", pgtype.Text{String: "room-def-1", Valid: true}).
		WillReturnRows(rows)

	task, err := repo.SetTaskMatchedRoom(context.Background(), "task-1", "room-def-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if task.TaskID != "task-1" {
		t.Errorf("task_id: want task-1, got %s", task.TaskID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestSetTaskMatchedRoom_AlreadySet_ReturnsError(t *testing.T) {
	mock := mustPool(t)
	defer mock.Close()
	repo := NewRepository(mock)

	// IS NULL guard fails → pgx.ErrNoRows
	mock.ExpectQuery(setMatchedRoomDefinition).
		WithArgs("task-1", pgtype.Text{String: "room-def-2", Valid: true}).
		WillReturnError(pgx.ErrNoRows)

	_, err := repo.SetTaskMatchedRoom(context.Background(), "task-1", "room-def-2")
	if !errors.Is(err, ErrSetOnceAlreadySet) {
		t.Fatalf("want ErrSetOnceAlreadySet, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

// ─── Transactional State Transition Tests ─────────────────────────────────────

var eventColumns = []string{
	"event_id", "instance_id", "task_id", "node_id",
	"event_type", "entity", "from_state", "to_state",
	"transition_id", "emitted_by", "payload", "created_at",
}

func eventRow() []any {
	return []any{
		"evt-1", "inst-1", "task-1", pgtype.Text{},
		"state_transition", EventEntityTask,
		pgtype.Text{String: "created", Valid: true},
		pgtype.Text{String: "accepted", Valid: true},
		pgtype.Text{String: "T1", Valid: true},
		EventEmitterStateMachine, []byte(nil), time.Now(),
	}
}

func TestTransitionTaskStatus_Commits(t *testing.T) {
	mock := mustPool(t)
	defer mock.Close()
	repo := NewRepository(mock)

	mock.ExpectBegin()

	statusRow := pgxmock.NewRows(taskColumns).AddRow(taskRow("task-1", TaskStatusAccepted)...)
	mock.ExpectQuery(updateTaskStatus).
		WithArgs("task-1", TaskStatusAccepted).
		WillReturnRows(statusRow)

	evtRow := pgxmock.NewRows(eventColumns).AddRow(eventRow()...)
	mock.ExpectQuery(createEventLog).
		WithArgs(
			"evt-1", "inst-1", "task-1", pgtype.Text{},
			"state_transition", EventEntityTask,
			pgtype.Text{String: "created", Valid: true},
			pgtype.Text{String: "accepted", Valid: true},
			pgtype.Text{String: "T1", Valid: true},
			EventEmitterStateMachine, []byte(nil),
		).
		WillReturnRows(evtRow)

	mock.ExpectCommit()

	task, err := repo.TransitionTaskStatus(context.Background(), "task-1", TaskStatusAccepted,
		CreateEventLogParams{
			EventID:      "evt-1",
			InstanceID:   "inst-1",
			TaskID:       "task-1",
			EventType:    "state_transition",
			Entity:       EventEntityTask,
			FromState:    pgtype.Text{String: "created", Valid: true},
			ToState:      pgtype.Text{String: "accepted", Valid: true},
			TransitionID: pgtype.Text{String: "T1", Valid: true},
			EmittedBy:    EventEmitterStateMachine,
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if task.Status != TaskStatusAccepted {
		t.Errorf("status: want accepted, got %s", task.Status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestTransitionTaskStatus_RollsBackOnEventError(t *testing.T) {
	mock := mustPool(t)
	defer mock.Close()
	repo := NewRepository(mock)

	mock.ExpectBegin()

	statusRow := pgxmock.NewRows(taskColumns).AddRow(taskRow("task-1", TaskStatusAccepted)...)
	mock.ExpectQuery(updateTaskStatus).
		WithArgs("task-1", TaskStatusAccepted).
		WillReturnRows(statusRow)

	mock.ExpectQuery(createEventLog).
		WithArgs(
			"evt-1", "inst-1", "task-1", pgtype.Text{},
			"state_transition", EventEntityTask,
			pgtype.Text{String: "created", Valid: true},
			pgtype.Text{String: "accepted", Valid: true},
			pgtype.Text{String: "T1", Valid: true},
			EventEmitterStateMachine, []byte(nil),
		).
		WillReturnError(errors.New("event write failed"))

	mock.ExpectRollback()

	_, err := repo.TransitionTaskStatus(context.Background(), "task-1", TaskStatusAccepted,
		CreateEventLogParams{
			EventID:      "evt-1",
			InstanceID:   "inst-1",
			TaskID:       "task-1",
			EventType:    "state_transition",
			Entity:       EventEntityTask,
			FromState:    pgtype.Text{String: "created", Valid: true},
			ToState:      pgtype.Text{String: "accepted", Valid: true},
			TransitionID: pgtype.Text{String: "T1", Valid: true},
			EmittedBy:    EventEmitterStateMachine,
		},
	)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestTransitionTaskStatus_NotFound(t *testing.T) {
	mock := mustPool(t)
	defer mock.Close()
	repo := NewRepository(mock)

	mock.ExpectBegin()

	mock.ExpectQuery(updateTaskStatus).
		WithArgs("nonexistent", TaskStatusAccepted).
		WillReturnError(pgx.ErrNoRows)

	mock.ExpectRollback()

	_, err := repo.TransitionTaskStatus(context.Background(), "nonexistent", TaskStatusAccepted,
		CreateEventLogParams{
			EventID:   "evt-1",
			InstanceID: "inst-1",
			TaskID:    "nonexistent",
			EventType: "state_transition",
			Entity:    EventEntityTask,
			EmittedBy: EventEmitterStateMachine,
		},
	)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

// ─── Idempotency Tests ───────────────────────────────────────────────────────

var idempotencyColumns = []string{
	"key", "endpoint", "body_hash", "response", "status_code", "created_at",
}

func TestCheckIdempotency_NewKey_Proceed(t *testing.T) {
	mock := mustPool(t)
	defer mock.Close()
	repo := NewRepository(mock)

	mock.ExpectQuery(getIdempotencyRecord).
		WithArgs("key-1").
		WillReturnError(pgx.ErrNoRows)

	_, isRepeat, err := repo.CheckIdempotency(context.Background(), "key-1", "hash-abc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if isRepeat {
		t.Error("expected isRepeat=false for new key")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestCheckIdempotency_SameKeyBody_Repeat(t *testing.T) {
	mock := mustPool(t)
	defer mock.Close()
	repo := NewRepository(mock)

	row := pgxmock.NewRows(idempotencyColumns).
		AddRow("key-1", "/api/plugin/enter-room", "hash-abc", json.RawMessage(`{"ok":true}`), int32(200), time.Now())
	mock.ExpectQuery(getIdempotencyRecord).
		WithArgs("key-1").
		WillReturnRows(row)

	rec, isRepeat, err := repo.CheckIdempotency(context.Background(), "key-1", "hash-abc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !isRepeat {
		t.Error("expected isRepeat=true for same key + same body")
	}
	if rec.StatusCode != 200 {
		t.Errorf("status_code: want 200, got %d", rec.StatusCode)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestCheckIdempotency_SameKeyDiffBody_Conflict(t *testing.T) {
	mock := mustPool(t)
	defer mock.Close()
	repo := NewRepository(mock)

	row := pgxmock.NewRows(idempotencyColumns).
		AddRow("key-1", "/api/plugin/enter-room", "hash-abc", json.RawMessage(`{"ok":true}`), int32(200), time.Now())
	mock.ExpectQuery(getIdempotencyRecord).
		WithArgs("key-1").
		WillReturnRows(row)

	_, _, err := repo.CheckIdempotency(context.Background(), "key-1", "hash-DIFFERENT")
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("want ErrIdempotencyConflict, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}
