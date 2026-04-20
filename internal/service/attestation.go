// Artifact attestation gate — closes the "agent self-reports, Matrix trusts
// shape-only" gap by requiring POSITIVE declarations on every submission:
//
//   1. Who submitted it (D27 triple: caller_id × framework × model)
//   2. Which skills were consulted, and what part of each (signature /
//      plan / atom) drove which part of the output
//   3. How the artifact relates to the originating task (keyword overlap
//      with task.input_payload, or explicit task_id mention)
//
// Matrix verifies declarations are internally consistent and match what
// the cell actually exposes; it does NOT verify the execution truly used
// an LLM (D21 keeps Matrix out of execution). But an agent that fabricates
// the attestation has to fabricate structured, checkable claims — a much
// higher bar than "submit schema-shaped JSON".
//
// Gating: enforced only when a room opts in via
//   dispatch_rules.variance.attestation.required = true
// and the global env MATRIX_ATTESTATION_ENABLED != "false".
//
// Rollback: unset room flag or global env; attestation fields become
// passthrough and the gate is a no-op.
package service

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode"
)

// SkillReference is one declared use of a skill during artifact production.
// Keep fields required-by-contract (required:true in json tag) explicitly
// documented so plugins know the minimum they must fill.
type SkillReference struct {
	// SkillID — required. Must equal one of the cell.skill_refs for the
	// current node. Unknown skills are rejected (prevents name-dropping).
	SkillID string `json:"skill_id"`
	// ConsultedFields — required non-empty. Which parts of the skill spec
	// the agent read. Canonical values: "signature.input", "signature.output",
	// "plan", "atom", "scope". Free-form strings allowed but we surface
	// unknown values in audit so reviewers can spot drift.
	ConsultedFields []string `json:"consulted_fields"`
	// AppliedMethod — required. How the agent used the skill. Canonical:
	//   "llm_generation_guided_by_signature" — LLM call shaped by signature.input/output
	//   "llm_generation_guided_by_plan"      — LLM call using plan steps as chain-of-thought
	//   "tool_invocation"                    — direct external tool call per atom.method
	//   "template_fill"                      — deterministic fill from plan
	//   "manual_authored_per_spec"           — human (or human-in-the-loop agent) wrote by hand
	// Unknown strings accepted but logged.
	AppliedMethod string `json:"applied_method"`
	// Notes — optional free text. Useful for auditor context.
	Notes string `json:"notes,omitempty"`
}

// TaskRelevance ties an artifact back to its originating task input. Not
// all artifacts can restate the task (e.g. pass-through nodes) so two
// relevance modes are supported: keyword overlap (auto-measured) or
// explicit "anchor" terms the agent claims it addressed.
type TaskRelevance struct {
	// Summary — required. Short free text claiming how this artifact
	// advances the task. Matrix does no semantic check; presence alone
	// forces the agent to acknowledge the task context.
	Summary string `json:"summary"`
	// AnchorTerms — optional. Terms from task.input_payload the agent
	// claims are addressed. Matrix verifies each term actually appears in
	// task.input_payload (prevents inventing terms).
	AnchorTerms []string `json:"anchor_terms,omitempty"`
}

// Attestation is the top-level declarative audit record for a content
// artifact. Attached to SubmitArtifactReq as an optional field; required
// when the room opts in.
type Attestation struct {
	// D27 triple — required. Matrix cross-checks these against request
	// headers when present; mismatch = reject.
	CallerID  string `json:"caller_id"`
	Framework string `json:"framework"`
	Model     string `json:"model"`

	// SkillsUsed — required non-empty when the cell has skill_refs.
	SkillsUsed []SkillReference `json:"skills_used"`

	// TaskRelevance — required. See type.
	TaskRelevance TaskRelevance `json:"task_relevance"`

	// Honesty — required. Explicit flag set by the agent. If an agent
	// genuinely cannot attest (e.g. it didn't consult the skill), it
	// should set honesty=false and provide Disclaimer; Matrix then
	// decides (per room policy) whether to accept the artifact anyway
	// as "unattested" or reject outright. Currently: honesty=false → reject.
	Honesty    bool   `json:"honesty"`
	Disclaimer string `json:"disclaimer,omitempty"`
}

