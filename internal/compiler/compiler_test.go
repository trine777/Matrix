package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// --- Stage 1: Parse tests ---

func TestParse_ValidManifest(t *testing.T) {
	path := writeTestManifest(t, minimalManifest())
	m, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if m.Room.ID != "room-test-v1" {
		t.Errorf("room.id = %q, want room-test-v1", m.Room.ID)
	}
	if m.Room.RoomKey != "test_room" {
		t.Errorf("room_key = %q, want test_room", m.Room.RoomKey)
	}
}

func TestParse_FileNotFound(t *testing.T) {
	_, err := Parse("/nonexistent/manifest.yaml")
	if err == nil || !strings.Contains(err.Error(), "manifest not found") {
		t.Errorf("expected 'manifest not found', got: %v", err)
	}
}

func TestParse_BadYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	os.WriteFile(path, []byte("{{invalid yaml"), 0o644)
	_, err := Parse(path)
	if err == nil || !strings.Contains(err.Error(), "yaml syntax error") {
		t.Errorf("expected yaml syntax error, got: %v", err)
	}
}

func TestParse_UnsupportedVersion(t *testing.T) {
	manifest := minimalManifest()
	manifest["compiler_version"] = "9.0.0"
	path := writeTestManifest(t, manifest)
	_, err := Parse(path)
	if err == nil || !strings.Contains(err.Error(), "unsupported compiler version") {
		t.Errorf("expected unsupported compiler version, got: %v", err)
	}
}

func TestParse_MissingRoomID(t *testing.T) {
	manifest := minimalManifest()
	room := manifest["room"].(map[string]interface{})
	room["id"] = ""
	path := writeTestManifest(t, manifest)
	_, err := Parse(path)
	if err == nil || !strings.Contains(err.Error(), "room.id") {
		t.Errorf("expected missing room.id error, got: %v", err)
	}
}

// --- Stage 2: Validate tests ---

func TestValidate_SkillFamilyNotExists(t *testing.T) {
	m := parsedMinimal(t)
	results := Validate(m, "/nonexistent/source")
	found := findResult(results, "skill_family_exists")
	if found == nil || found.Passed {
		t.Error("expected skill_family_exists to fail")
	}
}

func TestValidate_OutputFieldsEmpty(t *testing.T) {
	m := parsedMinimal(t)
	m.Workflows[0].Nodes[0].OutputFields = nil
	results := Validate(m, "")
	found := findResult(results, "output_fields_nonempty")
	if found == nil || found.Passed {
		t.Error("expected output_fields_nonempty to fail")
	}
}

func TestValidate_DuplicateNodeID(t *testing.T) {
	m := parsedMinimal(t)
	m.Workflows[0].Nodes = append(m.Workflows[0].Nodes, m.Workflows[0].Nodes[0])
	results := Validate(m, "")
	found := findResult(results, "node_id_unique")
	if found == nil || found.Passed {
		t.Error("expected node_id_unique to fail")
	}
}

func TestValidate_NoIsFinal(t *testing.T) {
	m := parsedMinimal(t)
	m.Workflows[0].Nodes[len(m.Workflows[0].Nodes)-1].IsFinal = false
	results := Validate(m, "")
	found := findResult(results, "is_final_exists")
	if found == nil || found.Passed {
		t.Error("expected is_final_exists to fail")
	}
}

func TestValidate_IsFinalNotLast(t *testing.T) {
	m := parsedMinimal(t)
	// Mark first node as final, unmark last.
	m.Workflows[0].Nodes[0].IsFinal = true
	m.Workflows[0].Nodes[len(m.Workflows[0].Nodes)-1].IsFinal = false
	results := Validate(m, "")
	found := findResult(results, "is_final_is_last")
	if found == nil || found.Passed {
		t.Error("expected is_final_is_last to fail")
	}
}

func TestValidate_TTLTooLow(t *testing.T) {
	m := parsedMinimal(t)
	m.Room.SeatPolicy = map[string]interface{}{"ttl": 10}
	results := Validate(m, "")
	found := findResult(results, "seat_policy_ttl_range")
	if found == nil || found.Passed || found.Level != "warning" {
		t.Error("expected seat_policy_ttl_range warning")
	}
}

// --- Stage 3: Resolve tests ---

func TestResolve_SkillCount(t *testing.T) {
	source := setupTestSkillSource(t)
	m := parsedMinimalWithSource(t, source)
	room, err := Resolve(m, source)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(room.Skills) != 2 {
		t.Errorf("skills = %d, want 2", len(room.Skills))
	}
	if len(room.Cells) != 2 {
		t.Errorf("cells = %d, want 2", len(room.Cells))
	}
}

func TestResolve_MissingFamilyMap(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "test_family", "versions"), 0o755)
	// No family_map.yaml
	m := parsedMinimalWithSource(t, dir)
	_, err := Resolve(m, dir)
	if err == nil || !strings.Contains(err.Error(), "family_map.yaml") {
		t.Errorf("expected family_map.yaml error, got: %v", err)
	}
}

// --- Stage 4: Emit tests ---

