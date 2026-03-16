package domain

import "testing"

func TestDefaultSeatPolicy(t *testing.T) {
	p := DefaultSeatPolicy()
	if p.MaxSeats != 1 {
		t.Errorf("MaxSeats: want 1, got %d", p.MaxSeats)
	}
	if !p.AllowTakeover {
		t.Error("AllowTakeover: want true")
	}
	if p.TTL != 300 {
		t.Errorf("TTL: want 300, got %d", p.TTL)
	}
	if p.GracePeriod != 30 {
		t.Errorf("GracePeriod: want 30, got %d", p.GracePeriod)
	}
}

func TestDefaultInstancePolicy(t *testing.T) {
	p := DefaultInstancePolicy()
	if p.MaxRetries != 3 {
		t.Errorf("MaxRetries: want 3, got %d", p.MaxRetries)
	}
	if p.MaxRevisionRounds != 3 {
		t.Errorf("MaxRevisionRounds: want 3, got %d", p.MaxRevisionRounds)
	}
	if p.MaxBlockedDuration != 3600 {
		t.Errorf("MaxBlockedDuration: want 3600, got %d", p.MaxBlockedDuration)
	}
	if p.HumanReviewRequired {
		t.Error("HumanReviewRequired: want false")
	}
}

func TestTaskStatusValues(t *testing.T) {
	expected := []TaskStatus{
		TaskStatusCreated, TaskStatusAccepted, TaskStatusAssigned,
		TaskStatusInProgress, TaskStatusPendingReview, TaskStatusApproved,
		TaskStatusRejected, TaskStatusClosed, TaskStatusFailed,
	}
	if len(expected) != 9 {
		t.Fatalf("task statuses: want 9, got %d", len(expected))
	}
	for _, s := range expected {
		if s == "" {
			t.Error("empty task status")
		}
	}
}

func TestRoomInstanceStatusValues(t *testing.T) {
	expected := []RoomInstanceStatus{
		RoomInstanceStatusCreated, RoomInstanceStatusRunning,
		RoomInstanceStatusBlocked, RoomInstanceStatusRetrying,
		RoomInstanceStatusCompleted, RoomInstanceStatusFailed,
		RoomInstanceStatusArchived,
	}
	if len(expected) != 7 {
		t.Fatalf("room instance statuses: want 7, got %d", len(expected))
	}
}

func TestSeatStatusValues(t *testing.T) {
	expected := []SeatStatus{
		SeatStatusIdle, SeatStatusReserved, SeatStatusOccupied,
		SeatStatusHeartbeatLost, SeatStatusReleased, SeatStatusRecycled,
	}
	if len(expected) != 6 {
		t.Fatalf("seat statuses: want 6, got %d", len(expected))
	}
}

func TestReviewDecisionValues(t *testing.T) {
	expected := []ReviewDecision{
		ReviewDecisionApproved, ReviewDecisionRejected,
		ReviewDecisionForceSelect, ReviewDecisionAutoApproved,
	}
	if len(expected) != 4 {
		t.Fatalf("review decisions: want 4, got %d", len(expected))
	}
}

func TestAssetStatusLifecycle(t *testing.T) {
	// candidate -> stable -> deprecated -> archived
	lifecycle := []AssetStatus{
		AssetStatusCandidate, AssetStatusStable,
		AssetStatusDeprecated, AssetStatusArchived,
	}
	if len(lifecycle) != 4 {
		t.Fatalf("asset statuses: want 4, got %d", len(lifecycle))
	}
}
