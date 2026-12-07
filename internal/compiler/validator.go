package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type ValidationResult struct {
	Rule   string `json:"rule"   yaml:"rule"`
	Level  string `json:"level"  yaml:"level"`
	Passed bool   `json:"passed" yaml:"passed"`
	Detail string `json:"detail" yaml:"detail,omitempty"`
	Path   string `json:"path"   yaml:"path,omitempty"`
}

var (
	roomIDPattern  = regexp.MustCompile(`^[a-z0-9-]+$`)
	roomKeyPattern = regexp.MustCompile(`^[a-z_]+$`)
	cellIDPrefix   = "cell-"
)

type validationRule struct {
	Name  string
	Level string
	Check func(m *Manifest, skillSource string) *ValidationResult
}

func Validate(m *Manifest, skillSource string) []ValidationResult {
	rules := allRules()
	results := make([]ValidationResult, 0, len(rules))
	for _, r := range rules {
		vr := r.Check(m, skillSource)
		if vr == nil {
			results = append(results, ValidationResult{Rule: r.Name, Level: r.Level, Passed: true})
		} else {
			results = append(results, *vr)
		}
	}
	return results
}

func HasErrors(results []ValidationResult) bool {
	for _, r := range results {
		if !r.Passed && r.Level == "error" {
			return true
		}
	}
	return false
}

func CountErrors(results []ValidationResult) int {
	n := 0
	for _, r := range results {
		if !r.Passed && r.Level == "error" {
			n++
		}
	}
	return n
}

func allRules() []validationRule {
	return []validationRule{
		{"room_id_format", "error", ruleRoomIDFormat},
		{"room_key_format", "error", ruleRoomKeyFormat},
		{"task_types_nonempty", "error", ruleTaskTypesNonempty},
		{"skill_family_exists", "error", ruleSkillFamilyExists},
		{"skill_yaml_parseable", "error", ruleSkillYAMLParseable},
		{"output_fields_nonempty", "error", ruleOutputFieldsNonempty},
		{"node_id_unique", "error", ruleNodeIDUnique},
		{"workflow_id_unique", "error", ruleWorkflowIDUnique},
		{"no_circular_dependency", "error", ruleNoCircularDependency},
		{"is_final_exists", "error", ruleIsFinalExists},
		{"is_final_is_last", "error", ruleIsFinalIsLast},
		{"quality_gate_node_exists", "error", ruleQualityGateNodeExists},
		{"quality_gate_layer_valid", "error", ruleQualityGateLayerValid},
		{"quality_gate_world_model_valid", "error", ruleQualityGateWorldModelValid},
		{"quality_profile_node_exists", "error", ruleQualityProfileNodeExists},
		{"quality_profile_file_exists", "error", ruleQualityProfileFileExists},
		{"gate_policy_on_nonfinal", "warning", ruleGatePolicyOnNonfinal},
		{"agent_has_credential", "warning", ruleAgentHasCredential},
		{"seat_policy_ttl_range", "warning", ruleSeatPolicyTTLRange},
		{"cell_id_matches_convention", "warning", ruleCellIDMatchesConvention},
		// F1 变律 A1 — binding field enums + supersedes graph.
		{"workflow_maturity_enum", "error", ruleWorkflowMaturityEnum},
		{"workflow_priority_range", "warning", ruleWorkflowPriorityRange},
		{"workflow_supersedes_exists", "error", ruleWorkflowSupersedesExists},
		{"evolution_tier_enum", "error", ruleEvolutionTierEnum},
		{"evolution_on_request_fallback_enum", "error", ruleEvolutionOnRequestFallbackEnum},
	}
}

func vfail(name, level, detail, path string) *ValidationResult {
	return &ValidationResult{Rule: name, Level: level, Passed: false, Detail: detail, Path: path}
}

// --- error-level rules ---

func ruleRoomIDFormat(m *Manifest, _ string) *ValidationResult {
	if !roomIDPattern.MatchString(m.Room.ID) {
		return vfail("room_id_format", "error",
			fmt.Sprintf("room.id %q must match ^[a-z0-9-]+$", m.Room.ID), "room.id")
	}
	return nil
}

