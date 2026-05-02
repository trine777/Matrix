package fsm

// SoloState is solo_branch_sessions.state.
// Source: stoa/contracts/fsm.solo.v1.yaml.
//
// α scope note: Solo Branch behavior is γ-deferred. The FSM is
// implemented in α so the state space is defined consistently and γ
// can flip on by enabling triggers, not by changing the table.
type SoloState string

const (
	SoloLocked    SoloState = "locked"
	SoloDeducing  SoloState = "deducing"
	SoloProducing SoloState = "producing"
	SoloReleased  SoloState = "released"
)

// SoloEvent triggers a Solo FSM transition.
type SoloEvent string

const (
	SEvContextInjected     SoloEvent = "context_injected"
	SEvEnterProducing      SoloEvent = "enter_producing"
	SEvCandidatesSubmitted SoloEvent = "candidates_submitted"
	SEvTimeoutOrCrash      SoloEvent = "timeout_or_crash"
)

// soloTransitions: legal (state,event) → next.
var soloTransitions = map[SoloState]map[SoloEvent]SoloState{
	SoloLocked: {
		SEvContextInjected: SoloDeducing,
	},
	SoloDeducing: {
		SEvEnterProducing: SoloProducing,
		SEvTimeoutOrCrash: SoloReleased,
	},
	SoloProducing: {
		SEvCandidatesSubmitted: SoloReleased,
		SEvTimeoutOrCrash:      SoloReleased,
	},
	// Terminal.
	SoloReleased: {},
}

// SoloTerminalStates: states with no outgoing edges.
var SoloTerminalStates = map[SoloState]bool{
	SoloReleased: true,
}

// SoloTransition returns the next solo session state.
func SoloTransition(current SoloState, event SoloEvent) (SoloState, error) {
	if SoloTerminalStates[current] {
		return current, ErrTerminalState
	}
	row, ok := soloTransitions[current]
	if !ok {
		return current, ErrInvalidTransition
	}
	next, ok := row[event]
	if !ok {
		return current, ErrInvalidTransition
	}
	return next, nil
}
