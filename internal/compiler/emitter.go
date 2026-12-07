package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"gopkg.in/yaml.v3"
)

func Emit(room *ResolvedRoom, validation []ValidationResult, outDir string) error {
	if outDir == "" {
		outDir = filepath.Join("build", room.Manifest.Room.RoomKey)
	}

	// Clean and recreate output directory.
	if err := os.RemoveAll(outDir); err != nil {
		return fmt.Errorf("cleaning output dir: %w", err)
	}

	subdirs := []string{"skills", "cells", "nodes", "workflows", "room", "validation"}
	for _, d := range subdirs {
		if err := os.MkdirAll(filepath.Join(outDir, d), 0o755); err != nil {
			return fmt.Errorf("creating %s: %w", d, err)
		}
	}

	// Skills
	skillPaths := make([]string, 0, len(room.Skills))
	for _, s := range room.Skills {
		fname := s.SkillSpecID + ".yaml"
		skillPaths = append(skillPaths, "skills/"+fname)
		if err := writeYAML(filepath.Join(outDir, "skills", fname), emitSkill(s)); err != nil {
			return fmt.Errorf("writing skill %s: %w", s.SkillSpecID, err)
		}
	}
	sort.Strings(skillPaths)

	// Cells
	cellPaths := make([]string, 0, len(room.Cells))
	for _, c := range room.Cells {
		fname := c.CellID + ".yaml"
		cellPaths = append(cellPaths, "cells/"+fname)
		if err := writeYAML(filepath.Join(outDir, "cells", fname), emitCell(c)); err != nil {
			return fmt.Errorf("writing cell %s: %w", c.CellID, err)
		}
	}
	sort.Strings(cellPaths)

	// Nodes
	nodePaths := make([]string, 0, len(room.Nodes))
	emittedNodes := make(map[string]bool)
	for _, n := range room.Nodes {
		if emittedNodes[n.NodeID] {
			continue
		}
		emittedNodes[n.NodeID] = true
		fname := n.NodeID + ".yaml"
		nodePaths = append(nodePaths, "nodes/"+fname)
		if err := writeYAML(filepath.Join(outDir, "nodes", fname), emitNode(n)); err != nil {
			return fmt.Errorf("writing node %s: %w", n.NodeID, err)
		}
	}
	sort.Strings(nodePaths)

	// Workflows
	wfPaths := make([]string, 0, len(room.Workflows))
	for _, wf := range room.Workflows {
		fname := wf.WorkflowID + ".yaml"
		wfPaths = append(wfPaths, "workflows/"+fname)
		if err := writeYAML(filepath.Join(outDir, "workflows", fname), emitWorkflow(wf)); err != nil {
			return fmt.Errorf("writing workflow %s: %w", wf.WorkflowID, err)
		}
	}
	sort.Strings(wfPaths)

	// Room
	roomPath := "room/" + room.Manifest.Room.ID + ".yaml"
	roomData, err := buildRoomData(room)
	if err != nil {
		return fmt.Errorf("building room definition: %w", err)
	}
	if err := writeYAML(filepath.Join(outDir, roomPath), roomData); err != nil {
		return fmt.Errorf("writing room: %w", err)
	}

	// Validation snapshot
	if err := writeYAML(filepath.Join(outDir, "validation", "bundle-validation.yaml"), validation); err != nil {
		return fmt.Errorf("writing validation: %w", err)
	}

	// Manifest
	manifest := map[string]interface{}{
		"bundle": map[string]interface{}{
			"bundle_id":      room.Manifest.Room.ID + "-bundle",
			"bundle_key":     room.Manifest.Room.RoomKey,
			"bundle_version": "1",
		},
		"provenance": map[string]interface{}{
			"compiler_version": CurrentCompilerVersion,
			"build_id":         room.BuildID,
			"compiled_at":      room.CompiledAt.Format("2006-01-02T15:04:05Z"),
			"source_manifest":  room.Manifest.CompilerVersion,
		},
		"assets": map[string]interface{}{
			"skills":    skillPaths,
			"cells":     cellPaths,
			"nodes":     nodePaths,
			"workflows": wfPaths,
			"room":      []string{roomPath},
		},
		"compatibility": map[string]interface{}{
			"min_matrix_version": "1.0",
		},
		"publish": map[string]interface{}{
			"publish_profile":    "compiled_room_profile",
			"registration_order": []string{"skills", "cells", "nodes", "workflows", "room"},
		},
	}
	if err := writeYAML(filepath.Join(outDir, "manifest.yaml"), manifest); err != nil {
		return fmt.Errorf("writing manifest: %w", err)
	}

	return nil
}

// --- emit helpers for each asset type ---

func emitSkill(s ResolvedSkill) map[string]interface{} {
	return map[string]interface{}{
		"skill_spec_id": s.SkillSpecID,
		"skill_key":     s.SkillKey,
		"version":       s.Version,
		"name":          s.Name,
		"skeleton":      s.Skeleton,
		"expression":    s.Expression,
		"constraints":   s.Constraints,
	}
}