func ruleRoomKeyFormat(m *Manifest, _ string) *ValidationResult {
	if !roomKeyPattern.MatchString(m.Room.RoomKey) {
		return vfail("room_key_format", "error",
			fmt.Sprintf("room.room_key %q must match ^[a-z_]+$ (underscore only)", m.Room.RoomKey), "room.room_key")
	}
	return nil
}

func ruleTaskTypesNonempty(m *Manifest, _ string) *ValidationResult {
	if len(m.Room.TaskTypes) == 0 {
		return vfail("task_types_nonempty", "error",
			"room.task_types must have at least one entry", "room.task_types")
	}
	return nil
}

func ruleSkillFamilyExists(m *Manifest, skillSource string) *ValidationResult {
	if skillSource == "" {
		return nil
	}
	for wi, wf := range m.Workflows {
		for ni, node := range wf.Nodes {
			for _, family := range node.Families() {
				dir := filepath.Join(skillSource, family)
				if _, err := os.Stat(dir); os.IsNotExist(err) {
					return vfail("skill_family_exists", "error",
						fmt.Sprintf("family %q not found at %s", family, dir),
						fmt.Sprintf("workflows[%d].nodes[%d]", wi, ni))
				}
			}
		}
	}
	for ei, ext := range m.Extensions {
		for _, family := range ext.Families() {
			dir := filepath.Join(skillSource, family)
			if _, err := os.Stat(dir); os.IsNotExist(err) {
				return vfail("skill_family_exists", "error",
					fmt.Sprintf("family %q not found at %s", family, dir),
					fmt.Sprintf("extensions[%d]", ei))
			}
		}
	}
	return nil
}

func ruleSkillYAMLParseable(m *Manifest, skillSource string) *ValidationResult {
	if skillSource == "" {
		return nil
	}
	for family, path := range collectFamilyPaths(m) {
		versionsDir := filepath.Join(skillSource, family, "versions")
		entries, err := os.ReadDir(versionsDir)
		if err != nil {
			return vfail("skill_yaml_parseable", "error",
				fmt.Sprintf("family %q: cannot read versions/ dir: %v", family, err), path)
		}
		hasYAML := false
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".yaml") {
				hasYAML = true
				break
			}
		}
		if !hasYAML {
			return vfail("skill_yaml_parseable", "error",
				fmt.Sprintf("family %q has no .yaml files in versions/", family), path)
		}
	}
	return nil
}

func ruleOutputFieldsNonempty(m *Manifest, _ string) *ValidationResult {
	for wi, wf := range m.Workflows {
		for ni, node := range wf.Nodes {
			if len(node.OutputFields) == 0 {
				return vfail("output_fields_nonempty", "error",
					fmt.Sprintf("node %q has no output_fields", node.ID),
					fmt.Sprintf("workflows[%d].nodes[%d].output_fields", wi, ni))
			}
		}
	}
	for ei, ext := range m.Extensions {
		if len(ext.OutputFields) == 0 {
			return vfail("output_fields_nonempty", "error",
				fmt.Sprintf("extension %q has no output_fields", ext.ID),
				fmt.Sprintf("extensions[%d].output_fields", ei))
		}
	}
	return nil
}

func ruleNodeIDUnique(m *Manifest, _ string) *ValidationResult {
	for wi, wf := range m.Workflows {
		seen := make(map[string]bool)
		for ni, node := range wf.Nodes {
			if seen[node.ID] {
				return vfail("node_id_unique", "error",
					fmt.Sprintf("duplicate node_id %q in workflow %q", node.ID, wf.ID),
					fmt.Sprintf("workflows[%d].nodes[%d].id", wi, ni))
			}
			seen[node.ID] = true
		}
	}
	return nil
}

func ruleWorkflowIDUnique(m *Manifest, _ string) *ValidationResult {
	seen := make(map[string]bool)
	for wi, wf := range m.Workflows {
		if seen[wf.ID] {
			return vfail("workflow_id_unique", "error",
				fmt.Sprintf("duplicate workflow_id %q", wf.ID),
				fmt.Sprintf("workflows[%d].id", wi))
		}
		seen[wf.ID] = true
	}
	return nil
}

