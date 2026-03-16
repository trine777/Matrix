package pgstore

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Domain errors returned by Repository methods.
var (
	ErrNotFound            = errors.New("entity not found")
	ErrSetOnceAlreadySet   = errors.New("set-once field already has a value")
	ErrIdempotencyConflict = errors.New("idempotency conflict: same key, different body")
)

// Pool abstracts *pgxpool.Pool for testing.
type Pool interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Repository enforces domain invariants (W1, SO, transactions) on top of sqlc Queries.
// It is the sole entry point for persistence — callers must not use Queries directly.
type Repository struct {
	pool Pool
}

// NewRepository creates a Repository backed by the given connection pool.
func NewRepository(pool Pool) *Repository {
	return &Repository{pool: pool}
}

// Queries returns a Queries handle for read-only operations.
func (r *Repository) Queries() *Queries {
	return New(r.pool)
}

// ─── SO Guard: Task.matched_room_definition_id ────────────────────────────────
// SetMatchedRoomDefinition is null → set → frozen.
// Returns ErrSetOnceAlreadySet when the field already has a value.

func (r *Repository) SetTaskMatchedRoom(ctx context.Context, taskID, roomDefID string) (Task, error) {
	q := New(r.pool)
	task, err := q.SetMatchedRoomDefinition(ctx, SetMatchedRoomDefinitionParams{
		TaskID:                  taskID,
		MatchedRoomDefinitionID: pgtype.Text{String: roomDefID, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrSetOnceAlreadySet
	}
	return task, err
}

// ─── Transactional State Transitions ──────────────────────────────────────────
// Every state change writes both the status update AND an event log atomically.

func (r *Repository) TransitionTaskStatus(
	ctx context.Context,
	taskID string,
	newStatus TaskStatus,
	event CreateEventLogParams,
) (Task, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	task, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
		TaskID: taskID,
		Status: newStatus,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}

	if _, err := q.CreateEventLog(ctx, event); err != nil {
		return Task{}, err
	}

	return task, tx.Commit(ctx)
}

func (r *Repository) TransitionInstanceStatus(
	ctx context.Context,
	instanceID string,
	newStatus RoomInstanceStatus,
	event CreateEventLogParams,
) (RoomInstance, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RoomInstance{}, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	inst, err := q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
		InstanceID: instanceID,
		Status:     newStatus,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return RoomInstance{}, ErrNotFound
	}
	if err != nil {
		return RoomInstance{}, err
	}

	if _, err := q.CreateEventLog(ctx, event); err != nil {
		return RoomInstance{}, err
	}

	return inst, tx.Commit(ctx)
}

