package compiler

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// familyMapFile mirrors the family_map.yaml on-disk format.
type familyMapFile struct {
	Family struct {
		Name        string `yaml:"name"`
		Version     string `yaml:"version"` // direct version field
		MemberNails struct {
			ActionNails   []interface{} `yaml:"action_nails"`
			ActionNailIDs []interface{} `yaml:"action_nail_ids"`
			Nails         []interface{} `yaml:"nails"`
		} `yaml:"member_nails"`
		Versioning struct {
			PrimaryVersion string `yaml:"primary_version"`
		} `yaml:"versioning"`
		// Flat action_nails at family level (some formats)
		ActionNails []interface{} `yaml:"action_nails"`
	} `yaml:"family"`
}

// nailFile mirrors the nail YAML on-disk format.
type nailFile struct {
	Nail struct {
		Signature      map[string]interface{} `yaml:"signature"`
		Implementation map[string]interface{} `yaml:"implementation"`
		Atom           map[string]interface{} `yaml:"atom"`
		Scope          map[string]interface{} `yaml:"scope"`
	} `yaml:"nail"`
}

func Resolve(m *Manifest, skillSource string) (*ResolvedRoom, error) {
	now := time.Now().UTC()

	// 1. Collect all unique families.
	allNodeDecls := gatherAllNodeDecls(m)
	uniqueFamilies := uniqueFamilyListFromNodes(allNodeDecls)

	// 2. Resolve skills per family.
	familySkills := make(map[string][]ResolvedSkill)
	for _, family := range uniqueFamilies {
		skills, err := resolveFamily(skillSource, family)
		if err != nil {
			return nil, fmt.Errorf("resolving family %s: %w", family, err)
		}
		familySkills[family] = skills
	}

	// 3. Flatten all skills (deduplicated, stable order).
	var allSkills []ResolvedSkill
	seen := make(map[string]bool)
	for _, family := range uniqueFamilies {
		for _, s := range familySkills[family] {
			if !seen[s.SkillSpecID] {
				allSkills = append(allSkills, s)
				seen[s.SkillSpecID] = true
			}
		}
	}

	// 4. Build cells (one per unique cell_id).
	// A cell may combine skills from multiple families (via skill_families).
	cellMap := make(map[string]ResolvedCell)
	for _, nd := range allNodeDecls {
		if _, ok := cellMap[nd.CellID]; ok {
			continue
		}
		var cellSkills []ResolvedSkill
		for _, f := range nd.Families() {
			cellSkills = append(cellSkills, familySkills[f]...)
		}
		cellMap[nd.CellID] = buildCell(nd, cellSkills, skillSource)
	}

	allCells := make([]ResolvedCell, 0, len(cellMap))
	for _, c := range cellMap {
		allCells = append(allCells, c)
	}
	sort.Slice(allCells, func(i, j int) bool { return allCells[i].CellID < allCells[j].CellID })

	// 5. Build resolved nodes.
	var allNodes []ResolvedNode
	for _, nd := range allNodeDecls {
		allNodes = append(allNodes, buildNode(nd))
	}

	// 6. Build workflows.
	var allWorkflows []ResolvedWorkflow
	for _, wf := range m.Workflows {
		var wfNodes []ResolvedNode
		for pos, nd := range wf.Nodes {
			rn := buildNode(nd)
			rn.Position = pos
			wfNodes = append(wfNodes, rn)
		}
		allWorkflows = append(allWorkflows, ResolvedWorkflow{
			WorkflowID: wf.ID,
			PathID:     wf.PathID,
			Nodes:      wfNodes,
			NodeCount:  len(wfNodes),
		})
	}

	// 7. Resolve quality profiles.
	var resolvedProfiles []ResolvedQualityProfile
	if len(m.QualityProfiles) > 0 {
		profileSource := m.QualityProfileSource
		if profileSource == "" {
			profileSource = filepath.Join(skillSource, "..", "_quality_profiles")
		}
		for _, ref := range m.QualityProfiles {
			rp, err := resolveQualityProfile(profileSource, ref)
			if err != nil {
				return nil, fmt.Errorf("resolving quality profile %s: %w", ref.Profile, err)
			}
			resolvedProfiles = append(resolvedProfiles, rp)
		}
	}

	// 8. Build ID.
	h := sha256.Sum256([]byte(fmt.Sprintf("%s-%s-%d", m.Room.ID, skillSource, now.UnixNano())))
	buildID := fmt.Sprintf("compile-%s-%x", now.Format("20060102T150405"), h[:4])

	return &ResolvedRoom{
		Manifest:        *m,
		Workflows:       allWorkflows,
		Skills:          allSkills,
		Cells:           allCells,
		Nodes:           allNodes,
		QualityProfiles: resolvedProfiles,
		BuildID:         buildID,
		CompiledAt:      now,
	}, nil
}

