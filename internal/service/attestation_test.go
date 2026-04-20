package service

import (
	"encoding/json"
	"strings"
	"testing"
)

// --- Helpers ---

func validAttestation() *Attestation {
	return &Attestation{
		CallerID:  "trine",
		Framework: "claude-code",
		Model:     "claude-opus-4-7",
		Honesty:   true,
		SkillsUsed: []SkillReference{{
			SkillID:         "ppt_agent.compose_content",
			ConsultedFields: []string{"signature.input", "plan"},
			AppliedMethod:   "llm_generation_guided_by_signature",
		}},
		TaskRelevance: TaskRelevance{
			Summary: "Generated 3 slides covering F1 chooser for a Matrix-intro tech talk.",
		},
	}
}

const pptCellSkillRefs = `ppt_agent.compose_content`

func pptRefs() []string {
	return []string{
		"ppt_agent.compose_content",
		"ppt_agent.design_style",
	}
}

func pptTaskInput() json.RawMessage {
	return json.RawMessage(`{
		"user_request": "Make a Matrix intro presentation covering F1 chooser",
		"task_type": "tech_talk"
	}`)
}

func artifactMentioningTask() json.RawMessage {
	return json.RawMessage(`{"slides":[{"title":"F1 chooser","body":"Matrix intro covering chooser"}]}`)
}

func artifactUnrelated() json.RawMessage {
	return json.RawMessage(`{"random":"unrelated gibberish about pineapples and sailing"}`)
}

// --- Happy path ---

func TestAttestation_ValidSubmissionPasses(t *testing.T) {
	a := validAttestation()
	a.TaskRelevance.AnchorTerms = []string{"matrix", "chooser"}
	passed, reasons, _ := RunAttestationGate(
		a, pptRefs(), pptTaskInput(), artifactMentioningTask(),
		"trine", "claude-code", "claude-opus-4-7",
	)
	if !passed {
		t.Errorf("valid attestation should pass; reasons=%v", reasons)
	}
}

func TestAttestation_KeywordOverlapOnlyPasses(t *testing.T) {
	// No anchor_terms — fall back to keyword overlap between artifact + task input.
	a := validAttestation()
	passed, reasons, res := RunAttestationGate(
		a, pptRefs(), pptTaskInput(), artifactMentioningTask(),
		"trine", "claude-code", "claude-opus-4-7",
	)
	if !passed {
		t.Errorf("keyword overlap should pass; reasons=%v", reasons)
	}
	if res.AnchorTermOverlap == 0 {
		t.Errorf("expected positive keyword overlap, got %d", res.AnchorTermOverlap)
	}
}

// --- Required fields ---

func TestAttestation_MissingD27TripleFails(t *testing.T) {
	a := validAttestation()
	a.Framework = ""
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "trine", "claude-code", "claude-opus-4-7")
	if passed {
		t.Error("missing framework should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "D27 triple") {
		t.Errorf("expected D27 triple mention: %v", reasons)
	}
}

func TestAttestation_NilAttestationFails(t *testing.T) {
	passed, reasons, _ := RunAttestationGate(nil, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "", "", "")
	if passed {
		t.Error("nil attestation should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "missing") {
		t.Errorf("expected missing-attestation message: %v", reasons)
	}
}

// --- Skill claims ---

func TestAttestation_EmptySkillsUsedFailsWhenCellHasRefs(t *testing.T) {
	a := validAttestation()
	a.SkillsUsed = nil
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "trine", "claude-code", "claude-opus-4-7")
	if passed {
		t.Error("empty skills_used with skill_refs on cell should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "skills_used missing") {
		t.Errorf("expected skills_used message: %v", reasons)
	}
}

func TestAttestation_UnknownSkillIDFails(t *testing.T) {
	a := validAttestation()
	a.SkillsUsed[0].SkillID = "some_other_framework.made_up_skill"
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "trine", "claude-code", "claude-opus-4-7")
	if passed {
		t.Error("unknown skill_id should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "not in cell.skill_refs") {
		t.Errorf("expected scope message: %v", reasons)
	}
}

func TestAttestation_EmptyConsultedFieldsFails(t *testing.T) {
	a := validAttestation()
	a.SkillsUsed[0].ConsultedFields = nil
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "trine", "claude-code", "claude-opus-4-7")
	if passed {
		t.Error("empty consulted_fields should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "consulted_fields required") {
		t.Errorf("expected consulted_fields message: %v", reasons)
	}
}

func TestAttestation_EmptyAppliedMethodFails(t *testing.T) {
	a := validAttestation()
	a.SkillsUsed[0].AppliedMethod = ""
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "trine", "claude-code", "claude-opus-4-7")
	if passed {
		t.Errorf("empty applied_method should fail; reasons=%v", reasons)
	}
}