func ruleNoCircularDependency(_ *Manifest, _ string) *ValidationResult {
	// Current model: nodes are linearly ordered within workflows.
	// No explicit dependency edges — circular deps are structurally impossible.
	// Placeholder for future DAG support (Kahn's algorithm).
	return nil
}

func ruleIsFinalExists(m *Manifest, _ string) *ValidationResult {
	for wi, wf := range m.Workflows {
		found := false
		for _, node := range wf.Nodes {
			if node.IsFinal {
				found = true
				break
			}
		}
		if !found {
			return vfail("is_final_exists", "error",
				fmt.Sprintf("workflow %q has no is_final node", wf.ID),
				fmt.Sprintf("workflows[%d]", wi))
		}
	}
	return nil
}

func ruleIsFinalIsLast(m *Manifest, _ string) *ValidationResult {
	for wi, wf := range m.Workflows {
		for ni, node := range wf.Nodes {
			if node.IsFinal && ni != len(wf.Nodes)-1 {
				return vfail("is_final_is_last", "error",
					fmt.Sprintf("is_final node %q is at position %d, must be last (%d)",
						node.ID, ni, len(wf.Nodes)-1),
					fmt.Sprintf("workflows[%d].nodes[%d]", wi, ni))
			}
		}
	}
	return nil
}

func ruleQualityGateNodeExists(m *Manifest, _ string) *ValidationResult {
	// Collect all node IDs across workflows.
	allNodes := make(map[string]bool)
	for _, wf := range m.Workflows {
		for _, nd := range wf.Nodes {
			allNodes[nd.ID] = true
		}
	}
	for _, ext := range m.Extensions {
		allNodes[ext.ID] = true
	}
	for gi, gate := range m.QualityGates {
		for _, nodeID := range gate.AppliesTo {
			if !allNodes[nodeID] {
				return vfail("quality_gate_node_exists", "error",
					fmt.Sprintf("quality_gate %q references unknown node %q", gate.GateID, nodeID),
					fmt.Sprintf("quality_gates[%d].applies_to", gi))
			}
		}
	}
	return nil
}

func ruleQualityProfileNodeExists(m *Manifest, _ string) *ValidationResult {
	allNodes := make(map[string]bool)
	for _, wf := range m.Workflows {
		for _, nd := range wf.Nodes {
			allNodes[nd.ID] = true
		}
	}
	for _, ext := range m.Extensions {
		allNodes[ext.ID] = true
	}
	for pi, prof := range m.QualityProfiles {
		for _, nodeID := range prof.AppliesTo {
			if !allNodes[nodeID] {
				return vfail("quality_profile_node_exists", "error",
					fmt.Sprintf("quality_profile %q references unknown node %q", prof.Profile, nodeID),
					fmt.Sprintf("quality_profiles[%d].applies_to", pi))
			}
		}
	}
	return nil
}

func ruleQualityProfileFileExists(m *Manifest, skillSource string) *ValidationResult {
	if len(m.QualityProfiles) == 0 {
		return nil
	}
	profileSource := m.QualityProfileSource
	if profileSource == "" && skillSource != "" {
		profileSource = filepath.Join(skillSource, "..", "_quality_profiles")
	}
	if profileSource == "" {
		return nil
	}
	for pi, prof := range m.QualityProfiles {
		baseName := prof.Profile
		if idx := strings.LastIndex(baseName, "_v"); idx > 0 {
			baseName = baseName[:idx]
		}
		path := filepath.Join(profileSource, baseName+".quality.yaml")
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return vfail("quality_profile_file_exists", "error",
				fmt.Sprintf("quality profile %q not found at %s", prof.Profile, path),
				fmt.Sprintf("quality_profiles[%d].profile", pi))
		}
	}
	return nil
}

func ruleQualityGateLayerValid(m *Manifest, _ string) *ValidationResult {
	validLayers := map[string]bool{"structure": true, "process": true, "quality": true}
	for gi, gate := range m.QualityGates {
		if !validLayers[gate.Layer] {
			return vfail("quality_gate_layer_valid", "error",
				fmt.Sprintf("quality_gate %q has invalid layer %q (must be structure|process|quality)", gate.GateID, gate.Layer),
				fmt.Sprintf("quality_gates[%d].layer", gi))
		}
	}
	return nil
}