// AttestationResult captures what the gate observed for the audit log.
type AttestationResult struct {
	Passed           bool     `json:"passed"`
	FailedChecks     []string `json:"failed_checks,omitempty"`
	UnknownMethods   []string `json:"unknown_methods,omitempty"`
	UnknownFields    []string `json:"unknown_fields,omitempty"`
	AnchorTermOverlap int     `json:"anchor_term_overlap,omitempty"`
}

const minTaskKeywordOverlap = 1 // agent must reference ≥1 word from input

var knownAppliedMethods = map[string]bool{
	"llm_generation_guided_by_signature": true,
	"llm_generation_guided_by_plan":      true,
	"tool_invocation":                    true,
	"template_fill":                      true,
	"manual_authored_per_spec":           true,
}

var knownConsultedFields = map[string]bool{
	"signature":        true,
	"signature.input":  true,
	"signature.output": true,
	"plan":             true,
	"atom":             true,
	"scope":            true,
	"implementation":   true,
}

// RunAttestationGate verifies the submitted attestation against:
//   - cell.skill_refs (skills_used.skill_id must be a subset)
//   - task.input_payload (task_relevance.anchor_terms must appear there;
//     if no anchor_terms, artifact text must have ≥ minTaskKeywordOverlap
//     keywords in common with input)
//   - D27 headers passed in the request (caller/framework/model match)
//
// Returns (passed, reasons, result). reasons are appended to gate_reasons
// by the caller when passed=false.
func RunAttestationGate(
	attestation *Attestation,
	cellSkillRefs []string,
	taskInput json.RawMessage,
	artifactContent json.RawMessage,
	headerCallerID, headerFramework, headerModel string,
) (passed bool, reasons []string, result AttestationResult) {
	if os.Getenv("MATRIX_ATTESTATION_ENABLED") == "false" {
		result.Passed = true
		return true, nil, result
	}
	if attestation == nil {
		return false, []string{"attestation missing: required when room opts in"}, result
	}

	// --- Identity ---
	if attestation.CallerID == "" || attestation.Framework == "" || attestation.Model == "" {
		reasons = append(reasons, "attestation.caller_id/framework/model all required (D27 triple)")
		result.FailedChecks = append(result.FailedChecks, "d27_triple_incomplete")
	}
	if headerCallerID != "" && attestation.CallerID != "" && headerCallerID != attestation.CallerID {
		reasons = append(reasons, fmt.Sprintf("attestation.caller_id %q != header X-Caller-ID %q",
			attestation.CallerID, headerCallerID))
		result.FailedChecks = append(result.FailedChecks, "caller_id_mismatch")
	}
	if headerFramework != "" && attestation.Framework != "" && headerFramework != attestation.Framework {
		reasons = append(reasons, fmt.Sprintf("attestation.framework %q != header X-Framework %q",
			attestation.Framework, headerFramework))
		result.FailedChecks = append(result.FailedChecks, "framework_mismatch")
	}
	if headerModel != "" && attestation.Model != "" && headerModel != attestation.Model {
		reasons = append(reasons, fmt.Sprintf("attestation.model %q != header X-Model %q",
			attestation.Model, headerModel))
		result.FailedChecks = append(result.FailedChecks, "model_mismatch")
	}

	// --- Honesty ---
	if !attestation.Honesty {
		reasons = append(reasons, fmt.Sprintf(
			"attestation.honesty=false; agent declined to attest. Disclaimer=%q",
			attestation.Disclaimer))
		result.FailedChecks = append(result.FailedChecks, "honesty_declined")
	}

	// --- Skills used ---
	if len(cellSkillRefs) > 0 {
		if len(attestation.SkillsUsed) == 0 {
			reasons = append(reasons, fmt.Sprintf(
				"attestation.skills_used missing: cell declares %d skill_refs, worker must cite ≥1",
				len(cellSkillRefs)))
			result.FailedChecks = append(result.FailedChecks, "skills_used_empty")
		}
		cellSet := make(map[string]bool, len(cellSkillRefs))
		for _, s := range cellSkillRefs {
			cellSet[s] = true
		}
		for i, ref := range attestation.SkillsUsed {
			if ref.SkillID == "" {
				reasons = append(reasons, fmt.Sprintf("skills_used[%d].skill_id empty", i))
				result.FailedChecks = append(result.FailedChecks, "skill_id_empty")
				continue
			}
			if !cellSet[ref.SkillID] {
				reasons = append(reasons, fmt.Sprintf(
					"skills_used[%d].skill_id %q not in cell.skill_refs %v",
					i, ref.SkillID, cellSkillRefs))
				result.FailedChecks = append(result.FailedChecks, "skill_id_not_in_cell")
				continue
			}
			if len(ref.ConsultedFields) == 0 {
				reasons = append(reasons, fmt.Sprintf(
					"skills_used[%d] (%s): consulted_fields required; declare which parts of the skill drove your output",
					i, ref.SkillID))
				result.FailedChecks = append(result.FailedChecks, "consulted_fields_empty")
			}
			for _, f := range ref.ConsultedFields {
				if !knownConsultedFields[f] {
					result.UnknownFields = append(result.UnknownFields, f)
				}
			}
			if ref.AppliedMethod == "" {
				reasons = append(reasons, fmt.Sprintf(
					"skills_used[%d] (%s): applied_method required",
					i, ref.SkillID))
				result.FailedChecks = append(result.FailedChecks, "applied_method_empty")
			} else if !knownAppliedMethods[ref.AppliedMethod] {
				result.UnknownMethods = append(result.UnknownMethods, ref.AppliedMethod)
			}
		}
	}

	// --- Task relevance ---
	if strings.TrimSpace(attestation.TaskRelevance.Summary) == "" {
		reasons = append(reasons, "task_relevance.summary required (state how this artifact advances the task)")
		result.FailedChecks = append(result.FailedChecks, "task_relevance_summary_empty")
	}
	inputKeywords := extractKeywords(taskInput)
	if len(attestation.TaskRelevance.AnchorTerms) > 0 {
		// Anchor terms must actually appear in task input.
		inputBlob := strings.ToLower(string(taskInput))
		matched := 0
		for _, term := range attestation.TaskRelevance.AnchorTerms {
			t := strings.ToLower(strings.TrimSpace(term))
			if t == "" {
				continue
			}
			if strings.Contains(inputBlob, t) {
				matched++
			}
		}
		result.AnchorTermOverlap = matched
		if matched == 0 {
			reasons = append(reasons,
				"task_relevance.anchor_terms declared none found in task.input_payload (invented terms)")
			result.FailedChecks = append(result.FailedChecks, "anchor_terms_fabricated")
		}
	} else {
		// No explicit anchors → require artifact ↔ input keyword overlap.
		artifactKeywords := extractKeywords(artifactContent)
		overlap := setIntersect(inputKeywords, artifactKeywords)
		result.AnchorTermOverlap = len(overlap)
		if len(overlap) < minTaskKeywordOverlap {
			reasons = append(reasons, fmt.Sprintf(
				"no shared keywords between artifact and task.input_payload (overlap=%d, require ≥%d); declare anchor_terms or address task content",
				len(overlap), minTaskKeywordOverlap))
			result.FailedChecks = append(result.FailedChecks, "task_relevance_overlap_zero")
		}
	}

	result.Passed = len(reasons) == 0
	return result.Passed, reasons, result
}

