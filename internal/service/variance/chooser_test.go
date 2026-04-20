package variance

import (
	"math"
	"testing"
)

// Core formula sanity check — stable + high priority + full tag overlap +
// strong LCB + good feedback should cross the default 0.7 threshold.
func TestChoose_StrongFitEmitsRoute(t *testing.T) {
	bindings := []PathBinding{{
		PathID: "p1", Priority: 80, Maturity: "stable",
		Tags:         []string{"etl", "daily"},
		RunsTotal:    100, SuccessCount: 95,
		QualityAvg:   0.9, UsefulnessAvg: 0.85, SampleCount: 8,
	}}
	dec := Choose(TaskContext{Tags: []string{"etl"}}, bindings, DefaultConfig())
	if dec.Verdict != VerdictRoute {
		t.Errorf("verdict = %q, want route", dec.Verdict)
	}
	if dec.ChosenPathID != "p1" {
		t.Errorf("chosen = %q, want p1", dec.ChosenPathID)
	}
}

// Marginal band: score between 0.4 and 0.7 yields marginal_route.
func TestChoose_MarginalFit(t *testing.T) {
	bindings := []PathBinding{{
		PathID: "p1", Priority: 50, Maturity: "stable",
		Tags:         []string{"etl"},
		RunsTotal:    10, SuccessCount: 7,
	}}
	dec := Choose(TaskContext{Tags: []string{"etl"}}, bindings, DefaultConfig())
	if dec.Verdict != VerdictMarginalRoute {
		t.Errorf("verdict = %q with score=%v, want marginal_route",
			dec.Verdict, dec.ScoredBindings[0].Score)
	}
}

// Low-score + rule tier = request_evolution.
func TestChoose_RuleBelowEvolutionThresholdRequestsEvolution(t *testing.T) {
	bindings := []PathBinding{{
		PathID: "p1", Priority: 0, Maturity: "stable",
		Tags: []string{}, RunsTotal: 0,
	}}
	dec := Choose(TaskContext{Tags: []string{"invoice"}}, bindings,
		ChooseConfig{RouteThreshold: 0.7, EvolutionThreshold: 0.4, Tier: "rule"})
	if dec.Verdict != VerdictRequestEvolution {
		t.Errorf("verdict = %q, want request_evolution", dec.Verdict)
	}
	if dec.Reason == "" {
		t.Error("reason must be populated")
	}
}

// Low-score + non-rule tier = marginal_route + warning pointing at MW.
func TestChoose_NonRuleTierFlagsMetaWorkerInLowBand(t *testing.T) {
	bindings := []PathBinding{{
		PathID: "p1", Priority: 5, Maturity: "stable", Tags: []string{},
	}}
	dec := Choose(TaskContext{Tags: []string{"x"}}, bindings,
		ChooseConfig{RouteThreshold: 0.7, EvolutionThreshold: 0.4, Tier: "gemma"})
	if dec.Verdict != VerdictMarginalRoute {
		t.Errorf("verdict = %q, want marginal_route", dec.Verdict)
	}
	found := false
	for _, w := range dec.Warnings {
		if w != "" && containsIgnoreCase(w, "meta-worker") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected meta-worker warning, got %v", dec.Warnings)
	}
}

// PathHint pins the route without consulting the scorer.
func TestChoose_PathHintBypassesScoring(t *testing.T) {
	bindings := []PathBinding{
		{PathID: "p1", Priority: 99, Maturity: "stable"},
		{PathID: "p2", Priority: 0, Maturity: "stable"},
	}
	dec := Choose(TaskContext{PathHint: "p2"}, bindings, DefaultConfig())
	if dec.Verdict != VerdictRoute || dec.ChosenPathID != "p2" {
		t.Errorf("hint route failed: verdict=%q chosen=%q", dec.Verdict, dec.ChosenPathID)
	}
	if !dec.HintApplied {
		t.Error("HintApplied=false, want true")
	}
}

// PathHint pointing at deprecated path falls back to scoring + warns.
func TestChoose_PathHintDeprecatedFallsBackToScoring(t *testing.T) {
	bindings := []PathBinding{
		{PathID: "old", Priority: 99, Maturity: "deprecated"},
		{PathID: "new", Priority: 90, Maturity: "stable",
			Tags: []string{"x"}, RunsTotal: 50, SuccessCount: 48,
			QualityAvg: 0.9, UsefulnessAvg: 0.9, SampleCount: 10,
		},
	}
	dec := Choose(TaskContext{PathHint: "old", Tags: []string{"x"}},
		bindings, DefaultConfig())
	if dec.ChosenPathID != "new" {
		t.Errorf("expected fallback to 'new', got %q", dec.ChosenPathID)
	}
	if !hasWarningContaining(dec.Warnings, "hint_deprecated") {
		t.Errorf("expected hint_deprecated warning, got %v", dec.Warnings)
	}
}