func emitCell(c ResolvedCell) map[string]interface{} {
	name := c.CellName
	if name == "" {
		name = slugToTitle(c.CellID)
	}
	m := map[string]interface{}{
		"cell_spec_id":    c.CellID,
		"cell_key":        c.CellID,
		"version":         1,
		"name":            name,
		"goal":            c.Goal,
		"input_schema":    map[string]interface{}{"type": "object"},
		"output_schema":   map[string]interface{}{"type": "object"},
		"skill_refs":      c.SkillRefs,
		"plan":            c.Plan,
		"retry_policy":    c.RetryPolicy,
		"exit_conditions": c.ExitConditions,
	}
	if len(c.QualityChecks) > 0 {
		m["quality_checks"] = c.QualityChecks
	} else {
		m["quality_checks"] = []interface{}{}
	}
	return m
}

func emitNode(n ResolvedNode) map[string]interface{} {
	return map[string]interface{}{
		"node_template_id":      n.NodeID,
		"node_key":              n.NodeID,
		"version":               1,
		"name":                  slugToTitle(trimPrefix(n.NodeID, "node-")),
		"node_type":             n.NodeType,
		"main_cell_id":          n.CellID,
		"output_required_fields": n.OutputFields,
		"compile_role":          n.CompileRole,
	}
}

func emitWorkflow(wf ResolvedWorkflow) map[string]interface{} {
	steps := make([]map[string]interface{}, len(wf.Nodes))
	for i, n := range wf.Nodes {
		steps[i] = map[string]interface{}{
			"position":         i,
			"node_template_id": n.NodeID,
			"is_final":         n.IsFinal,
		}
	}
	return map[string]interface{}{
		"workflow_template_id": wf.WorkflowID,
		"workflow_key":         wf.PathID,
		"version":              1,
		"name":                 slugToTitle(wf.PathID),
		"steps":                steps,
	}
}

func emitQualityGatesAndProfiles(gates []QualityGateDecl, profiles []ResolvedQualityProfile) interface{} {
	var out []map[string]interface{}

	// Inline gates.
	for _, g := range gates {
		m := map[string]interface{}{
			"gate_id":    g.GateID,
			"layer":      g.Layer,
			"applies_to": g.AppliesTo,
			"type":       g.Type,
		}
		if len(g.Checks) > 0 {
			m["checks"] = g.Checks
		}
		if len(g.HardRules) > 0 {
			m["hard_rules"] = g.HardRules
		}
		if len(g.Assessment) > 0 {
			m["assessment"] = g.Assessment
		}
		if len(g.Config) > 0 {
			m["config"] = g.Config
		}
		if len(g.WorldModel) > 0 {
			m["world_model"] = g.WorldModel
		}
		out = append(out, m)
	}

	// Resolved quality profiles — each becomes a full gate entry.
	for _, p := range profiles {
		m := map[string]interface{}{
			"gate_id":    p.ProfileID,
			"applies_to": p.AppliesTo,
			"type":       "quality_profile",
			"profile":    p.Content,
		}
		out = append(out, m)
	}

	if len(out) == 0 {
		return []interface{}{}
	}
	return out
}

