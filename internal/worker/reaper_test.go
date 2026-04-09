package worker

import (
	"context"
	"testing"
	"time"
)

type mockReaperStore struct {
	staleSeats      []StaleSeat
	graceExpired    []GraceExpiredSeat
	timedOutBlocked []BlockedInstance

	heartbeatLostCalls []string
	releaseCalls       []releaseCall
	failCalls          []failCall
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

// Reaper sweep only runs discussion lease cleanup now.
// Execution room interference has been removed.

func TestReaper_NoInterference_EmptySweep(t *testing.T) {
	m := newMockReaperStore()
	m.staleSeats = []StaleSeat{{SeatID: "s1", InstanceID: "i1"}}
	m.graceExpired = []GraceExpiredSeat{{SeatID: "s2", InstanceID: "i2"}}
	m.timedOutBlocked = []BlockedInstance{{InstanceID: "i3", TaskID: "t3"}}

	reaper := NewReaper(m, time.Minute)
	reaper.RunOnce(context.Background())

	// None of the execution room sweeps should fire
	if len(m.heartbeatLostCalls) != 0 {
		t.Errorf("expected 0 heartbeat_lost, got %d", len(m.heartbeatLostCalls))
	}
	if len(m.releaseCalls) != 0 {
		t.Errorf("expected 0 release, got %d", len(m.releaseCalls))
	}
	if len(m.failCalls) != 0 {
		t.Errorf("expected 0 fail, got %d", len(m.failCalls))
	}
}