func (r *Repository) TransitionSeatStatus(
	ctx context.Context,
	seatID string,
	newStatus SeatStatus,
	event CreateEventLogParams,
) (Seat, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Seat{}, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	seat, err := q.UpdateSeatStatus(ctx, UpdateSeatStatusParams{
		SeatID: seatID,
		Status: newStatus,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Seat{}, ErrNotFound
	}
	if err != nil {
		return Seat{}, err
	}

	if _, err := q.CreateEventLog(ctx, event); err != nil {
		return Seat{}, err
	}

	return seat, tx.Commit(ctx)
}

// ─── Transactional Room Instance Creation ─────────────────────────────────────
// Creates instance + seat + updates task derived caches, all in one tx.

func (r *Repository) CreateRoomInstanceTx(
	ctx context.Context,
	instParams CreateRoomInstanceParams,
	seatParams CreateSeatParams,
	taskID string,
) (RoomInstance, Seat, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RoomInstance{}, Seat{}, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	inst, err := q.CreateRoomInstance(ctx, instParams)
	if err != nil {
		return RoomInstance{}, Seat{}, err
	}

	seat, err := q.CreateSeat(ctx, seatParams)
	if err != nil {
		return RoomInstance{}, Seat{}, err
	}

	// Refresh task derived caches.
	instances, err := q.ListRoomInstancesByTask(ctx, taskID)
	if err != nil {
		return RoomInstance{}, Seat{}, err
	}
	refs := make([]string, len(instances))
	maxRev := int32(0)
	for i, ri := range instances {
		refs[i] = ri.InstanceID
		if ri.Revision > maxRev {
			maxRev = ri.Revision
		}
	}
	if err := q.UpdateTaskDerivedCaches(ctx, UpdateTaskDerivedCachesParams{
		TaskID:          taskID,
		InstanceRefs:    refs,
		CurrentRevision: maxRev,
	}); err != nil {
		return RoomInstance{}, Seat{}, err
	}

	return inst, seat, tx.Commit(ctx)
}

// ─── Idempotent Write Pattern ─────────────────────────────────────────────────
// CheckIdempotency checks if the key has been seen before.
// Returns:
//   - (record, true, nil)            — repeat: same key + same body → return cached
//   - (record, false, Conflict)      — conflict: same key + different body → 422
//   - (_, false, nil)                — new: proceed with operation
//   - (_, false, err)                — unexpected error

func (r *Repository) CheckIdempotency(ctx context.Context, key, bodyHash string) (IdempotencyRecord, bool, error) {
	q := New(r.pool)
	rec, err := q.GetIdempotencyRecord(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return IdempotencyRecord{}, false, nil
	}
	if err != nil {
		return IdempotencyRecord{}, false, err
	}
	if rec.BodyHash == bodyHash {
		return rec, true, nil
	}
	return rec, false, ErrIdempotencyConflict
}

// RecordIdempotency stores the result of a successful idempotent operation.
func (r *Repository) RecordIdempotency(
	ctx context.Context,
	tx pgx.Tx,
	key, endpoint, bodyHash string,
	response json.RawMessage,
	statusCode int32,
) error {
	q := New(tx)
	_, err := q.CreateIdempotencyRecord(ctx, CreateIdempotencyRecordParams{
		Key:        key,
		Endpoint:   endpoint,
		BodyHash:   bodyHash,
		Response:   response,
		StatusCode: statusCode,
	})
	return err
}

// ─── Transactional Room Registration ─────────────────────────────────────────
// Creates room definition + auth registry entries + review ACL entries, all in one tx.

func (r *Repository) RegisterRoomTx(
	ctx context.Context,
	roomParams CreateRoomDefinitionParams,
	authEntries []CreateAuthEntryParams,
	aclEntries []CreateReviewACLParams,
) (RoomDefinition, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RoomDefinition{}, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	room, err := q.CreateRoomDefinition(ctx, roomParams)
	if err != nil {
		return RoomDefinition{}, err
	}

	for _, auth := range authEntries {
		auth.RoomDefinitionID = room.RoomDefinitionID
		if _, err := q.CreateAuthEntry(ctx, auth); err != nil {
			return RoomDefinition{}, err
		}
	}

	for _, acl := range aclEntries {
		acl.RoomDefinitionID = room.RoomDefinitionID
		if _, err := q.CreateReviewACL(ctx, acl); err != nil {
			return RoomDefinition{}, err
		}
	}

	return room, tx.Commit(ctx)
}

// ─── Transactional Review Submission ──────────────────────────────────────────
// Creates review record + updates task review ref + optionally transitions task status.

func (r *Repository) SubmitReviewTx(
	ctx context.Context,
	review CreateReviewRecordParams,
	taskStatus *TaskStatus, // nil = don't change task status
	event CreateEventLogParams,
) (ReviewRecord, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ReviewRecord{}, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	rec, err := q.CreateReviewRecord(ctx, review)
	if err != nil {
		return ReviewRecord{}, err
	}

	if err := q.UpdateTaskReviewRef(ctx, UpdateTaskReviewRefParams{
		TaskID:           review.TaskID,
		CurrentReviewRef: pgtype.Text{String: review.ReviewID, Valid: true},
	}); err != nil {
		return ReviewRecord{}, err
	}

	if taskStatus != nil {
		if _, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: review.TaskID,
			Status: *taskStatus,
		}); err != nil {
			return ReviewRecord{}, err
		}
	}

	if _, err := q.CreateEventLog(ctx, event); err != nil {
		return ReviewRecord{}, err
	}

	return rec, tx.Commit(ctx)
}