// --- family / skill resolution ---

func resolveFamily(skillSource, familyID string) ([]ResolvedSkill, error) {
	familyDir := filepath.Join(skillSource, familyID)
	fmPath := filepath.Join(familyDir, "family_map.yaml")

	data, err := os.ReadFile(fmPath)
	if err != nil {
		return nil, fmt.Errorf("family %s: no family_map.yaml: %w", familyID, err)
	}

	var fm familyMapFile
	if err := yaml.Unmarshal(data, &fm); err != nil {
		return nil, fmt.Errorf("family %s: bad family_map.yaml: %w", familyID, err)
	}

	nailIDs := extractNailIDs(fm)
	if len(nailIDs) == 0 {
		return nil, fmt.Errorf("family %s: no action nails declared", familyID)
	}

	primaryVersion := fm.Family.Versioning.PrimaryVersion
	if primaryVersion == "" {
		primaryVersion = fm.Family.Version // fallback to direct version field
	}
	if primaryVersion == "" {
		primaryVersion = "S0.1-E0-A0-L1"
	}

	versionsDir := filepath.Join(familyDir, "versions")
	var skills []ResolvedSkill

	for _, nailID := range nailIDs {
		nailPath := filepath.Join(versionsDir, fmt.Sprintf("%s.%s.yaml", nailID, primaryVersion))
		skill, err := resolveNail(nailPath, familyID, nailID)
		if err != nil {
			return nil, fmt.Errorf("family %s nail %s: %w", familyID, nailID, err)
		}
		skills = append(skills, skill)
	}
	return skills, nil
}

func resolveNail(path, familyID, nailID string) (ResolvedSkill, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ResolvedSkill{}, fmt.Errorf("reading %s: %w", path, err)
	}
	var nf nailFile
	if err := yaml.Unmarshal(data, &nf); err != nil {
		return ResolvedSkill{}, fmt.Errorf("parsing %s: %w", path, err)
	}

	sig := nf.Nail.Signature
	specID := fmt.Sprintf("%s.%s", familyID, nailID)

	name := ""
	if desc, ok := sig["description"]; ok {
		name = fmt.Sprintf("%v", desc)
	} else {
		name = slugToTitle(nailID)
	}

	skeleton := map[string]interface{}{
		"input":  mapOr(sig, "input", map[string]interface{}{"type": "object"}),
		"output": mapOr(sig, "output", map[string]interface{}{"type": "object"}),
		"atom":   nf.Nail.Atom,
	}
	if v, ok := sig["effect"]; ok {
		skeleton["effect"] = v
	}
	if v, ok := sig["idempotent"]; ok {
		skeleton["idempotent"] = v
	}

	return ResolvedSkill{
		SkillSpecID: specID,
		SkillKey:    specID,
		Version:     1,
		Name:        name,
		Skeleton:    skeleton,
		Expression:  nf.Nail.Implementation,
		Constraints: map[string]interface{}{"scope": nf.Nail.Scope},
		SourceFile:  path,
	}, nil
}

func extractNailIDs(fm familyMapFile) []string {
	mn := fm.Family.MemberNails

	// Try member_nails.action_nails first (may be list of strings or dicts).
	if ids := extractIDsFromMixed(mn.ActionNails); len(ids) > 0 {
		return ids
	}
	// Try family-level action_nails (some formats put it here).
	if ids := extractIDsFromMixed(fm.Family.ActionNails); len(ids) > 0 {
		return ids
	}
	// Legacy: action_nail_ids
	if ids := extractIDsFromMixed(mn.ActionNailIDs); len(ids) > 0 {
		return ids
	}
	// Legacy: nails
	return extractIDsFromMixed(mn.Nails)
}

// extractIDsFromMixed handles both ["name1","name2"] and [{id:"name1"},{id:"name2"}].
func extractIDsFromMixed(raw []interface{}) []string {
	var ids []string
	for _, item := range raw {
		switch v := item.(type) {
		case string:
			ids = append(ids, v)
		case map[string]interface{}:
			if id, ok := v["nail_id"]; ok {
				ids = append(ids, fmt.Sprintf("%v", id))
			} else if id, ok := v["id"]; ok {
				ids = append(ids, fmt.Sprintf("%v", id))
			}
		}
	}
	return ids
}

// --- quality profile resolution ---

// qualityProfileFile mirrors the on-disk format of _quality_profiles/*.quality.yaml.
type qualityProfileFile struct {
	QualityProfile map[string]interface{} `yaml:"quality_profile"`
}

