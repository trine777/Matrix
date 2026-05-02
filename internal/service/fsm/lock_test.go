package fsm

import (
	"errors"
	"testing"
)

func TestLock_should_advance_free_to_main_on_join_seat_atomic(t *testing.T) {
	got, err := LockTransition(LockFree, LEvJoinSeatAtomic)
	if err != nil || got != LockLockedToMain {
		t.Errorf("free → locked_to_main failed: %v %v", got, err)
	}
}

func TestLock_should_release_main_to_free_on_normal_release(t *testing.T) {
	got, err := LockTransition(LockLockedToMain, LEvReleaseNormal)
	if err != nil || got != LockFree {
		t.Errorf("main → free (normal) failed: %v %v", got, err)
	}
}

func TestLock_should_release_main_to_free_on_emergency_stop(t *testing.T) {
	got, err := LockTransition(LockLockedToMain, LEvReleaseEmergencyStop)
	if err != nil || got != LockFree {
		t.Errorf("main → free (emergency) failed: %v %v", got, err)
	}
}

func TestLock_should_release_main_to_free_on_heartbeat_timeout(t *testing.T) {
	got, err := LockTransition(LockLockedToMain, LEvHeartbeatTimeout)
	if err != nil || got != LockFree {
		t.Errorf("main → free (timeout) failed: %v %v", got, err)
	}
}

func TestLock_should_transfer_main_to_solo(t *testing.T) {
	got, err := LockTransition(LockLockedToMain, LEvTransferToSolo)
	if err != nil || got != LockLockedToSolo {
		t.Errorf("main → solo failed: %v %v", got, err)
	}
}

func TestLock_should_transfer_solo_back_to_main(t *testing.T) {
	got, err := LockTransition(LockLockedToSolo, LEvTransferBackToMain)
	if err != nil || got != LockLockedToMain {
		t.Errorf("solo → main failed: %v %v", got, err)
	}
}

func TestLock_should_fallback_solo_to_main_on_timeout(t *testing.T) {
	got, err := LockTransition(LockLockedToSolo, LEvSoloTimeoutFallback)
	if err != nil || got != LockLockedToMain {
		t.Errorf("solo → main (timeout) failed: %v %v", got, err)
	}
}

func TestLock_should_reject_release_normal_from_solo(t *testing.T) {
	// Per fsm.lock.v1.yaml forbidden_transitions: solo cannot release directly.
	_, err := LockTransition(LockLockedToSolo, LEvReleaseNormal)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition; got %v", err)
	}
}

func TestLock_should_reject_join_from_locked_state(t *testing.T) {
	// Cannot join atomically when already locked.
	for _, from := range []LockState{LockLockedToMain, LockLockedToSolo} {
		_, err := LockTransition(from, LEvJoinSeatAtomic)
		if !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("from %s join_seat_atomic should fail; got %v", from, err)
		}
	}
}

func TestLock_should_reject_transfer_to_solo_from_free(t *testing.T) {
	_, err := LockTransition(LockFree, LEvTransferToSolo)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("free → solo (no main first) should fail; got %v", err)
	}
}

func TestLockReaperProperty_P5_skip_when_locked_to_solo(t *testing.T) {
	if !LockReaperShouldSkip(LockLockedToSolo) {
		t.Error("reaper must skip locked_to_solo")
	}
	if LockReaperShouldSkip(LockLockedToMain) {
		t.Error("reaper must NOT skip locked_to_main (TTL applies normally)")
	}
	if LockReaperShouldSkip(LockFree) {
		t.Error("reaper must NOT skip free (nothing to skip)")
	}
}
