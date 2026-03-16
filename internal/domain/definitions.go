package domain

import (
	"encoding/json"
	"time"
)

// VersionedAsset holds the fields shared by all definition assets (§0).
type VersionedAsset struct {
	Version      int         `json:"version"`
	Status       AssetStatus `json:"status"`
	SupersedesID *string     `json:"supersedes_id,omitempty"`
	RegisteredAt time.Time   `json:"registered_at"`
	ArchivedAt   *time.Time  `json:"archived_at,omitempty"`
}

// --- RoomDefinition (§1) ---

type RoomDefinition struct {
	VersionedAsset
	RoomDefinitionID   string          `json:"room_definition_id"`
	RoomKey            string          `json:"room_key"`
	AcceptedTaskTypes  []string        `json:"accepted_task_types"`
	InputSchema        json.RawMessage `json:"input_schema"`
	WorkflowPaths      json.RawMessage `json:"workflow_paths"`
	CapabilityBindings json.RawMessage `json:"capability_bindings"`
	MemorySlots        json.RawMessage `json:"memory_slots"`
	QualityGates       json.RawMessage `json:"quality_gates"`
	OutputSchema       json.RawMessage `json:"output_schema"`
	SeatPolicy         SeatPolicy      `json:"seat_policy"`
	InstancePolicy     InstancePolicy  `json:"instance_policy"`
	ReviewPolicy       *ReviewPolicy   `json:"review_policy,omitempty"`
	DispatchRules      json.RawMessage `json:"dispatch_rules"`
	XingjiSpecs        json.RawMessage `json:"xingji_specs"`
}

// --- SkillSpec (§8) ---

type SkillSpec struct {
	VersionedAsset
	SkillSpecID string          `json:"skill_spec_id"`
	SkillKey    string          `json:"skill_key"`
	Name        string          `json:"name"`
	Skeleton    json.RawMessage `json:"skeleton"`
	Expression  json.RawMessage `json:"expression"`
	Constraints json.RawMessage `json:"constraints"`
}

// --- CellSpec (§8) ---

type CellSpec struct {
	VersionedAsset
	CellSpecID     string          `json:"cell_spec_id"`
	CellKey        string          `json:"cell_key"`
	Goal           string          `json:"goal"`
	InputSchema    json.RawMessage `json:"input_schema"`
	OutputSchema   json.RawMessage `json:"output_schema"`
	SkillRefs      []string        `json:"skill_refs"`
	Plan           json.RawMessage `json:"plan"`
	RetryPolicy    json.RawMessage `json:"retry_policy"`
	ExitConditions json.RawMessage `json:"exit_conditions"`
	QualityChecks  json.RawMessage `json:"quality_checks,omitempty"`
	FallbackPolicy json.RawMessage `json:"fallback_policy,omitempty"`
}

// --- NodeTemplate (§8) ---

type NodeTemplate struct {
	VersionedAsset
	NodeTemplateID       string   `json:"node_template_id"`
	NodeKey              string   `json:"node_key"`
	Name                 string   `json:"name"`
	NodeType             NodeType `json:"node_type"`
	MainCellID           string   `json:"main_cell_id"`
	FallbackCellID       *string  `json:"fallback_cell_id,omitempty"`
	OutputRequiredFields []string `json:"output_required_fields"`
}

// --- WorkflowTemplate (§8) ---

type WorkflowStep struct {
	Position       int    `json:"position"`
	NodeTemplateID string `json:"node_template_id"`
	IsFinal        bool   `json:"is_final"`
}

type WorkflowTemplate struct {
	VersionedAsset
	WorkflowTemplateID string         `json:"workflow_template_id"`
	WorkflowKey        string         `json:"workflow_key"`
	Name               string         `json:"name"`
	Steps              []WorkflowStep `json:"steps"`
}

// --- Petal (§8) ---

type Petal struct {
	VersionedAsset
	PetalID  string   `json:"petal_id"`
	PetalKey string   `json:"petal_key"`
	Name     string   `json:"name"`
	CellRefs []string `json:"cell_refs"`
}
