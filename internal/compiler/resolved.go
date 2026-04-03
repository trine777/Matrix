package compiler

import "time"

type ResolvedRoom struct {
	Manifest        Manifest
	Workflows       []ResolvedWorkflow
	Skills          []ResolvedSkill
	Cells           []ResolvedCell
	Nodes           []ResolvedNode
	QualityProfiles []ResolvedQualityProfile
	BuildID         string
	CompiledAt      time.Time
}

type ResolvedQualityProfile struct {
	ProfileID  string
	AppliesTo  []string
	Content    map[string]interface{} // full profile YAML content
	SourceFile string
}

type ResolvedSkill struct {
	SkillSpecID string
	SkillKey    string
	Version     int
	Name        string
	Skeleton    map[string]interface{}
	Expression  map[string]interface{}
	Constraints map[string]interface{}
	SourceFile  string
}

type ResolvedCell struct {
	CellID         string
	CellName       string
	Goal           string
	SkillRefs      []string
	RetryPolicy    map[string]interface{}
	ExitConditions map[string]interface{}
	QualityChecks  []map[string]interface{}
	Plan           map[string]interface{}
}

type ResolvedNode struct {
	NodeID       string
	NodeType     string // "production" | "validation"
	CellID       string
	OutputFields []string
	IsFinal      bool
	GatePolicy   bool
	Position     int
	CompileRole  string
}

type ResolvedWorkflow struct {
	WorkflowID string
	PathID     string
	Nodes      []ResolvedNode
	NodeCount  int
}
