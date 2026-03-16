package domain

// --- Task Status ---

type TaskStatus string

const (
	TaskStatusCreated       TaskStatus = "created"
	TaskStatusAccepted      TaskStatus = "accepted"
	TaskStatusAssigned      TaskStatus = "assigned"
	TaskStatusInProgress    TaskStatus = "in_progress"
	TaskStatusPendingReview TaskStatus = "pending_review"
	TaskStatusApproved      TaskStatus = "approved"
	TaskStatusRejected      TaskStatus = "rejected"
	TaskStatusClosed        TaskStatus = "closed"
	TaskStatusFailed        TaskStatus = "failed"
)

// --- RoomInstance Status ---

type RoomInstanceStatus string

const (
	RoomInstanceStatusCreated   RoomInstanceStatus = "created"
	RoomInstanceStatusRunning   RoomInstanceStatus = "running"
	RoomInstanceStatusBlocked   RoomInstanceStatus = "blocked"
	RoomInstanceStatusRetrying  RoomInstanceStatus = "retrying"
	RoomInstanceStatusCompleted RoomInstanceStatus = "completed"
	RoomInstanceStatusFailed    RoomInstanceStatus = "failed"
	RoomInstanceStatusArchived  RoomInstanceStatus = "archived"
)

// --- Seat Status ---

type SeatStatus string

const (
	SeatStatusIdle          SeatStatus = "idle"
	SeatStatusReserved      SeatStatus = "reserved"
	SeatStatusOccupied      SeatStatus = "occupied"
	SeatStatusHeartbeatLost SeatStatus = "heartbeat_lost"
	SeatStatusReleased      SeatStatus = "released"
	SeatStatusRecycled      SeatStatus = "recycled"
)

// --- Definition Asset Status ---

type AssetStatus string

const (
	AssetStatusCandidate  AssetStatus = "candidate"
	AssetStatusStable     AssetStatus = "stable"
	AssetStatusDeprecated AssetStatus = "deprecated"
	AssetStatusArchived   AssetStatus = "archived"
)

// --- Node Type ---

type NodeType string

const (
	NodeTypeProduction NodeType = "production"
	NodeTypeValidation NodeType = "validation"
	NodeTypeAlignment  NodeType = "alignment"
)

// --- Review Decision ---

type ReviewDecision string

const (
	ReviewDecisionApproved    ReviewDecision = "approved"
	ReviewDecisionRejected    ReviewDecision = "rejected"
	ReviewDecisionForceSelect ReviewDecision = "force_select"
	ReviewDecisionAutoApproved ReviewDecision = "auto_approved"
)

// --- Event Emitter ---

type EventEmitter string

const (
	EventEmitterXingJi       EventEmitter = "xingji"
	EventEmitterStateMachine EventEmitter = "state_machine"
	EventEmitterReviewer     EventEmitter = "reviewer"
	EventEmitterSystem       EventEmitter = "system"
)

// --- Event Entity ---

type EventEntity string

const (
	EventEntityTask         EventEntity = "task"
	EventEntityRoomInstance EventEntity = "room_instance"
	EventEntitySeat         EventEntity = "seat"
)

// --- Auth Status ---

type AuthStatus string

const (
	AuthStatusActive  AuthStatus = "active"
	AuthStatusRevoked AuthStatus = "revoked"
)
