package domain

import (
	"encoding/json"
	"time"
)

// --- Task (§2) ---

type Task struct {
	// Identity (W1)
	TaskID         string          `json:"task_id"`
	TaskType       string          `json:"task_type"`
	RequesterID    string          `json:"requester_id"`
	IdempotencyKey string          `json:"idempotency_key"`
	IntentHint     *string         `json:"intent_hint,omitempty"`
	InputPayload   json.RawMessage `json:"input_payload"`
	RequestedRoomKey *string       `json:"requested_room_key,omitempty"`

	// Set-once (SO)
	MatchedRoomDefinitionID *string `json:"matched_room_definition_id,omitempty"`

	// Lifecycle (mutable)
	Status           TaskStatus `json:"status"`
	CurrentReviewRef *string    `json:"current_review_ref,omitempty"`

	// Timestamps
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Derived caches (D) — truth sources elsewhere
	InstanceRefs    []string `json:"instance_refs,omitempty"`
	CurrentRevision int      `json:"current_revision"`
	Score           *float64 `json:"score,omitempty"`
}

// --- RoomInstance (§3) ---

type RoomInstance struct {
	// Identity (W1)
	InstanceID       string `json:"instance_id"`
	RoomDefinitionID string `json:"room_definition_id"`
	TaskID           string `json:"task_id"`
	RequesterID      string `json:"requester_id"`
	Revision         int    `json:"revision"`
	WorkflowPath     string `json:"workflow_path"`

	// Runtime (mutable)
	CurrentNode    string             `json:"current_node"`
	CompletedNodes []string           `json:"completed_nodes"`
	RetryCount     int                `json:"retry_count"`
	Status         RoomInstanceStatus `json:"status"`

	// Blocked / failure fields
	Resumable     bool       `json:"resumable"`
	BlockedReason *string    `json:"blocked_reason,omitempty"`
	BlockedAt     *time.Time `json:"blocked_at,omitempty"`
	FailureReason *string    `json:"failure_reason,omitempty"`

	// Path resolution audit (W1)
	PathResolution json.RawMessage `json:"path_resolution"`

	// Internal state (mutable)
	TaskLocalMemory json.RawMessage `json:"task_local_memory,omitempty"`
	RoomLocalCache  json.RawMessage `json:"room_local_cache,omitempty"`
	GateStatus      json.RawMessage `json:"gate_status,omitempty"`
	Flags           []string        `json:"flags,omitempty"`

	// Timestamps
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Derived (D)
	PendingNodes []string `json:"pending_nodes,omitempty"`
}

// --- Seat (§4) ---

type Seat struct {
	// Identity (W1)
	SeatID     string `json:"seat_id"`
	InstanceID string `json:"instance_id"`

	// Runtime (mutable)
	AgentID         *string    `json:"agent_id,omitempty"`
	Status          SeatStatus `json:"status"`
	LeaseGeneration int        `json:"lease_generation"`
	TTL             int        `json:"ttl"`
	GracePeriod     int        `json:"grace_period"`
	LastHeartbeat   time.Time  `json:"last_heartbeat"`

	// Timestamps
	CreatedAt time.Time `json:"created_at"`
}

// --- Artifact (§5) ---

type Artifact struct {
	ArtifactID       string          `json:"artifact_id"`
	InstanceID       string          `json:"instance_id"`
	NodeID           string          `json:"node_id"`
	ArtifactType     string          `json:"artifact_type"`
	ArtifactRevision int             `json:"artifact_revision"`
	Content          json.RawMessage `json:"content"`
	ContentHash      string          `json:"content_hash"`
	CreatedByAgentID *string         `json:"created_by_agent_id,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
}

// --- ReviewRecord (§6, append-only) ---

type ReviewRecord struct {
	ReviewID           string         `json:"review_id"`
	TaskID             string         `json:"task_id"`
	InstanceID         *string        `json:"instance_id,omitempty"`
	Round              int            `json:"round"`
	Decision           ReviewDecision `json:"decision"`
	ReviewerID         string         `json:"reviewer_id"`
	Score              *float64       `json:"score,omitempty"`
	Feedback           *string        `json:"feedback,omitempty"`
	SelectedArtifactID *string        `json:"selected_artifact_id,omitempty"`
	CreatedAt          time.Time      `json:"created_at"`
}

// --- ExecutionEventLog (§7, append-only) ---

type ExecutionEventLog struct {
	EventID      string        `json:"event_id"`
	InstanceID   string        `json:"instance_id"`
	TaskID       string        `json:"task_id"`
	NodeID       *string       `json:"node_id,omitempty"`
	EventType    string        `json:"event_type"`
	Entity       EventEntity   `json:"entity"`
	FromState    *string       `json:"from_state,omitempty"`
	ToState      *string       `json:"to_state,omitempty"`
	TransitionID *string       `json:"transition_id,omitempty"`
	EmittedBy    EventEmitter  `json:"emitted_by"`
	Payload      json.RawMessage `json:"payload,omitempty"`
	CreatedAt    time.Time     `json:"created_at"`
}