func TestAttestation_UnknownAppliedMethodLoggedNotRejected(t *testing.T) {
	a := validAttestation()
	a.SkillsUsed[0].AppliedMethod = "some_novel_method"
	a.TaskRelevance.AnchorTerms = []string{"matrix"}
	passed, gotReasons, res := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "trine", "claude-code", "claude-opus-4-7")
	if !passed {
		t.Errorf("unknown applied_method should be logged, not blocking; reasons=%v", gotReasons)
	}
	if len(res.UnknownMethods) != 1 || res.UnknownMethods[0] != "some_novel_method" {
		t.Errorf("expected unknown method in audit: %v", res.UnknownMethods)
	}
}

// --- Identity cross-check ---

func TestAttestation_HeaderCallerMismatchFails(t *testing.T) {
	a := validAttestation()
	a.TaskRelevance.AnchorTerms = []string{"matrix"}
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "someone_else", "claude-code", "claude-opus-4-7")
	if passed {
		t.Error("caller_id mismatch should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "caller_id") {
		t.Errorf("expected caller_id message: %v", reasons)
	}
}

func TestAttestation_MissingHeadersNotCrossChecked(t *testing.T) {
	// When headers are empty (e.g. legacy client), we skip the cross-check
	// rather than fail — attestation body alone is still required.
	a := validAttestation()
	a.TaskRelevance.AnchorTerms = []string{"matrix"}
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "", "", "")
	if !passed {
		t.Errorf("empty headers should not block (body claim still present): %v", reasons)
	}
}

// --- Honesty ---

func TestAttestation_HonestyFalseRejected(t *testing.T) {
	a := validAttestation()
	a.Honesty = false
	a.Disclaimer = "I skipped the skill"
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "trine", "claude-code", "claude-opus-4-7")
	if passed {
		t.Error("honesty=false should be rejected")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "honesty=false") {
		t.Errorf("expected honesty mention: %v", reasons)
	}
}

// --- Task relevance ---

func TestAttestation_AnchorTermsNotInTaskInputFails(t *testing.T) {
	a := validAttestation()
	a.TaskRelevance.AnchorTerms = []string{"blockchain", "ethereum"}
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "trine", "claude-code", "claude-opus-4-7")
	if passed {
		t.Error("anchor_terms not in task input should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "invented") {
		t.Errorf("expected 'invented terms' message: %v", reasons)
	}
}

func TestAttestation_UnrelatedArtifactFailsKeywordCheck(t *testing.T) {
	a := validAttestation()
	// No anchor_terms → falls back to keyword overlap
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactUnrelated(), "trine", "claude-code", "claude-opus-4-7")
	if passed {
		t.Error("unrelated artifact should fail keyword check")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "shared keywords") {
		t.Errorf("expected shared keywords message: %v", reasons)
	}
}

func TestAttestation_EmptyTaskRelevanceSummaryFails(t *testing.T) {
	a := validAttestation()
	a.TaskRelevance.Summary = ""
	passed, reasons, _ := RunAttestationGate(a, pptRefs(), pptTaskInput(),
		artifactMentioningTask(), "trine", "claude-code", "claude-opus-4-7")
	if passed {
		t.Error("empty task_relevance.summary should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "summary required") {
		t.Errorf("expected summary message: %v", reasons)
	}
}

// --- Room-level opt-in ---

func TestIsAttestationRequired_EnabledRoom(t *testing.T) {
	dr := json.RawMessage(`{"variance":{"attestation":{"required":true}}}`)
	if !IsAttestationRequired(dr) {
		t.Error("required=true should return true")
	}
}

func TestIsAttestationRequired_DisabledRoomDefault(t *testing.T) {
	// Empty dispatch_rules (most rooms today) → attestation NOT required.
	if IsAttestationRequired(nil) {
		t.Error("empty dispatch_rules should NOT require attestation")
	}
	if IsAttestationRequired(json.RawMessage(`{}`)) {
		t.Error("empty object dispatch_rules should NOT require attestation")
	}
}

func TestIsAttestationRequired_MalformedFailsClosed(t *testing.T) {
	// A malformed dispatch_rules JSONB defaults to NOT required (fail-closed
	// for the gate activation decision, not for the gate itself).
	if IsAttestationRequired(json.RawMessage(`not-json`)) {
		t.Error("malformed should default to not-required")
	}
}

// --- Regression: placeholder attack from earlier smoke ---

func TestAttestation_PlaceholderAttemptRejected(t *testing.T) {
	// Simulate the exact hack my /tmp/ppt_run.py did: schema-valid JSON
	// with no attestation at all. Should fail loud.
	passed, reasons, _ := RunAttestationGate(nil, pptRefs(), pptTaskInput(),
		json.RawMessage(`{"slides":[{"title":"x","body":"one sentence placeholder"}]}`),
		"trine-as-ppt-agent", "", "")
	if passed {
		t.Error("placeholder submission without attestation should fail")
	}
	// And the reason should name the missing attestation clearly so the
	// caller knows what to add.
	if !strings.Contains(strings.Join(reasons, "|"), "attestation missing") {
		t.Errorf("expected attestation missing message: %v", reasons)
	}
}
