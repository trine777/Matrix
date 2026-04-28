package fsm

import (
	"errors"
	"testing"
)

func TestSolo_should_advance_locked_to_deducing_on_context_injected(t *testing.T) {
	got, err := SoloTransition(SoloLocked, SEvContextInjected)
	if err != nil || got != SoloDeducing {
		t.Errorf("locked → deducing failed: %v %v", got, err)
	}
}

func TestSolo_should_advance_deducing_to_producing(t *testing.T) {
	got, err := SoloTransition(SoloDeducing, SEvEnterProducing)
	if err != nil || got != SoloProducing {
		t.Errorf("deducing → producing failed: %v %v", got, err)
	}
}

func TestSolo_should_advance_producing_to_released_on_submit(t *testing.T) {
	got, err := SoloTransition(SoloProducing, SEvCandidatesSubmitted)
	if err != nil || got != SoloReleased {
		t.Errorf("producing → released failed: %v %v", got, err)
	}
}

func TestSolo_should_release_on_deducing_timeout(t *testing.T) {
	got, err := SoloTransition(SoloDeducing, SEvTimeoutOrCrash)
	if err != nil || got != SoloReleased {
		t.Errorf("deducing → released (timeout) failed: %v %v", got, err)
	}
}

func TestSolo_should_release_on_producing_timeout(t *testing.T) {
	got, err := SoloTransition(SoloProducing, SEvTimeoutOrCrash)
	if err != nil || got != SoloReleased {
		t.Errorf("producing → released (timeout) failed: %v %v", got, err)
	}
}

func TestSolo_should_reject_submit_from_locked(t *testing.T) {
	// Forbidden in fsm.solo.v1.yaml: must produce before release.
	_, err := SoloTransition(SoloLocked, SEvCandidatesSubmitted)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition; got %v", err)
	}
}

func TestSolo_should_reject_outgoing_event_from_released(t *testing.T) {
	_, err := SoloTransition(SoloReleased, SEvContextInjected)
	if !errors.Is(err, ErrTerminalState) {
		t.Errorf("expected ErrTerminalState; got %v", err)
	}
}

func TestSoloProperty_P2_released_reachable_from_any_non_terminal_in_at_most_3_events(t *testing.T) {
	// BFS check.
	visited := map[SoloState]int{SoloLocked: 0, SoloDeducing: 0, SoloProducing: 0}
	allEvents := []SoloEvent{SEvContextInjected, SEvEnterProducing, SEvCandidatesSubmitted, SEvTimeoutOrCrash}

	for from := range visited {
		queue := []struct {
			s     SoloState
			depth int
		}{{from, 0}}
		seen := map[SoloState]bool{from: true}
		reached := false
		for len(queue) > 0 {
			head := queue[0]
			queue = queue[1:]
			if head.s == SoloReleased {
				if head.depth > 3 {
					t.Errorf("released reachable from %s in depth %d (>3)", from, head.depth)
				}
				reached = true
				break
			}
			for _, ev := range allEvents {
				next, err := SoloTransition(head.s, ev)
				if err == nil && !seen[next] {
					seen[next] = true
					queue = append(queue, struct {
						s     SoloState
						depth int
					}{next, head.depth + 1})
				}
			}
		}
		if !reached {
			t.Errorf("released unreachable from %s", from)
		}
	}
}
