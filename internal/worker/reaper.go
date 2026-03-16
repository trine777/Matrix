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

// ReaperStore abstracts persistence for the reaper worker.
type ReaperStore interface {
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

func (r *Reaper) sweep(ctx context.Context) {
	r.sweepStaleSeats(ctx)
	r.sweepGraceExpired(ctx)
	r.sweepBlockedTimeout(ctx)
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