func buildRoomData(room *ResolvedRoom) (map[string]interface{}, error) {
	m := room.Manifest

	// If room_definition_path is provided, load and enrich it.
	if m.RoomDefinitionPath != "" {
		return loadAndEnrichRoomDraft(m)
	}

	// Generate from manifest + resolved data.
	// F1 变律: each workflow_paths entry carries inlined binding fields.
	// Defaults fill what the manifest didn't declare so existing manifests keep working.
	emittedAt := time.Now().UTC().Format(time.RFC3339)
	wfPaths := make([]map[string]interface{}, len(room.Workflows))
	for i, wf := range room.Workflows {
		decl := findWorkflowDecl(m.Workflows, wf.WorkflowID)

		priority := 10
		if decl != nil && decl.Priority != nil {
			priority = *decl.Priority
		}

		maturity := "stable"
		if decl != nil && decl.Maturity != "" {
			maturity = decl.Maturity
		}

		tags := []string{}
		if decl != nil && len(decl.Tags) > 0 {
			tags = append(tags, decl.Tags...)
		}

		entry := map[string]interface{}{
			"path_id":              wf.PathID,
			"workflow_template_id": wf.WorkflowID,
			"label":                slugToTitle(wf.PathID),
			"is_default":           i == 0,
			"priority":             priority,
			"tags":                 tags,
			"maturity":             maturity,
			"added_at":             emittedAt,
			"auto_metrics":         map[string]interface{}{},
			"feedback_metrics":     map[string]interface{}{},
		}
		if decl != nil && decl.Supersedes != "" {
			entry["supersedes"] = decl.Supersedes
		}
		if decl != nil && decl.SupersededBy != "" {
			entry["superseded_by"] = decl.SupersededBy
		}
		wfPaths[i] = entry
	}

	capBindings := make(map[string]interface{})
	for _, c := range room.Cells {
		family, _ := c.Plan["source_family"].(string)
		role, _ := c.Plan["role"].(string)
		capBindings[c.CellID] = map[string]interface{}{
			"family_id": family,
			"role":      role,
		}
	}

	agents := make([]map[string]interface{}, len(m.Agents))
	for i, a := range m.Agents {
		agents[i] = map[string]interface{}{
			"agent_id":        a.AgentID,
			"credential_hash": a.CredentialHash,
		}
	}

	reviewers := make([]string, len(m.Reviewers))
	for i, r := range m.Reviewers {
		reviewers[i] = r.ReviewerID
	}

	qualityGates := emitQualityGatesAndProfiles(m.QualityGates, room.QualityProfiles)

	rd := map[string]interface{}{
		"room_definition_id":  m.Room.ID,
		"room_key":            m.Room.RoomKey,
		"version":             1,
		"accepted_task_types": m.Room.TaskTypes,
		"input_schema":        map[string]interface{}{"type": "object"},
		"output_schema":       map[string]interface{}{"type": "object"},
		"workflow_paths":      wfPaths,
		"capability_bindings": map[string]interface{}{"cells": capBindings},
		"authorized_agents":   agents,
		"memory_slots":        []interface{}{},
		"quality_gates":       qualityGates,
		"dispatch_rules":      []interface{}{},
		"xingji_specs":        []interface{}{},
	}

	if m.Room.SeatPolicy != nil {
		rd["seat_policy"] = m.Room.SeatPolicy
	}
	if m.Room.InstancePolicy != nil {
		rd["instance_policy"] = m.Room.InstancePolicy
	}
	if m.Room.OwnerID != "" {
		rd["owner_id"] = m.Room.OwnerID
	}
	if len(reviewers) > 0 {
		rd["review_policy"] = map[string]interface{}{"allowed_reviewers": reviewers}
	}

	// F1 变律: stash evolution inside dispatch_rules.variance until there's
	// a dedicated column. Kernel treats absence as pre_route_enabled=false
	// (legacy routing). Keeping it under dispatch_rules avoids a schema
	// migration while this feature is still shaking out — once proven we
	// can promote to a first-class column.
	if ev := m.Room.Evolution; ev != nil {
		evMap := map[string]interface{}{
			"pre_route_enabled": ev.PreRouteEnabled,
		}
		if ev.ChooserAgentTier != "" {
			evMap["chooser_agent_tier"] = ev.ChooserAgentTier
		}
		if ev.MetaWorkerURL != "" {
			evMap["meta_worker_url"] = ev.MetaWorkerURL
		}
		if ev.OnRequestFallback != "" {
			evMap["on_request_fallback"] = ev.OnRequestFallback
		} else if ev.PreRouteEnabled {
			evMap["on_request_fallback"] = "marginal"
		}
		if ev.HibernateOnRequest {
			evMap["hibernate_on_request"] = true
		}

		existing, _ := rd["dispatch_rules"].(map[string]interface{})
		if existing == nil {
			existing = map[string]interface{}{}
		}
		existing["variance"] = map[string]interface{}{"evolution": evMap}
		rd["dispatch_rules"] = existing
	}

	return rd, nil
}

// findWorkflowDecl locates the manifest-level WorkflowDecl matching workflowID.
// Returns nil when not found (should not happen post-Resolve; defensive).
func findWorkflowDecl(decls []WorkflowDecl, workflowID string) *WorkflowDecl {
	for i := range decls {
		if decls[i].ID == workflowID {
			return &decls[i]
		}
	}
	return nil
}

func loadAndEnrichRoomDraft(m Manifest) (map[string]interface{}, error) {
	// Resolve path relative to manifest directory if not absolute.
	path := m.RoomDefinitionPath
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("loading room definition draft: %w", err)
	}

	var rd map[string]interface{}
	if err := yaml.Unmarshal(data, &rd); err != nil {
		return nil, fmt.Errorf("parsing room definition draft: %w", err)
	}

	// Enrich with authorized_agents.
	if len(m.Agents) > 0 {
		agents := make([]map[string]interface{}, len(m.Agents))
		for i, a := range m.Agents {
			agents[i] = map[string]interface{}{
				"agent_id":        a.AgentID,
				"credential_hash": a.CredentialHash,
			}
		}
		rd["authorized_agents"] = agents
	}

	return rd, nil
}

// --- YAML write ---

func writeYAML(path string, data interface{}) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	enc := yaml.NewEncoder(f)
	enc.SetIndent(2)
	if err := enc.Encode(data); err != nil {
		return err
	}
	return enc.Close()
}

func trimPrefix(s, prefix string) string {
	if len(s) > len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):]
	}
	return s
}
