package service

import (
	"encoding/json"
	"strings"
	"testing"
)

// --- PPT room quality_gates shape used as fixture everywhere. ---

var pptQualityGates = json.RawMessage(`[
  {"gate_id":"gate-outline-shape",        "applies_to":["node-plan-outline"],
   "checks":["narrative_arc_present","total_slides_reasonable","outline_non_empty"]},
  {"gate_id":"gate-content-completeness", "applies_to":["node-compose-content"],
   "checks":["slides_present","all_titles_filled","slides_have_substance","speaker_notes_nontrivial"]},
  {"gate_id":"gate-render-success",       "applies_to":["node-render-deck"],
   "checks":["artifact_path_present","slide_count_match"]},
  {"gate_id":"gate-qa-pass",              "applies_to":["node-qa-deck"],
   "checks":["passed_true","overall_score_ge_70"]},
  {"gate_id":"gate-delivery-package",     "applies_to":["node-package"],
   "checks":["package_path_present","manifest_complete"]}
]`)

func eval(t *testing.T, node string, content map[string]any) (bool, []string) {
	t.Helper()
	passed, reasons, _ := RunQualityGateChecks(node, pptQualityGates, content)
	return passed, reasons
}

// --- "Placeholder-level" content (what my earlier run submitted) ---

func placeholderSlide(i int, title, body string) map[string]any {
	return map[string]any{
		"index":         i,
		"title":         title,
		"body":          body,
		"speaker_notes": "Section Foo: emphasize " + title,
		"visuals":       []any{"text"},
	}
}

func TestGate_ComposeContent_PlaceholderRejected(t *testing.T) {
	// Body is 1 line ~26 chars + speaker_notes "Section X: emphasize Y" —
	// the exact shape my smoke run used. Must fail.
	content := map[string]any{
		"slides": []any{
			placeholderSlide(1, "Cover", "Go + Postgres + Fly.io 的 agent 编排层"),
			placeholderSlide(2, "Why", "agent 执行需要宪制而非胶水"),
		},
	}
	passed, reasons := eval(t, "node-compose-content", content)
	if passed {
		t.Error("placeholder content should be rejected")
	}
	joined := strings.Join(reasons, "|")
	// Both substance and speaker_notes should fire.
	if !strings.Contains(joined, "slides_have_substance") {
		t.Errorf("expected slides_have_substance failure, got: %s", joined)
	}
	if !strings.Contains(joined, "speaker_notes_nontrivial") {
		t.Errorf("expected speaker_notes_nontrivial failure, got: %s", joined)
	}
}

func TestGate_ComposeContent_SubstantiveAccepted(t *testing.T) {
	// Real-ish slide with body > 80 chars + narrative speaker notes.
	body := "Matrix 在 D21 之前用的是单一 room 模型 —— task 进 room 直接执行，" +
		"没有声明式 workflow_paths、没有 per-path 成败统计、也没有自动归因。" +
		"F1 变律把这三件事补齐，三者组成一个最小闭环。"
	notes := "这页讲为什么 F1 变律不是可选。以前 room 只能被动接 task；" +
		"加了 per-path 的 auto_metrics + feedback_metrics 之后，chooser 能基于真实数据选路径。"
	slide := map[string]any{
		"index": 1, "title": "F1 变律 — 动机",
		"body": body, "speaker_notes": notes,
		"visuals": []any{"diagram"},
	}
	content := map[string]any{"slides": []any{slide}}
	passed, reasons := eval(t, "node-compose-content", content)
	if !passed {
		t.Errorf("substantive content should pass, got failures: %v", reasons)
	}
}

func TestGate_ComposeContent_MissingTitleRejected(t *testing.T) {
	content := map[string]any{
		"slides": []any{
			map[string]any{"index": 1, "title": "", "body": strings.Repeat("x", 100),
				"speaker_notes": strings.Repeat("y", 60)},
		},
	}
	passed, reasons := eval(t, "node-compose-content", content)
	if passed {
		t.Error("empty title should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "all_titles_filled") {
		t.Errorf("expected all_titles_filled failure: %v", reasons)
	}
}

// --- plan-outline gate ---

func TestGate_PlanOutline_AllFieldsEnforced(t *testing.T) {
	passed, reasons := eval(t, "node-plan-outline", map[string]any{})
	if passed {
		t.Error("empty content should fail")
	}
	joined := strings.Join(reasons, "|")
	for _, want := range []string{"narrative_arc_present", "total_slides_reasonable", "outline_non_empty"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected %q failure, got %v", want, reasons)
		}
	}
}

