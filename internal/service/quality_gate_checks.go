// Runtime evaluator for the `checks:` entries declared inside a room's
// quality_gates manifest block. Before this existed, those checks were
// documentation only — the compiler emitted them, but the runtime
// evaluated only output_required_fields presence via runStructureGate,
// which let placeholder content pass as "complete".
//
// Design posture:
//   - Only known check names are enforced. Unknown names are silently
//     skipped so manifests can declare aspirational checks without
//     blocking deploy.
//   - Violations surface as regular gate_reasons, feeding the existing
//     BRANCH 4c retry / 4d fail paths.
//   - Each check reads artifact content only; no cross-artifact state.
//     Multi-artifact invariants (e.g. slide_count_match against earlier
//     nodes) are intentionally out-of-scope for v0.1 to keep this layer
//     stateless and unit-testable.
package service

import (
	"encoding/json"
	"fmt"
	"strings"
)

// qualityCheck is a single named assertion run against artifact content.
// Returns (passed, detail). detail is ignored when passed=true.
type qualityCheck func(content map[string]any) (bool, string)

// qualityChecks is the registry of enforceable check names. Add new
// entries here; manifests referencing unknown names trigger no errors
// (they are skipped + surfaced in gate.SkippedChecks for visibility).
var qualityChecks = map[string]qualityCheck{
	// plan-outline gate-outline-shape
	"narrative_arc_present":   checkNarrativeArcPresent,
	"total_slides_reasonable": checkTotalSlidesReasonable,
	"outline_non_empty":       checkOutlineNonEmpty,
	// compose-content gate-content-completeness
	"slides_present":        checkSlidesPresent,
	"all_titles_filled":     checkAllTitlesFilled,
	"slides_have_substance": checkSlidesHaveSubstance,
	"speaker_notes_nontrivial": checkSpeakerNotesNonTrivial,
	// render-deck gate-render-success
	"artifact_path_present": checkArtifactPathPresent,
	"slide_count_match":     checkSlideCountPresent, // cross-artifact deferred
	// qa-deck gate-qa-pass
	"passed_true":         checkPassedTrue,
	"overall_score_ge_70": checkOverallScoreGe70,
	// package gate-delivery-package
	"package_path_present": checkPackagePathPresent,
	"manifest_complete":    checkManifestComplete,
}

// QualityGateEvaluation is the result surfaced in QualityGateResult.
type QualityGateEvaluation struct {
	GateID         string   `json:"gate_id"`
	Passed         bool     `json:"passed"`
	FailedChecks   []string `json:"failed_checks,omitempty"`
	SkippedChecks  []string `json:"skipped_checks,omitempty"`
	Detail         string   `json:"detail,omitempty"`
}

// RunQualityGateChecks evaluates every gate in room.quality_gates whose
// applies_to list includes nodeID. Returns aggregate passed bool plus
// per-gate evaluation details for auditing.
//
// content is the parsed artifact JSON. quality_gates is the raw JSONB
// from the room definition (shape: [{gate_id, applies_to[], checks[]}]).
func RunQualityGateChecks(
	nodeID string,
	qualityGatesRaw json.RawMessage,
	content map[string]any,
) (passed bool, reasons []string, evaluations []QualityGateEvaluation) {
	passed = true
	if len(qualityGatesRaw) == 0 {
		return
	}
	var gates []qualityGateDecl
	if err := json.Unmarshal(qualityGatesRaw, &gates); err != nil {
		return // malformed — fail open; structure gate still runs
	}
	for _, g := range gates {
		if !stringInList(g.AppliesTo, nodeID) {
			continue
		}
		eval := QualityGateEvaluation{GateID: g.GateID}
		gatePassed := true
		for _, name := range g.Checks {
			fn, ok := qualityChecks[name]
			if !ok {
				eval.SkippedChecks = append(eval.SkippedChecks, name)
				continue
			}
			ok2, detail := fn(content)
			if !ok2 {
				gatePassed = false
				eval.FailedChecks = append(eval.FailedChecks, name)
				reasons = append(reasons,
					fmt.Sprintf("%s.%s: %s", g.GateID, name, detail))
			}
		}
		if gatePassed && len(g.Commands) > 0 {
			cmdOK, cmdReasons, failedCmds := runGateCommands(g.GateID, g.Commands, content)
			if !cmdOK {
				gatePassed = false
				reasons = append(reasons, cmdReasons...)
				eval.FailedChecks = append(eval.FailedChecks, failedCmds...)
			}
		}
		eval.Passed = gatePassed
		evaluations = append(evaluations, eval)
		if !gatePassed {
			passed = false
		}
	}
	return
}

type qualityGateDecl struct {
	GateID    string   `json:"gate_id"`
	AppliesTo []string `json:"applies_to"`
	Checks    []string `json:"checks"`
	// Commands are external validators (P1.2). They run only after the
	// named checks above pass, and only if the binary is allowlisted.
	Commands []qualityCommandDecl `json:"commands,omitempty"`
	// WorldModel consults world-model guidance (WM → Matrix gate). Evaluated
	// separately by RunWorldModelGates because it needs ctx + network.
	WorldModel *wmGateDecl `json:"world_model,omitempty"`
}