func TestEmit_OutputStructure(t *testing.T) {
	source := setupTestSkillSource(t)
	m := parsedMinimalWithSource(t, source)
	room, _ := Resolve(m, source)
	outDir := filepath.Join(t.TempDir(), "out")

	results := Validate(m, source)
	if err := Emit(room, results, outDir); err != nil {
		t.Fatalf("Emit: %v", err)
	}

	expected := []string{
		"manifest.yaml",
		"skills/test_family.nail_a.yaml",
		"skills/test_family.nail_b.yaml",
		"cells/cell-test.yaml",
		"nodes/node-test.yaml",
		"workflows/wf-test-v1.yaml",
		"room/room-test-v1.yaml",
		"validation/bundle-validation.yaml",
	}
	for _, rel := range expected {
		path := filepath.Join(outDir, rel)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			t.Errorf("missing: %s", rel)
		}
	}
}

// --- Full pipeline test ---

func TestCompile_ValidateOnly(t *testing.T) {
	source := setupTestSkillSource(t)
	manifest := minimalManifest()
	manifest["skill_source"] = source
	path := writeTestManifest(t, manifest)

	result, err := Compile(CompileOptions{
		ManifestPath: path,
		ValidateOnly: true,
	})
	if err != nil {
		t.Fatalf("Compile validate-only: %v", err)
	}
	if result.Room != nil {
		t.Error("expected Room to be nil in validate-only mode")
	}
	if HasErrors(result.Validation) {
		t.Error("unexpected validation errors")
	}
}

func TestCompile_Idempotent(t *testing.T) {
	source := setupTestSkillSource(t)
	manifest := minimalManifest()
	manifest["skill_source"] = source
	path := writeTestManifest(t, manifest)

	out1 := filepath.Join(t.TempDir(), "out1")
	out2 := filepath.Join(t.TempDir(), "out2")

	Compile(CompileOptions{ManifestPath: path, OutputDir: out1})
	Compile(CompileOptions{ManifestPath: path, OutputDir: out2})

	// Compare skill files (they should be identical).
	data1, _ := os.ReadFile(filepath.Join(out1, "skills", "test_family.nail_a.yaml"))
	data2, _ := os.ReadFile(filepath.Join(out2, "skills", "test_family.nail_a.yaml"))
	if string(data1) != string(data2) {
		t.Error("idempotency violation: skill files differ between runs")
	}
}

// --- helpers ---

func minimalManifest() map[string]interface{} {
	return map[string]interface{}{
		"compiler_version": "1.0.0",
		"room": map[string]interface{}{
			"id":         "room-test-v1",
			"room_key":   "test_room",
			"task_types": []interface{}{"test_task"},
		},
		"skill_source": "/tmp/fake",
		"workflows": []interface{}{
			map[string]interface{}{
				"id":      "wf-test-v1",
				"path_id": "test_path",
				"nodes": []interface{}{
					map[string]interface{}{
						"id":            "node-test",
						"cell_id":       "cell-test",
						"skill_family":  "test_family",
						"goal":          "test",
						"output_fields": []interface{}{"field_a"},
					},
					map[string]interface{}{
						"id":            "node-final",
						"cell_id":       "cell-final",
						"skill_family":  "test_family",
						"goal":          "delivery",
						"output_fields": []interface{}{"output"},
						"is_final":      true,
					},
				},
			},
		},
		"agents": []interface{}{
			map[string]interface{}{
				"agent_id":        "agent-test",
				"credential_hash": "test-hash",
			},
		},
	}
}

func writeTestManifest(t *testing.T, data map[string]interface{}) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.yaml")
	f, _ := os.Create(path)
	defer f.Close()
	enc := yaml.NewEncoder(f)
	enc.SetIndent(2)
	enc.Encode(data)
	enc.Close()
	return path
}

func parsedMinimal(t *testing.T) *Manifest {
	t.Helper()
	path := writeTestManifest(t, minimalManifest())
	m, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return m
}

func parsedMinimalWithSource(t *testing.T, source string) *Manifest {
	t.Helper()
	manifest := minimalManifest()
	manifest["skill_source"] = source
	path := writeTestManifest(t, manifest)
	m, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return m
}

func setupTestSkillSource(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	familyDir := filepath.Join(dir, "test_family")
	versionsDir := filepath.Join(familyDir, "versions")
	os.MkdirAll(versionsDir, 0o755)

	familyMap := map[string]interface{}{
		"family": map[string]interface{}{
			"name":    "Test Family",
			"version": "S0.1-E0-A0-L1",
			"member_nails": map[string]interface{}{
				"action_nails": []interface{}{"nail_a", "nail_b"},
			},
		},
	}
	writeYAMLHelper(t, filepath.Join(familyDir, "family_map.yaml"), familyMap)

	for _, nail := range []string{"nail_a", "nail_b"} {
		nailData := map[string]interface{}{
			"nail": map[string]interface{}{
				"signature": map[string]interface{}{
					"description": "Test " + nail,
					"input":       map[string]interface{}{"type": "object"},
					"output":      map[string]interface{}{"type": "object"},
				},
				"implementation": map[string]interface{}{"type": "llm_call"},
				"atom":           map[string]interface{}{"method": "test"},
				"scope":          map[string]interface{}{},
			},
		}
		writeYAMLHelper(t, filepath.Join(versionsDir, nail+".S0.1-E0-A0-L1.yaml"), nailData)
	}
	return dir
}

func writeYAMLHelper(t *testing.T, path string, data interface{}) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := yaml.NewEncoder(f)
	enc.SetIndent(2)
	enc.Encode(data)
	enc.Close()
}

func findResult(results []ValidationResult, rule string) *ValidationResult {
	for _, r := range results {
		if r.Rule == rule {
			return &r
		}
	}
	return nil
}