// extractKeywords normalizes a JSON blob to a set of lowercase token
// strings of length ≥ 3. Crude but cheap; good enough to catch "task is
// about Matrix" vs "artifact is about unrelated topic".
func extractKeywords(raw json.RawMessage) map[string]bool {
	out := map[string]bool{}
	if len(raw) == 0 {
		return out
	}
	s := strings.ToLower(string(raw))
	var current strings.Builder
	flush := func() {
		if w := current.String(); len(w) >= 3 {
			out[w] = true
		}
		current.Reset()
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	// Remove stopwords / json noise.
	for _, w := range []string{
		"the", "and", "for", "with", "from", "this", "that", "null", "true", "false",
		"content", "type", "value", "field", "http", "https", "com", "org", "json",
		"object", "array", "string", "number", "boolean",
	} {
		delete(out, w)
	}
	return out
}

func setIntersect(a, b map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		if b[k] {
			out[k] = true
		}
	}
	return out
}

// IsAttestationRequired inspects dispatch_rules.variance.attestation.required.
// Room-level opt-in keeps existing rooms working without code change.
func IsAttestationRequired(dispatchRules json.RawMessage) bool {
	if len(dispatchRules) == 0 {
		return false
	}
	var wrap struct {
		Variance struct {
			Attestation struct {
				Required bool `json:"required"`
			} `json:"attestation"`
		} `json:"variance"`
	}
	if err := json.Unmarshal(dispatchRules, &wrap); err != nil {
		return false
	}
	return wrap.Variance.Attestation.Required
}
