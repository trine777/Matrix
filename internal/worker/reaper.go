package worker

import (
	"context"
	"log/slog"
	"time"
)

// StaleSeat represents an occupied seat whose TTL has expired.
type StaleSeat struct {
	SeatID        string
	InstanceID    string
	LastHeartbeat time.Time
	TTL           int // seconds
	GracePeriod   int // seconds
}

// GraceExpiredSeat represents a heartbeat_lost seat whose grace period has expired.
type GraceExpiredSeat struct {
	SeatID        string
	InstanceID    string
	LastHeartbeat time.Time
}

// BlockedInstance represents a blocked RoomInstance that may have timed out.
type BlockedInstance struct {
	InstanceID string
	TaskID     string
	BlockedAt  time.Time
}

// OrphanTask represents an in_progress task with no active seat.
type OrphanTask struct {
	TaskID      string
	OrphanSince time.Time
}

// ExpiredLease represents a discussion seat_lease whose heartbeat has expired.
type ExpiredLease struct {
	LeaseID    string
	SessionID  string
	SeatRole   string
	RuntimeID  string
}

// ReaperStore abstracts persistence for the reaper worker.
type ReaperStore interface {
	// --- Execution Room (existing) ---

	// ListStaleSeats returns occupied seats where last_heartbeat + TTL < now.
	ListStaleSeats(ctx context.Context) ([]StaleSeat, error)

	// MarkHeartbeatLost transitions an occupied seat to heartbeat_lost (S5).
	MarkHeartbeatLost(ctx context.Context, seatID string) error

	// ListGraceExpiredSeats returns heartbeat_lost seats whose grace period has expired.
	ListGraceExpiredSeats(ctx context.Context) ([]GraceExpiredSeat, error)

	// ReleaseSeatAndBlockInstance atomically: S7 (seat→released) + R18 (instance→blocked).
	ReleaseSeatAndBlockInstance(ctx context.Context, seatID, instanceID string) error

	// ListTimedOutBlockedInstances returns blocked instances past max_blocked_duration.
	ListTimedOutBlockedInstances(ctx context.Context) ([]BlockedInstance, error)

	// FailBlockedInstance atomically: R19 (instance→failed) + T6 (task→failed) + S9 (seat→released).
	FailBlockedInstance(ctx context.Context, instanceID, taskID string) error

	// ListLongRunningSeats returns occupied seats where heartbeat is alive but node execution
	// exceeds max_node_duration. Detects agent stuck (LLM hang, plugin bug).
	ListLongRunningSeats(ctx context.Context, maxDuration time.Duration) ([]StaleSeat, error)

	// --- Orphan task recovery ---

// ListOrphanInProgressTasks returns in_progress tasks with no occupied/heartbeat_lost seat
// for longer than the grace period. These are orphaned after gateway restart.
ListOrphanInProgressTasks(ctx context.Context, grace time.Duration) ([]OrphanTask, error)

// ResetOrphanTask resets an orphaned in_progress task back to accepted.
ResetOrphanTask(ctx context.Context, taskID string) error

// --- Discussion Room ---

	// ListExpiredDiscussionLeases returns active seat_leases past TTL+grace.
	ListExpiredDiscussionLeases(ctx context.Context) ([]ExpiredLease, error)

	// ReleaseLeaseAndPauseIfChair releases the lease. If the seat_role is "chair",
	// transitions the session to paused (integrity_pause).
	ReleaseLeaseAndPauseIfChair(ctx context.Context, leaseID, sessionID, seatRole, runtimeID string) error
}

// Reaper runs periodic background sweeps to detect and handle:
//   - S5: occupied seats with expired TTL → heartbeat_lost
//   - S7: heartbeat_lost seats past grace period → released + R18 (instance blocked)
//   - R19: blocked instances past max_blocked_duration → failed + T6 (task failed)
type Reaper struct {
	store    ReaperStore
	interval time.Duration
	logger   *slog.Logger
}

// NewReaper creates a reaper with the given sweep interval.
func NewReaper(store ReaperStore, interval time.Duration) *Reaper {
	return &Reaper{
		store:    store,
		interval: interval,
		logger:   slog.Default().With("component", "reaper"),
	}
}

// Run starts the reaper loop. It blocks until ctx is cancelled.
func (r *Reaper) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	r.logger.Info("reaper started", "interval", r.interval)
	for {
		select {
		case <-ctx.Done():
			r.logger.Info("reaper stopped")
			return
		case <-ticker.C:
			r.sweep(ctx)
		}
	}
}

// RunOnce executes a single sweep — useful for testing.
func (r *Reaper) RunOnce(ctx context.Context) {
	r.sweep(ctx)
}

const defaultMaxNodeDuration = 20 * time.Minute // node stall: no artifact for 20min = stuck

const defaultOrphanGrace = 60 * time.Second

func (r *Reaper) sweep(ctx context.Context) {
	r.sweepStaleSeats(ctx)
	r.sweepGraceExpired(ctx)
	r.sweepLongRunning(ctx)
	r.sweepOrphanTasks(ctx)
	r.sweepBlockedTimeout(ctx)
	r.sweepExpiredDiscussionLeases(ctx)
}

