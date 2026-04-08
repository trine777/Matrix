package worker

import (
	"context"
	"testing"
	"time"
)

// --- Mock ReaperStore ---

type mockReaperStore struct {
	staleSeats     []StaleSeat
	graceExpired   []GraceExpiredSeat
	timedOutBlocked []BlockedInstance

	heartbeatLostCalls []string          // seat IDs
	releaseCalls       []releaseCall     // S7+R18
	failCalls          []failCall        // R19+T6
}

type releaseCall struct {
	SeatID     string
	InstanceID string
}

type failCall struct {
	InstanceID string
	TaskID     string
}

func newMockReaperStore() *mockReaperStore {
	return &mockReaperStore{}
}

func (m *mockReaperStore) ListStaleSeats(_ context.Context) ([]StaleSeat, error) {
	return m.staleSeats, nil
}

func (m *mockReaperStore) MarkHeartbeatLost(_ context.Context, seatID string) error {
	m.heartbeatLostCalls = append(m.heartbeatLostCalls, seatID)
	return nil
}

func (m *mockReaperStore) ListGraceExpiredSeats(_ context.Context) ([]GraceExpiredSeat, error) {
	return m.graceExpired, nil
}

func (m *mockReaperStore) ReleaseSeatAndBlockInstance(_ context.Context, seatID, instanceID string) error {
	m.releaseCalls = append(m.releaseCalls, releaseCall{seatID, instanceID})
	return nil
}

func (m *mockReaperStore) ListTimedOutBlockedInstances(_ context.Context) ([]BlockedInstance, error) {
	return m.timedOutBlocked, nil
}

func (m *mockReaperStore) FailBlockedInstance(_ context.Context, instanceID, taskID string) error {
	m.failCalls = append(m.failCalls, failCall{instanceID, taskID})
	return nil
}

func (m *mockReaperStore) ListLongRunningSeats(_ context.Context, _ time.Duration) ([]StaleSeat, error) {
	return nil, nil
}

func (m *mockReaperStore) ListExpiredDiscussionLeases(_ context.Context) ([]ExpiredLease, error) {
	return nil, nil
}

func (m *mockReaperStore) ReleaseLeaseAndPauseIfChair(_ context.Context, _, _, _, _ string) error {
	return nil
}

func (m *mockReaperStore) ListOrphanInProgressTasks(_ context.Context, _ time.Duration) ([]OrphanTask, error) {
	return nil, nil
}

func (m *mockReaperStore) ResetOrphanTask(_ context.Context, _ string) error {
	return nil
}

// --- AC1: S5 — Stale heartbeat → heartbeat_lost ---

func TestReaper_S5_HeartbeatLost(t *testing.T) {
	m := newMockReaperStore()
	m.staleSeats = []StaleSeat{
		{SeatID: "seat-1", InstanceID: "inst-1", LastHeartbeat: time.Now().Add(-10 * time.Minute), TTL: 300},
		{SeatID: "seat-2", InstanceID: "inst-2", LastHeartbeat: time.Now().Add(-20 * time.Minute), TTL: 300},
	}

	reaper := NewReaper(m, time.Minute)
	reaper.RunOnce(context.Background())

	if len(m.heartbeatLostCalls) != 2 {
		t.Fatalf("expected 2 heartbeat_lost calls, got %d", len(m.heartbeatLostCalls))
	}
	if m.heartbeatLostCalls[0] != "seat-1" || m.heartbeatLostCalls[1] != "seat-2" {
		t.Errorf("unexpected seat IDs: %v", m.heartbeatLostCalls)
	}
}

// --- AC2: S7+R18 — Grace expired → released + blocked ---

func TestReaper_S7_R18_GraceExpired(t *testing.T) {
	m := newMockReaperStore()
	m.graceExpired = []GraceExpiredSeat{
		{SeatID: "seat-3", InstanceID: "inst-3", LastHeartbeat: time.Now().Add(-15 * time.Minute)},
	}

	reaper := NewReaper(m, time.Minute)
	reaper.RunOnce(context.Background())

	if len(m.releaseCalls) != 1 {
		t.Fatalf("expected 1 release+block call, got %d", len(m.releaseCalls))
	}
	if m.releaseCalls[0].SeatID != "seat-3" || m.releaseCalls[0].InstanceID != "inst-3" {
		t.Errorf("unexpected release call: %+v", m.releaseCalls[0])
	}
}

