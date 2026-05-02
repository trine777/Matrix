// Package fsm holds the four pure state machines that govern Stoa
// d35-aware room_instances and resolutions:
//
//   - Meeting   (room_instances.d35_state)  — the discussion lifecycle
//   - Decision  (resolutions.d35_state)     — binding decision lifecycle
//   - Lock      (agent_locks composite)      — agent_lock + seat_lease state
//   - Solo      (solo_branch_sessions.state) — per-agent solo session
//
// Each FSM is implemented as a table-driven Go module with zero IO.
// Service layers (discussion, decision_library, agent_lock, etc.) call
// fsm.<Name>Transition(currentState, event) → (nextState, error) inside
// transactions; persistence and side effects sit outside the FSM.
//
// Source of truth for transition tables: stoa/contracts/fsm.{name}.v1.yaml.
// Property tests assert the invariants stated in those YAML files.
package fsm

import "errors"

// ErrInvalidTransition is returned by every Transition function when
// the (state, event) pair is not in the canonical table.
var ErrInvalidTransition = errors.New("fsm: invalid transition")

// ErrTerminalState is returned when an event is dispatched to a state
// that has no outgoing edges (resolved, abandoned, terminated, etc.).
var ErrTerminalState = errors.New("fsm: terminal state has no outgoing transitions")

// Actor enumerates who may issue an event. Used only for documentation +
// service-layer authorization checks; the FSM itself is permissive on
// actor and only enforces structural correctness.
type Actor string

const (
	ActorHuman  Actor = "human"
	ActorChair  Actor = "chair"
	ActorAgent  Actor = "agent"
	ActorSystem Actor = "system"
	ActorReaper Actor = "reaper"
	ActorCron   Actor = "cron"
)
