package variance

import (
	"math"
	"sort"
	"strings"
)

// Verdict is the tri-state output of the pre-route hook.
// See bianlu-routing-technical.md v0.3 §4 / §5.
type Verdict string

const (
	VerdictRoute             Verdict = "route"
	VerdictMarginalRoute     Verdict = "marginal_route"
	VerdictRequestEvolution  Verdict = "request_evolution"
)

// PathBinding is the runtime view of one workflow_paths entry that the
// chooser scores. All numeric JSONB values arrive pre-parsed by the caller.
type PathBinding struct {
	PathID             string
	WorkflowTemplateID string
	Priority           int      // 0–100, default 10
	Tags               []string // lower-case, deduped by caller
	Maturity           string   // stable | experimental | deprecated
	IsDefault          bool

	// auto_metrics-derived signals. Zero values mean "no data".
	RunsTotal        int
	SuccessCount     int
	DesignFailCount  int
	ExternalFailCount int
	UnknownFailCount  int

	// feedback_metrics-derived signals. [0,1] range, 0 when absent.
	QualityAvg    float64
	UsefulnessAvg float64
	SampleCount   int
}

// TaskContext is the pre-route hook's view of the inbound task. The chooser
// cares about classification hints (tags) + an optional explicit hint from
// the caller. Content of the task payload is not scored here — that's what
// the meta-worker tier is for.
type TaskContext struct {
	Tags     []string
	PathHint string // maps to a specific path_id; bypasses scoring if it resolves
}

// ChooseConfig gates chooser behavior at the room level.
type ChooseConfig struct {
	// RouteThreshold above which we emit VerdictRoute without calling MW.
	// Default 0.7.
	RouteThreshold float64
	// EvolutionThreshold below which the rule tier emits request_evolution.
	// Default 0.4. Scores between EvolutionThreshold and RouteThreshold
	// are "marginal" — caller decides whether to ask MW.
	EvolutionThreshold float64
	// Tier: rule (pure scoring) or anything else (caller consults MW in the
	// marginal band). chooser itself is tier-agnostic; the field is kept here
	// so the caller can produce consistent verdicts without re-reading the
	// room config.
	Tier string
}

// DefaultConfig returns the config used when the room manifest omits values.
func DefaultConfig() ChooseConfig {
	return ChooseConfig{RouteThreshold: 0.7, EvolutionThreshold: 0.4, Tier: "rule"}
}

// ScoredBinding annotates a PathBinding with its rule score + diagnostic
// sub-components. Returned to the caller so the decision can be audited in
// task_instances.pre_route_verdict_snapshot.
type ScoredBinding struct {
	PathID       string  `json:"path_id"`
	Score        float64 `json:"score"`
	Priority     float64 `json:"priority_component"`
	TagOverlap   float64 `json:"tag_overlap_component"`
	BayesianLCB  float64 `json:"bayesian_lcb_component"`
	Feedback     float64 `json:"feedback_component"`
	MaturityPenalty float64 `json:"maturity_penalty"`
}

// Decision is the full chooser output.
type Decision struct {
	Verdict         Verdict          `json:"verdict"`
	ChosenPathID    string           `json:"chosen_path_id,omitempty"`
	Reason          string           `json:"reason,omitempty"`
	Warnings        []string         `json:"warnings,omitempty"`
	ScoredBindings  []ScoredBinding  `json:"scored_bindings"`
	// HintApplied is true when a PathHint bypassed scoring.
	HintApplied bool `json:"hint_applied,omitempty"`
}

// Choose runs the deterministic rule tier. Never errors: any ill-formed
// binding degrades to a low score and stays in the output.
//
// Caller contract:
//   - Bindings[] must only include maturity != deprecated entries the caller
//     wants the chooser to consider. Deprecated paths are filtered by the
//     caller (we can't suppress them here without forgetting they exist,
//     which matters for PathHint validation — see L.1).
//   - When RouteThreshold/EvolutionThreshold are zero, DefaultConfig values
//     are substituted.
func Choose(task TaskContext, bindings []PathBinding, cfg ChooseConfig) Decision {
	if cfg.RouteThreshold == 0 && cfg.EvolutionThreshold == 0 {
		cfg = DefaultConfig()
	}
	dec := Decision{}

	// L.1 PathHint pre-check — must run before we filter out deprecated.
	if task.PathHint != "" {
		for _, b := range bindings {
			if b.PathID == task.PathHint {
				if b.Maturity == "deprecated" {
					dec.Warnings = append(dec.Warnings, "hint_deprecated: fell back to rule scoring")
					break // fall through to scoring
				}
				dec.Verdict = VerdictRoute
				dec.ChosenPathID = task.PathHint
				dec.Reason = "path_hint"
				dec.HintApplied = true
				return dec
			}
		}
		// PathHint did not match any binding — caller decides how to react
		// (soft: fall through to scoring; strict: reject). Here we warn +
		// continue.
		dec.Warnings = append(dec.Warnings, "hint_not_found: ignored")
	}

	dec.ScoredBindings = scoreAll(task, bindings)

	// Reject deprecated entries from eligibility after scoring (they can
	// still surface in the audit snapshot).
	best, bestScore := findBest(dec.ScoredBindings, bindings)
	if best == "" {
		dec.Verdict = VerdictRequestEvolution
		dec.Reason = "no_eligible_bindings"
		return dec
	}

	switch {
	case bestScore >= cfg.RouteThreshold:
		dec.Verdict = VerdictRoute
		dec.ChosenPathID = best
		dec.Reason = "rule_strong_fit"
	case bestScore >= cfg.EvolutionThreshold:
		dec.Verdict = VerdictMarginalRoute
		dec.ChosenPathID = best
		dec.Reason = "rule_marginal_fit"
	default:
		if strings.EqualFold(cfg.Tier, "rule") {
			dec.Verdict = VerdictRequestEvolution
			dec.Reason = "rule_below_evolution_threshold"
		} else {
			// Non-rule tiers bounce to the meta-worker in the marginal band
			// as well; chooser still flags the low confidence so the caller
			// decides whether to call MW.
			dec.Verdict = VerdictMarginalRoute
			dec.ChosenPathID = best
			dec.Reason = "rule_low_needs_metaworker"
			dec.Warnings = append(dec.Warnings, "low_rule_confidence: meta-worker consultation advised")
		}
	}
	return dec
}

