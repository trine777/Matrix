package service

import (
	"context"
	"encoding/json"
	"time"
)

// DiscussionStore abstracts persistence for Discussion Room.
type DiscussionStore interface {
	// Topic
	CreateTopic(ctx context.Context, p CreateTopicParams) (*TopicInfo, error)
	GetTopic(ctx context.Context, topicID string) (*TopicInfo, error)
	ConfirmTopic(ctx context.Context, topicID string, overrides TopicOverrides) error
	ListTopicsByOwner(ctx context.Context, ownerID string, confirmedOnly bool) ([]TopicInfo, error)

	// Task adapter
	CreateDiscussionTask(ctx context.Context, taskID, topicID, ownerID, roomDefID string) error

	// Atomic: confirm topic + create task + create session in one transaction
	ConfirmTopicAndCreateSession(ctx context.Context, topicID string, overrides TopicOverrides, taskID string, sessionP CreateDiscussionSessionParams) (*SessionResult, error)

	// Session
	CreateDiscussionSession(ctx context.Context, p CreateDiscussionSessionParams) (*SessionResult, error)
	GetDiscussionSession(ctx context.Context, sessionID string) (*DiscussionSessionInfo, error)

	// SeatLease (atomic join)
	JoinSeatAtomic(ctx context.Context, agentID string, runtimeP CreateAgentRuntimeParams, leaseP CreateSeatLeaseParams) (*AgentRuntimeInfo, *SeatLeaseInfo, error)
	GetSeatLease(ctx context.Context, leaseID string) (*SeatLeaseInfo, error)
	GetActiveLeasesForSession(ctx context.Context, sessionID string) ([]SeatLeaseInfo, error)
	GetAllLeasesForSession(ctx context.Context, sessionID string) ([]SeatLeaseInfo, error) // includes released
	ReleaseLease(ctx context.Context, leaseID, reason string) error
	ReleaseAgentRuntime(ctx context.Context, runtimeID string) error

	// Speech + Confirmation
	CreateSpeech(ctx context.Context, p CreateSpeechParams) (*SpeechInfo, error)
	GetSpeeches(ctx context.Context, sessionID string) ([]SpeechInfo, error)
	CreateConfirmation(ctx context.Context, p CreateConfirmationParams) (*ConfirmationInfo, error)
	GetConfirmations(ctx context.Context, sessionID string, revision int) ([]ConfirmationInfo, error)

	// Resolution
	CreateResolution(ctx context.Context, p CreateResolutionParams) (*ResolutionInfo, error)
	GetResolution(ctx context.Context, sessionID string) (*ResolutionInfo, error)
	SetHumanReviewed(ctx context.Context, resolutionID string) error
	FinalizeResolution(ctx context.Context, resolutionID string) error

	// State machine
	PersistDiscussionTransition(ctx context.Context, p DiscussionTransition) error

	// Phase / Budget helpers
	UpdatePhase(ctx context.Context, instanceID, phase string) error
	IncrementRoundCount(ctx context.Context, instanceID string) error
	IncrementRevisionCount(ctx context.Context, instanceID string) error
	UpdateExtendedRounds(ctx context.Context, instanceID string, amount int) error
	SetPausedFrom(ctx context.Context, instanceID, fromStatus string) error

	// Room definition
	GetRoomSeatPolicy(ctx context.Context, roomDefID string) (*SeatPolicy, error)

	// Heartbeat
	UpdateLeaseHeartbeat(ctx context.Context, leaseID string) error
	GetExpiredLeases(ctx context.Context) ([]SeatLeaseInfo, error)

	// Idempotency
	CheckIdempotency(ctx context.Context, key, bodyHash string) (*IdempotencyHit, error)
	RecordIdempotency(ctx context.Context, key, endpoint, bodyHash string, response json.RawMessage, statusCode int) error

	// Attachments (D35)
	CreateDiscussionAttachment(ctx context.Context, p CreateAttachmentParams) (*AttachmentInfo, error)
	ListDiscussionAttachments(ctx context.Context, sessionID string) ([]AttachmentInfo, error)
	GetDiscussionAttachment(ctx context.Context, attachmentID string) (*AttachmentInfo, error)
	GetAttachmentContent(ctx context.Context, attachmentID string) (string, error)
	DeleteDiscussionAttachment(ctx context.Context, sessionID, attachmentID string) error
	CountDiscussionAttachments(ctx context.Context, sessionID string) (int, error)
	NextAttachmentOrdinal(ctx context.Context, sessionID string) (int, error)
	RecordAttachmentRead(ctx context.Context, attachmentID, agentID string) error
	ListUnreadAttachments(ctx context.Context, sessionID, agentID string) ([]AttachmentInfo, error)
	// HasAgentSpoken returns true if this agent has at least one speech in the
	// session (used to gate first-speak-only attachment reads).
	HasAgentSpoken(ctx context.Context, sessionID, agentID string) (bool, error)
	// ReplaceDiscussionAttachment swaps the underlying box_item content for an
	// existing attachment, soft-deleting the old item so that all prior reads
	// are invalidated. The link's attachment_id and ordinal stay stable so
	// the UI doesn't have to re-render position.
	ReplaceDiscussionAttachment(ctx context.Context, p ReplaceAttachmentParams) (*AttachmentInfo, error)
	// GetAttachmentBlob returns the original bytes for a PDF/binary
	// attachment. Returns ErrNotFound when the attachment is markdown-only
	// (no blob row).
	GetAttachmentBlob(ctx context.Context, attachmentID string) (*AttachmentBlob, error)
}