func stringInList(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// --- individual checks ---

// Minimum per-slide body length. Set to 80 so a terse bullet list still
// passes but a one-liner "emphasize foo" placeholder fails. Tune based on
// observed real slides; start strict, relax on feedback.
const minSlideBodyChars = 80

func checkSlidesPresent(c map[string]any) (bool, string) {
	s, _ := c["slides"].([]any)
	if len(s) == 0 {
		return false, "slides field missing or empty"
	}
	return true, ""
}

func checkAllTitlesFilled(c map[string]any) (bool, string) {
	slides, _ := c["slides"].([]any)
	if len(slides) == 0 {
		return false, "no slides to check"
	}
	for i, raw := range slides {
		sl, _ := raw.(map[string]any)
		t, _ := sl["title"].(string)
		if strings.TrimSpace(t) == "" {
			return false, fmt.Sprintf("slide %d has no title", i+1)
		}
	}
	return true, ""
}

// checkSlidesHaveSubstance rejects placeholder content: every slide's
// body must be >= minSlideBodyChars. Catches the "one-sentence body" trap.
func checkSlidesHaveSubstance(c map[string]any) (bool, string) {
	slides, _ := c["slides"].([]any)
	if len(slides) == 0 {
		return false, "no slides"
	}
	for i, raw := range slides {
		sl, _ := raw.(map[string]any)
		body, _ := sl["body"].(string)
		if len(strings.TrimSpace(body)) < minSlideBodyChars {
			return false, fmt.Sprintf(
				"slide %d body is %d chars (< %d required); placeholder-level content",
				i+1, len(strings.TrimSpace(body)), minSlideBodyChars)
		}
	}
	return true, ""
}

// checkSpeakerNotesNonTrivial rejects machine-generated speaker notes of
// the form "Section X: emphasize Y" (the pattern my earlier placeholder
// used). Real speaker notes should read as human speech.
func checkSpeakerNotesNonTrivial(c map[string]any) (bool, string) {
	slides, _ := c["slides"].([]any)
	if len(slides) == 0 {
		return false, "no slides"
	}
	mockPattern := "section "
	for i, raw := range slides {
		sl, _ := raw.(map[string]any)
		notes, _ := sl["speaker_notes"].(string)
		n := strings.TrimSpace(notes)
		if n == "" {
			return false, fmt.Sprintf("slide %d missing speaker_notes", i+1)
		}
		low := strings.ToLower(n)
		if strings.HasPrefix(low, mockPattern) && strings.Contains(low, "emphasize") && len(n) < 120 {
			return false, fmt.Sprintf(
				"slide %d speaker_notes looks auto-generated (%q); expect human prose",
				i+1, truncate(n, 60))
		}
		if len(n) < 40 {
			return false, fmt.Sprintf(
				"slide %d speaker_notes too short (%d chars)", i+1, len(n))
		}
	}
	return true, ""
}

func checkNarrativeArcPresent(c map[string]any) (bool, string) {
	s, _ := c["narrative_arc"].(string)
	if strings.TrimSpace(s) == "" {
		return false, "narrative_arc is empty"
	}
	return true, ""
}

func checkTotalSlidesReasonable(c map[string]any) (bool, string) {
	n, ok := numeric(c, "total_slides")
	if !ok {
		return false, "total_slides missing or non-numeric"
	}
	if n < 3 {
		return false, fmt.Sprintf("total_slides=%d < 3", n)
	}
	if n > 100 {
		return false, fmt.Sprintf("total_slides=%d > 100 (sanity cap)", n)
	}
	return true, ""
}

func checkOutlineNonEmpty(c map[string]any) (bool, string) {
	o, _ := c["outline"].([]any)
	if len(o) == 0 {
		return false, "outline empty"
	}
	return true, ""
}

func checkArtifactPathPresent(c map[string]any) (bool, string) {
	s, _ := c["artifact_path"].(string)
	if strings.TrimSpace(s) == "" {
		return false, "artifact_path empty"
	}
	return true, ""
}

func checkSlideCountPresent(c map[string]any) (bool, string) {
	if _, ok := numeric(c, "slide_count"); !ok {
		return false, "slide_count missing or non-numeric"
	}
	return true, ""
}

func checkPassedTrue(c map[string]any) (bool, string) {
	p, ok := c["passed"].(bool)
	if !ok {
		return false, "passed is not a bool"
	}
	if !p {
		return false, "passed is false"
	}
	return true, ""
}

func checkOverallScoreGe70(c map[string]any) (bool, string) {
	n, ok := numeric(c, "overall_score")
	if !ok {
		return false, "overall_score missing"
	}
	if n < 70 {
		return false, fmt.Sprintf("overall_score=%d < 70", n)
	}
	return true, ""
}

func checkPackagePathPresent(c map[string]any) (bool, string) {
	s, _ := c["package_path"].(string)
	if strings.TrimSpace(s) == "" {
		return false, "package_path empty"
	}
	return true, ""
}

func checkManifestComplete(c map[string]any) (bool, string) {
	m, ok := c["manifest"].(map[string]any)
	if !ok || len(m) == 0 {
		return false, "manifest missing or empty"
	}
	// Minimal "complete" = at least one content listing.
	if _, ok := m["contents"]; !ok {
		if _, ok := m["slides"]; !ok {
			return false, "manifest.contents and manifest.slides both missing"
		}
	}
	return true, ""
}

func numeric(c map[string]any, key string) (int, bool) {
	switch v := c[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	case json.Number:
		i, err := v.Int64()
		if err == nil {
			return int(i), true
		}
	}
	return 0, false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