// ruleQualityGateWorldModelValid checks the optional world_model block:
// domain is required, mode must be soft|hard.
func ruleQualityGateWorldModelValid(m *Manifest, _ string) *ValidationResult {
	for gi, gate := range m.QualityGates {
		if gate.WorldModel == nil {
			continue
		}
		if d, _ := gate.WorldModel["domain"].(string); strings.TrimSpace(d) == "" {
			return vfail("quality_gate_world_model_valid", "error",
				fmt.Sprintf("quality_gate %q world_model.domain is required", gate.GateID),
				fmt.Sprintf("quality_gates[%d].world_model.domain", gi))
		}
		if raw, ok := gate.WorldModel["mode"]; ok {
			mode, _ := raw.(string)
			if mode != "soft" && mode != "hard" {
				return vfail("quality_gate_world_model_valid", "error",
					fmt.Sprintf("quality_gate %q world_model.mode %v invalid (must be soft|hard)", gate.GateID, raw),
					fmt.Sprintf("quality_gates[%d].world_model.mode", gi))
			}
		}
	}
	return nil
}

// --- warning-level rules ---

func ruleGatePolicyOnNonfinal(m *Manifest, _ string) *ValidationResult {
	for wi, wf := range m.Workflows {
		for ni, node := range wf.Nodes {
			if node.GatePolicy && node.IsFinal {
				return vfail("gate_policy_on_nonfinal", "warning",
					fmt.Sprintf("gate_policy on final node %q is unnecessary", node.ID),
					fmt.Sprintf("workflows[%d].nodes[%d]", wi, ni))
			}
		}
	}
	return nil
}

func ruleAgentHasCredential(m *Manifest, _ string) *ValidationResult {
	for ai, agent := range m.Agents {
		if strings.TrimSpace(agent.CredentialHash) == "" {
			return vfail("agent_has_credential", "warning",
				fmt.Sprintf("agent %q has empty credential_hash", agent.AgentID),
				fmt.Sprintf("agents[%d].credential_hash", ai))
		}
	}
	return nil
}

func ruleSeatPolicyTTLRange(m *Manifest, _ string) *ValidationResult {
	if m.Room.SeatPolicy == nil {
		return nil
	}
	ttlVal, ok := m.Room.SeatPolicy["ttl"]
	if !ok {
		return nil
	}
	ttl, ok := toInt(ttlVal)
	if !ok {
		return nil
	}
	if ttl < 60 {
		return vfail("seat_policy_ttl_range", "warning",
			fmt.Sprintf("ttl=%d is below minimum 60", ttl), "room.seat_policy.ttl")
	}
	if ttl > 3600 {
		return vfail("seat_policy_ttl_range", "warning",
			fmt.Sprintf("ttl=%d exceeds maximum 3600", ttl), "room.seat_policy.ttl")
	}
	return nil
}

func ruleCellIDMatchesConvention(m *Manifest, _ string) *ValidationResult {
	for wi, wf := range m.Workflows {
		for ni, node := range wf.Nodes {
			if !strings.HasPrefix(node.CellID, cellIDPrefix) {
				return vfail("cell_id_matches_convention", "warning",
					fmt.Sprintf("cell_id %q should start with %q", node.CellID, cellIDPrefix),
					fmt.Sprintf("workflows[%d].nodes[%d].cell_id", wi, ni))
			}
		}
	}
	for ei, ext := range m.Extensions {
		if !strings.HasPrefix(ext.CellID, cellIDPrefix) {
			return vfail("cell_id_matches_convention", "warning",
				fmt.Sprintf("cell_id %q should start with %q", ext.CellID, cellIDPrefix),
				fmt.Sprintf("extensions[%d].cell_id", ei))
		}
	}
	return nil
}

// --- F1 变律 A1 rules ---