func resolveQualityProfile(profileSource string, ref QualityProfileRef) (ResolvedQualityProfile, error) {
	// Profile ID like "defi_structured_data_v1" → file "defi_structured_data.quality.yaml"
	// Strip version suffix for filename: defi_structured_data_v1 → defi_structured_data
	baseName := ref.Profile
	if idx := strings.LastIndex(baseName, "_v"); idx > 0 {
		baseName = baseName[:idx]
	}
	path := filepath.Join(profileSource, baseName+".quality.yaml")

	data, err := os.ReadFile(path)
	if err != nil {
		return ResolvedQualityProfile{}, fmt.Errorf("reading profile %s: %w", path, err)
	}

	var pf qualityProfileFile
	if err := yaml.Unmarshal(data, &pf); err != nil {
		return ResolvedQualityProfile{}, fmt.Errorf("parsing profile %s: %w", path, err)
	}

	return ResolvedQualityProfile{
		ProfileID:  ref.Profile,
		AppliesTo:  ref.AppliesTo,
		Content:    pf.QualityProfile,
		SourceFile: path,
	}, nil
}

// --- cell / node building ---

func buildCell(nd NodeDecl, skills []ResolvedSkill, skillSource string) ResolvedCell {
	refs := make([]string, len(skills))
	for i, s := range skills {
		refs[i] = s.SkillSpecID
	}

	families := nd.Families()
	var qualityChecks []map[string]interface{}
	for _, f := range families {
		qcPath := filepath.Join(skillSource, f, "quality_check.py")
		if _, err := os.Stat(qcPath); err == nil {
			qualityChecks = append(qualityChecks, map[string]interface{}{
				"type":        "external_python_check",
				"source_file": qcPath,
			})
		}
	}

	plan := map[string]interface{}{
		"compile_mode": "skill_linked",
		"role":         nd.Goal,
		"notes":        []interface{}{},
	}
	if len(families) == 1 {
		plan["source_family"] = families[0]
		plan["source_dir"] = filepath.Join(skillSource, families[0])
	} else {
		plan["source_families"] = families
	}

	// Resolve display name from the primary family's family_map.yaml.
	cellName := slugToTitle(nd.CellID)
	if len(families) > 0 {
		if name := readFamilyDisplayName(skillSource, families[0]); name != "" {
			cellName = name
		}
	}

	return ResolvedCell{
		CellID:         nd.CellID,
		CellName:       cellName,
		Goal:           nd.Goal,
		SkillRefs:      refs,
		Plan:           plan,
		RetryPolicy:    map[string]interface{}{"max_retries": 3},
		ExitConditions: map[string]interface{}{"mode": "artifact_emitted"},
		QualityChecks:  qualityChecks,
	}
}

func readFamilyDisplayName(skillSource, family string) string {
	fmPath := filepath.Join(skillSource, family, "family_map.yaml")
	data, err := os.ReadFile(fmPath)
	if err != nil {
		return ""
	}
	var fm familyMapFile
	if err := yaml.Unmarshal(data, &fm); err != nil {
		return ""
	}
	return fm.Family.Name
}

func buildNode(nd NodeDecl) ResolvedNode {
	nodeType := "production"
	if nd.IsFinal {
		nodeType = "validation"
	}
	return ResolvedNode{
		NodeID:       nd.ID,
		NodeType:     nodeType,
		CellID:       nd.CellID,
		OutputFields: nd.OutputFields,
		IsFinal:      nd.IsFinal,
		GatePolicy:   nd.GatePolicy,
		Position:     -1,
		CompileRole:  nd.Goal,
	}
}

// --- helpers ---

func gatherAllNodeDecls(m *Manifest) []NodeDecl {
	var nodes []NodeDecl
	for _, wf := range m.Workflows {
		nodes = append(nodes, wf.Nodes...)
	}
	nodes = append(nodes, m.Extensions...)
	return nodes
}

func uniqueFamilyListFromNodes(nodes []NodeDecl) []string {
	seen := make(map[string]bool)
	var list []string
	for _, nd := range nodes {
		for _, f := range nd.Families() {
			if !seen[f] {
				seen[f] = true
				list = append(list, f)
			}
		}
	}
	return list
}

func slugToTitle(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.ReplaceAll(s, "-", " ")
	return strings.Title(s) //nolint:staticcheck
}

func mapOr(m map[string]interface{}, key string, fallback interface{}) interface{} {
	if v, ok := m[key]; ok {
		return v
	}
	return fallback
}

func toStringSlice(raw []interface{}) []string {
	var out []string
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
