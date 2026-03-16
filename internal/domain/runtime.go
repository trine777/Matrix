package domain

import "encoding/json"

// Runtime types (§11) — not persisted, generated on demand.

// TaskContract is assembled on get-contract from CellSpec + NodeTemplate + RoomInstance state.
type TaskContract struct {
	InstanceID   string          `json:"instance_id"`
	NodeID       string          `json:"node_id"`
	NodeType     NodeType        `json:"node_type"`
	CellGoal     string          `json:"cell_goal"`
	InputSchema  json.RawMessage `json:"input_schema"`
	OutputSchema json.RawMessage `json:"output_schema"`
	SkillRefs    []string        `json:"skill_refs"`
	Context      json.RawMessage `json:"context,omitempty"`
}

// PathCandidate represents one possible workflow path for a task.
type PathCandidate struct {
	WorkflowPath string  `json:"workflow_path"`
	Score        float64 `json:"score"`
	Reason       string  `json:"reason"`
}

// GateResult is the outcome of a quality gate check.
type GateResult struct {
	Passed  bool            `json:"passed"`
	Details json.RawMessage `json:"details,omitempty"`
}

// IdempotencyRecord tracks caller-provided idempotency keys (§12).
type IdempotencyRecord struct {
	Key        string          `json:"key"`
	Endpoint   string          `json:"endpoint"`
	BodyHash   string          `json:"body_hash"`
	Response   json.RawMessage `json:"response"`
	StatusCode int             `json:"status_code"`
	CreatedAt  int64           `json:"created_at"` // unix seconds
}
