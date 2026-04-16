package pgstore

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/worker"
)

// ReaperStore implements worker.ReaperStore backed by PostgreSQL.
type ReaperStore struct {
	pool               Pool
	defaultMaxBlocked  time.Duration // default max_blocked_duration from instance_policy
}

func NewReaperStore(pool Pool) *ReaperStore {
	return &ReaperStore{
		pool:              pool,
		defaultMaxBlocked: 30 * time.Minute,
	}
}

func (s *ReaperStore) ListStaleSeats(ctx context.Context) ([]worker.StaleSeat, error) {
	// Liveness = GREATEST(last_heartbeat, last_artifact_time, instance.updated_at).
	// Even if heartbeat is blocked by LLM call, recent artifact submission or
	// node advance proves the agent is alive. Only mark stale if ALL signals are old.
	now := time.Now()
	rows, err := s.pool.Query(ctx, `
		SELECT s.seat_id, s.instance_id, s.last_heartbeat, s.ttl, s.grace_period,
		       GREATEST(
		           s.last_heartbeat,
		           i.updated_at,
		           COALESCE((SELECT MAX(a.created_at) FROM artifacts a WHERE a.instance_id = s.instance_id), s.last_heartbeat)
		       ) AS last_activity
		FROM seats s
		JOIN room_instances i ON i.instance_id = s.instance_id
		WHERE s.status = 'occupied'
		  AND i.status = 'running'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []worker.StaleSeat
	for rows.Next() {
		var seat worker.StaleSeat
		var ttl, grace int32
		var lastActivity time.Time
		if err := rows.Scan(&seat.SeatID, &seat.InstanceID, &seat.LastHeartbeat, &ttl, &grace, &lastActivity); err != nil {
			return nil, err
		}
		seat.TTL = int(ttl)
		seat.GracePeriod = int(grace)
		// Use last_activity (not just last_heartbeat) to judge staleness
		deadline := lastActivity.Add(time.Duration(ttl) * time.Second)
		if now.After(deadline) {
			result = append(result, seat)
		}
	}
	return result, nil
}

func (s *ReaperStore) ListLongRunningSeats(ctx context.Context, maxDuration time.Duration) ([]worker.StaleSeat, error) {
	// Node stall detection: agent may be alive (heartbeat OK) but stuck on a node.
	// Stalled = no artifact submitted on current node for > maxDuration.
	// Uses GREATEST(instance.updated_at, last artifact time) as last-progress signal.
	cutoff := time.Now().Add(-maxDuration)
	rows, err := s.pool.Query(ctx,
		`SELECT s.seat_id, s.instance_id, s.last_heartbeat, s.ttl, s.grace_period
		 FROM seats s
		 JOIN room_instances i ON i.instance_id = s.instance_id
		 WHERE s.status = 'occupied'
		   AND i.status = 'running'
		   AND GREATEST(
		       i.updated_at,
		       COALESCE((SELECT MAX(a.created_at) FROM artifacts a WHERE a.instance_id = s.instance_id), i.updated_at)
		   ) < $1`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []worker.StaleSeat
	for rows.Next() {
		var s worker.StaleSeat
		var ttl, grace int32
		if err := rows.Scan(&s.SeatID, &s.InstanceID, &s.LastHeartbeat, &ttl, &grace); err != nil {
			return nil, err
		}
		s.TTL = int(ttl)
		s.GracePeriod = int(grace)
		result = append(result, s)
	}
	return result, nil
}

func (s *ReaperStore) MarkHeartbeatLost(ctx context.Context, seatID string) error {
	q := New(s.pool)
	_, err := q.UpdateSeatStatus(ctx, UpdateSeatStatusParams{
		SeatID: seatID,
		Status: SeatStatusHeartbeatLost,
	})
	return err
}

func (s *ReaperStore) ListGraceExpiredSeats(ctx context.Context) ([]worker.GraceExpiredSeat, error) {
	now := time.Now()
	// Use GREATEST(last_heartbeat, instance.updated_at, last_artifact) as liveness signal
	rows, err := s.pool.Query(ctx, `
		SELECT s.seat_id, s.instance_id, s.last_heartbeat, s.ttl, s.grace_period,
		       GREATEST(
		           s.last_heartbeat,
		           COALESCE(i.updated_at, s.last_heartbeat),
		           COALESCE((SELECT MAX(a.created_at) FROM artifacts a WHERE a.instance_id = s.instance_id), s.last_heartbeat)
		       ) AS last_activity
		FROM seats s
		JOIN room_instances i ON i.instance_id = s.instance_id
		WHERE s.status = 'heartbeat_lost'
		  AND i.status = 'running'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []worker.GraceExpiredSeat
	for rows.Next() {
		var seatID, instanceID string
		var lastHB, lastActivity time.Time
		var ttl, grace int32
		if err := rows.Scan(&seatID, &instanceID, &lastHB, &ttl, &grace, &lastActivity); err != nil {
			return nil, err
		}
		graceDeadline := lastActivity.Add(
			time.Duration(ttl+grace) * time.Second,
		)
		if now.After(graceDeadline) {
			result = append(result, worker.GraceExpiredSeat{
				SeatID:        seatID,
				InstanceID:    instanceID,
				LastHeartbeat: lastHB,
			})
		}
	}
	return result, nil
}

func (s *ReaperStore) ReleaseSeatAndBlockInstance(ctx context.Context, seatID, instanceID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// S7: seat → released.
	if _, err := q.ReleaseSeat(ctx, seatID); err != nil {
		return err
	}

	// Get instance before mutating — need task_id and current status for event log.
	inst, err := q.GetRoomInstance(ctx, instanceID)
	if err != nil {
		return err
	}
	fromState := string(inst.Status) // running or retrying per R18 spec

	// R18: instance → blocked (agent_lost, resumable=true).
	if err := q.SetRoomInstanceBlocked(ctx, SetRoomInstanceBlockedParams{
		InstanceID:    instanceID,
		Resumable:     true,
		BlockedReason: pgtype.Text{String: "agent_lost", Valid: true},
	}); err != nil {
		return err
	}

	// Event log: S7.
	eventS7 := reaperEventID()
	if _, err := q.CreateEventLog(ctx, CreateEventLogParams{
		EventID:      eventS7,
		InstanceID:   instanceID,
		TaskID:       inst.TaskID,
		EventType:    "state_transition",
		Entity:       EventEntitySeat,
		FromState:    pgtype.Text{String: "heartbeat_lost", Valid: true},
		ToState:      pgtype.Text{String: "released", Valid: true},
		TransitionID: pgtype.Text{String: "S7", Valid: true},
		EmittedBy:    EventEmitterSystem,
	}); err != nil {
		return err
	}

	// Event log: R18.
	eventR18 := reaperEventID()
	if _, err := q.CreateEventLog(ctx, CreateEventLogParams{
		EventID:      eventR18,
		InstanceID:   instanceID,
		TaskID:       inst.TaskID,
		EventType:    "state_transition",
		Entity:       EventEntityRoomInstance,
		FromState:    pgtype.Text{String: fromState, Valid: true},
		ToState:      pgtype.Text{String: "blocked", Valid: true},
		TransitionID: pgtype.Text{String: "R18", Valid: true},
		EmittedBy:    EventEmitterSystem,
	}); err != nil {
		return err
	}

	// Reset task to accepted so it can be re-picked up by another agent.
	if _, err := tx.Exec(ctx,
		`UPDATE tasks SET status = 'accepted', updated_at = now() WHERE task_id = $1 AND status = 'in_progress'`,
		inst.TaskID,
	); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (s *ReaperStore) ListTimedOutBlockedInstances(ctx context.Context) ([]worker.BlockedInstance, error) {
	q := New(s.pool)
	// Get all blocked instances, then filter by max_blocked_duration from their room's instance_policy.
	now := time.Now()
	cutoff := pgtype.Timestamptz{Time: now, Valid: true}
	instances, err := q.ListBlockedInstances(ctx, cutoff)
	if err != nil {
		return nil, err
	}
	var result []worker.BlockedInstance
	for _, inst := range instances {
		if !inst.BlockedAt.Valid {
			continue
		}
		maxBlocked := s.defaultMaxBlocked
		// Try to get room-specific max_blocked_duration.
		room, err := q.GetRoomDefinition(ctx, inst.RoomDefinitionID)
		if err == nil {
			maxBlocked = parseMaxBlockedDuration(room.InstancePolicy)
		}
		deadline := inst.BlockedAt.Time.Add(maxBlocked)
		if now.After(deadline) {
			result = append(result, worker.BlockedInstance{
				InstanceID: inst.InstanceID,
				TaskID:     inst.TaskID,
				BlockedAt:  inst.BlockedAt.Time,
			})
		}
	}
	return result, nil
}

func (s *ReaperStore) FailBlockedInstance(ctx context.Context, instanceID, taskID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// R19: instance → failed.
	if err := q.SetRoomInstanceFailed(ctx, SetRoomInstanceFailedParams{
		InstanceID:    instanceID,
		FailureReason: pgtype.Text{String: "blocked_timeout", Valid: true},
	}); err != nil {
		return err
	}

	// T6: task → failed.
	if _, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
		TaskID: taskID,
		Status: TaskStatusFailed,
	}); err != nil {
		return err
	}

	// Release any active seats for this instance (S9).
	seats, err := q.GetSeatByInstance(ctx, instanceID)
	if err != nil {
		return err
	}
	for _, seat := range seats {
		if seat.Status != SeatStatusReleased && seat.Status != SeatStatusRecycled {
			if _, err := q.ReleaseSeat(ctx, seat.SeatID); err != nil {
				return err
			}
		}
	}

	// Event logs.
	eventR19 := reaperEventID()
	if _, err := q.CreateEventLog(ctx, CreateEventLogParams{
		EventID:      eventR19,
		InstanceID:   instanceID,
		TaskID:       taskID,
		EventType:    "state_transition",
		Entity:       EventEntityRoomInstance,
		FromState:    pgtype.Text{String: "blocked", Valid: true},
		ToState:      pgtype.Text{String: "failed", Valid: true},
		TransitionID: pgtype.Text{String: "R19", Valid: true},
		EmittedBy:    EventEmitterSystem,
	}); err != nil {
		return err
	}

	eventT6 := reaperEventID()
	if _, err := q.CreateEventLog(ctx, CreateEventLogParams{
		EventID:      eventT6,
		InstanceID:   instanceID,
		TaskID:       taskID,
		EventType:    "state_transition",
		Entity:       EventEntityTask,
		FromState:    pgtype.Text{String: "in_progress", Valid: true},
		ToState:      pgtype.Text{String: "failed", Valid: true},
		TransitionID: pgtype.Text{String: "T6", Valid: true},
		EmittedBy:    EventEmitterSystem,
	}); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func reaperEventID() string {
	b := make([]byte, 8)
	_, _ = crand.Read(b)
	return "evt-" + hex.EncodeToString(b)
}

func parseMaxBlockedDuration(raw json.RawMessage) time.Duration {
	var policy struct {
		MaxBlockedDuration int `json:"max_blocked_duration"`
	}
	_ = json.Unmarshal(raw, &policy)
	if policy.MaxBlockedDuration <= 0 {
		return 30 * time.Minute
	}
	return time.Duration(policy.MaxBlockedDuration) * time.Second
}

// --- Discussion Room lease cleanup ---

func (s *ReaperStore) ListExpiredDiscussionLeases(ctx context.Context) ([]worker.ExpiredLease, error) {
	q := New(s.pool)
	rows, err := q.GetExpiredLeases(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]worker.ExpiredLease, len(rows))
	for i, r := range rows {
		result[i] = worker.ExpiredLease{
			LeaseID:   r.LeaseID,
			SessionID: r.SessionID,
			SeatRole:  r.SeatRole,
			RuntimeID: r.RuntimeID,
		}
	}
	return result, nil
}