// CreateAttachmentParams · service-layer DTO for an upload.
// The store is responsible for lazy-creating the per-session box and the
// underlying box_item; the service only supplies user-facing fields.
type CreateAttachmentParams struct {
	AttachmentID     string
	SessionID        string
	Ordinal          int
	Title            string
	Content          string // markdown body (≤ MaxAttachmentBytes enforced in service)
	UploadedBy       string // caller_id of the topic owner who uploaded it
	UploadedByUserID string // optional; populated from session cookie when present
	// SourceFormat describes what the owner actually uploaded:
	//   "markdown" — owner pasted/typed; Content is the literal body
	//   "pdf"      — owner uploaded a PDF; Content is the extracted text
	//                (possibly a warning banner if extraction returned empty),
	//                and Blob carries the original bytes for audit.
	SourceFormat string
	// Blob is the original PDF bytes when SourceFormat=="pdf". Empty for markdown.
	Blob *AttachmentBlob
}

// AttachmentBlob is the original-bytes carrier for non-markdown uploads.
// Validated and size-capped at the service layer (see MaxPDFBytes).
type AttachmentBlob struct {
	MimeType         string
	OriginalFilename string
	SizeBytes        int64
	SHA256           string
	Bytes            []byte
}

// ReplaceAttachmentParams · service-layer DTO for an in-place content update.
// The link row stays (same AttachmentID + Ordinal); only the underlying
// box_item is rewritten. All prior reads are invalidated by virtue of the
// new item_id, forcing every non-owner agent to re-ack.
type ReplaceAttachmentParams struct {
	AttachmentID string
	SessionID    string
	Title        string
	Content      string
	UpdatedBy    string
}

type AttachmentInfo struct {
	AttachmentID string    `json:"attachment_id"`
	SessionID    string    `json:"session_id"`
	ItemID       string    `json:"item_id"`
	Ordinal      int       `json:"ordinal"`
	Title        string    `json:"title"`
	Format       string    `json:"format"`
	ContentHash  string    `json:"content_hash"`
	UploadedBy   string    `json:"uploaded_by"`
	UploadedAt   time.Time `json:"uploaded_at"`
	// Content is populated only when callers ask for ?with_content=true
	// on get-session or list-attachments. Keeps the small-payload default
	// fast and the inline-content path one round-trip cheaper for agents.
	Content string `json:"content,omitempty"`
}

// --- DTO types for DiscussionStore ---

type CreateTopicParams struct {
	TopicID            string
	Title              string
	Question           string
	Background         string
	Constraints        json.RawMessage
	ExpectedOutputType string
	EvidenceRefs       json.RawMessage
	SourceTaskID       string
	Urgency            string
	OwnerID            string
}

type TopicInfo struct {
	TopicID            string
	Title              string
	Question           string
	Background         string
	Constraints        json.RawMessage
	ExpectedOutputType string
	EvidenceRefs       json.RawMessage
	SourceTaskID       string
	Urgency            string
	OwnerID            string
	Confirmed          bool
	DiscussionTaskID   string
	CreatedAt          time.Time
}

type TopicOverrides struct {
	Title              string
	Question           string
	Background         string
	ExpectedOutputType string
	DiscussionTaskID   string
}

type CreateDiscussionSessionParams struct {
	InstanceID       string
	RoomDefinitionID string
	TaskID           string
	OwnerID          string
	TopicID          string
	WorkflowPath     string
	RoundBudget      int
	RevisionBudget   int
}

