package fsm

// LockState is the LOGICAL state of an agent_locks row. It is derived
// from columns:
//   - row absent or expired → free
//   - row present, parked_main_instance IS NULL → locked_to_main
//   - row present, parked_main_instance IS NOT NULL → locked_to_solo
//
// Source: stoa/contracts/fsm.lock.v1.yaml.
type LockState string

const (
	LockFree          LockState = "free"
	LockLockedToMain  LockState = "locked_to_main"
	LockLockedToSolo  LockState = "locked_to_solo"
)

// LockEvent corresponds to one of the helper invocations in the
// agent_lock package (Phase B M8). Names match the fsm.lock.v1.yaml
// contract.
type LockEvent string

const (
	LEvJoinSeatAtomic         LockEvent = "join_seat_atomic"
	LEvReleaseNormal          LockEvent = "release_normal"
	LEvReleaseMeetingResolved LockEvent = "release_meeting_resolved"
	LEvReleaseEmergencyStop   LockEvent = "release_emergency_stop"
	LEvHeartbeatTimeout       LockEvent = "heartbeat_timeout"
	LEvHumanForceRelease      LockEvent = "human_force_release"
	LEvTransferToSolo         LockEvent = "transfer_to_solo"
	LEvTransferBackToMain     LockEvent = "transfer_back_to_main"
	LEvSoloTimeoutFallback    LockEvent = "solo_timeout_fallback"
)

// lockTransitions: legal (state,event) → next_state.
var lockTransitions = map[LockState]map[LockEvent]LockState{
	LockFree: {
		LEvJoinSeatAtomic: LockLockedToMain,
	},
	LockLockedToMain: {
		LEvReleaseNormal:          LockFree,
		LEvReleaseMeetingResolved: LockFree,
		LEvReleaseEmergencyStop:   LockFree,
		LEvHeartbeatTimeout:       LockFree,
		LEvHumanForceRelease:      LockFree,
		LEvTransferToSolo:         LockLockedToSolo,
	},
	LockLockedToSolo: {
		LEvTransferBackToMain:  LockLockedToMain,
		LEvSoloTimeoutFallback: LockLockedToMain,
	},
}

// LockTransition returns the next lock state.
func LockTransition(current LockState, event LockEvent) (LockState, error) {
	row, ok := lockTransitions[current]
	if !ok {
		return current, ErrInvalidTransition
	}
	next, ok := row[event]
	if !ok {
		return current, ErrInvalidTransition
	}
	return next, nil
}

// LockReaperShouldSkip encodes the reaper rule (architecture §3.4.2):
// reaper skips locks where parked_main_instance IS NOT NULL (locked_to_solo).
// Pure predicate; agent_lock package consumes it during reaper sweeps.
func LockReaperShouldSkip(s LockState) bool {
	return s == LockLockedToSolo
}