var validMaturity = map[string]bool{"stable": true, "experimental": true, "deprecated": true}
var validEvolutionTier = map[string]bool{"rule": true, "gemma": true, "claude": true, "auto": true}
var validOnRequestFallback = map[string]bool{"fail": true, "marginal": true}

func ruleWorkflowMaturityEnum(m *Manifest, _ string) *ValidationResult {
	for wi, wf := range m.Workflows {
		if wf.Maturity == "" {
			continue
		}
		if !validMaturity[wf.Maturity] {
			return vfail("workflow_maturity_enum", "error",
				fmt.Sprintf("workflow %q maturity %q must be stable|experimental|deprecated",
					wf.ID, wf.Maturity),
				fmt.Sprintf("workflows[%d].maturity", wi))
		}
	}
	return nil
}

func ruleWorkflowPriorityRange(m *Manifest, _ string) *ValidationResult {
	for wi, wf := range m.Workflows {
		if wf.Priority == nil {
			continue
		}
		if *wf.Priority < 0 || *wf.Priority > 100 {
			return vfail("workflow_priority_range", "warning",
				fmt.Sprintf("workflow %q priority=%d outside [0,100]", wf.ID, *wf.Priority),
				fmt.Sprintf("workflows[%d].priority", wi))
		}
	}
	return nil
}

func ruleWorkflowSupersedesExists(m *Manifest, _ string) *ValidationResult {
	pathIDs := make(map[string]bool, len(m.Workflows))
	for _, wf := range m.Workflows {
		pathIDs[wf.PathID] = true
	}
	for wi, wf := range m.Workflows {
		if wf.Supersedes != "" && !pathIDs[wf.Supersedes] {
			return vfail("workflow_supersedes_exists", "error",
				fmt.Sprintf("workflow %q supersedes unknown path_id %q", wf.ID, wf.Supersedes),
				fmt.Sprintf("workflows[%d].supersedes", wi))
		}
		if wf.SupersededBy != "" && !pathIDs[wf.SupersededBy] {
			return vfail("workflow_supersedes_exists", "error",
				fmt.Sprintf("workflow %q superseded_by unknown path_id %q", wf.ID, wf.SupersededBy),
				fmt.Sprintf("workflows[%d].superseded_by", wi))
		}
	}
	return nil
}

func ruleEvolutionTierEnum(m *Manifest, _ string) *ValidationResult {
	if m.Room.Evolution == nil {
		return nil
	}
	tier := m.Room.Evolution.ChooserAgentTier
	if tier == "" {
		return nil
	}
	if !validEvolutionTier[tier] {
		return vfail("evolution_tier_enum", "error",
			fmt.Sprintf("evolution.chooser_agent_tier %q must be rule|gemma|claude|auto", tier),
			"room.evolution.chooser_agent_tier")
	}
	return nil
}

func ruleEvolutionOnRequestFallbackEnum(m *Manifest, _ string) *ValidationResult {
	if m.Room.Evolution == nil {
		return nil
	}
	fb := m.Room.Evolution.OnRequestFallback
	if fb == "" {
		return nil
	}
	if !validOnRequestFallback[fb] {
		return vfail("evolution_on_request_fallback_enum", "error",
			fmt.Sprintf("evolution.on_request_fallback %q must be fail|marginal", fb),
			"room.evolution.on_request_fallback")
	}
	return nil
}

// --- helpers ---

func collectFamilyPaths(m *Manifest) map[string]string {
	families := make(map[string]string)
	for wi, wf := range m.Workflows {
		for ni, node := range wf.Nodes {
			for _, f := range node.Families() {
				if _, ok := families[f]; !ok {
					families[f] = fmt.Sprintf("workflows[%d].nodes[%d]", wi, ni)
				}
			}
		}
	}
	for ei, ext := range m.Extensions {
		for _, f := range ext.Families() {
			if _, ok := families[f]; !ok {
				families[f] = fmt.Sprintf("extensions[%d]", ei)
			}
		}
	}
	return families
}

func toInt(v interface{}) (int, bool) {
	switch val := v.(type) {
	case int:
		return val, true
	case float64:
		return int(val), true
	case int64:
		return int(val), true
	default:
		return 0, false
	}
}
