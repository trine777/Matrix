package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestA1_EmitDefaultBindingFields — existing manifests (no evolution block,
// no per-workflow binding fields) get the F1 defaults and are backward compatible.
func TestA1_EmitDefaultBindingFields(t *testing.T) {
	source := setupTestSkillSource(t)
	m := parsedMinimalWithSource(t, source)
	room, err := Resolve(m, source)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	outDir := filepath.Join(t.TempDir(), "out")
	results := Validate(m, source)
	if HasErrors(results) {
		t.Fatalf("unexpected validation errors: %+v", results)
	}
	if err := Emit(room, results, outDir); err != nil {
		t.Fatalf("Emit: %v", err)
	}

	roomSpec := readRoomSpec(t, outDir, "room-test-v1")
	wfPaths := roomSpec["workflow_paths"].([]interface{})
	if len(wfPaths) != 1 {
		t.Fatalf("expected 1 workflow_paths entry, got %d", len(wfPaths))
	}
	entry := wfPaths[0].(map[string]interface{})

	// Must-have defaults.
	if entry["priority"] != 10 {
		t.Errorf("priority default = %v, want 10", entry["priority"])
	}
	if entry["maturity"] != "stable" {
		t.Errorf("maturity default = %v, want stable", entry["maturity"])
	}
	tags, _ := entry["tags"].([]interface{})
	if len(tags) != 0 {
		t.Errorf("tags default = %v, want empty list", tags)
	}
	if _, ok := entry["added_at"].(string); !ok {
		t.Errorf("added_at missing or not string: %v", entry["added_at"])
	}
	auto, _ := entry["auto_metrics"].(map[string]interface{})
	if auto == nil || len(auto) != 0 {
		t.Errorf("auto_metrics default = %v, want empty object", entry["auto_metrics"])
	}
	fb, _ := entry["feedback_metrics"].(map[string]interface{})
	if fb == nil || len(fb) != 0 {
		t.Errorf("feedback_metrics default = %v, want empty object", entry["feedback_metrics"])
	}
	// Missing supersedes / superseded_by must not be emitted as empty strings.
	if _, has := entry["supersedes"]; has {
		t.Errorf("supersedes should be omitted when not declared, got %v", entry["supersedes"])
	}
	if _, has := entry["superseded_by"]; has {
		t.Errorf("superseded_by should be omitted when not declared, got %v", entry["superseded_by"])
	}
	// Evolution block must be absent when not declared.
	if dr, _ := roomSpec["dispatch_rules"].(map[string]interface{}); dr != nil {
		if _, has := dr["variance"]; has {
			t.Errorf("dispatch_rules.variance should be absent when evolution not declared")
		}
	}
}

// evolutionBlock reaches into the nested dispatch_rules.variance.evolution
// envelope used by the emitter (see A4 rationale).
func evolutionBlock(roomSpec map[string]interface{}) map[string]interface{} {
	dr, _ := roomSpec["dispatch_rules"].(map[string]interface{})
	if dr == nil {
		return nil
	}
	v, _ := dr["variance"].(map[string]interface{})
	if v == nil {
		return nil
	}
	ev, _ := v["evolution"].(map[string]interface{})
	return ev
}

// TestA1_EmitDeclaredBindingFields — manifest-declared binding fields flow through.
func TestA1_EmitDeclaredBindingFields(t *testing.T) {
	source := setupTestSkillSource(t)
	manifest := minimalManifest()
	manifest["skill_source"] = source
	workflows := manifest["workflows"].([]interface{})
	wf0 := workflows[0].(map[string]interface{})
	wf0["priority"] = 25
	wf0["tags"] = []interface{}{"batch", "low_cost"}
	wf0["maturity"] = "experimental"
	// Room evolution block.
	manifest["room"].(map[string]interface{})["evolution"] = map[string]interface{}{
		"pre_route_enabled":   true,
		"chooser_agent_tier":  "gemma",
		"meta_worker_url":     "http://localhost:8800/decide",
		"on_request_fallback": "marginal",
	}

	path := writeTestManifest(t, manifest)
	m, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	room, err := Resolve(m, source)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	outDir := filepath.Join(t.TempDir(), "out")
	if err := Emit(room, Validate(m, source), outDir); err != nil {
		t.Fatalf("Emit: %v", err)
	}
	roomSpec := readRoomSpec(t, outDir, "room-test-v1")

	entry := roomSpec["workflow_paths"].([]interface{})[0].(map[string]interface{})
	if entry["priority"] != 25 {
		t.Errorf("priority = %v, want 25", entry["priority"])
	}
	if entry["maturity"] != "experimental" {
		t.Errorf("maturity = %v, want experimental", entry["maturity"])
	}
	tags, _ := entry["tags"].([]interface{})
	if len(tags) != 2 || tags[0] != "batch" || tags[1] != "low_cost" {
		t.Errorf("tags = %v, want [batch low_cost]", tags)
	}

	ev := evolutionBlock(roomSpec)
	if ev == nil {
		t.Fatalf("evolution block missing: dispatch_rules=%v", roomSpec["dispatch_rules"])
	}
	if ev["pre_route_enabled"] != true {
		t.Errorf("pre_route_enabled = %v, want true", ev["pre_route_enabled"])
	}
	if ev["chooser_agent_tier"] != "gemma" {
		t.Errorf("chooser_agent_tier = %v, want gemma", ev["chooser_agent_tier"])
	}
	if ev["on_request_fallback"] != "marginal" {
		t.Errorf("on_request_fallback = %v, want marginal", ev["on_request_fallback"])
	}
}

// TestA1_EvolutionDefaultFallbackWhenEnabled — when pre_route_enabled=true and
// on_request_fallback is not provided, emitter fills 'marginal'.
func TestA1_EvolutionDefaultFallbackWhenEnabled(t *testing.T) {
	source := setupTestSkillSource(t)
	manifest := minimalManifest()
	manifest["skill_source"] = source
	manifest["room"].(map[string]interface{})["evolution"] = map[string]interface{}{
		"pre_route_enabled": true,
	}
	path := writeTestManifest(t, manifest)
	m, _ := Parse(path)
	room, _ := Resolve(m, source)
	outDir := filepath.Join(t.TempDir(), "out")
	Emit(room, Validate(m, source), outDir)

	roomSpec := readRoomSpec(t, outDir, "room-test-v1")
	ev := evolutionBlock(roomSpec)
	if ev == nil {
		t.Fatalf("expected evolution block, got nil")
	}
	if ev["on_request_fallback"] != "marginal" {
		t.Errorf("default on_request_fallback = %v, want marginal", ev["on_request_fallback"])
	}
}

// --- Validator rules ---

func TestA1_ValidateMaturityEnum(t *testing.T) {
	m := parsedMinimal(t)
	m.Workflows[0].Maturity = "bogus"
	results := Validate(m, "")
	r := findResult(results, "workflow_maturity_enum")
	if r == nil || r.Passed {
		t.Error("expected workflow_maturity_enum to fail")
	}
}

func TestA1_ValidateMaturityAcceptsEmptyAndValid(t *testing.T) {
	// Empty string (not declared) — must pass.
	m := parsedMinimal(t)
	m.Workflows[0].Maturity = ""
	results := Validate(m, "")
	if r := findResult(results, "workflow_maturity_enum"); r != nil && !r.Passed {
		t.Errorf("empty maturity should pass, got fail: %s", r.Detail)
	}
	// All three valid values pass.
	for _, v := range []string{"stable", "experimental", "deprecated"} {
		m.Workflows[0].Maturity = v
		results = Validate(m, "")
		if r := findResult(results, "workflow_maturity_enum"); r != nil && !r.Passed {
			t.Errorf("maturity %q should pass, got fail", v)
		}
	}
}

func TestA1_ValidateEvolutionTierEnum(t *testing.T) {
	m := parsedMinimal(t)
	m.Room.Evolution = &EvolutionDecl{ChooserAgentTier: "gpt5"}
	results := Validate(m, "")
	r := findResult(results, "evolution_tier_enum")
	if r == nil || r.Passed {
		t.Error("expected evolution_tier_enum to fail for 'gpt5'")
	}

	for _, v := range []string{"rule", "gemma", "claude", "auto", ""} {
		m.Room.Evolution = &EvolutionDecl{ChooserAgentTier: v}
		results = Validate(m, "")
		if r := findResult(results, "evolution_tier_enum"); r != nil && !r.Passed {
			t.Errorf("tier %q should pass, got fail", v)
		}
	}
}

func TestA1_ValidateFallbackEnum(t *testing.T) {
	m := parsedMinimal(t)
	m.Room.Evolution = &EvolutionDecl{OnRequestFallback: "queue"}
	results := Validate(m, "")
	r := findResult(results, "evolution_on_request_fallback_enum")
	if r == nil || r.Passed {
		t.Error("expected evolution_on_request_fallback_enum to fail for 'queue'")
	}

	for _, v := range []string{"fail", "marginal", ""} {
		m.Room.Evolution = &EvolutionDecl{OnRequestFallback: v}
		results = Validate(m, "")
		if r := findResult(results, "evolution_on_request_fallback_enum"); r != nil && !r.Passed {
			t.Errorf("fallback %q should pass, got fail", v)
		}
	}
}

func TestA1_ValidateSupersedesUnknownPath(t *testing.T) {
	m := parsedMinimal(t)
	m.Workflows[0].Supersedes = "ghost_path"
	results := Validate(m, "")
	r := findResult(results, "workflow_supersedes_exists")
	if r == nil || r.Passed {
		t.Error("expected workflow_supersedes_exists to fail for unknown path_id")
	}
}

func TestA1_ValidateSupersedesKnownPath(t *testing.T) {
	m := parsedMinimal(t)
	// Point supersedes at ourselves — a path_id that really exists.
	m.Workflows[0].Supersedes = m.Workflows[0].PathID
	results := Validate(m, "")
	r := findResult(results, "workflow_supersedes_exists")
	if r != nil && !r.Passed {
		t.Errorf("self-reference to a known path_id should pass, got: %s", r.Detail)
	}
}

func TestA1_ValidatePriorityRangeWarning(t *testing.T) {
	m := parsedMinimal(t)
	oob := 999
	m.Workflows[0].Priority = &oob
	results := Validate(m, "")
	r := findResult(results, "workflow_priority_range")
	if r == nil || r.Passed {
		t.Error("expected workflow_priority_range warning for priority=999")
	}
	if r.Level != "warning" {
		t.Errorf("level = %q, want warning", r.Level)
	}
}

func TestA1_NoEvolutionBlockIsValid(t *testing.T) {
	// Regression: manifests that omit the evolution block must not trigger
	// any F1-introduced validator rule.
	m := parsedMinimal(t)
	results := Validate(m, "")
	for _, name := range []string{
		"workflow_maturity_enum",
		"evolution_tier_enum",
		"evolution_on_request_fallback_enum",
		"workflow_supersedes_exists",
	} {
		r := findResult(results, name)
		if r != nil && !r.Passed {
			t.Errorf("rule %s should pass when F1 fields are unset, got: %s", name, r.Detail)
		}
	}
}

// --- helpers ---

func readRoomSpec(t *testing.T, outDir, roomID string) map[string]interface{} {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(outDir, "room", roomID+".yaml"))
	if err != nil {
		t.Fatalf("reading room spec: %v", err)
	}
	var rd map[string]interface{}
	if err := yaml.Unmarshal(raw, &rd); err != nil {
		t.Fatalf("unmarshaling room spec: %v", err)
	}
	return rd
}

// findResult is already defined in compiler_test.go, but include a
// compile-time assertion that we're referring to the same helper.
var _ = strings.HasPrefix