func TestGate_PlanOutline_SlideCountBoundary(t *testing.T) {
	cases := []struct {
		n      int
		wantOK bool
	}{{2, false}, {3, true}, {50, true}, {100, true}, {101, false}}
	for _, c := range cases {
		content := map[string]any{
			"narrative_arc": "problem-model-protocol",
			"total_slides":  c.n,
			"outline":       []any{map[string]any{"index": 1}},
		}
		passed, reasons := eval(t, "node-plan-outline", content)
		if passed != c.wantOK {
			t.Errorf("total_slides=%d: passed=%v, want %v, reasons=%v",
				c.n, passed, c.wantOK, reasons)
		}
	}
}

// --- qa gate ---

func TestGate_QA_ScoreGe70(t *testing.T) {
	okContent := map[string]any{"passed": true, "overall_score": 70}
	if passed, _ := eval(t, "node-qa-deck", okContent); !passed {
		t.Error("score=70 should pass (boundary inclusive)")
	}
	bad := map[string]any{"passed": true, "overall_score": 69}
	if passed, _ := eval(t, "node-qa-deck", bad); passed {
		t.Error("score=69 should fail")
	}
	faked := map[string]any{"passed": false, "overall_score": 99}
	if passed, _ := eval(t, "node-qa-deck", faked); passed {
		t.Error("passed=false must fail even with high score")
	}
}

// --- package gate ---

func TestGate_Package_ManifestComplete(t *testing.T) {
	bare := map[string]any{
		"package_path": "/tmp/foo",
		"manifest":     map[string]any{"version": "0.1"},
	}
	passed, reasons := eval(t, "node-package", bare)
	if passed {
		t.Error("manifest without contents/slides should fail")
	}
	if !strings.Contains(strings.Join(reasons, "|"), "manifest_complete") {
		t.Errorf("expected manifest_complete failure: %v", reasons)
	}

	good := map[string]any{
		"package_path": "/tmp/foo",
		"manifest":     map[string]any{"contents": []any{"deck.md"}},
	}
	if p, r := eval(t, "node-package", good); !p {
		t.Errorf("good manifest should pass: %v", r)
	}
}

// --- Skipped unknown checks don't fail the gate ---

func TestGate_UnknownChecksAreSkippedNotFailed(t *testing.T) {
	gates := json.RawMessage(`[{"gate_id":"g1","applies_to":["n"],
	  "checks":["all_titles_filled","some_future_check_name"]}]`)
	content := map[string]any{
		"slides": []any{map[string]any{"title": "OK", "body": strings.Repeat("x", 100),
			"speaker_notes": strings.Repeat("y", 60)}},
	}
	passed, reasons, evals := RunQualityGateChecks("n", gates, content)
	if !passed {
		t.Errorf("unknown check should not block; reasons=%v", reasons)
	}
	if len(evals) != 1 || len(evals[0].SkippedChecks) != 1 ||
		evals[0].SkippedChecks[0] != "some_future_check_name" {
		t.Errorf("expected 1 skipped check entry; got %+v", evals)
	}
}

// --- Non-matching gate (applies_to mismatch) is ignored ---

func TestGate_NodeIDFilter(t *testing.T) {
	passed, reasons, evals := RunQualityGateChecks("node-other-unrelated",
		pptQualityGates, map[string]any{"slides": []any{}})
	if !passed {
		t.Errorf("no gates should apply → pass, got reasons %v", reasons)
	}
	if len(evals) != 0 {
		t.Errorf("no evals should run for unrelated node, got %d", len(evals))
	}
}

// --- Malformed quality_gates JSONB fails open (structure gate still runs) ---

func TestGate_MalformedManifestFailsOpen(t *testing.T) {
	passed, reasons, evals := RunQualityGateChecks("node-x",
		json.RawMessage(`{not json`), map[string]any{})
	if !passed || len(reasons) > 0 || len(evals) > 0 {
		t.Errorf("malformed gates should silently pass: %v / %v", reasons, evals)
	}
}