// --- AC3: Task stays in_progress when instance becomes blocked ---
// (Verified by the absence of a FailBlockedInstance call when only grace expires.)

func TestReaper_TaskStaysInProgress_WhenBlocked(t *testing.T) {
	m := newMockReaperStore()
	// Only grace-expired seat, no timed-out blocked instances.
	m.graceExpired = []GraceExpiredSeat{
		{SeatID: "seat-4", InstanceID: "inst-4"},
	}

	reaper := NewReaper(m, time.Minute)
	reaper.RunOnce(context.Background())

	// ReleaseSeatAndBlockInstance is called (R18 blocks instance), but FailBlockedInstance is NOT called.
	if len(m.releaseCalls) != 1 {
		t.Fatalf("expected 1 release call, got %d", len(m.releaseCalls))
	}
	if len(m.failCalls) != 0 {
		t.Fatalf("task should NOT be failed — expected 0 fail calls, got %d", len(m.failCalls))
	}
}

// --- AC4: S6 grace period recovery ---
// S6 is tested in plugin_test.go (RecoverHeartbeat). The reaper just needs to NOT
// process seats that recovered. We verify the reaper only acts on what the store returns.

func TestReaper_NoStaleSeats_NoCalls(t *testing.T) {
	m := newMockReaperStore()
	// Empty — simulates all seats have active heartbeats or recovered via S6.

	reaper := NewReaper(m, time.Minute)
	reaper.RunOnce(context.Background())

	if len(m.heartbeatLostCalls) != 0 {
		t.Errorf("expected 0 heartbeat_lost calls, got %d", len(m.heartbeatLostCalls))
	}
	if len(m.releaseCalls) != 0 {
		t.Errorf("expected 0 release calls, got %d", len(m.releaseCalls))
	}
	if len(m.failCalls) != 0 {
		t.Errorf("expected 0 fail calls, got %d", len(m.failCalls))
	}
}

// --- AC5: R19+T6 — Blocked timeout → instance failed + task failed ---

func TestReaper_R19_T6_BlockedTimeout(t *testing.T) {
	m := newMockReaperStore()
	m.timedOutBlocked = []BlockedInstance{
		{InstanceID: "inst-5", TaskID: "task-5", BlockedAt: time.Now().Add(-1 * time.Hour)},
	}

	reaper := NewReaper(m, time.Minute)
	reaper.RunOnce(context.Background())

	if len(m.failCalls) != 1 {
		t.Fatalf("expected 1 fail call, got %d", len(m.failCalls))
	}
	if m.failCalls[0].InstanceID != "inst-5" || m.failCalls[0].TaskID != "task-5" {
		t.Errorf("unexpected fail call: %+v", m.failCalls[0])
	}
}

// --- Full sweep: all three chains in one cycle ---

func TestReaper_FullSweep(t *testing.T) {
	m := newMockReaperStore()
	m.staleSeats = []StaleSeat{{SeatID: "s1", InstanceID: "i1"}}
	m.graceExpired = []GraceExpiredSeat{{SeatID: "s2", InstanceID: "i2"}}
	m.timedOutBlocked = []BlockedInstance{{InstanceID: "i3", TaskID: "t3"}}

	reaper := NewReaper(m, time.Minute)
	reaper.RunOnce(context.Background())

	if len(m.heartbeatLostCalls) != 1 {
		t.Errorf("S5: expected 1, got %d", len(m.heartbeatLostCalls))
	}
	if len(m.releaseCalls) != 1 {
		t.Errorf("S7+R18: expected 1, got %d", len(m.releaseCalls))
	}
	if len(m.failCalls) != 1 {
		t.Errorf("R19+T6: expected 1, got %d", len(m.failCalls))
	}
}