// sweepStaleSeats: S5 — occupied seats with expired TTL → heartbeat_lost.
func (r *Reaper) sweepStaleSeats(ctx context.Context) {
	seats, err := r.store.ListStaleSeats(ctx)
	if err != nil {
		r.logger.Error("list stale seats", "error", err)
		return
	}
	for _, s := range seats {
		if err := r.store.MarkHeartbeatLost(ctx, s.SeatID); err != nil {
			r.logger.Error("S5 heartbeat_lost", "seat_id", s.SeatID, "error", err)
			continue
		}
		r.logger.Info("S5 heartbeat_lost", "seat_id", s.SeatID, "instance_id", s.InstanceID)
	}
}

// sweepGraceExpired: S7 + R18 — heartbeat_lost seats past grace → released + instance blocked.
func (r *Reaper) sweepGraceExpired(ctx context.Context) {
	seats, err := r.store.ListGraceExpiredSeats(ctx)
	if err != nil {
		r.logger.Error("list grace-expired seats", "error", err)
		return
	}
	for _, s := range seats {
		if err := r.store.ReleaseSeatAndBlockInstance(ctx, s.SeatID, s.InstanceID); err != nil {
			r.logger.Error("S7+R18 release+block", "seat_id", s.SeatID, "error", err)
			continue
		}
		r.logger.Info("S7+R18 released+blocked", "seat_id", s.SeatID, "instance_id", s.InstanceID)
	}
}

// sweepLongRunning: detect agents that are alive (heartbeat OK) but stuck on a node too long.
// Directly releases seat + blocks instance + resets task. Does not go through heartbeat_lost
// because the agent's heartbeat would immediately restore the seat status.
func (r *Reaper) sweepLongRunning(ctx context.Context) {
	seats, err := r.store.ListLongRunningSeats(ctx, defaultMaxNodeDuration)
	if err != nil {
		r.logger.Error("list long-running seats", "error", err)
		return
	}
	for _, s := range seats {
		if err := r.store.ReleaseSeatAndBlockInstance(ctx, s.SeatID, s.InstanceID); err != nil {
			r.logger.Error("long-running → release+block", "seat_id", s.SeatID, "error", err)
			continue
		}
		r.logger.Warn("long-running node → released+blocked+task_reset",
			"seat_id", s.SeatID, "instance_id", s.InstanceID,
			"max_duration", defaultMaxNodeDuration)
	}
}

// sweepExpiredDiscussionLeases: release expired discussion leases.
// If the expired lease is the chair, pause the session (integrity_pause).
func (r *Reaper) sweepExpiredDiscussionLeases(ctx context.Context) {
	leases, err := r.store.ListExpiredDiscussionLeases(ctx)
	if err != nil {
		r.logger.Error("list expired discussion leases", "error", err)
		return
	}
	for _, l := range leases {
		if err := r.store.ReleaseLeaseAndPauseIfChair(ctx, l.LeaseID, l.SessionID, l.SeatRole, l.RuntimeID); err != nil {
			r.logger.Error("release discussion lease", "lease_id", l.LeaseID, "error", err)
			continue
		}
		if l.SeatRole == "chair" {
			r.logger.Warn("chair lease expired, session paused", "lease_id", l.LeaseID, "session_id", l.SessionID)
		} else {
			r.logger.Info("discussion lease released", "lease_id", l.LeaseID, "session_id", l.SessionID)
		}
	}
}

// sweepOrphanTasks: in_progress tasks with no occupied seat for > orphanGrace → reset to accepted.
// Covers gateway restart: plugin dies, heartbeat stops, reaper releases seat,
// but task stays in_progress with no active session. This rule resets it fast.
func (r *Reaper) sweepOrphanTasks(ctx context.Context) {
	orphans, err := r.store.ListOrphanInProgressTasks(ctx, defaultOrphanGrace)
	if err != nil {
		r.logger.Error("list orphan in_progress tasks", "error", err)
		return
	}
	for _, o := range orphans {
		if err := r.store.ResetOrphanTask(ctx, o.TaskID); err != nil {
			r.logger.Error("reset orphan task", "task_id", o.TaskID, "error", err)
			continue
		}
		r.logger.Warn("orphan task reset to accepted", "task_id", o.TaskID, "orphan_since", o.OrphanSince)
	}
}

// sweepBlockedTimeout: R19 + T6 — blocked instances past max_blocked_duration → failed.
func (r *Reaper) sweepBlockedTimeout(ctx context.Context) {
	instances, err := r.store.ListTimedOutBlockedInstances(ctx)
	if err != nil {
		r.logger.Error("list timed-out blocked", "error", err)
		return
	}
	for _, inst := range instances {
		if err := r.store.FailBlockedInstance(ctx, inst.InstanceID, inst.TaskID); err != nil {
			r.logger.Error("R19+T6 fail", "instance_id", inst.InstanceID, "error", err)
			continue
		}
		r.logger.Info("R19+T6 blocked->failed", "instance_id", inst.InstanceID, "task_id", inst.TaskID)
	}
}
