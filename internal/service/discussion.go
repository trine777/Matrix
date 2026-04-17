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

	// D31: Seat invitations
	CreateSeatInvitation(ctx context.Context, p CreateSeatInvitationParams) error
	// RedeemSeatInvitation atomically updates a pending, non-expired invite to redeemed
	// and returns the row. Returns nil info if no eligible row.
	RedeemSeatInvitation(ctx context.Context, tokenHash, agentID string) (*SeatInvitationInfo, error)
	GetSeatInvitation(ctx context.Context, inviteID string) (*SeatInvitationInfo, error)
	RevokeSeatInvitation(ctx context.Context, inviteID string) error
	ListSeatInvitationsBySession(ctx context.Context, sessionID string) ([]SeatInvitationInfo, error)
	// RevertRedeemedSeatInvitation marks a redeemed invite back to pending
	// (compensation path when the subsequent JoinSeat fails).
	RevertRedeemedSeatInvitation(ctx context.Context, inviteID string) error
	// GetSessionChairAgentID returns the agent_id of the active chair lease,
	// or ("", ErrNotFound) if none.
	GetSessionChairAgentID(ctx context.Context, sessionID string) (string, error)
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
