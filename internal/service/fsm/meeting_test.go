package fsm

import (
	"errors"
	"testing"
)

// --- happy-path transitions per fsm.meeting.v1.yaml -------------------------

func TestMeeting_should_advance_draft_to_seating_on_start_seating(t *testing.T) {
	got, err := MeetingTransition(MeetingDraft, EvStartSeating)
	if err != nil || got != MeetingSeating {
		t.Errorf("draft → seating failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_seating_to_running_on_self_check(t *testing.T) {
	got, err := MeetingTransition(MeetingSeating, EvAllSeatedSelfCheck)
	if err != nil || got != MeetingRunning {
		t.Errorf("seating → running failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_running_to_integrating_on_close_topic(t *testing.T) {
	got, err := MeetingTransition(MeetingRunning, EvCloseTopic)
	if err != nil || got != MeetingIntegrating {
		t.Errorf("running → integrating failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_integrating_to_pending_decision_on_candidates_returned(t *testing.T) {
	got, err := MeetingTransition(MeetingIntegrating, EvCandidatesReturned)
	if err != nil || got != MeetingPendingDecision {
		t.Errorf("integrating → pending_decision failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_pending_decision_to_resolved_on_pick(t *testing.T) {
	got, err := MeetingTransition(MeetingPendingDecision, EvPickResolution)
	if err != nil || got != MeetingResolved {
		t.Errorf("pending_decision → resolved failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_pending_decision_to_solo_branched_on_reject_all_solo(t *testing.T) {
	got, err := MeetingTransition(MeetingPendingDecision, EvRejectAllSolo)
	if err != nil || got != MeetingSoloBranched {
		t.Errorf("pending_decision → solo_branched failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_pending_decision_to_restarted_on_reject_all_restart(t *testing.T) {
	got, err := MeetingTransition(MeetingPendingDecision, EvRejectAllRestart)
	if err != nil || got != MeetingRestarted {
		t.Errorf("pending_decision → restarted failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_solo_branched_to_aggregating(t *testing.T) {
	got, err := MeetingTransition(MeetingSoloBranched, EvAllSolosFinished)
	if err != nil || got != MeetingAggregating {
		t.Errorf("solo_branched → aggregating failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_aggregating_to_pending_final(t *testing.T) {
	got, err := MeetingTransition(MeetingAggregating, EvCandidates3NReturned)
	if err != nil || got != MeetingPendingFinal {
		t.Errorf("aggregating → pending_final failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_pending_final_to_resolved_on_pick(t *testing.T) {
	got, err := MeetingTransition(MeetingPendingFinal, EvPickResolution)
	if err != nil || got != MeetingResolved {
		t.Errorf("pending_final → resolved failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_pending_final_to_abandoning_on_abandon(t *testing.T) {
	got, err := MeetingTransition(MeetingPendingFinal, EvAbandon)
	if err != nil || got != MeetingAbandoning {
		t.Errorf("pending_final → abandoning failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_abandoning_to_extracting_experiences(t *testing.T) {
	got, err := MeetingTransition(MeetingAbandoning, EvExtractionRequired)
	if err != nil || got != MeetingExtractingExperiences {
		t.Errorf("abandoning → extracting_experiences failed: got=%v err=%v", got, err)
	}
}

func TestMeeting_should_advance_extracting_to_abandoned_on_extraction_complete(t *testing.T) {
	got, err := MeetingTransition(MeetingExtractingExperiences, EvExtractionComplete)
	if err != nil || got != MeetingAbandoned {
		t.Errorf("extracting_experiences → abandoned failed: got=%v err=%v", got, err)
	}
}

// --- forbidden transitions (CR-B + sinks) -----------------------------------

func TestMeeting_should_reject_pending_decision_to_abandoning_directly(t *testing.T) {
	// CR-B v2.3: abandonment requires Solo Branch first.
	_, err := MeetingTransition(MeetingPendingDecision, EvAbandon)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition (CR-B violation); got %v", err)
	}
}

func TestMeeting_should_reject_running_to_resolved_directly(t *testing.T) {
	// Property P7: shortest_path(running, resolved) length >= 3.
	_, err := MeetingTransition(MeetingRunning, EvPickResolution)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition; got %v", err)
	}
}

func TestMeeting_should_reject_outgoing_event_from_resolved(t *testing.T) {
	_, err := MeetingTransition(MeetingResolved, EvCloseTopic)
	if !errors.Is(err, ErrTerminalState) {
		t.Errorf("expected ErrTerminalState; got %v", err)
	}
}

func TestMeeting_should_reject_outgoing_event_from_abandoned(t *testing.T) {
	_, err := MeetingTransition(MeetingAbandoned, EvAbandon)
	if !errors.Is(err, ErrTerminalState) {
		t.Errorf("expected ErrTerminalState; got %v", err)
	}
}

func TestMeeting_should_reject_outgoing_event_from_terminated(t *testing.T) {
	_, err := MeetingTransition(MeetingTerminated, EvAllSolosFinished)
	if !errors.Is(err, ErrTerminalState) {
		t.Errorf("expected ErrTerminalState; got %v", err)
	}
}

// --- emergency_stop universal coverage --------------------------------------

func TestMeeting_should_emergency_stop_from_every_active_phase_per_property_P1(t *testing.T) {
	activePhases := []MeetingState{
		MeetingSeating, MeetingRunning, MeetingIntegrating, MeetingPendingDecision,
		MeetingSoloBranched, MeetingAggregating, MeetingPendingFinal, MeetingRestarted,
		MeetingAbandoning, MeetingExtractingExperiences,
	}
	for _, s := range activePhases {
		got, err := MeetingTransition(s, EvEmergencyStop)
		if err != nil {
			t.Errorf("emergency_stop from %s: unexpected error %v", s, err)
		}
		if got != MeetingTerminated {
			t.Errorf("emergency_stop from %s should yield terminated; got %s", s, got)
		}
	}
}

func TestMeeting_should_reject_emergency_stop_from_draft(t *testing.T) {
	// draft has no agents engaged → no emergency to stop.
	_, err := MeetingTransition(MeetingDraft, EvEmergencyStop)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition; got %v", err)
	}
}

// --- property tests from fsm.meeting.v1.yaml --------------------------------

func TestMeetingProperty_P2_abandonment_reachable_only_via_solo_branch(t *testing.T) {
	// shortest_path(pending_decision, abandoned) goes through solo_branched.
	// Verify the only way to reach abandoning is from pending_final, which
	// is only reachable from aggregating, which is only reachable from
	// solo_branched.

	// Direct abandon from pending_decision must fail.
	if _, err := MeetingTransition(MeetingPendingDecision, EvAbandon); err == nil {
		t.Error("CR-B violation: pending_decision → abandon allowed")
	}

	// Path: pending_decision -RejectAllSolo→ solo_branched -AllSolosFinished→
	//       aggregating -Candidates3NReturned→ pending_final -Abandon→ abandoning.
	steps := []struct {
		from  MeetingState
		event MeetingEvent
		to    MeetingState
	}{
		{MeetingPendingDecision, EvRejectAllSolo, MeetingSoloBranched},
		{MeetingSoloBranched, EvAllSolosFinished, MeetingAggregating},
		{MeetingAggregating, EvCandidates3NReturned, MeetingPendingFinal},
		{MeetingPendingFinal, EvAbandon, MeetingAbandoning},
	}
	cur := MeetingPendingDecision
	for _, s := range steps {
		if cur != s.from {
			t.Fatalf("step expected from=%s, got %s", s.from, cur)
		}
		next, err := MeetingTransition(cur, s.event)
		if err != nil {
			t.Fatalf("step %s+%s failed: %v", s.from, s.event, err)
		}
		if next != s.to {
			t.Fatalf("step %s+%s: want %s, got %s", s.from, s.event, s.to, next)
		}
		cur = next
	}
}

func TestMeetingProperty_P3_extraction_mandatory_before_abandoned(t *testing.T) {
	// incoming_states(abandoned) == [extracting_experiences].
	// Try every state's events to see if any reach abandoned without going
	// through extracting_experiences.
	allEvents := []MeetingEvent{
		EvStartSeating, EvAllSeatedSelfCheck, EvCloseTopic, EvCandidatesReturned,
		EvPickResolution, EvRejectAllSolo, EvRejectAllRestart, EvAllSolosFinished,
		EvCandidates3NReturned, EvReviseDirection, EvAbandon, EvExtractionRequired,
		EvExtractionComplete, EvSpawnNewMeeting, EvEmergencyStop,
	}
	for s := range meetingTransitions {
		if s == MeetingExtractingExperiences {
			continue
		}
		for _, e := range allEvents {
			got, err := MeetingTransition(s, e)
			if err == nil && got == MeetingAbandoned {
				t.Errorf("path skips extraction: %s + %s → abandoned", s, e)
			}
		}
	}
}

func TestMeetingProperty_P4_terminal_states_have_no_outgoing(t *testing.T) {
	for s := range MeetingTerminalStates {
		// Try a wide range of events; all must error.
		events := []MeetingEvent{
			EvStartSeating, EvCloseTopic, EvPickResolution, EvAbandon, EvEmergencyStop,
		}
		for _, e := range events {
			if _, err := MeetingTransition(s, e); err == nil {
				t.Errorf("terminal state %s should reject event %s; got success", s, e)
			}
		}
	}
}

func TestMeetingProperty_P6_status_terminal_states_map_to_completed_or_failed(t *testing.T) {
	// Property P6 (revised against actual room_instance_status enum):
	// resolved/abandoned → completed; terminated → failed; else running.
	cases := map[MeetingState]string{
		MeetingDraft:                 "running",
		MeetingSeating:               "running",
		MeetingRunning:               "running",
		MeetingIntegrating:           "running",
		MeetingPendingDecision:       "running",
		MeetingSoloBranched:          "running",
		MeetingAggregating:           "running",
		MeetingPendingFinal:          "running",
		MeetingRestarted:             "running",
		MeetingAbandoning:            "running",
		MeetingExtractingExperiences: "running",
		MeetingResolved:              "completed",
		MeetingAbandoned:             "completed",
		MeetingTerminated:            "failed",
	}
	for s, want := range cases {
		if got := MeetingStatusFor(s); got != want {
			t.Errorf("status(%s): want %s, got %s", s, want, got)
		}
	}
}

// --- coverage smoke ---------------------------------------------------------

func TestMeeting_active_states_excludes_terminals(t *testing.T) {
	for _, s := range MeetingActiveStates() {
		if MeetingTerminalStates[s] {
			t.Errorf("active states include terminal %s", s)
		}
	}
}