// Unknown PathHint is a soft warn, scoring proceeds.
func TestChoose_PathHintUnknownFallsThrough(t *testing.T) {
	bindings := []PathBinding{
		{PathID: "p1", Priority: 90, Maturity: "stable", Tags: []string{"x"}},
	}
	dec := Choose(TaskContext{PathHint: "ghost", Tags: []string{"x"}},
		bindings, DefaultConfig())
	if !hasWarningContaining(dec.Warnings, "hint_not_found") {
		t.Errorf("expected hint_not_found warning, got %v", dec.Warnings)
	}
	// We still route to p1 via scoring.
	if dec.Verdict == "" {
		t.Error("expected a verdict even when hint missing")
	}
}

// Deprecated binding must never be ChosenPathID, even if formula quirk
// puts it on top.
func TestChoose_DeprecatedBindingNeverChosen(t *testing.T) {
	bindings := []PathBinding{
		{PathID: "old", Priority: 100, Maturity: "deprecated", Tags: []string{"x"}},
		{PathID: "new", Priority: 20, Maturity: "stable", Tags: []string{"x"}},
	}
	dec := Choose(TaskContext{Tags: []string{"x"}}, bindings, DefaultConfig())
	if dec.ChosenPathID == "old" {
		t.Error("deprecated path was selected")
	}
}

// Empty bindings list = request_evolution with no_eligible_bindings reason.
func TestChoose_NoBindingsRequestsEvolution(t *testing.T) {
	dec := Choose(TaskContext{}, nil, DefaultConfig())
	if dec.Verdict != VerdictRequestEvolution {
		t.Errorf("verdict = %q, want request_evolution", dec.Verdict)
	}
	if dec.Reason != "no_eligible_bindings" {
		t.Errorf("reason = %q", dec.Reason)
	}
}

// Only deprecated bindings = request_evolution.
func TestChoose_OnlyDeprecatedRequestsEvolution(t *testing.T) {
	bindings := []PathBinding{
		{PathID: "a", Priority: 50, Maturity: "deprecated"},
		{PathID: "b", Priority: 50, Maturity: "deprecated"},
	}
	dec := Choose(TaskContext{}, bindings, DefaultConfig())
	if dec.Verdict != VerdictRequestEvolution {
		t.Errorf("verdict = %q, want request_evolution", dec.Verdict)
	}
}

// Wilson LCB sanity: 0-run path should score 0 on that component.
func TestChoose_ZeroRunsZeroLCB(t *testing.T) {
	bindings := []PathBinding{{PathID: "p", Priority: 100, Maturity: "stable"}}
	dec := Choose(TaskContext{}, bindings, DefaultConfig())
	if len(dec.ScoredBindings) != 1 {
		t.Fatalf("expected 1 scored binding, got %d", len(dec.ScoredBindings))
	}
	if dec.ScoredBindings[0].BayesianLCB != 0 {
		t.Errorf("zero-run LCB = %v, want 0", dec.ScoredBindings[0].BayesianLCB)
	}
}

// Tag overlap should be case-insensitive.
func TestChoose_TagMatchingIsCaseInsensitive(t *testing.T) {
	bindings := []PathBinding{{
		PathID: "p", Priority: 0, Maturity: "stable", Tags: []string{"ETL"},
	}}
	dec := Choose(TaskContext{Tags: []string{"etl"}}, bindings, DefaultConfig())
	if dec.ScoredBindings[0].TagOverlap != 1.0 {
		t.Errorf("case-insensitive overlap = %v, want 1.0",
			dec.ScoredBindings[0].TagOverlap)
	}
}

// Feedback log-scale: 10 samples saturates, 1 sample should not dominate.
func TestChoose_FeedbackScalesWithSamples(t *testing.T) {
	oneSample := PathBinding{
		PathID: "a", Priority: 0, Maturity: "stable",
		QualityAvg: 1, UsefulnessAvg: 1, SampleCount: 1,
	}
	many := PathBinding{
		PathID: "b", Priority: 0, Maturity: "stable",
		QualityAvg: 1, UsefulnessAvg: 1, SampleCount: 20,
	}
	dec := Choose(TaskContext{}, []PathBinding{oneSample, many}, DefaultConfig())
	scoreA := 0.0
	scoreB := 0.0
	for _, s := range dec.ScoredBindings {
		if s.PathID == "a" {
			scoreA = s.Feedback
		} else {
			scoreB = s.Feedback
		}
	}
	if !(scoreB > scoreA) {
		t.Errorf("expected more-sampled feedback > less-sampled: a=%v b=%v", scoreA, scoreB)
	}
	// And saturation: doubling from 10 to 20 samples shouldn't meaningfully
	// increase the component (the log scaler is capped at ~1).
	if math.Abs(scoreB-1.0) > 0.01 {
		t.Errorf("saturated feedback should approach 1.0, got %v", scoreB)
	}
}

// --- helpers ---

func containsIgnoreCase(haystack, needle string) bool {
	return indexFold(haystack, needle) >= 0
}
func indexFold(s, substr string) int {
	// tiny case-insensitive indexer to avoid pulling strings.Contains twice.
	if len(substr) == 0 {
		return 0
	}
	for i := 0; i+len(substr) <= len(s); i++ {
		match := true
		for j := 0; j < len(substr); j++ {
			if lower(s[i+j]) != lower(substr[j]) {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
func lower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}
func hasWarningContaining(ws []string, token string) bool {
	for _, w := range ws {
		if containsIgnoreCase(w, token) {
			return true
		}
	}
	return false
}
