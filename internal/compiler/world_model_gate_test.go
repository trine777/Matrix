package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestValidate_WorldModelGateValidAndInvalid(t *testing.T) {
	// 1) Valid soft gate
	m := parsedMinimal(t)
	m.QualityGates = []QualityGateDecl{
		{
			GateID:    "gate-wm",
			Layer:     "structure",
			AppliesTo: []string{m.Workflows[0].Nodes[0].ID},
			Type:      "output_shape",
			WorldModel: map[string]interface{}{
				"domain":     "windborne",
				"mode":       "soft",
				"min_health": 60,
			},
		},
	}
	res := findResult(Validate(m, ""), "quality_gate_world_model_valid")
	if res == nil || !res.Passed {
		t.Fatalf("expected valid world_model gate to pass, got %+v", res)
	}

	// 2) Missing domain → fails
	m.QualityGates[0].WorldModel = map[string]interface{}{"mode": "soft"}
	res = findResult(Validate(m, ""), "quality_gate_world_model_valid")
	if res == nil || res.Passed || !strings.Contains(res.Detail, "domain is required") {
		t.Fatalf("expected missing domain failure, got %+v", res)
	}

	// 3) Invalid mode → fails
	m.QualityGates[0].WorldModel = map[string]interface{}{"domain": "windborne", "mode": "strict"}
	res = findResult(Validate(m, ""), "quality_gate_world_model_valid")
	if res == nil || res.Passed || !strings.Contains(res.Detail, "must be soft|hard") {
		t.Fatalf("expected invalid mode failure, got %+v", res)
	}
}

func TestEmit_PreservesWorldModelGateBlock(t *testing.T) {
	source := setupTestSkillSource(t)
	manifest := minimalManifest()
	manifest["skill_source"] = source
	manifest["quality_gates"] = []interface{}{
		map[string]interface{}{
			"gate_id":    "gate-wm-soft",
			"layer":      "structure",
			"applies_to": []interface{}{"node-test"},
			"type":       "output_shape",
			"world_model": map[string]interface{}{
				"domain":     "windborne",
				"mode":       "soft",
				"min_health": 65,
			},
		},
	}
	outDir := filepath.Join(t.TempDir(), "out")
	result, err := Compile(CompileOptions{
		ManifestPath: writeTestManifest(t, manifest),
		OutputDir:    outDir,
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if HasErrors(result.Validation) {
		t.Fatalf("unexpected validation errors: %+v", result.Validation)
	}

	raw, err := os.ReadFile(filepath.Join(outDir, "room", "room-test-v1.yaml"))
	if err != nil {
		t.Fatalf("read room.yaml: %v", err)
	}
	var roomDoc map[string]interface{}
	if err := yaml.Unmarshal(raw, &roomDoc); err != nil {
		t.Fatalf("unmarshal room.yaml: %v", err)
	}
	gates, _ := roomDoc["quality_gates"].([]interface{})
	if len(gates) != 1 {
		t.Fatalf("expected 1 emitted gate, got %d", len(gates))
	}
	gm, _ := gates[0].(map[string]interface{})
	wm, _ := gm["world_model"].(map[string]interface{})
	if wm["domain"] != "windborne" || wm["mode"] != "soft" {
		t.Fatalf("expected world_model block preserved in room.yaml, got %+v", wm)
	}
}