func scoreAll(task TaskContext, bindings []PathBinding) []ScoredBinding {
	out := make([]ScoredBinding, len(bindings))
	taskTags := normTagSet(task.Tags)
	for i, b := range bindings {
		out[i] = scoreOne(b, taskTags)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// scoreOne applies the formula from bianlu-routing-technical.md §5:
//
//   score = priority*0.2 + tag_overlap*0.3 + bayesian_lcb*0.3 + feedback*0.2
//           - maturity_penalty
//
// All components are normalized to [0,1] before weighting. maturity_penalty
// is 0 for stable, 0.1 for experimental, +Inf-ish for deprecated (the caller
// should not have passed deprecated, but we still de-rank it severely).
func scoreOne(b PathBinding, taskTags map[string]struct{}) ScoredBinding {
	s := ScoredBinding{PathID: b.PathID}

	// priority: 0..100 → 0..1
	priority := float64(b.Priority)
	if priority < 0 {
		priority = 0
	}
	if priority > 100 {
		priority = 100
	}
	s.Priority = priority / 100.0

	// tag_overlap: |overlap| / max(|task.tags|, 1)
	if len(taskTags) > 0 {
		overlap := 0
		for _, tag := range b.Tags {
			if _, ok := taskTags[strings.ToLower(tag)]; ok {
				overlap++
			}
		}
		s.TagOverlap = float64(overlap) / float64(len(taskTags))
	}

	// bayesian_lcb: Wilson lower-bound of success rate at 95% CI.
	s.BayesianLCB = wilsonLCB(b.SuccessCount, b.RunsTotal)

	// feedback: equally weighted quality/usefulness, scaled by log(samples+1)
	// so a single glowing review doesn't dominate.
	if b.SampleCount > 0 {
		raw := 0.5*b.QualityAvg + 0.5*b.UsefulnessAvg
		scale := math.Log(float64(b.SampleCount)+1) / math.Log(11) // saturates at 10 samples
		if scale > 1 {
			scale = 1
		}
		s.Feedback = raw * scale
	}

	// maturity_penalty
	switch strings.ToLower(b.Maturity) {
	case "experimental":
		s.MaturityPenalty = 0.1
	case "deprecated":
		s.MaturityPenalty = 0.9 // effectively disqualified
	}

	s.Score = s.Priority*0.2 + s.TagOverlap*0.3 + s.BayesianLCB*0.3 + s.Feedback*0.2 - s.MaturityPenalty
	if s.Score < 0 {
		s.Score = 0
	}
	return s
}

// findBest picks the highest-score eligible path_id. Deprecated bindings
// are filtered here so they never land as ChosenPathID even if their score
// somehow outranks the rest (defensive; the penalty above should dominate).
func findBest(scored []ScoredBinding, bindings []PathBinding) (string, float64) {
	maturity := make(map[string]string, len(bindings))
	for _, b := range bindings {
		maturity[b.PathID] = strings.ToLower(b.Maturity)
	}
	for _, s := range scored {
		if maturity[s.PathID] == "deprecated" {
			continue
		}
		return s.PathID, s.Score
	}
	return "", 0
}

func normTagSet(tags []string) map[string]struct{} {
	out := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" {
			out[t] = struct{}{}
		}
	}
	return out
}

// wilsonLCB returns the Wilson score interval lower bound at 95% CI.
// Correctly handles runs==0 (returns 0, not NaN).
func wilsonLCB(successes, total int) float64 {
	if total <= 0 {
		return 0
	}
	n := float64(total)
	p := float64(successes) / n
	const z = 1.96 // 95% CI
	denom := 1 + z*z/n
	center := p + z*z/(2*n)
	margin := z * math.Sqrt((p*(1-p)+z*z/(4*n))/n)
	return (center - margin) / denom
}
