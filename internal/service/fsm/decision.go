package fsm

// DecisionState is resolutions.d35_state.
// Source: stoa/contracts/fsm.decision.v1.yaml.
type DecisionState string

const (
	DecisionActive     DecisionState = "active"
	DecisionDormant    DecisionState = "dormant"
	DecisionChallenged DecisionState = "challenged"
	DecisionSuperseded DecisionState = "superseded"
	DecisionExpired    DecisionState = "expired"
	DecisionDeprecated DecisionState = "deprecated"
)

// DecisionEvent triggers a Decision FSM transition.
type DecisionEvent string

const (
	DEvUnreferenced90d         DecisionEvent = "unreferenced_90d"
	DEvChallengeInitiated      DecisionEvent = "challenge_initiated"
	DEvHumanDeprecate          DecisionEvent = "human_deprecate"
	DEvReferencedInNewTask     DecisionEvent = "referenced_in_new_task"
	DEvHumanRefresh            DecisionEvent = "human_refresh"
	DEvUnreferenced365d        DecisionEvent = "unreferenced_365d"
	DEvPastExpiresAt           DecisionEvent = "past_expires_at"
	DEvChallengePassed         DecisionEvent = "challenge_passed"
	DEvChallengeFailed         DecisionEvent = "challenge_failed"
)

// decisionTransitions: legal (state, event) → next.
var decisionTransitions = map[DecisionState]map[DecisionEvent]DecisionState{
	DecisionActive: {
		DEvUnreferenced90d:    DecisionDormant,
		DEvChallengeInitiated: DecisionChallenged,
		DEvHumanDeprecate:     DecisionDeprecated,
	},
	DecisionDormant: {
		DEvReferencedInNewTask: DecisionActive,
		DEvHumanRefresh:        DecisionActive,
		DEvUnreferenced365d:    DecisionExpired,
		DEvPastExpiresAt:       DecisionExpired,
	},
	DecisionChallenged: {
		DEvChallengePassed: DecisionSuperseded,
		DEvChallengeFailed: DecisionActive,
	},
	// Terminal states.
	DecisionSuperseded: {},
	DecisionExpired:    {},
	DecisionDeprecated: {},
}

// DecisionTerminalStates: states with no outgoing edges.
var DecisionTerminalStates = map[DecisionState]bool{
	DecisionSuperseded: true,
	DecisionExpired:    true,
	DecisionDeprecated: true,
}

// InjectMode is the task pre-dispatch behavior per state, per architecture
// §6.1 PRD table.
type InjectMode string

const (
	InjectHard      InjectMode = "hard_inject"
	InjectWarm      InjectMode = "warm_reference"
	InjectHotPrompt InjectMode = "hot_prompt"
	InjectNone      InjectMode = "no_inject"
)

// InjectVisibility scopes who sees an injected decision.
type InjectVisibility string

const (
	VisAll       InjectVisibility = "all"
	VisChairOnly InjectVisibility = "chair_only"
	VisAuditOnly InjectVisibility = "audit_only"
)

// InjectBehavior defines how a decision is injected into a new task.
type InjectBehavior struct {
	Mode       InjectMode
	Visibility InjectVisibility
	Bypassable bool
}

// decisionInjectBehavior: per-state inject policy.
var decisionInjectBehavior = map[DecisionState]InjectBehavior{
	DecisionActive:     {Mode: InjectHard, Visibility: VisAll},
	DecisionDormant:    {Mode: InjectWarm, Visibility: VisAll, Bypassable: true},
	DecisionChallenged: {Mode: InjectHotPrompt, Visibility: VisChairOnly},
	DecisionSuperseded: {Mode: InjectNone, Visibility: VisAuditOnly},
	DecisionExpired:    {Mode: InjectNone, Visibility: VisAuditOnly},
	DecisionDeprecated: {Mode: InjectNone, Visibility: VisAuditOnly},
}

// DecisionTransition returns the next state, or an error.
func DecisionTransition(current DecisionState, event DecisionEvent) (DecisionState, error) {
	if DecisionTerminalStates[current] {
		return current, ErrTerminalState
	}
	row, ok := decisionTransitions[current]
	if !ok {
		return current, ErrInvalidTransition
	}
	next, ok := row[event]
	if !ok {
		return current, ErrInvalidTransition
	}
	return next, nil
}

// DecisionInject returns the inject behavior for a given state. Pure
// lookup; service layer applies it during task pre-dispatch.
func DecisionInject(s DecisionState) InjectBehavior {
	if b, ok := decisionInjectBehavior[s]; ok {
		return b
	}
	return InjectBehavior{Mode: InjectNone, Visibility: VisAuditOnly}
}
