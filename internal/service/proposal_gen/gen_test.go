package proposal_gen

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestGenerate_should_return_exactly_3_candidates(t *testing.T) {
	svc := New()
	got, err := svc.Generate(context.Background(), GenerateReq{
		MeetingID: "m1",
		SummaryText: "Should we adopt Stoa? The decision archive provides binding " +
			"context for every subsequent task. Backend favors integration; product wants " +
			"phased rollout; security flags PII concerns at evidence boundaries.",
		KeyPoints: []string{"binding context", "phased rollout", "PII concerns"},
		BindingScope: []string{"area-d35"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("nil set")
	}
	if len(got.Candidates) != 3 {
		t.Errorf("want 3 candidates; got %d", len(got.Candidates))
	}
}

func TestGenerate_should_meet_dispersion_threshold(t *testing.T) {
	svc := New()
	got, err := svc.Generate(context.Background(), GenerateReq{
		MeetingID: "m1",
		SummaryText: "Adopt Stoa to unify decision archival. Backend integration is " +
			"low-risk; product rollout deserves staging. Security needs PII redaction at evidence " +
			"boundaries before T2 storage. Cost is modest; benefit compounds across rooms.",
		KeyPoints: []string{"unify archive", "phased rollout", "PII redaction", "compounding benefit"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.DispersionScore < MinDispersion {
		t.Errorf("dispersion %.3f below threshold %.2f", got.DispersionScore, MinDispersion)
	}
}

func TestGenerate_should_label_three_distinct_angles(t *testing.T) {
	svc := New()
	got, _ := svc.Generate(context.Background(), GenerateReq{
		MeetingID: "m1",
		SummaryText: "decision summary " + strings.Repeat("alpha beta gamma delta epsilon ", 10),
	})
	angles := map[string]bool{}
	for _, c := range got.Candidates {
		angles[c.Angle] = true
	}
	for _, want := range []string{"maximalist", "minimalist", "balanced"} {
		if !angles[want] {
			t.Errorf("missing angle %s; got %v", want, angles)
		}
	}
}

func TestGenerate_should_reject_empty_summary(t *testing.T) {
	svc := New()
	_, err := svc.Generate(context.Background(), GenerateReq{MeetingID: "m1"})
	if !errors.Is(err, ErrEmptySummary) {
		t.Errorf("expected ErrEmptySummary; got %v", err)
	}
}

func TestGenerate_should_always_meet_threshold_with_deterministic_angle_profiles(t *testing.T) {
	// α invariant: the deterministic angle profiles guarantee dispersion
	// ≥ 0.3 regardless of summary content. ErrInsufficientDispersion is
	// reserved for γ when an LLM-generated candidate set may converge.
	// We assert here that even pathological inputs (1-char summary) yield
	// a valid set.
	svc := New()
	got, err := svc.Generate(context.Background(), GenerateReq{
		MeetingID: "m1", SummaryText: "x",
	})
	if err != nil {
		t.Errorf("deterministic profiles should always pass threshold; got %v", err)
	}
	if got != nil && got.DispersionScore < MinDispersion {
		t.Errorf("dispersion %.3f below threshold", got.DispersionScore)
	}
}

func TestComputeDispersion_should_be_1_for_disjoint_inputs(t *testing.T) {
	cs := [3]Candidate{
		{Rationale: "alpha beta gamma"},
		{Rationale: "one two three"},
		{Rationale: "red green blue"},
	}
	d := computeDispersion(cs)
	if d < 0.99 {
		t.Errorf("disjoint should yield ~1.0; got %.3f", d)
	}
}

func TestComputeDispersion_should_be_0_for_identical_inputs(t *testing.T) {
	cs := [3]Candidate{
		{Rationale: "the quick brown fox"},
		{Rationale: "the quick brown fox"},
		{Rationale: "the quick brown fox"},
	}
	d := computeDispersion(cs)
	if d > 0.05 {
		t.Errorf("identical should yield ~0; got %.3f", d)
	}
}

func TestJoinKeyPoints_should_rotate_per_angle(t *testing.T) {
	pts := []string{"A", "B", "C", "D"}
	max := joinKeyPoints(pts, "maximalist")
	min := joinKeyPoints(pts, "minimalist")
	bal := joinKeyPoints(pts, "balanced")
	if max == min || max == bal || min == bal {
		t.Errorf("orderings should differ: max=%q min=%q bal=%q", max, min, bal)
	}
}

func TestBagOfWords_should_drop_short_tokens_and_stopwords(t *testing.T) {
	bag := bagOfWords("The quick fox AND the lazy DOG")
	if bag["the"] || bag["and"] {
		t.Errorf("stopwords leaked: %v", bag)
	}
	if !bag["quick"] || !bag["lazy"] {
		t.Errorf("expected words missing: %v", bag)
	}
}

func TestJaccard_should_be_ratio_of_intersection_over_union(t *testing.T) {
	a := map[string]bool{"x": true, "y": true, "z": true}
	b := map[string]bool{"y": true, "z": true, "w": true}
	got := jaccard(a, b) // |inter|=2, |union|=4 → 0.5
	if got < 0.49 || got > 0.51 {
		t.Errorf("expected ~0.5; got %.3f", got)
	}
}