type SessionResult struct {
	InstanceID string
	Status     string
}

type DiscussionSessionInfo struct {
	InstanceID       string
	RoomDefinitionID string
	TaskID           string
	Status           string
	OwnerID          string
	TopicID          string
	SessionType      string
	CurrentPhase     string
	RoundCount       int
	RevisionCount    int
	RoundBudget      int
	RevisionBudget   int
	ExtendedRounds   int
	PausedFrom       string
	TopicTitle       string
	TopicQuestion    string
	TopicExpectedOutputType string
}

type CreateSeatLeaseParams struct {
	LeaseID           string
	RuntimeID         string
	AgentID           string
	SessionID         string
	SeatID            string
	SeatRole          string
	SeatVersion       string
	SeatInstanceIndex int
	Powers            []string
	ReadinessProfile  map[string]interface{}
	TTL               int
	GracePeriod       int
	MaxCardinality    int // from seat_policy, for atomic cardinality check
}

type SeatLeaseInfo struct {
	LeaseID           string
	RuntimeID         string
	AgentID           string // the agent who holds this lease
	SessionID         string
	SeatID            string
	SeatRole          string
	SeatVersion       string
	SeatInstanceIndex int
	Powers            []string
	ReadinessProfile  map[string]interface{}
	GrantedAt         time.Time
	ReleasedAt        *time.Time
	ReleaseReason     string
	LastHeartbeat     time.Time
	TTL               int
	GracePeriod       int
}

type CreateAgentRuntimeParams struct {
	RuntimeID     string
	AgentID       string
	ActiveRoom    string
	ActiveSession string
	ActiveLeaseID string
}

type AgentRuntimeInfo struct {
	RuntimeID     string
	AgentID       string
	ActiveSession string
	ActiveLeaseID string
	Status        string
}

type CreateSpeechParams struct {
	SpeechID    string
	SessionID   string
	LeaseID     string
	SeatRole    string
	Phase       string
	Round       int
	Content     string
	EvidenceRef string
}

type SpeechInfo struct {
	SpeechID    string
	SessionID   string
	SeatRole    string
	Phase       string
	Round       int
	Content     string
	EvidenceRef string
	CreatedAt   time.Time
}

type CreateConfirmationParams struct {
	ConfirmationID   string
	SessionID        string
	LeaseID          string
	SeatRole         string
	SeatID           string
	SeatInstanceIndex int
	Revision         int
	Stance           string
	Reason           string
}

type ConfirmationInfo struct {
	ConfirmationID   string
	SessionID        string
	SeatRole         string
	SeatID           string
	SeatInstanceIndex int
	Revision         int
	Stance           string
	Reason           string
	CreatedAt        time.Time
}

type CreateResolutionParams struct {
	ResolutionID      string
	SessionID         string
	TopicID           string
	ResolutionType    string
	RoundsUsed        int
	RevisionsUsed     int
	HumanReviewed     bool
	ConsensusPoints   json.RawMessage
	DivergencePoints  json.RawMessage
	SeatConfirmations json.RawMessage
	EscalationReason  string
	EscalationSource  string
	Risks             json.RawMessage
	Assumptions       json.RawMessage
	ActionItems       json.RawMessage
	EvidenceChain     json.RawMessage
}

type ResolutionInfo struct {
	ResolutionID      string
	SessionID         string
	TopicID           string
	ResolutionType    string
	RoundsUsed        int
	RevisionsUsed     int
	HumanReviewed     bool
	ConsensusPoints   json.RawMessage
	DivergencePoints  json.RawMessage
	SeatConfirmations json.RawMessage
	EscalationReason  string
	EscalationSource  string
	Risks             json.RawMessage
	Assumptions       json.RawMessage
	ActionItems       json.RawMessage
	EvidenceChain     json.RawMessage
	CreatedAt         time.Time
	FinalizedAt       *time.Time
}

type SeatPolicy struct {
	Seats []SeatPolicyItem `json:"seats"`
}

type SeatPolicyItem struct {
	SeatID      string   `json:"seat_id"`
	Role        string   `json:"role"`
	Powers      []string `json:"powers"`
	Cardinality []int    `json:"cardinality"` // [min, max]
}

type DiscussionTransition struct {
	Branch       string
	SessionID    string
	TaskID       string
	EventID      string
	LeaseID      string
	FromPhase    string
	ToPhase      string
	OwnerID      string
	OverrideReason string
	ExtendAmount int
	ResolutionID string
	FailureReasons []string
	Payload      json.RawMessage
}
