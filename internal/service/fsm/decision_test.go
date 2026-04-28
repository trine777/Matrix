package fsm

import (
	"errors"
	"testing"
)

func TestDecision_should_advance_active_to_dormant_on_unreferenced_90d(t *testing.T) {
	got, err := DecisionTransition(DecisionActive, DEvUnreferenced90d)
	if err != nil || got != DecisionDormant {
		t.Errorf("active→dormant failed: got=%v err=%v", got, err)
	}
}

func TestDecision_should_advance_active_to_challenged_on_challenge_initiated(t *testing.T) {
	got, err := DecisionTransition(DecisionActive, DEvChallengeInitiated)
	if err != nil || got != DecisionChallenged {
		t.Errorf("active→challenged failed: got=%v err=%v", got, err)
	}
}

func TestDecision_should_advance_active_to_deprecated_on_human_deprecate(t *testing.T) {
	got, err := DecisionTransition(DecisionActive, DEvHumanDeprecate)
	if err != nil || got != DecisionDeprecated {
		t.Errorf("active→deprecated failed: got=%v err=%v", got, err)
	}
}

func TestDecision_should_round_trip_active_dormant_active(t *testing.T) {
	mid, err := DecisionTransition(DecisionActive, DEvUnreferenced90d)
	if err != nil || mid != DecisionDormant {
		t.Fatalf("active→dormant: %v / %v", mid, err)
	}
	got, err := DecisionTransition(mid, DEvReferencedInNewTask)
	if err != nil || got != DecisionActive {
		t.Errorf("dormant→active failed: %v / %v", got, err)
	}
}

func TestDecision_should_advance_dormant_to_active_on_human_refresh(t *testing.T) {
	got, err := DecisionTransition(DecisionDormant, DEvHumanRefresh)
	if err != nil || got != DecisionActive {
		t.Errorf("dormant→active (refresh) failed: %v %v", got, err)
	}
}

func TestDecision_should_advance_dormant_to_expired_on_unreferenced_365d(t *testing.T) {
	got, err := DecisionTransition(DecisionDormant, DEvUnreferenced365d)
	if err != nil || got != DecisionExpired {
		t.Errorf("dormant→expired (365d) failed: %v %v", got, err)
	}
}

func TestDecision_should_advance_dormant_to_expired_on_past_expires_at(t *testing.T) {
	got, err := DecisionTransition(DecisionDormant, DEvPastExpiresAt)
	if err != nil || got != DecisionExpired {
		t.Errorf("dormant→expired (expires_at) failed: %v %v", got, err)
	}
}

func TestDecision_should_advance_challenged_to_superseded_on_pass(t *testing.T) {
	got, err := DecisionTransition(DecisionChallenged, DEvChallengePassed)
	if err != nil || got != DecisionSuperseded {
		t.Errorf("challenged→superseded failed: %v %v", got, err)
	}
}

func TestDecision_should_revert_challenged_to_active_on_fail(t *testing.T) {
	got, err := DecisionTransition(DecisionChallenged, DEvChallengeFailed)
	if err != nil || got != DecisionActive {
		t.Errorf("challenged→active failed: %v %v", got, err)
	}
}

// --- forbidden / terminal ---------------------------------------------------

func TestDecisionProperty_P2_challenged_outgoing_subset_active_or_superseded(t *testing.T) {
	// Verify by checking that challenge_failed or challenge_passed are the
	// only events that leave challenged.
	row := decisionTransitions[DecisionChallenged]
	if len(row) != 2 {
		t.Errorf("challenged should have 2 outgoing edges; got %d", len(row))
	}
	for _, target := range row {
		if target != DecisionActive && target != DecisionSuperseded {
			t.Errorf("challenged outgoing target %s not in {active, superseded}", target)
		}
	}
}

func TestDecisionProperty_P4_no_path_skips_dormant_before_expired(t *testing.T) {
	// incoming(expired) should be only [dormant].
	for s, row := range decisionTransitions {
		for _, next := range row {
			if next == DecisionExpired && s != DecisionDormant {
				t.Errorf("expired reachable from %s (not dormant) — violates P4", s)
			}
		}
	}
}

func TestDecisionProperty_P5_terminal_states_have_no_outgoing(t *testing.T) {
	for s := range DecisionTerminalStates {
		_, err := DecisionTransition(s, DEvHumanRefresh)
		if !errors.Is(err, ErrTerminalState) {
			t.Errorf("terminal %s should reject events; got %v", s, err)
		}
	}
}

func TestDecision_should_reject_direct_delete_via_no_event(t *testing.T) {
	// Decisions are immutable — supersede instead. We assert this by
	// confirming no transition exists from active to a terminal state
	// EXCEPT through a documented event (challenge → superseded; no
	// "delete" event exists in the table).
	for ev := range decisionTransitions[DecisionActive] {
		got, _ := DecisionTransition(DecisionActive, ev)
		if got == DecisionSuperseded {
			t.Errorf("active → superseded reachable in single step via %s; superseded should require challenge → pass chain", ev)
		}
	}
}

// --- inject behavior --------------------------------------------------------

func TestDecisionInject_active_should_be_hard_inject_visible_to_all(t *testing.T) {
	b := DecisionInject(DecisionActive)
	if b.Mode != InjectHard || b.Visibility != VisAll {
		t.Errorf("active inject behavior: %+v", b)
	}
}

func TestDecisionInject_dormant_should_be_warm_and_bypassable(t *testing.T) {
	b := DecisionInject(DecisionDormant)
	if b.Mode != InjectWarm || !b.Bypassable {
		t.Errorf("dormant inject behavior: %+v", b)
	}
}

func TestDecisionInject_challenged_should_be_hot_prompt_chair_only(t *testing.T) {
	b := DecisionInject(DecisionChallenged)
	if b.Mode != InjectHotPrompt || b.Visibility != VisChairOnly {
		t.Errorf("challenged inject behavior: %+v", b)
	}
}

func TestDecisionInject_superseded_expired_deprecated_should_no_inject_audit_only(t *testing.T) {
	for _, s := range []DecisionState{DecisionSuperseded, DecisionExpired, DecisionDeprecated} {
		b := DecisionInject(s)
		if b.Mode != InjectNone || b.Visibility != VisAuditOnly {
			t.Errorf("%s inject behavior: %+v", s, b)
		}
	}
}
