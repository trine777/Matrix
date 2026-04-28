package fsm

// MeetingState is room_instances.d35_state.
// Source: stoa/contracts/fsm.meeting.v1.yaml.
type MeetingState string

const (
	MeetingDraft                 MeetingState = "draft"
	MeetingSeating               MeetingState = "seating"
	MeetingRunning               MeetingState = "running"
	MeetingIntegrating           MeetingState = "integrating"
	MeetingPendingDecision       MeetingState = "pending_decision"
	MeetingSoloBranched          MeetingState = "solo_branched"
	MeetingAggregating           MeetingState = "aggregating"
	MeetingPendingFinal          MeetingState = "pending_final"
	MeetingRestarted             MeetingState = "restarted"
	MeetingAbandoning            MeetingState = "abandoning"
	MeetingExtractingExperiences MeetingState = "extracting_experiences"
	MeetingAbandoned             MeetingState = "abandoned"
	MeetingResolved              MeetingState = "resolved"
	MeetingTerminated            MeetingState = "terminated"
)

// MeetingEvent triggers a transition. Event names mirror PRD §6.2.
type MeetingEvent string

const (
	EvStartSeating         MeetingEvent = "start_seating"
	EvAllSeatedSelfCheck   MeetingEvent = "all_seated_self_check"
	EvCloseTopic           MeetingEvent = "close_topic"
	EvCandidatesReturned   MeetingEvent = "candidates_returned"
	EvPickResolution       MeetingEvent = "pick_resolution"
	EvRejectAllSolo        MeetingEvent = "reject_all_solo"
	EvRejectAllRestart     MeetingEvent = "reject_all_restart"
	EvAllSolosFinished     MeetingEvent = "all_solos_finished"
	EvCandidates3NReturned MeetingEvent = "candidates_3n_returned"
	EvReviseDirection      MeetingEvent = "revise_direction"
	EvAbandon              MeetingEvent = "abandon"
	EvExtractionRequired   MeetingEvent = "extraction_required"
	EvExtractionComplete   MeetingEvent = "extraction_complete"
	EvSpawnNewMeeting      MeetingEvent = "spawn_new_meeting"
	EvEmergencyStop        MeetingEvent = "emergency_stop"
)

// meetingTransitions: legal (state,event) → next_state.
var meetingTransitions = map[MeetingState]map[MeetingEvent]MeetingState{
	MeetingDraft: {
		EvStartSeating: MeetingSeating,
	},
	MeetingSeating: {
		EvAllSeatedSelfCheck: MeetingRunning,
	},
	MeetingRunning: {
		EvCloseTopic: MeetingIntegrating,
	},
	MeetingIntegrating: {
		EvCandidatesReturned: MeetingPendingDecision,
	},
	MeetingPendingDecision: {
		EvPickResolution:   MeetingResolved,
		EvRejectAllSolo:    MeetingSoloBranched,
		EvRejectAllRestart: MeetingRestarted,
	},
	MeetingSoloBranched: {
		EvAllSolosFinished: MeetingAggregating,
	},
	MeetingAggregating: {
		EvCandidates3NReturned: MeetingPendingFinal,
	},
	MeetingPendingFinal: {
		EvPickResolution:  MeetingResolved,
		EvReviseDirection: MeetingRestarted,
		EvAbandon:         MeetingAbandoning,
	},
	MeetingRestarted: {
		EvSpawnNewMeeting: MeetingTerminated, // closes parent meeting
	},
	MeetingAbandoning: {
		EvExtractionRequired: MeetingExtractingExperiences,
	},
	MeetingExtractingExperiences: {
		EvExtractionComplete: MeetingAbandoned,
	},
	// Terminal states (no outgoing edges):
	MeetingResolved:   {},
	MeetingAbandoned:  {},
	MeetingTerminated: {},
}

// emergencyStopApplies are the active phases from which emergency_stop
// transitions to terminated. Mirrors fsm.meeting.v1.yaml emergency_stop.applies_from.
var emergencyStopApplies = map[MeetingState]bool{
	MeetingSeating:               true,
	MeetingRunning:               true,
	MeetingIntegrating:           true,
	MeetingPendingDecision:       true,
	MeetingSoloBranched:          true,
	MeetingAggregating:           true,
	MeetingPendingFinal:          true,
	MeetingRestarted:             true,
	MeetingAbandoning:            true,
	MeetingExtractingExperiences: true,
}

// MeetingTerminalStates is the set of terminal states (status='done').
var MeetingTerminalStates = map[MeetingState]bool{
	MeetingResolved:   true,
	MeetingAbandoned:  true,
	MeetingTerminated: true,
}

// MeetingTransition returns the next state for (current, event), or
// ErrInvalidTransition if the pair is illegal. Pure function — no IO.
func MeetingTransition(current MeetingState, event MeetingEvent) (MeetingState, error) {
	// Emergency stop is universal across active phases.
	if event == EvEmergencyStop {
		if emergencyStopApplies[current] {
			return MeetingTerminated, nil
		}
		// Terminal states cannot be re-terminated.
		if MeetingTerminalStates[current] {
			return current, ErrTerminalState
		}
		// draft is the only non-terminal state where emergency_stop is illegal
		// (no agents have engaged yet — just delete the meeting).
		return current, ErrInvalidTransition
	}

	// Terminal states reject any other event.
	if MeetingTerminalStates[current] {
		return current, ErrTerminalState
	}

	row, ok := meetingTransitions[current]
	if !ok {
		return current, ErrInvalidTransition
	}
	next, ok := row[event]
	if !ok {
		return current, ErrInvalidTransition
	}
	return next, nil
}

// MeetingStatusFor returns the D21 lifecycle status that mirrors the
// d35_state per architecture §6.1. Architecture says {resolved,
// abandoned, terminated} → "done", but the actual room_instance_status
// PG enum (mig 001) only has {created, running, blocked, retrying,
// completed, failed, archived}. The mapping below is the closest fit:
//
//   resolved   → completed   (success path)
//   abandoned  → completed   (terminal but not failed — meta_unresolvable archived)
//   terminated → failed      (emergency_stop or unrecoverable abort)
//   <any non-terminal> → running
//
// Phase E will revisit if Solo Branch / abandon paths need finer-grained
// status mapping (γ scope).
func MeetingStatusFor(s MeetingState) string {
	switch s {
	case MeetingResolved, MeetingAbandoned:
		return "completed"
	case MeetingTerminated:
		return "failed"
	default:
		return "running"
	}
}

// MeetingActiveStates returns every non-terminal state. Used by tests
// and by emergency_stop validation.
func MeetingActiveStates() []MeetingState {
	out := make([]MeetingState, 0)
	for s := range meetingTransitions {
		if !MeetingTerminalStates[s] {
			out = append(out, s)
		}
	}
	return out
}