func (s *ReaperStore) ReleaseLeaseAndPauseIfChair(ctx context.Context, leaseID, sessionID, seatRole, runtimeID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := New(tx)

	// Release the lease.
	if err := q.ReleaseSeatLease(ctx, ReleaseSeatLeaseParams{
		LeaseID:       leaseID,
		ReleaseReason: pgtype.Text{String: "timeout", Valid: true},
	}); err != nil {
		return err
	}

	// Release the agent runtime.
	if err := q.ReleaseAgentRuntime(ctx, runtimeID); err != nil {
		return err
	}

	// If chair seat expired, pause the session (integrity_pause).
	if seatRole == "chair" {
		// Get current session status.
		inst, err := q.GetDiscussionInstance(ctx, sessionID)
		if err != nil {
			return err
		}
		currentStatus := string(inst.Status)
		// Only pause if session is in an active state.
		if currentStatus == "running" || currentStatus == "concluding" || currentStatus == "seating" {
			if err := q.SetPausedFrom(ctx, SetPausedFromParams{
				InstanceID: sessionID,
				PausedFrom: pgtype.Text{String: currentStatus, Valid: true},
			}); err != nil {
				return err
			}
			if _, err := q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
				InstanceID: sessionID,
				Status:     RoomInstanceStatusPaused,
			}); err != nil {
				return err
			}
			// Write event log.
			evtID := make([]byte, 8)
			_, _ = crand.Read(evtID)
			_, _ = q.CreateEventLog(ctx, CreateEventLogParams{
				EventID:      "evt-" + hex.EncodeToString(evtID),
				InstanceID:   sessionID,
				TaskID:       inst.TaskID,
				EventType:    "integrity_pause",
				Entity:       EventEntityRoomInstance,
				FromState:    pgtype.Text{String: currentStatus, Valid: true},
				ToState:      pgtype.Text{String: "paused", Valid: true},
				TransitionID: pgtype.Text{String: "chair_timeout", Valid: true},
				EmittedBy:    EventEmitterSystem,
				Payload:      json.RawMessage(`{"reason":"chair heartbeat expired"}`),
			})
		}
	}

	return tx.Commit(ctx)
}

// ListOrphanInProgressTasks finds in_progress tasks with no occupied/heartbeat_lost seat
// for longer than the grace duration. These are orphaned after gateway restart.
func (s *ReaperStore) ListOrphanInProgressTasks(ctx context.Context, grace time.Duration) ([]worker.OrphanTask, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.task_id, t.updated_at
		FROM tasks t
		WHERE t.status = 'in_progress'
		  AND t.updated_at < now() - $1::interval
		  AND NOT EXISTS (
			SELECT 1 FROM room_instances ri
			JOIN seats s ON s.instance_id = ri.instance_id
			WHERE ri.task_id = t.task_id
			  AND ri.status = 'running'
			  AND s.status IN ('occupied', 'heartbeat_lost')
		  )`, grace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []worker.OrphanTask
	for rows.Next() {
		var o worker.OrphanTask
		if err := rows.Scan(&o.TaskID, &o.OrphanSince); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// ResetOrphanTask resets an orphaned in_progress task back to accepted.
func (s *ReaperStore) ResetOrphanTask(ctx context.Context, taskID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE tasks SET status = 'accepted', updated_at = now()
		WHERE task_id = $1 AND status = 'in_progress'`, taskID)
	return err
}
