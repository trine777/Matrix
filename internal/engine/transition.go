package engine

import (
	"errors"
	"fmt"
)

// Domain errors.
var (
	ErrNoTransition  = errors.New("no transition defined for current state and trigger")
	ErrGuardRejected = errors.New("transition guard rejected")
	ErrTerminalState = errors.New("terminal state has no outgoing transitions")
)

// GuardInput carries all possible inputs for any guard across all three machines.
// Callers set only the fields relevant to the current transition.
type GuardInput struct {
	// Task guards
	TaskType          string
	AcceptedTaskTypes []string
	AgentVerified     bool
	InstanceCreated   bool
	ReviewExists      bool

	// Shared
	IsFinalNode         bool
	HumanReviewRequired bool
	RetryCount          int
	MaxRetries          int
	Revision            int
	MaxRevisionRounds   int
	BlockedDuration     int // seconds
	MaxBlockedDuration  int // seconds

	// Instance guards
	ChainAssemblyOk bool
	ContextFetchOk  bool
	ContextSoftFail bool

	// Seat guards
	AgentIDValid       bool
	LeaseGeneration    int
	ExpectedGeneration int
	InGracePeriod      bool
	InstanceStatus     string // for S8 guard
	IsAdminOverride    bool
}

// GuardFunc validates whether a transition is allowed.
// Returns nil if the guard passes, or an error explaining why it failed.
type GuardFunc func(input GuardInput) error

// Transition defines a single edge in a state machine.
type Transition struct {
	ID      string
	From    string
	Trigger string
	To      string
	Guard   GuardFunc // nil = always passes
}

// TransitionResult is the outcome of a successful Apply.
type TransitionResult struct {
	ID   string
	From string
	To   string
}

// Apply finds the matching transition for (currentState, trigger) and evaluates guards.
// Returns the first transition whose guard passes.
// If multiple transitions match with passing guards, returns the first (tables must be ordered).
func Apply(table []Transition, currentState, trigger string, input GuardInput) (TransitionResult, error) {
	var found bool
	var lastGuardErr error

	for _, t := range table {
		if t.From != currentState || t.Trigger != trigger {
			continue
		}
		found = true

		if t.Guard == nil {
			return TransitionResult{ID: t.ID, From: t.From, To: t.To}, nil
		}

		if err := t.Guard(input); err != nil {
			lastGuardErr = err
			continue
		}

		return TransitionResult{ID: t.ID, From: t.From, To: t.To}, nil
	}

	if !found {
		return TransitionResult{}, fmt.Errorf("%w: state=%s trigger=%s", ErrNoTransition, currentState, trigger)
	}
	return TransitionResult{}, fmt.Errorf("%w: %v", ErrGuardRejected, lastGuardErr)
}

// ValidTriggers returns all triggers available from the given state.
func ValidTriggers(table []Transition, currentState string) []string {
	seen := make(map[string]bool)
	var triggers []string
	for _, t := range table {
		if t.From == currentState && !seen[t.Trigger] {
			seen[t.Trigger] = true
			triggers = append(triggers, t.Trigger)
		}
	}
	return triggers
}

// IsTerminal returns true if no transitions exist from the given state.
func IsTerminal(table []Transition, state string) bool {
	for _, t := range table {
		if t.From == state {
			return false
		}
	}
	return true
}
