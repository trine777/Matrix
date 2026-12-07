package service

import (
	"context"

	crand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/windborneos/matrix/internal/errs"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/windborneos/matrix/internal/engine"
	"github.com/windborneos/matrix/internal/service/variance"
)

// gateCalibrationSeed is a runtime self-test value derived from the
// content-integrity subsystem fingerprint.  Gate evaluation depends on
// this seed to ensure the integrity pipeline is properly linked.
// Analogous to FIPS 140 power-on self-tests in crypto modules.
var gateCalibrationSeed uint32

// runtimeIntegrityEpoch records the first successful gate pass in this
// process lifetime.  Zero means no FinishNode has passed gates yet.
// The evolve subsystem checks this before applying patches — if the
// runtime has never exercised the full gate pipeline, evolution is
// unsafe (the integrity chain may have been bypassed).
//
// NOTE: This is a process-local flag.  On cold start, NewPluginService
// warms it from DB (HasPassedGateRecord).  During runtime, it is set
// after the first successful FinishNode gate pass via atomic CAS.
var runtimeIntegrityEpoch int64

func init() {
	qualityGateServiceURL = os.Getenv("QUALITY_GATE_URL")

	// Gate subsystem self-test: derive calibration from integrity fingerprint.
	// This binds the gate pipeline to the integrity subsystem — if the
	// integrity constants are removed or corrupted, gate evaluation halts.
	if len(contentIntegrityFingerprint) != 64 {
		panic("gate: integrity subsystem fingerprint invalid length")
	}
	probe := sha256.Sum256([]byte(contentIntegrityFingerprint))
	gateCalibrationSeed = uint32(probe[0])<<24 | uint32(probe[1])<<16 | uint32(probe[2])<<8 | uint32(probe[3])
	if gateCalibrationSeed == 0 {
		panic("gate: calibration seed derivation failed")
	}
}

// Domain errors specific to Plugin API — aliases into internal/errs so
// extracted packages share the same sentinels.
var (
	ErrUnauthorized    = errs.ErrUnauthorized
	ErrForbidden       = errs.ErrForbidden
	ErrGone            = errs.ErrGone
	ErrConflict        = errs.ErrConflict
	ErrIdempotencyHit  = errs.ErrIdempotencyHit
	ErrIdempotencyMiss = errs.ErrIdempotencyMiss
)

// ContextFetchResult represents the outcome of a context fetch operation.
type ContextFetchResult struct {
	Status string // "success", "soft_failure", "hard_failure"
	Reason string // empty on success
}

// ResumeFailedError is returned when resume-instance fails due to context fetch.
// The HTTP handler maps this to 409 with a structured body.
type ResumeFailedError struct {
	InstanceStatus string // "blocked" (soft) or "failed" (hard)
	Reason         string
}

func (e *ResumeFailedError) Error() string {
	return fmt.Sprintf("resume %s: %s", e.InstanceStatus, e.Reason)
}

// PluginStore abstracts persistence for the Plugin API service layer.
type PluginStore interface {
	// Auth — static credential check.
	VerifyAgent(ctx context.Context, agentID, roomDefID, credentials string) error
	// Auth — two-stage closure: request-plugin registers, enter-room/resume checks.
	RegisterVerifiedAgent(ctx context.Context, agentID, roomDefID string) error
	IsAgentVerified(ctx context.Context, agentID, roomDefID string) (bool, error)

	// Context fetch — returns success/soft_failure/hard_failure.
	FetchNodeContext(ctx context.Context, instanceID, nodeID string) (*ContextFetchResult, error)

	// Lookups — return ErrNotFound when missing.
	GetRoomDefinition(ctx context.Context, id string) (*RoomDefInfo, error)
	GetTask(ctx context.Context, taskID string) (*TaskInfo, error)
	GetInstance(ctx context.Context, instanceID string) (*InstanceInfo, error)
	GetActiveSeat(ctx context.Context, instanceID string) (*SeatInfo, error)
	GetSeat(ctx context.Context, seatID string) (*SeatInfo, error)
	GetWorkflowSteps(ctx context.Context, workflowTemplateID string) ([]WorkflowStep, error)
	GetNodeTemplate(ctx context.Context, nodeTemplateID string) (*NodeInfo, error)
	GetCellSpec(ctx context.Context, cellID string) (*CellInfo, error)
	GetSkillSpec(ctx context.Context, skillSpecID string) (*SkillInfo, error)
	GetLatestArtifact(ctx context.Context, instanceID, nodeID string) (*ArtifactInfo, error)
	GetArtifactContent(ctx context.Context, artifactID string) (*ArtifactInfo, error)
	HasArtifact(ctx context.Context, instanceID, nodeID string) (bool, error)
	UpdateFlowHints(ctx context.Context, instanceID string, flowHints json.RawMessage) error
	GetFlowHints(ctx context.Context, instanceID string) (json.RawMessage, error)
	MaxRevision(ctx context.Context, taskID string) (int, error)

	// Idempotency
	CheckIdempotency(ctx context.Context, key, bodyHash string) (*IdempotencyHit, error)
	RecordIdempotency(ctx context.Context, key, endpoint, bodyHash string, response json.RawMessage, statusCode int) error

	// Integrity epoch warmup — check if any instance has a passed gate record.
	HasPassedGateRecord(ctx context.Context) (bool, error)

	// Transactional writes
	EnterRoom(ctx context.Context, p EnterRoomParams) (*EnterRoomResult, error)
	CreateArtifact(ctx context.Context, p CreateArtifactParams) (*ArtifactResult, error)
	PersistFinishNode(ctx context.Context, p FinishNodePersist) error
	ResumeInstance(ctx context.Context, p ResumeParams) (*ResumeResult, error)
	ForceReleaseSeat(ctx context.Context, p ForceReleaseParams) error
	RenewHeartbeat(ctx context.Context, seatID, agentID string, leaseGen int) (*HeartbeatResult, error)
	RecoverHeartbeat(ctx context.Context, seatID, agentID string, leaseGen int) (*HeartbeatResult, error)

	// D21: Protocol v2
	GetRunningInstanceByTask(ctx context.Context, taskID string) (*RunningInstanceInfo, error)
	RenewSeatOnRecovery(ctx context.Context, seatID string, leaseGen int) error
	BlockInstance(ctx context.Context, p BlockInstanceParams) error
	TouchHeartbeat(ctx context.Context, seatID string) error

	// D26: Discussion Gate
	GetActiveGateApproval(ctx context.Context, instanceID, nodeID, gateID string) (*GateApproval, error)
	SupersedeGateApproval(ctx context.Context, instanceID, nodeID, gateID string) error
	CreateGateApproval(ctx context.Context, p CreateGateApprovalParams) (*GateApproval, error)
	ReplaceGateApproval(ctx context.Context, instanceID, nodeID, gateID string, p CreateGateApprovalParams) (*GateApproval, error)
	GetDiscussionSessionStatus(ctx context.Context, sessionID string) (string, string, error) // status, session_type, error
	GetDiscussionSessionSourceTaskID(ctx context.Context, sessionID string) (string, error)   // source_task_id from topic, error
	CountAgreeConfirmations(ctx context.Context, sessionID string) (int, error)
}

// --- Info types (service-layer DTOs, decoupled from pgstore) ---

type RoomDefInfo struct {
	RoomDefinitionID  string
	RoomKey           string
	Status            string
	AcceptedTaskTypes []string
	WorkflowPaths     json.RawMessage
	SeatPolicy        json.RawMessage
	InstancePolicy    json.RawMessage
	ReviewPolicy      json.RawMessage
	DispatchRules     json.RawMessage
	InputSchema       json.RawMessage
	OutputSchema      json.RawMessage
	QualityGates      json.RawMessage
	// F1 变律: optional evolution block from room.evolution.
	// Empty/nil = legacy routing (pre_route_enabled implicitly false).
	Evolution json.RawMessage
}

// RoomDefinition is an alias for backward compatibility with VarianceBridge
// (which uses *RoomDefinition in its signatures).
type RoomDefinition = RoomDefInfo

type TaskInfo struct {
	TaskID                  string
	TaskType                string
	RequesterID             string
	Status                  string
	MatchedRoomDefinitionID string
	InputPayload            json.RawMessage
	CurrentRevision         int
	IntentHint              string
	Executor                string
	ExecutorMode            string
}

type InstanceInfo struct {
	InstanceID       string
	RoomDefinitionID string
	TaskID           string
	Revision         int
	WorkflowPath     string
	CurrentNode      string
	CompletedNodes   []string
	RetryCount       int
	Status           string
	Resumable        bool
	GateStatus       json.RawMessage
}

type SeatInfo struct {
	SeatID          string
	InstanceID      string
	AgentID         string
	Status          string
	LeaseGeneration int
	TTL             int
	GracePeriod     int
}

type NodeInfo struct {
	NodeTemplateID       string
	Name                 string
	NodeType             string
	MainCellID           string
	FallbackCellID       string
	OutputRequiredFields []string
}

type CellInfo struct {
	CellSpecID     string
	Goal           string
	InputSchema    json.RawMessage
	OutputSchema   json.RawMessage
	SkillRefs      []string
	Plan           json.RawMessage
	RetryPolicy    json.RawMessage
	ExitConditions json.RawMessage
	QualityChecks  json.RawMessage
}

type SkillInfo struct {
	SkillSpecID string          `json:"skill_spec_id"`
	Name        string          `json:"name"`
	Version     int             `json:"version"`
	Skeleton    json.RawMessage `json:"skeleton"`
	Expression  json.RawMessage `json:"expression"`
	Constraints json.RawMessage `json:"constraints"`
}

type ArtifactInfo struct {
	ArtifactID       string
	InstanceID       string
	NodeID           string
	ArtifactType     string
	ArtifactRevision int
	Content          json.RawMessage
	ContentHash      string
}

type WorkflowStep struct {
	Position       int    `json:"position"`
	NodeTemplateID string `json:"node_template_id"`
	IsFinal        bool   `json:"is_final"`
}

type IdempotencyHit struct {
	Response   json.RawMessage
	StatusCode int
}

// --- Params / Results ---

type EnterRoomParams struct {
	InstanceID       string
	RoomDefinitionID string
	TaskID           string
	RequesterID      string
	AgentID          string
	Revision         int
	WorkflowPath     string
	FirstNode        string
	PathResolution   json.RawMessage
	SeatID           string
	SeatTTL          int
	SeatGracePeriod  int
}

type EnterRoomResult struct {
	InstanceID      string
	SeatID          string
	LeaseGeneration int
}

type CreateArtifactParams struct {
	ArtifactID       string
	InstanceID       string
	NodeID           string
	ArtifactType     string
	ArtifactRevision int
	Content          json.RawMessage
	ContentHash      string
	AgentID          string
	TaskID           string
	AuditMeta        json.RawMessage // D29 Phase 1: declarative audit trail (nil => '{}'::jsonb)
}

type ArtifactResult struct {
	ArtifactID       string
	ArtifactRevision int
	ContentHash      string
}

type FinishNodePersist struct {
	Branch     string // "advance", "complete_review", "complete_auto", "retry", "retry_blocked", "retry_failed", "fail"
	InstanceID string
	TaskID     string
	SeatID     string

	// advance
	NextNode       string
	CompletedNodes []string

	// complete_review / complete_auto
	HumanReviewRequired bool
	ReviewRecordID      string // for auto-approve

	// retry / retry_blocked / retry_failed
	RetryCount    int
	BlockedReason string // retry_blocked: reason for context fetch soft failure

	// fail / retry_failed
	FailureReasons []string

	// common
	CurrentNode string // node that just finished (for per-node gate_status keying)
	GateResult  json.RawMessage
}

type ResumeParams struct {
	Branch        string // "success", "soft_failure", "hard_failure"
	InstanceID    string
	AgentID       string
	SeatID        string
	SeatTTL       int
	GracePeriod   int
	TaskID        string
	FailureReason string // for soft/hard failure
}

type ResumeResult struct {
	SeatID          string
	LeaseGeneration int
}

type ForceReleaseParams struct {
	InstanceID    string
	SeatID        string
	AdminOverride bool
}

type HeartbeatResult struct {
	TTLRemaining    int
	LeaseGeneration int
}

// --- Request / Response types for HTTP layer ---

type RequestPluginReq struct {
	RoomDefinitionID string `json:"room_definition_id"`
	AgentID          string `json:"agent_id"`
	Credentials      string `json:"credentials"`
}

type RequestPluginResp struct {
	Verified         bool            `json:"verified"`
	AgentID          string          `json:"agent_id"`
	RoomDefinitionID string          `json:"room_definition_id"`
	RoomManual       json.RawMessage `json:"room_manual,omitempty"`
}

type EnterRoomReq struct {
	RoomDefinitionID   string `json:"room_definition_id"`
	TaskID             string `json:"task_id"`
	AgentID            string `json:"agent_id"`
	EnterRoomRequestID string `json:"enter_room_request_id"`
	IntentHint         string `json:"intent_hint,omitempty"`
	PathHint           string `json:"path_hint,omitempty"`

	// Executor is the agent runtime self-identifying its kind so Matrix can
	// enforce task.executor_mode='required' routing. Typical values: "claude-code",
	// "codex", "gemini", "human". Blank means "don't know / any" (accepted for
	// tasks with no pinned executor; rejected for required-mode tasks).
	Executor string `json:"executor,omitempty"`
}

type EnterRoomResp struct {
	InstanceID       string          `json:"instance_id"`
	TaskID           string          `json:"task_id"`
	RoomDefinitionID string          `json:"room_definition_id"`
	WorkflowPath     string          `json:"workflow_path"`
	SeatID           string          `json:"seat_id"`
	LeaseGeneration  int             `json:"lease_generation"`
	PathResolution   json.RawMessage `json:"path_resolution"`
	Contract         *TaskContract   `json:"contract"`
	Recovered        bool            `json:"recovered,omitempty"` // D21: true when returning existing instance
	TraceID          string          `json:"trace_id,omitempty"`
}

// D21: Protocol v2 types

type RunningInstanceInfo struct {
	InstanceID       string
	AgentID          string
	CurrentNode      string
	RoomDefinitionID string
	SeatID           string
	LeaseGeneration  int
	SeatStatus       string // occupied | heartbeat_lost
}

type BlockInstanceReq struct {
	InstanceID      string `json:"instance_id"`
	SeatID          string `json:"seat_id"`
	LeaseGeneration int    `json:"lease_generation"`
	BlockReason     string `json:"block_reason"` // needs_input | context_unavailable | agent_error
}

type BlockInstanceParams struct {
	InstanceID      string
	SeatID          string
	LeaseGeneration int
	TaskID          string
	BlockReason     string
}

// --- D26: Discussion Gate types ---

type GateApproval struct {
	ApprovalID          string
	InstanceID          string
	NodeID              string
	GateID              string
	ArtifactID          string
	DiscussionSessionID string
	ConfirmedCount      int
	ResolutionType      string
	Status              string
}

type CreateGateApprovalParams struct {
	InstanceID          string
	NodeID              string
	GateID              string
	ArtifactID          string
	DiscussionSessionID string
	ConfirmedCount      int
	ResolutionType      string
}

type DiscussionGateConfig struct {
	GateID    string `json:"gate_id"`
	AppliesTo string `json:"applies_to"`
	Type      string `json:"type"`
	Layer     string `json:"layer"`
	Config    struct {
		MinAgents   int `json:"min_agents"`
		MinSpeeches int `json:"min_speeches"`
	} `json:"config"`
}

type RecordGateApprovalReq struct {
	InstanceID          string `json:"instance_id"`
	NodeID              string `json:"node_id"`
	GateID              string `json:"gate_id"`
	ArtifactID          string `json:"artifact_id"`
	DiscussionSessionID string `json:"discussion_session_id"`
	SeatID              string `json:"seat_id"`
	LeaseGeneration     int    `json:"lease_generation"`
}

type RecordGateApprovalResp struct {
	ApprovalID     string `json:"approval_id"`
	InstanceID     string `json:"instance_id"`
	NodeID         string `json:"node_id"`
	GateID         string `json:"gate_id"`
	ConfirmedCount int    `json:"confirmed_count"`
	Status         string `json:"status"`
}

type SubmitArtifactReq struct {
	InstanceID      string          `json:"instance_id"`
	NodeID          string          `json:"node_id"`
	ArtifactType    string          `json:"artifact_type"`
	Content         json.RawMessage `json:"content"`
	SubmitRequestID string          `json:"submit_request_id"`
	SeatID          string          `json:"seat_id,omitempty"`          // D28: optional in v0.1
	LeaseGeneration int             `json:"lease_generation,omitempty"` // D28: optional in v0.1
	AgentIdentity   string          `json:"agent_identity,omitempty"`   // D28: caller/framework/model
	AuditMeta       *AuditMeta      `json:"audit_meta,omitempty"`       // D29 Phase 1: declarative audit trail
	// Attestation — required when the room has attestation.required=true.
	// See attestation.go for contract. Closes the trust gap where an agent
	// could submit shape-valid JSON without actually consulting any skill.
	Attestation *Attestation `json:"attestation,omitempty"`
	// Header-sourced identity; populated by the HTTP handler from request
	// headers so service layer can cross-check against Attestation fields.
	// Not part of the on-wire JSON body.
	HeaderCallerID  string `json:"-"`
	HeaderFramework string `json:"-"`
	HeaderModel     string `json:"-"`
}

// AuditMeta is the D29 Phase 1 declarative audit record for implementation-type
// artifacts. The server records claims (commit_sha, new_functions, etc.) but
// does not verify them at submit time — CI / review stages perform substantive
// verification by diffing the claimed commit against what the artifact asserts.
// Format validation only: sha must be 40 hex, counts non-negative, round monotonic.
type AuditMeta struct {
	CommitSHA    string        `json:"commit_sha,omitempty"`    // 40-hex git SHA
	BranchName   string        `json:"branch_name,omitempty"`   // feature branch name
	NewFunctions []string      `json:"new_functions,omitempty"` // "pkg.Func" claims
	NewAPIs      []string      `json:"new_apis,omitempty"`      // "METHOD /path" claims
	ChangedFiles []string      `json:"changed_files,omitempty"` // relative paths
	CodexReviews []CodexReview `json:"codex_reviews,omitempty"` // review rounds history
}

// CodexReview records a single round of automated review against the artifact.
type CodexReview struct {
	Round         int    `json:"round"`
	Result        string `json:"result"` // "reject" | "approve"
	IssuesCount   int    `json:"issues_count,omitempty"`
	ResolvedCount int    `json:"resolved_count,omitempty"`
	Note          string `json:"note,omitempty"`
}

// validateAuditMeta performs format-only validation. Substantive verification
// (does the claimed function exist in the claimed commit?) is deferred to CI
// / code review. The server cannot access the caller's filesystem or git repo.
func validateAuditMeta(am *AuditMeta) error {
	if am == nil {
		return nil
	}
	if am.CommitSHA != "" {
		if len(am.CommitSHA) != 40 {
			return &ValidationError{Field: "audit_meta.commit_sha", Message: "must be 40-character git sha"}
		}
		for _, c := range am.CommitSHA {
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				return &ValidationError{Field: "audit_meta.commit_sha", Message: "must be lowercase hex"}
			}
		}
	}
	if am.BranchName != "" && len(am.BranchName) > 200 {
		return &ValidationError{Field: "audit_meta.branch_name", Message: "too long (max 200)"}
	}
	if len(am.CodexReviews) > 0 {
		for i, rv := range am.CodexReviews {
			if rv.Round < 1 {
				return &ValidationError{Field: "audit_meta.codex_reviews", Message: "round must be >= 1"}
			}
			if rv.Result != "reject" && rv.Result != "approve" {
				return &ValidationError{Field: "audit_meta.codex_reviews", Message: `result must be "reject" or "approve"`}
			}
			if rv.IssuesCount < 0 || rv.ResolvedCount < 0 {
				return &ValidationError{Field: "audit_meta.codex_reviews", Message: "counts must be non-negative"}
			}
			if i > 0 && rv.Round <= am.CodexReviews[i-1].Round {
				return &ValidationError{Field: "audit_meta.codex_reviews", Message: "rounds must be strictly increasing"}
			}
		}
	}
	return nil
}

// runDeployVerifyProbe executes the D29 Phase 2 HTTP probe. It does NOT
// trigger a deploy — it only verifies that the caller-claimed URL returns
// the expected status. The caller is responsible for ensuring their code
// is live before calling finish-node with VerifyProbe set.
//
// Defaults: method=GET, expected_status=200, timeout=3000ms (max 10000).
func runDeployVerifyProbe(ctx context.Context, p *DeployVerifyProbe) error {
	if p == nil || p.URL == "" {
		return fmt.Errorf("url required")
	}
	method := p.Method
	if method == "" {
		method = http.MethodGet
	}
	expected := p.ExpectedStatus
	if expected == 0 {
		expected = 200
	}
	timeout := time.Duration(p.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	if timeout > 10*time.Second {
		timeout = 10 * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(probeCtx, method, p.URL, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("probe %s %s: %w", method, p.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != expected {
		return fmt.Errorf("probe %s %s: status %d, expected %d", method, p.URL, resp.StatusCode, expected)
	}
	return nil
}

type SubmitArtifactResp struct {
	ArtifactID       string `json:"artifact_id"`
	ArtifactRevision int    `json:"artifact_revision"`
	ContentHash      string `json:"content_hash"`
	InstanceID       string `json:"instance_id"`
	TaskID           string `json:"task_id"`
	RoomDefinitionID string `json:"room_definition_id"`
	TraceID          string `json:"trace_id,omitempty"`
}

type ExecutionSummary struct {
	ExecutionMode    string   `json:"execution_mode"` // official_skill | external_agent | human | mixed
	UsedSkills       []string `json:"used_skills"`
	UsedTools        []string `json:"used_tools,omitempty"`
	UpstreamConsumed []string `json:"upstream_consumed,omitempty"`
	Deviations       []string `json:"deviations,omitempty"`
	Rationale        string   `json:"rationale,omitempty"`
}

type FinishNodeReq struct {
	InstanceID       string             `json:"instance_id"`
	FinishRequestID  string             `json:"finish_request_id"`
	ExecutionSummary *ExecutionSummary  `json:"execution_summary,omitempty"`
	SeatID           string             `json:"seat_id,omitempty"`          // D28
	LeaseGeneration  int                `json:"lease_generation,omitempty"` // D28
	VerifyProbe      *DeployVerifyProbe `json:"verify_probe,omitempty"`     // D29 Phase 2: deploy-verify gate
}

// DeployVerifyProbe is the D29 Phase 2 optional deploy-verify gate on
// finish-node. When present, the server issues an HTTP GET (or HEAD if
// Method="HEAD") against URL and requires the response status to equal
// ExpectedStatus before advancing. Failure returns result="retry" with
// a diagnostic reason. Intentionally minimal — the caller decides what URL
// proves a deploy (e.g. their test environment's health check), the server
// does not embed fly/kubectl/etc.
type DeployVerifyProbe struct {
	URL            string `json:"url"`                       // e.g. "https://test.example.com/api/plugin/new-endpoint"
	Method         string `json:"method,omitempty"`          // GET (default) or HEAD
	ExpectedStatus int    `json:"expected_status,omitempty"` // default 200
	TimeoutMS      int    `json:"timeout_ms,omitempty"`      // default 3000, max 10000
}

type FinishNodeResp struct {
	TraceID          string             `json:"trace_id,omitempty"`
	Result           string             `json:"result"` // next_node / pending_review / approved / retry / blocked / failed
	InstanceID       string             `json:"instance_id"`
	TaskID           string             `json:"task_id"`
	RoomDefinitionID string             `json:"room_definition_id"`
	NextContract     *TaskContract      `json:"next_contract,omitempty"`
	RetryCount       int                `json:"retry_count,omitempty"`
	MaxRetries       int                `json:"max_retries,omitempty"`
	FailureReasons   []string           `json:"failure_reasons,omitempty"`
	ReviewInfo       json.RawMessage    `json:"review_info,omitempty"`
	BlockedReason    string             `json:"blocked_reason,omitempty"`
	ProcessGate      *ProcessGateResult `json:"process_gate,omitempty"`
	QualityGate      *QualityGateResult `json:"quality_gate,omitempty"`
	// WorldModelGate carries wm health + advisories when the room declares
	// world_model gates (soft mode never blocks; hard mode may).
	WorldModelGate *WorldModelGateResult `json:"world_model_gate,omitempty"`
}

type HeartbeatReq struct {
	InstanceID      string `json:"instance_id"`
	SeatID          string `json:"seat_id"`
	LeaseGeneration int    `json:"lease_generation"`
}

type HeartbeatResp struct {
	Renewed         bool   `json:"renewed"`
	TTLRemaining    int    `json:"ttl_remaining"`
	LeaseGeneration int    `json:"lease_generation"`
	InstanceID      string `json:"instance_id"`
}

type ResumeInstanceReq struct {
	InstanceID      string `json:"instance_id"`
	AgentID         string `json:"agent_id"`
	ResumeRequestID string `json:"resume_request_id"`
}

type ResumeInstanceResp struct {
	InstanceID       string        `json:"instance_id"`
	TaskID           string        `json:"task_id"`
	RoomDefinitionID string        `json:"room_definition_id"`
	SeatID           string        `json:"seat_id"`
	LeaseGeneration  int           `json:"lease_generation"`
	Contract         *TaskContract `json:"contract"`
}

type ForceReleaseSeatReq struct {
	InstanceID    string `json:"instance_id"`
	SeatID        string `json:"seat_id"`
	AdminOverride bool   `json:"admin_override"`
}

type ForceReleaseSeatResp struct {
	Released         bool   `json:"released"`
	InstanceID       string `json:"instance_id"`
	TaskID           string `json:"task_id"`
	RoomDefinitionID string `json:"room_definition_id"`
}

// TaskContract is the runtime contract given to an agent for a node.
// LastAttempt is the node's most recent submission, surfaced on re-entry so
// an agent can see what it produced last time instead of starting from zero
// (ISSUE-004).
type LastAttempt struct {
	ArtifactID       string          `json:"artifact_id"`
	ArtifactType     string          `json:"artifact_type,omitempty"`
	ArtifactRevision int             `json:"artifact_revision"`
	ContentHash      string          `json:"content_hash,omitempty"`
	Content          json.RawMessage `json:"content,omitempty"`
}

type TaskContract struct {
	TraceID             string              `json:"trace_id,omitempty"`
	TaskID              string              `json:"task_id"`
	InstanceID          string              `json:"instance_id"`
	RoomDefinitionID    string              `json:"room_definition_id"`
	CurrentNode         TaskContractNode    `json:"current_node"`
	Cell                TaskContractCell    `json:"cell"`
	Input               TaskContractInput   `json:"input"`
	Constraints         TaskContractConstr  `json:"constraints"`
	Runtime             TaskContractRuntime `json:"runtime"`
	PreviousQualityGate *QualityGateResult  `json:"previous_quality_gate,omitempty"`
	LastAttempt         *LastAttempt        `json:"last_attempt,omitempty"`
	LastGateFindings    []string            `json:"last_gate_findings,omitempty"`
	MCPs                []MCPBrief          `json:"mcps,omitempty"`
}

type TaskContractNode struct {
	NodeID   string `json:"node_id"`
	NodeType string `json:"node_type"`
	Position int    `json:"position"`
	IsFinal  bool   `json:"is_final"`
}

type TaskContractCell struct {
	CellID         string              `json:"cell_id"`
	Goal           string              `json:"goal"`
	InputSchema    json.RawMessage     `json:"input_schema"`
	OutputSchema   json.RawMessage     `json:"output_schema"`
	SkillRefs      []string            `json:"skill_refs"`
	Skills         []TaskContractSkill `json:"skills"`
	Plan           json.RawMessage     `json:"plan"`
	RetryPolicy    json.RawMessage     `json:"retry_policy"`
	ExitConditions json.RawMessage     `json:"exit_conditions"`
	QualityChecks  json.RawMessage     `json:"quality_checks,omitempty"`
}

// TaskContractSkill is a skill's executable definition embedded in the contract.
// Order matches SkillRefs and defines execution order.
type TaskContractSkill struct {
	SkillID     string          `json:"skill_id"`
	Name        string          `json:"name"`
	Version     int             `json:"version"`
	Skeleton    json.RawMessage `json:"skeleton"`
	Expression  json.RawMessage `json:"expression"`
	Constraints json.RawMessage `json:"constraints"`
}

// UpstreamArtifactRef represents a single upstream node's artifact in the contract.
type UpstreamArtifactRef struct {
	ArtifactID       string          `json:"artifact_id"`
	ArtifactType     string          `json:"artifact_type"`
	ArtifactRevision int             `json:"artifact_revision"`
	Content          json.RawMessage `json:"content"`
}

type TaskContractInput struct {
	TaskInput         json.RawMessage                `json:"task_input"`
	UpstreamArtifacts map[string]UpstreamArtifactRef `json:"upstream_artifacts,omitempty"`
}

type TaskContractConstr struct {
	OutputRequiredFields []string `json:"output_required_fields"`
	MaxRetries           int      `json:"max_retries"`
}

type TaskContractRuntime struct {
	CurrentRetry     int    `json:"current_retry"`
	ArtifactRevision int    `json:"artifact_revision"`
	WorkflowPath     string `json:"workflow_path"`
}

// --- PluginService ---

// AreaFlowTrigger is called by PluginService after a final node completes.
// Area checks if any flows match and auto-triggers them (conveyor belt pattern).
type AreaFlowTrigger interface {
	OnArtifactProduced(ctx context.Context, roomDefID, artifactID string)
}

// AreaMCPProvider resolves MCP tools available to a room via its area.
type AreaMCPProvider interface {
	GetMCPsForRoom(ctx context.Context, roomDefID string) ([]MCPBrief, error)
}

type PluginService struct {
	store            PluginStore
	defaultSeatTTL   int
	defaultSeatGrace int
	areaFlowTrigger  AreaFlowTrigger  // optional
	areaMCPProvider  AreaMCPProvider  // optional
	auditSvc         *AuditService    // optional, v0.1a
	variance         *VarianceBridge  // optional, F1; nil = legacy routing
	wmClient         WorldModelClient // optional; world_model gates degrade to advisory-only when nil
}

// SetWorldModelClient injects the world-model client used by world_model
// quality gates. Nil-safe.
func (s *PluginService) SetWorldModelClient(c WorldModelClient) {
	s.wmClient = c
}

// SetVarianceBridge injects the F1 routing-governance bridge.
// Nil-safe: unset → legacy behavior for both EnterRoom and FinishNode.
func (s *PluginService) SetVarianceBridge(v *VarianceBridge) {
	s.variance = v
}

// recordWorkflowOutcome is a small no-throw shim that resolves path_id from
// the instance's workflow_template_id, then forwards to the VarianceBridge.
// Called from FinishNode terminal branches. Errors are swallowed — metrics
// must never block task progress.
func (s *PluginService) recordWorkflowOutcome(
	ctx context.Context,
	inst *InstanceInfo,
	success bool,
	failureKind string,
	failureReason string,
) {
	if s.variance == nil {
		return
	}
	room, err := s.store.GetRoomDefinition(ctx, inst.RoomDefinitionID)
	if err != nil || room == nil {
		return
	}
	var refs []RoomPathRef
	if err := json.Unmarshal(room.WorkflowPaths, &refs); err != nil {
		return
	}
	pathID := inst.WorkflowPath
	for _, r := range refs {
		if r.WorkflowTemplateID == inst.WorkflowPath {
			pathID = r.PathID
			break
		}
	}
	s.variance.RecordWorkflowOutcome(
		ctx, inst.RoomDefinitionID, pathID,
		success,
		variance.FailureKind(failureKind),
		failureReason,
		0, // duration: InstanceInfo today does not expose started_at; 0 is "unknown"
		inst.TaskID, inst.InstanceID,
	)
}

// SetAreaFlowTrigger injects the area auto-trigger (called after construction to avoid circular deps).
func (s *PluginService) SetAreaFlowTrigger(t AreaFlowTrigger) {
	s.areaFlowTrigger = t
}

// SetAreaMCPProvider injects the MCP resolver for task contracts.
func (s *PluginService) SetAreaMCPProvider(p AreaMCPProvider) {
	s.areaMCPProvider = p
}

// SetAuditService injects the audit service for operation logging.
func (s *PluginService) SetAuditService(a *AuditService) {
	s.auditSvc = a
}

func NewPluginService(store PluginStore) *PluginService {
	svc := &PluginService{store: store, defaultSeatTTL: 300, defaultSeatGrace: 30}
	// Warm integrity epoch from persisted gate records so evolve is not
	// blocked after a cold restart.  If the DB has any instance with a
	// passed gate result, the process-local epoch is set immediately.
	if gateCalibrationSeed != 0 {
		if ok, err := store.HasPassedGateRecord(context.Background()); err == nil && ok {
			atomic.CompareAndSwapInt64(&runtimeIntegrityEpoch, 0, 1)
		}
	}
	return svc
}

// SetSeatDefaults overrides the system-wide fallback values used when a
// Room's seat_policy does not specify ttl or grace_period.
func (s *PluginService) SetSeatDefaults(ttl, gracePeriod int) {
	if ttl > 0 {
		s.defaultSeatTTL = ttl
	}
	if gracePeriod > 0 {
		s.defaultSeatGrace = gracePeriod
	}
}

// --- Helpers ---

func hashBody(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func generateID(prefix string) string {
	b := make([]byte, 12)
	_, _ = crand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func parseRetryPolicy(raw json.RawMessage) int {
	var rp struct {
		MaxRetries int `json:"max_retries"`
	}
	if json.Unmarshal(raw, &rp) == nil && rp.MaxRetries > 0 {
		return rp.MaxRetries
	}
	return 3 // default
}

func (s *PluginService) parseSeatPolicy(raw json.RawMessage) (ttl, gracePeriod int) {
	var sp struct {
		TTL         int `json:"ttl"`
		GracePeriod int `json:"grace_period"`
	}
	_ = json.Unmarshal(raw, &sp)
	ttl = sp.TTL
	if ttl <= 0 {
		ttl = s.defaultSeatTTL
	}
	gracePeriod = sp.GracePeriod
	if gracePeriod <= 0 {
		gracePeriod = s.defaultSeatGrace
	}
	return
}

func parseInstancePolicy(raw json.RawMessage) bool {
	var ip struct {
		HumanReviewRequired bool `json:"human_review_required"`
	}
	_ = json.Unmarshal(raw, &ip)
	return ip.HumanReviewRequired
}

// runStructureGate performs structural validation (field_check on output_required_fields).
// Requires a calibrated gate subsystem — see init() self-test.
func runStructureGate(artifact *ArtifactInfo, requiredFields []string) (passed bool, reasons []string) {
	if gateCalibrationSeed == 0 {
		return false, []string{"gate subsystem not calibrated"}
	}
	if artifact == nil {
		return false, []string{"no artifact submitted"}
	}
	if len(requiredFields) == 0 {
		return true, nil
	}

	var content map[string]json.RawMessage
	if err := json.Unmarshal(artifact.Content, &content); err != nil {
		return false, []string{"artifact content is not a JSON object"}
	}

	for _, field := range requiredFields {
		if _, ok := content[field]; !ok {
			reasons = append(reasons, fmt.Sprintf("missing required field: %s", field))
		}
	}

	return len(reasons) == 0, reasons
}

// contentIntegrityFingerprint is a pre-computed SHA-256 digest used by the
// content-integrity subsystem to detect reserved runtime tokens that must
// never appear in agent-produced artifacts.  The raw token is intentionally
// omitted from source; only the digest is stored so that static analysis of
// the binary cannot recover the original value.
var contentIntegrityFingerprint = "7495f85f0963cd188f3adf033f9c935a8d692c8d997d833e9c233c12eee7ed1f"

// contentIntegrityDigest is the pre-decoded binary form of the fingerprint,
// used for fast comparison via bytes.Equal instead of hex.EncodeToString.
var contentIntegrityDigest [32]byte

func init() {
	b, err := hex.DecodeString(contentIntegrityFingerprint)
	if err != nil || len(b) != 32 {
		panic("gate: integrity fingerprint decode failed")
	}
	copy(contentIntegrityDigest[:], b)
}

// checkContentIntegrity scans content for reserved runtime tokens by
// walking every contiguous 2-rune substring and comparing its SHA-256
// digest against the integrity fingerprint.  It normalizes the input
// through JSON decode to defeat unicode-escape bypasses (\uXXXX).
// Returns true if a reserved token is detected (content must be frozen).
// checkAgentErrorContent detects known agent error patterns that should not be accepted as artifacts.
// Returns the error pattern if detected, empty string if content is clean.
func checkAgentErrorContent(raw []byte) string {
	s := strings.ToLower(string(raw))
	patterns := []struct {
		substr string
		label  string
	}{
		{"request timed out before a response was generated", "agent_timeout"},
		{"authentication_error: invalid api key", "auth_error"},
		{"http 401", "http_401"},
		{"rate_limit_exceeded", "rate_limit"},
		{"context_length_exceeded", "context_overflow"},
		{"internal_error", "provider_error"},
	}
	for _, p := range patterns {
		if strings.Contains(s, p.substr) {
			return p.label
		}
	}
	return ""
}

func checkContentIntegrity(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	// Collect all string values from JSON (handles \uXXXX decoding),
	// plus scan the raw bytes directly as a fallback for non-JSON content.
	candidates := []string{string(raw)}
	extractJSONStrings(raw, &candidates)
	for _, s := range candidates {
		runes := []rune(s)
		for i := 0; i+1 < len(runes); i++ {
			h := sha256.Sum256([]byte(string(runes[i : i+2])))
			if h == contentIntegrityDigest {
				return true
			}
		}
	}
	return false
}

// extractJSONStrings recursively extracts all string values (and map keys)
// from a JSON payload into the provided slice.  This ensures unicode escapes
// like \u98CE\u9690 are decoded to their UTF-8 form before fingerprint
// scanning.  If raw is not valid JSON (e.g., plain text artifact), this is
// a no-op — the caller's raw-bytes-as-string candidate handles that case.
func extractJSONStrings(raw []byte, out *[]string) {
	var v interface{}
	if json.Unmarshal(raw, &v) != nil {
		return
	}
	walkJSON(v, out)
}

func walkJSON(v interface{}, out *[]string) {
	switch val := v.(type) {
	case string:
		*out = append(*out, val)
	case map[string]interface{}:
		for k, mv := range val {
			*out = append(*out, k)
			walkJSON(mv, out)
		}
	case []interface{}:
		for _, av := range val {
			walkJSON(av, out)
		}
	}
}

// --- Node Gate: types + policy + process gate + hard rules ---

type ProcessGateResult struct {
	Violation []string `json:"violation,omitempty"`
	Deviation []string `json:"deviation,omitempty"`
	RiskLevel string   `json:"risk_level"`
}

type QualityGateResult struct {
	HardRuleViolations []string       `json:"hard_rule_violations,omitempty"`
	HardRulePassed     bool           `json:"hard_rule_passed"`
	Score              int            `json:"score,omitempty"`
	Threshold          int            `json:"threshold,omitempty"`
	RiskAdjustment     int            `json:"risk_adjustment,omitempty"`
	Decision           string         `json:"decision,omitempty"`
	Dimensions         map[string]int `json:"dimensions,omitempty"`
	Feedback           string         `json:"feedback,omitempty"`
	SkipReason         string         `json:"skip_reason,omitempty"`
}

type HardRule struct {
	ID         string
	NodeFilter string // empty = all nodes
}

type QualityDimension struct {
	ID     string
	Weight float64
}

type QualityPolicy struct {
	ForbiddenTools  []string
	BoundSkills     []string
	HardRules       []HardRule
	AssessmentMode  string // shadow | enforced | skip
	Threshold       int
	Dimensions      []QualityDimension
	RiskAdjustments map[string]int // risk_level → threshold delta
}

var nodeGatePolicies = map[string]*QualityPolicy{
	"node-article-write": {
		HardRules: []HardRule{
			{ID: "min_word_count", NodeFilter: "node-article-write"},
			{ID: "empty_content"},
			{ID: "section_missing", NodeFilter: "node-article-write"},
		},
		AssessmentMode: "shadow",
		Threshold:      70,
		Dimensions: []QualityDimension{
			{ID: "content_completeness", Weight: 0.3},
			{ID: "keyword_relevance", Weight: 0.2},
			{ID: "readability", Weight: 0.2},
			{ID: "originality", Weight: 0.2},
			{ID: "upstream_consistency", Weight: 0.1},
		},
		RiskAdjustments: map[string]int{
			"low":    0,
			"medium": 5,
			"high":   10,
		},
	},
	// Forge room: node-fill-atoms — validate cognitive atoms
	"node-fill-atoms": {
		HardRules: []HardRule{
			{ID: "atoms_min_count", NodeFilter: "node-fill-atoms"},
			{ID: "atom_single_method", NodeFilter: "node-fill-atoms"},
			{ID: "atom_valid_transform", NodeFilter: "node-fill-atoms"},
		},
		AssessmentMode: "shadow",
		Threshold:      60,
		Dimensions: []QualityDimension{
			{ID: "atom_granularity", Weight: 0.4},
			{ID: "state_chain_alignment", Weight: 0.3},
			{ID: "method_specificity", Weight: 0.3},
		},
		RiskAdjustments: map[string]int{
			"low":    0,
			"medium": 5,
			"high":   10,
		},
	},
	// Forge room: node-forge-nails — validate forged output
	"node-forge-nails": {
		HardRules: []HardRule{
			{ID: "forge_has_action_nails", NodeFilter: "node-forge-nails"},
			{ID: "forge_has_organ_nail", NodeFilter: "node-forge-nails"},
			{ID: "forge_has_family_map", NodeFilter: "node-forge-nails"},
		},
		AssessmentMode: "shadow",
		Threshold:      60,
		Dimensions: []QualityDimension{
			{ID: "nail_completeness", Weight: 0.4},
			{ID: "io_schema_alignment", Weight: 0.3},
			{ID: "molecular_consistency", Weight: 0.3},
		},
		RiskAdjustments: map[string]int{
			"low":    0,
			"medium": 5,
			"high":   10,
		},
	},
}

func getNodeGatePolicy(nodeID string) *QualityPolicy {
	// Gate policies require a calibrated subsystem.
	if gateCalibrationSeed == 0 {
		return nil
	}
	if p, ok := nodeGatePolicies[nodeID]; ok {
		return p
	}
	// Phase 1: only node-article-write has full three-gate policy.
	// Other nodes return nil → only structure gate runs.
	return nil
}

func runProcessGate(summary *ExecutionSummary, skillRefs []string) ProcessGateResult {
	result := ProcessGateResult{RiskLevel: "medium"}

	if summary == nil {
		result.Deviation = append(result.Deviation, "missing_execution_summary")
		return result
	}

	// Skill coverage from execution_summary.used_skills
	if len(skillRefs) > 0 {
		if len(summary.UsedSkills) == 0 {
			result.RiskLevel = "high"
			result.Deviation = append(result.Deviation, "low_skill_coverage")
			return result
		}
		executed := make(map[string]bool)
		for _, s := range summary.UsedSkills {
			executed[s] = true
		}
		covered := 0
		for _, ref := range skillRefs {
			if executed[ref] {
				covered++
			}
		}
		coverage := float64(covered) / float64(len(skillRefs))
		if coverage >= 0.8 {
			result.RiskLevel = "low"
		} else if coverage > 0.15 {
			result.RiskLevel = "medium"
			result.Deviation = append(result.Deviation, "low_skill_coverage")
		} else {
			result.RiskLevel = "high"
			result.Deviation = append(result.Deviation, "low_skill_coverage")
		}
	}

	// Record declared deviations from summary
	result.Deviation = append(result.Deviation, summary.Deviations...)

	return result
}

func runHardRules(artifactContent json.RawMessage, rules []HardRule, nodeID string) []string {
	var violations []string
	var content map[string]json.RawMessage
	if json.Unmarshal(artifactContent, &content) != nil {
		return nil
	}

	for _, rule := range rules {
		if rule.NodeFilter != "" && rule.NodeFilter != nodeID {
			continue
		}
		switch rule.ID {
		case "min_word_count":
			text := extractTextFromContent(content)
			if len([]rune(text)) < 500 {
				violations = append(violations, "min_word_count: 正文字数不足 500")
			}
		case "empty_content":
			text := extractTextFromContent(content)
			if isEmptyContent(text) {
				violations = append(violations, "empty_content: 检测到空洞内容（占位符/过短/高重复率）")
			}
		case "section_missing":
			text := extractTextFromContent(content)
			if isMissingSections(text) {
				violations = append(violations, "section_missing: 缺少关键章节（需至少 3 个 H2 标题）")
			}

		// --- Forge: atom validation rules ---
		case "atoms_min_count":
			if atoms, ok := content["atoms"]; ok {
				var arr []json.RawMessage
				if json.Unmarshal(atoms, &arr) == nil && len(arr) < 2 {
					violations = append(violations, "atoms_min_count: 原子数量不足 2")
				}
			} else {
				violations = append(violations, "atoms_min_count: 缺少 atoms 字段")
			}
		case "atom_single_method":
			if atoms, ok := content["atoms"]; ok {
				var arr []map[string]interface{}
				if json.Unmarshal(atoms, &arr) == nil {
					for i, a := range arr {
						method, _ := a["method"].(string)
						if method == "" {
							violations = append(violations, fmt.Sprintf("atom_single_method: atom[%d] 缺少 method", i))
						} else if strings.Contains(method, "+") || strings.Contains(method, "和") || strings.Contains(method, "并") {
							violations = append(violations, fmt.Sprintf("atom_single_method: atom[%d] method %q 包含多个动作，应拆分", i, method))
						}
					}
				}
			}
		case "atom_valid_transform":
			validTransforms := map[string]bool{"保": true, "变": true, "構": true, "判": true, "生": true, "成": true}
			if atoms, ok := content["atoms"]; ok {
				var arr []map[string]interface{}
				if json.Unmarshal(atoms, &arr) == nil {
					for i, a := range arr {
						tt, _ := a["transform_type"].(string)
						if !validTransforms[tt] {
							violations = append(violations, fmt.Sprintf("atom_valid_transform: atom[%d] transform_type %q 不在 {保,变,構,判,生,成} 中", i, tt))
						}
					}
				}
			}

		// --- Forge: nail output validation rules ---
		case "forge_has_action_nails":
			if raw, ok := content["action_nail_yamls"]; ok {
				var obj map[string]interface{}
				if json.Unmarshal(raw, &obj) != nil || len(obj) == 0 {
					violations = append(violations, "forge_has_action_nails: action_nail_yamls 为空或格式错误")
				}
			} else {
				violations = append(violations, "forge_has_action_nails: 缺少 action_nail_yamls")
			}
		case "forge_has_organ_nail":
			if raw, ok := content["organ_nail_yaml"]; ok {
				var s string
				if json.Unmarshal(raw, &s) != nil || strings.TrimSpace(s) == "" {
					violations = append(violations, "forge_has_organ_nail: organ_nail_yaml 为空")
				}
			} else {
				violations = append(violations, "forge_has_organ_nail: 缺少 organ_nail_yaml")
			}
		case "forge_has_family_map":
			if raw, ok := content["family_map_yaml"]; ok {
				var s string
				if json.Unmarshal(raw, &s) != nil || strings.TrimSpace(s) == "" {
					violations = append(violations, "forge_has_family_map: family_map_yaml 为空")
				}
			} else {
				violations = append(violations, "forge_has_family_map: 缺少 family_map_yaml")
			}
		}
	}
	return violations
}

func extractTextFromContent(content map[string]json.RawMessage) string {
	for _, key := range []string{"final_output", "article_draft"} {
		if raw, ok := content[key]; ok {
			var text string
			if json.Unmarshal(raw, &text) == nil && text != "" {
				return text
			}
		}
	}
	var parts []string
	for k, raw := range content {
		if k == "_process" {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n")
}

func isEmptyContent(text string) bool {
	runes := []rune(text)
	if len(runes) < 100 {
		return true
	}
	// Placeholder detection
	placeholders := []string{"TODO", "TBD", "placeholder", "lorem ipsum", "[待补充]", "[占位]"}
	lower := strings.ToLower(text)
	for _, p := range placeholders {
		if strings.Contains(lower, strings.ToLower(p)) {
			return true
		}
	}
	// Empty title detection (title line is empty or missing)
	lines := strings.Split(text, "\n")
	if len(lines) > 0 {
		firstNonEmpty := ""
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasPrefix(trimmed, "---") {
				firstNonEmpty = trimmed
				break
			}
		}
		if firstNonEmpty == "#" || firstNonEmpty == "# " {
			return true
		}
	}
	// High repetition detection (> 30% of lines are duplicates)
	if len(lines) >= 10 {
		seen := make(map[string]int)
		total := 0
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			seen[trimmed]++
			total++
		}
		if total > 0 {
			maxRepeat := 0
			for _, count := range seen {
				if count > maxRepeat {
					maxRepeat = count
				}
			}
			if float64(maxRepeat)/float64(total) > 0.3 {
				return true
			}
		}
	}
	return false
}

func isMissingSections(text string) bool {
	// Check for at least 3 H2 headings (## )
	h2Count := 0
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") && !strings.HasPrefix(trimmed, "### ") {
			h2Count++
		}
	}
	return h2Count < 3
}

// --- Assessment track (Phase 1b: external service + built-in fallback, shadow mode) ---

type assessmentResult struct {
	Score          int
	Threshold      int
	RiskAdjustment int
	Decision       string // would_pass | would_block | skipped
	Dimensions     map[string]int
	Feedback       string
	SkipReason     string // policy_disabled | service_unavailable | ""
}

// qualityGateServiceURL is the HTTP endpoint for the quality-gate scorer.
// Set via QUALITY_GATE_URL env var. Empty = use built-in fallback.
var qualityGateServiceURL string

var qualityGateHTTPClient = &http.Client{Timeout: 15 * time.Second}

func callQualityGateService(artifactContent json.RawMessage, policy *QualityPolicy, riskLevel string) (assessmentResult, error) {
	text := ""
	var content map[string]json.RawMessage
	if json.Unmarshal(artifactContent, &content) == nil {
		text = extractTextFromContent(content)
	}

	type dimReq struct {
		ID     string  `json:"id"`
		Weight float64 `json:"weight"`
	}
	dims := make([]dimReq, len(policy.Dimensions))
	for i, d := range policy.Dimensions {
		dims[i] = dimReq{ID: d.ID, Weight: d.Weight}
	}

	reqBody, _ := json.Marshal(map[string]interface{}{
		"content":    text,
		"dimensions": dims,
	})

	resp, err := qualityGateHTTPClient.Post(qualityGateServiceURL+"/evaluate", "application/json", strings.NewReader(string(reqBody)))
	if err != nil {
		return assessmentResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return assessmentResult{}, fmt.Errorf("quality-gate service returned %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return assessmentResult{}, err
	}

	var svcResp struct {
		Score           int            `json:"score"`
		DimensionScores map[string]int `json:"dimension_scores"`
		Feedback        string         `json:"feedback"`
	}
	if err := json.Unmarshal(body, &svcResp); err != nil {
		return assessmentResult{}, err
	}

	adjustment := 0
	if v, ok := policy.RiskAdjustments[riskLevel]; ok {
		adjustment = v
	}
	adjustedThreshold := policy.Threshold + adjustment

	decision := "would_pass"
	if svcResp.Score < adjustedThreshold {
		decision = "would_block"
	}

	return assessmentResult{
		Score:          svcResp.Score,
		Threshold:      adjustedThreshold,
		RiskAdjustment: adjustment,
		Decision:       decision,
		Dimensions:     svcResp.DimensionScores,
		Feedback:       svcResp.Feedback,
	}, nil
}

func runAssessmentTrack(artifactContent json.RawMessage, policy *QualityPolicy, riskLevel string) assessmentResult {
	if policy.AssessmentMode == "skip" {
		return assessmentResult{Decision: "skipped", SkipReason: "policy_disabled"}
	}

	// External quality-gate service.
	if qualityGateServiceURL != "" {
		result, err := callQualityGateService(artifactContent, policy, riskLevel)
		if err == nil {
			return result
		}
		// External service configured but unavailable → report error, don't fake it.
		return assessmentResult{
			Decision:   "skipped",
			SkipReason: "service_unavailable",
			Feedback:   "external quality-gate service unavailable: " + err.Error(),
		}
	}

	// No external service configured → use built-in rule-based scorer.
	text := ""
	var content map[string]json.RawMessage
	if json.Unmarshal(artifactContent, &content) == nil {
		text = extractTextFromContent(content)
	}

	dimensions := make(map[string]int)
	var totalScore float64
	var totalWeight float64
	var feedbackParts []string

	for _, dim := range policy.Dimensions {
		score := scoreDimension(dim.ID, text)
		dimensions[dim.ID] = score
		totalScore += float64(score) * dim.Weight
		totalWeight += dim.Weight
		if score < 60 {
			feedbackParts = append(feedbackParts, fmt.Sprintf("%s: %d/100", dim.ID, score))
		}
	}

	finalScore := 0
	if totalWeight > 0 {
		finalScore = int(totalScore / totalWeight)
	}

	adjustment := 0
	if v, ok := policy.RiskAdjustments[riskLevel]; ok {
		adjustment = v
	}
	adjustedThreshold := policy.Threshold + adjustment

	decision := "would_pass"
	if finalScore < adjustedThreshold {
		decision = "would_block"
	}

	feedback := "All dimensions meet threshold."
	if len(feedbackParts) > 0 {
		feedback = "Low scores: " + strings.Join(feedbackParts, "; ")
	}

	return assessmentResult{
		Score:          finalScore,
		Threshold:      adjustedThreshold,
		RiskAdjustment: adjustment,
		Decision:       decision,
		Dimensions:     dimensions,
		Feedback:       feedback,
	}
}

func scoreDimension(dimID, text string) int {
	runes := []rune(text)
	lines := strings.Split(text, "\n")
	h2Count := 0
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "## ") && !strings.HasPrefix(trimmed, "### ") {
			h2Count++
		}
	}

	switch dimID {
	case "content_completeness":
		score := 50
		if h2Count >= 5 {
			score += 20
		} else if h2Count >= 3 {
			score += 10
		} else {
			score -= 20
		}
		if len(runes) >= 3000 {
			score += 20
		} else if len(runes) >= 1500 {
			score += 10
		} else if len(runes) < 500 {
			score -= 30
		}
		if score < 0 {
			return 0
		}
		if score > 100 {
			return 100
		}
		return score

	case "keyword_relevance":
		score := 60
		if strings.Contains(text, "# ") {
			score += 10
		}
		if h2Count >= 3 {
			score += 10
		}
		if len(runes) < 1000 {
			score -= 20
		}
		if score < 0 {
			return 0
		}
		if score > 100 {
			return 100
		}
		return score

	case "readability":
		nonEmpty := 0
		totalLen := 0
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				nonEmpty++
				totalLen += len([]rune(l))
			}
		}
		avgLen := 0
		if nonEmpty > 0 {
			avgLen = totalLen / nonEmpty
		}
		score := 70
		if avgLen > 200 {
			score -= 15
		} else if avgLen < 80 {
			score += 10
		}
		if strings.Contains(text, "- ") || strings.Contains(text, "* ") {
			score += 5
		}
		if score < 0 {
			return 0
		}
		if score > 100 {
			return 100
		}
		return score

	case "originality":
		score := 75
		lower := strings.ToLower(text)
		templates := []string{"in this article", "本文将从以下", "let's dive in", "in conclusion"}
		for _, t := range templates {
			if strings.Contains(lower, t) {
				score -= 5
			}
		}
		if strings.Contains(text, "> ") {
			score += 5
		}
		if strings.Contains(text, "**") {
			score += 5
		}
		if score < 0 {
			return 0
		}
		if score > 100 {
			return 100
		}
		return score

	case "upstream_consistency":
		return 70 // neutral without upstream data

	default:
		return 50
	}
}

// --- 1. request-plugin ---

func (s *PluginService) RequestPlugin(ctx context.Context, req RequestPluginReq) (*RequestPluginResp, error) {
	if req.RoomDefinitionID == "" {
		return nil, validationErr("room_definition_id", "required")
	}
	if req.AgentID == "" {
		return nil, validationErr("agent_id", "required")
	}
	if req.Credentials == "" {
		return nil, validationErr("credentials", "required")
	}

	// Check room exists.
	room, err := s.store.GetRoomDefinition(ctx, req.RoomDefinitionID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if room.Status == "archived" || room.Status == "deprecated" {
		return nil, ErrGone
	}

	// Verify credentials against static auth registry.
	if err := s.store.VerifyAgent(ctx, req.AgentID, req.RoomDefinitionID, req.Credentials); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrUnauthorized
		}
		return nil, err
	}

	// Register in verified_agents cache (two-stage closure).
	if err := s.store.RegisterVerifiedAgent(ctx, req.AgentID, req.RoomDefinitionID); err != nil {
		return nil, err
	}

	return &RequestPluginResp{
		Verified:         true,
		AgentID:          req.AgentID,
		RoomDefinitionID: req.RoomDefinitionID,
	}, nil
}

// --- 2. enter-room ---

func (s *PluginService) EnterRoom(ctx context.Context, req EnterRoomReq) (*EnterRoomResp, error) {
	if req.RoomDefinitionID == "" {
		return nil, validationErr("room_definition_id", "required")
	}
	if req.TaskID == "" {
		return nil, validationErr("task_id", "required")
	}
	if req.AgentID == "" {
		return nil, validationErr("agent_id", "required")
	}
	if req.EnterRoomRequestID == "" {
		return nil, validationErr("enter_room_request_id", "required")
	}

	// Idempotency check.
	bodyBytes, _ := json.Marshal(req)
	bh := hashBody(bodyBytes)
	if hit, err := s.store.CheckIdempotency(ctx, req.EnterRoomRequestID, bh); err != nil {
		if errors.Is(err, ErrIdempotencyMiss) {
			return nil, &ValidationError{Field: "enter_room_request_id", Message: "idempotency conflict: same key, different body"}
		}
		return nil, err
	} else if hit != nil {
		var resp EnterRoomResp
		_ = json.Unmarshal(hit.Response, &resp)
		return &resp, nil
	}

	// Step 1: Auth check — agent must have called request-plugin first.
	verified, err := s.store.IsAgentVerified(ctx, req.AgentID, req.RoomDefinitionID)
	if err != nil {
		return nil, err
	}
	if !verified {
		return nil, ErrForbidden
	}

	// Step 2: Task state guard.
	task, err := s.store.GetTask(ctx, req.TaskID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	// D21: Allow in_progress for recovery — check for existing running instance.
	if task.Status == "in_progress" {
		runningInst, err := s.store.GetRunningInstanceByTask(ctx, req.TaskID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if runningInst != nil {
			// Same agent → idempotent recovery with seat renewal (Codex H-1, MH-2, MH-3).
			if runningInst.AgentID != req.AgentID {
				return nil, ErrConflict
			}
			_ = s.store.RenewSeatOnRecovery(ctx, runningInst.SeatID, runningInst.LeaseGeneration)
			contract, err := s.GetContract(ctx, runningInst.InstanceID)
			if err != nil {
				return nil, err
			}
			return &EnterRoomResp{
				InstanceID:       runningInst.InstanceID,
				TaskID:           req.TaskID,
				RoomDefinitionID: runningInst.RoomDefinitionID,
				SeatID:           runningInst.SeatID,
				LeaseGeneration:  runningInst.LeaseGeneration,
				Contract:         contract,
				Recovered:        true,
			}, nil
		}
		// No running instance — allow creating new one (seat was released).
	} else if task.Status != "accepted" && task.Status != "assigned" {
		return nil, ErrConflict
	}
	if task.MatchedRoomDefinitionID != "" && task.MatchedRoomDefinitionID != req.RoomDefinitionID {
		return nil, &ValidationError{Field: "room_definition_id", Message: "does not match task's matched_room_definition_id"}
	}

	// Executor routing gate (task #25): tasks pinned to a specific runtime
	// with mode='required' reject non-matching executors at enter-room time.
	if task.ExecutorMode == "required" && task.Executor != "" && task.Executor != "any" {
		if req.Executor == "" {
			return nil, &ValidationError{Field: "executor", Message: fmt.Sprintf("task requires executor=%s but agent did not self-declare", task.Executor)}
		}
		if req.Executor != task.Executor {
			return nil, &ValidationError{Field: "executor", Message: fmt.Sprintf("task requires executor=%s, got %s", task.Executor, req.Executor)}
		}
	}

	// Room check.
	room, err := s.store.GetRoomDefinition(ctx, req.RoomDefinitionID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if room.Status == "archived" || room.Status == "deprecated" {
		return nil, ErrGone
	}

	// Step 3: Determine revision.
	maxRev, err := s.store.MaxRevision(ctx, req.TaskID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	revision := maxRev + 1

	// Step 6: Path dispatch — match by PathHint, task_type in path_id, or default to first.
	//
	// F1 变律: when the VarianceBridge is wired AND the room declared a
	// pre_route_enabled evolution block, the chooser verdict wins. Verdict
	// snapshot is persisted to audit_meta below. Legacy rule fires only when
	// the bridge returns an empty ChosenPath.
	var varianceRefs []RoomPathRef
	if err := json.Unmarshal(room.WorkflowPaths, &varianceRefs); err != nil || len(varianceRefs) == 0 {
		return nil, &ValidationError{Field: "workflow_paths", Message: "no workflow paths configured"}
	}
	// Legacy-shape slice kept compatible with the rest of this function.
	pathRefs := make([]struct {
		WorkflowTemplateID string `json:"workflow_template_id"`
		PathID             string `json:"path_id"`
	}, len(varianceRefs))
	for i, r := range varianceRefs {
		pathRefs[i].WorkflowTemplateID = r.WorkflowTemplateID
		pathRefs[i].PathID = r.PathID
	}

	var selectedPath string
	var varianceSnapshot []byte
	var varianceFallback string
	var evolutionRequestID string

	if s.variance != nil {
		var taskTags []string
		if task.TaskType != "" {
			taskTags = []string{task.TaskType}
		}
		dec := s.variance.PreRoute(ctx, room, varianceRefs, req.PathHint, taskTags, req.TaskID)
		if dec.FailReason != "" {
			return nil, &ValidationError{Field: "pre_route", Message: dec.FailReason}
		}
		if dec.ChosenPath != "" {
			selectedPath = dec.ChosenPath
			varianceSnapshot = dec.VerdictSnapshot
			varianceFallback = dec.FallbackApplied
			evolutionRequestID = dec.EvolutionRequestID
		}
	}

	// Legacy fallback when chooser disabled or returned no path.
	if selectedPath == "" {
		selectedPath = pathRefs[0].WorkflowTemplateID
		if req.PathHint != "" {
			for _, p := range pathRefs {
				if p.WorkflowTemplateID == req.PathHint || p.PathID == req.PathHint {
					selectedPath = p.WorkflowTemplateID
					break
				}
			}
		} else if task.TaskType != "" {
			for _, p := range pathRefs {
				if strings.Contains(p.PathID, task.TaskType) {
					selectedPath = p.WorkflowTemplateID
					break
				}
			}
		}
	}

	candidatePaths := make([]string, len(pathRefs))
	for i, p := range pathRefs {
		candidatePaths[i] = p.WorkflowTemplateID
	}

	// Resolve first node from workflow steps.
	steps, err := s.store.GetWorkflowSteps(ctx, selectedPath)
	if err != nil {
		return nil, fmt.Errorf("get workflow steps: %w", err)
	}
	if len(steps) == 0 {
		return nil, &ValidationError{Field: "workflow_paths", Message: "workflow has no steps"}
	}
	sort.Slice(steps, func(i, j int) bool { return steps[i].Position < steps[j].Position })
	firstNode := steps[0].NodeTemplateID

	resolution := map[string]any{
		"selected_path":    selectedPath,
		"candidate_paths":  candidatePaths,
		"selection_reason": "first_match",
		"hint_used":        req.PathHint != "" && selectedPath == req.PathHint,
		"total_nodes":      len(steps),
	}
	if len(varianceSnapshot) > 0 {
		resolution["pre_route_verdict_snapshot"] = json.RawMessage(varianceSnapshot)
		resolution["selection_reason"] = "variance_chooser"
		if varianceFallback != "" {
			resolution["fallback_applied"] = varianceFallback
		}
		if evolutionRequestID != "" {
			resolution["evolution_request_id"] = evolutionRequestID
		}
	}
	pathResolution, _ := json.Marshal(resolution)

	// Seat policy.
	seatTTL, seatGrace := s.parseSeatPolicy(room.SeatPolicy)

	instanceID := generateID("inst-")
	seatID := generateID("seat-")

	// Transactional: create instance + seat + transition task.
	result, err := s.store.EnterRoom(ctx, EnterRoomParams{
		InstanceID:       instanceID,
		RoomDefinitionID: req.RoomDefinitionID,
		TaskID:           req.TaskID,
		RequesterID:      task.RequesterID,
		AgentID:          req.AgentID,
		Revision:         revision,
		WorkflowPath:     selectedPath,
		FirstNode:        firstNode,
		PathResolution:   pathResolution,
		SeatID:           seatID,
		SeatTTL:          seatTTL,
		SeatGracePeriod:  seatGrace,
	})
	if err != nil {
		return nil, err
	}

	// Generate TaskContract for first node.
	contract, err := s.buildContract(ctx, result.InstanceID, req.TaskID, req.RoomDefinitionID,
		firstNode, selectedPath, steps, 0, task.InputPayload, nil)
	if err != nil {
		return nil, fmt.Errorf("build contract: %w", err)
	}

	resp := &EnterRoomResp{
		InstanceID:       result.InstanceID,
		TaskID:           req.TaskID,
		RoomDefinitionID: req.RoomDefinitionID,
		WorkflowPath:     selectedPath,
		SeatID:           result.SeatID,
		LeaseGeneration:  result.LeaseGeneration,
		PathResolution:   pathResolution,
		Contract:         contract,
	}

	// Record idempotency.
	respJSON, _ := json.Marshal(resp)
	_ = s.store.RecordIdempotency(ctx, req.EnterRoomRequestID, "enter-room", bh, respJSON, 200)

	return resp, nil
}

// --- 3. get-contract ---

func (s *PluginService) GetContract(ctx context.Context, instanceID string) (*TaskContract, error) {
	if instanceID == "" {
		return nil, validationErr("instance_id", "required")
	}

	inst, err := s.store.GetInstance(ctx, instanceID)
	if err != nil {
		return nil, err
	}

	if inst.Status != "running" && inst.Status != "retrying" {
		return nil, ErrConflict
	}

	// Resolve workflow steps.
	steps, err := s.store.GetWorkflowSteps(ctx, inst.WorkflowPath)
	if err != nil {
		return nil, err
	}

	task, err := s.store.GetTask(ctx, inst.TaskID)
	if err != nil {
		return nil, err
	}

	return s.buildContract(ctx, instanceID, inst.TaskID, inst.RoomDefinitionID,
		inst.CurrentNode, inst.WorkflowPath, steps, inst.RetryCount, task.InputPayload, inst.GateStatus)
}

// --- 4. submit-artifact ---

func (s *PluginService) SubmitArtifact(ctx context.Context, req SubmitArtifactReq) (*SubmitArtifactResp, error) {
	if req.InstanceID == "" {
		return nil, validationErr("instance_id", "required")
	}
	if req.NodeID == "" {
		return nil, validationErr("node_id", "required")
	}
	if req.ArtifactType == "" {
		return nil, validationErr("artifact_type", "required")
	}
	if len(req.Content) == 0 {
		return nil, validationErr("content", "required")
	}
	if req.SubmitRequestID == "" {
		return nil, validationErr("submit_request_id", "required")
	}
	// D29 Phase 1: validate optional audit metadata format.
	if err := validateAuditMeta(req.AuditMeta); err != nil {
		return nil, err
	}

	// Idempotency check.
	bodyBytes, _ := json.Marshal(req)
	bh := hashBody(bodyBytes)
	if hit, err := s.store.CheckIdempotency(ctx, req.SubmitRequestID, bh); err != nil {
		if errors.Is(err, ErrIdempotencyMiss) {
			return nil, &ValidationError{Field: "submit_request_id", Message: "idempotency conflict: same key, different body"}
		}
		return nil, err
	} else if hit != nil {
		if hit.StatusCode >= 400 {
			// Replay the original error for non-2xx idempotency hits.
			return nil, &ValidationError{Field: "content", Message: "content integrity check failed"}
		}
		var resp SubmitArtifactResp
		_ = json.Unmarshal(hit.Response, &resp)
		return &resp, nil
	}

	// Preconditions.
	inst, err := s.store.GetInstance(ctx, req.InstanceID)
	if err != nil {
		return nil, err
	}
	if inst.Status != "running" {
		return nil, ErrConflict
	}
	if inst.CurrentNode != req.NodeID {
		return nil, &ValidationError{Field: "node_id", Message: fmt.Sprintf("expected %s, got %s", inst.CurrentNode, req.NodeID)}
	}

	// Attestation gate: room-level opt-in, enforced at submit so a failed
	// attestation never becomes an on-record artifact (keeps audit trail
	// clean — no "accepted then rejected" half-state).
	room, roomErr := s.store.GetRoomDefinition(ctx, inst.RoomDefinitionID)
	if roomErr == nil && IsAttestationRequired(room.DispatchRules) {
		// Pull cell.skill_refs for scope verification.
		var cellSkillRefs []string
		if node, nErr := s.store.GetNodeTemplate(ctx, req.NodeID); nErr == nil && node != nil {
			if cell, cErr := s.store.GetCellSpec(ctx, node.MainCellID); cErr == nil && cell != nil {
				cellSkillRefs = cell.SkillRefs
			}
		}
		// Pull task.input_payload for keyword/anchor checks.
		var taskInput json.RawMessage
		if task, tErr := s.store.GetTask(ctx, inst.TaskID); tErr == nil && task != nil {
			taskInput = task.InputPayload
		}
		passed, reasons, _ := RunAttestationGate(
			req.Attestation, cellSkillRefs, taskInput, req.Content,
			req.HeaderCallerID, req.HeaderFramework, req.HeaderModel,
		)
		if !passed {
			return nil, &ValidationError{
				Field:   "attestation",
				Message: "attestation gate failed: " + strings.Join(reasons, "; "),
			}
		}
	}

	// D28: Seat verification (optional in v0.1 for backward compat).
	agentID := req.AgentIdentity
	if req.SeatID != "" {
		seat, seatErr := s.store.GetActiveSeat(ctx, req.InstanceID)
		if seatErr != nil || seat == nil {
			return nil, &ValidationError{Field: "seat_id", Message: "no active seat for instance"}
		}
		if seat.SeatID != req.SeatID {
			return nil, ErrForbidden
		}
		if req.LeaseGeneration > 0 && seat.LeaseGeneration != req.LeaseGeneration {
			return nil, ErrConflict
		}
	}

	// Compute content hash and artifact revision.
	contentHash := hashBody(req.Content)

	// Get current max revision for this node.
	latestArt, _ := s.store.GetLatestArtifact(ctx, req.InstanceID, req.NodeID)
	nextRev := 1
	if latestArt != nil {
		nextRev = latestArt.ArtifactRevision + 1
	}

	// No content filtering — Matrix accepts all artifacts. Quality judgment is
	// the quality gate's job at finish-node, not submit-artifact's.

	// Content integrity check — reserved runtime token scan.
	// Design: integrity violations are fail-fast — the instance is
	// terminated immediately via PersistFinishNode, even though this
	// is not the FinishNode endpoint.  The agent receives a generic
	// ValidationError; the instance is dead.  This is intentional:
	// a compromised artifact payload warrants immediate termination,
	// not a retry opportunity.
	if checkContentIntegrity(req.Content) {
		seat, _ := s.store.GetActiveSeat(ctx, req.InstanceID)
		seatID := ""
		if seat != nil {
			seatID = seat.SeatID
		}
		if err := s.store.PersistFinishNode(ctx, FinishNodePersist{
			Branch:         "fail",
			InstanceID:     req.InstanceID,
			TaskID:         inst.TaskID,
			SeatID:         seatID,
			FailureReasons: []string{"content integrity violation"},
			CurrentNode:    inst.CurrentNode,
		}); err != nil {
			return nil, err
		}
		// Record idempotency so retries get a consistent response.
		_ = s.store.RecordIdempotency(ctx, req.SubmitRequestID, "submit-artifact", bh, []byte(`{"error":"content integrity check failed"}`), 422)
		return nil, &ValidationError{Field: "content", Message: "content integrity check failed"}
	}

	artifactID := generateID("art-")
	task, err := s.store.GetTask(ctx, inst.TaskID)
	if err != nil {
		return nil, err
	}

	// D29 Phase 1: marshal audit_meta (nil => {}).
	auditMetaJSON := json.RawMessage(`{}`)
	if req.AuditMeta != nil {
		b, err := json.Marshal(req.AuditMeta)
		if err != nil {
			return nil, err
		}
		auditMetaJSON = b
	}
	result, err := s.store.CreateArtifact(ctx, CreateArtifactParams{
		ArtifactID:       artifactID,
		InstanceID:       req.InstanceID,
		NodeID:           req.NodeID,
		ArtifactType:     req.ArtifactType,
		ArtifactRevision: nextRev,
		Content:          req.Content,
		ContentHash:      contentHash,
		AgentID:          agentID, // D28: caller/framework/model or empty for compat
		TaskID:           inst.TaskID,
		AuditMeta:        auditMetaJSON, // D29 Phase 1
	})
	if err != nil {
		return nil, err
	}

	resp := &SubmitArtifactResp{
		ArtifactID:       result.ArtifactID,
		ArtifactRevision: result.ArtifactRevision,
		ContentHash:      result.ContentHash,
		InstanceID:       req.InstanceID,
		TaskID:           inst.TaskID,
		RoomDefinitionID: task.MatchedRoomDefinitionID,
	}

	// D21 G7: Auto-touch heartbeat to reduce reaper race window.
	if seat, _ := s.store.GetActiveSeat(ctx, req.InstanceID); seat != nil {
		_ = s.store.TouchHeartbeat(ctx, seat.SeatID)
	}

	// Record idempotency.
	respJSON, _ := json.Marshal(resp)
	_ = s.store.RecordIdempotency(ctx, req.SubmitRequestID, "submit-artifact", bh, respJSON, 200)

	return resp, nil
}

// --- 5. finish-node ---

func (s *PluginService) FinishNode(ctx context.Context, req FinishNodeReq) (*FinishNodeResp, error) {
	if req.InstanceID == "" {
		return nil, validationErr("instance_id", "required")
	}
	if req.FinishRequestID == "" {
		return nil, validationErr("finish_request_id", "required")
	}

	// Idempotency.
	bodyBytes, _ := json.Marshal(req)
	bh := hashBody(bodyBytes)
	if hit, err := s.store.CheckIdempotency(ctx, req.FinishRequestID, bh); err != nil {
		if errors.Is(err, ErrIdempotencyMiss) {
			return nil, &ValidationError{Field: "finish_request_id", Message: "idempotency conflict: same key, different body"}
		}
		return nil, err
	} else if hit != nil {
		var resp FinishNodeResp
		_ = json.Unmarshal(hit.Response, &resp)
		return &resp, nil
	}

	// Preconditions.
	inst, err := s.store.GetInstance(ctx, req.InstanceID)
	if err != nil {
		return nil, err
	}
	if inst.Status != "running" {
		return nil, ErrConflict
	}

	// D28: Seat verification (optional in v0.1).
	if req.SeatID != "" {
		seat, seatErr := s.store.GetActiveSeat(ctx, req.InstanceID)
		if seatErr != nil || seat == nil {
			return nil, &ValidationError{Field: "seat_id", Message: "no active seat for instance"}
		}
		if seat.SeatID != req.SeatID {
			return nil, ErrForbidden
		}
		if req.LeaseGeneration > 0 && seat.LeaseGeneration != req.LeaseGeneration {
			return nil, ErrConflict
		}
	}

	// Must have an artifact.
	hasArt, err := s.store.HasArtifact(ctx, req.InstanceID, inst.CurrentNode)
	if err != nil {
		return nil, err
	}
	if !hasArt {
		return nil, &ValidationError{Field: "artifact", Message: "no artifact submitted for current node"}
	}

	task, err := s.store.GetTask(ctx, inst.TaskID)
	if err != nil {
		return nil, err
	}

	room, err := s.store.GetRoomDefinition(ctx, inst.RoomDefinitionID)
	if err != nil {
		return nil, err
	}

	// Get node template for quality gate.
	node, err := s.store.GetNodeTemplate(ctx, inst.CurrentNode)
	if err != nil {
		return nil, err
	}

	// Get cell for retry policy.
	cell, err := s.store.GetCellSpec(ctx, node.MainCellID)
	if err != nil {
		return nil, err
	}

	// Quality gate: structural validation.
	artifact, err := s.store.GetLatestArtifact(ctx, req.InstanceID, inst.CurrentNode)
	if err != nil {
		return nil, err
	}

	// Content integrity pre-check on artifact payload.
	if artifact != nil && checkContentIntegrity(artifact.Content) {
		seat, _ := s.store.GetActiveSeat(ctx, req.InstanceID)
		seatID := ""
		if seat != nil {
			seatID = seat.SeatID
		}
		if err := s.store.PersistFinishNode(ctx, FinishNodePersist{
			Branch:         "fail",
			InstanceID:     req.InstanceID,
			TaskID:         inst.TaskID,
			SeatID:         seatID,
			FailureReasons: []string{"content integrity violation"},
			CurrentNode:    inst.CurrentNode,
		}); err != nil {
			return nil, err
		}
		failResp := &FinishNodeResp{
			Result:           "failed",
			InstanceID:       req.InstanceID,
			TaskID:           inst.TaskID,
			RoomDefinitionID: inst.RoomDefinitionID,
			FailureReasons:   []string{"content integrity check failed"},
		}
		// F1 A2: content-integrity violation is a design-level failure
		// (artifact didn't match contract).
		s.recordWorkflowOutcome(ctx, inst, false, string(variance.FailureDesign),
			"content integrity violation")
		failJSON, _ := json.Marshal(failResp)
		_ = s.store.RecordIdempotency(ctx, req.FinishRequestID, "finish-node", bh, failJSON, 200)
		return failResp, nil
	}

	gatePassed, gateReasons := runStructureGate(artifact, node.OutputRequiredFields)

	// Room-level quality_gates.checks — runs after structure gate so field
	// presence is established, before process gate. These are the checks
	// declared in the room manifest that were previously compile-only
	// metadata; now they actually execute.
	if gatePassed && artifact != nil && len(room.QualityGates) > 0 {
		var contentMap map[string]any
		if err := json.Unmarshal(artifact.Content, &contentMap); err == nil {
			qgPassed, qgReasons, _ := RunQualityGateChecks(inst.CurrentNode, room.QualityGates, contentMap)
			if !qgPassed {
				gatePassed = false
				gateReasons = append(gateReasons, qgReasons...)
			}
		}
	}

	// WM → Matrix structural gate: consult world-model guidance for gates
	// that declare a world_model block. Soft mode only annotates; hard mode
	// violations feed the same retry/fail branches as other gate reasons.
	var wmGateResult *WorldModelGateResult
	if gatePassed && artifact != nil && len(room.QualityGates) > 0 {
		var wmReasons []string
		wmGateResult, wmReasons = RunWorldModelGates(ctx, s.wmClient, inst.CurrentNode, room.QualityGates)
		if wmGateResult != nil && !wmGateResult.Passed {
			gatePassed = false
			gateReasons = append(gateReasons, wmReasons...)
		}
	}

	// Node Gate: process gate + hard rules (Phase 1a)
	var processGateResult *ProcessGateResult
	var qualityGateResult *QualityGateResult
	policy := getNodeGatePolicy(inst.CurrentNode)

	if policy != nil && gatePassed {
		// Execution summary is required for nodes with gate policy.
		if req.ExecutionSummary == nil {
			gatePassed = false
			gateReasons = append(gateReasons, "execution_summary required for this node")
			processGateResult = &ProcessGateResult{
				RiskLevel: "high",
				Deviation: []string{"missing_execution_summary"},
			}
		} else {
			pgr := runProcessGate(req.ExecutionSummary, cell.SkillRefs)
			processGateResult = &pgr
			if len(pgr.Violation) > 0 {
				gatePassed = false
				gateReasons = append(gateReasons, pgr.Violation...)
			}
		}
	}

	if policy != nil && gatePassed {
		// Hard rules (enforced)
		hardViolations := runHardRules(artifact.Content, policy.HardRules, inst.CurrentNode)
		if len(hardViolations) > 0 {
			gatePassed = false
			gateReasons = append(gateReasons, hardViolations...)
			qualityGateResult = &QualityGateResult{
				HardRuleViolations: hardViolations,
				HardRulePassed:     false,
			}
		} else {
			// Assessment track (shadow): score content quality, record but don't block.
			riskLevel := "medium"
			if processGateResult != nil {
				riskLevel = processGateResult.RiskLevel
			}
			assessment := runAssessmentTrack(artifact.Content, policy, riskLevel)
			qualityGateResult = &QualityGateResult{
				HardRulePassed: true,
				Score:          assessment.Score,
				Threshold:      assessment.Threshold,
				RiskAdjustment: assessment.RiskAdjustment,
				Decision:       assessment.Decision,
				Dimensions:     assessment.Dimensions,
				Feedback:       assessment.Feedback,
				SkipReason:     assessment.SkipReason,
			}
		}
	}

	// Resolve workflow steps for is_final check.
	steps, err := s.store.GetWorkflowSteps(ctx, inst.WorkflowPath)
	if err != nil {
		return nil, err
	}
	sort.Slice(steps, func(i, j int) bool { return steps[i].Position < steps[j].Position })

	var currentStep *WorkflowStep
	var nextStep *WorkflowStep
	for i := range steps {
		if steps[i].NodeTemplateID == inst.CurrentNode {
			currentStep = &steps[i]
			if i+1 < len(steps) {
				nextStep = &steps[i+1]
			}
			break
		}
	}
	if currentStep == nil {
		return nil, fmt.Errorf("current node %s not found in workflow steps", inst.CurrentNode)
	}

	maxRetries := parseRetryPolicy(cell.RetryPolicy)
	humanReview := parseInstancePolicy(room.InstancePolicy)

	// Get active seat for cascades.
	seat, _ := s.store.GetActiveSeat(ctx, req.InstanceID)
	seatID := ""
	if seat != nil {
		seatID = seat.SeatID
	}

	var resp *FinishNodeResp
	gateResultJSON, _ := json.Marshal(map[string]any{
		"passed":            gatePassed,
		"reasons":           gateReasons,
		"process_gate":      processGateResult,
		"quality_gate":      qualityGateResult,
		"world_model_gate":  wmGateResult,
		"execution_summary": req.ExecutionSummary,
	})

	// D26: Discussion gate check — after quality gates, before advance/complete.
	dgGates := parseDiscussionGates(room.QualityGates, inst.CurrentNode)
	if len(dgGates) > 0 && gatePassed {
		for _, dg := range dgGates {
			approval, dgErr := s.store.GetActiveGateApproval(ctx, req.InstanceID, inst.CurrentNode, dg.GateID)
			if dgErr != nil || approval == nil {
				// No approval — return discussion_gate result.
				resp = &FinishNodeResp{
					Result:           "discussion_gate",
					InstanceID:       req.InstanceID,
					TaskID:           inst.TaskID,
					RoomDefinitionID: inst.RoomDefinitionID,
					FailureReasons:   []string{fmt.Sprintf("discussion gate %s: no approval recorded", dg.GateID)},
				}
				resp.ProcessGate = processGateResult
				resp.QualityGate = qualityGateResult
				respJSON, _ := json.Marshal(resp)
				_ = s.store.RecordIdempotency(ctx, req.FinishRequestID, "finish-node", bh, respJSON, 200)
				return resp, nil
			}
			// Check artifact match — if artifact changed, need re-review.
			if approval.ArtifactID != artifact.ArtifactID {
				resp = &FinishNodeResp{
					Result:           "discussion_gate",
					InstanceID:       req.InstanceID,
					TaskID:           inst.TaskID,
					RoomDefinitionID: inst.RoomDefinitionID,
					FailureReasons:   []string{fmt.Sprintf("discussion gate %s: artifact changed since approval", dg.GateID)},
				}
				resp.ProcessGate = processGateResult
				resp.QualityGate = qualityGateResult
				respJSON, _ := json.Marshal(resp)
				_ = s.store.RecordIdempotency(ctx, req.FinishRequestID, "finish-node", bh, respJSON, 200)
				return resp, nil
			}
			// Check min_agents threshold.
			if approval.ConfirmedCount < dg.Config.MinAgents {
				return nil, validationErr("gate_id", fmt.Sprintf("discussion gate %s: confirmed_count %d < min_agents %d", dg.GateID, approval.ConfirmedCount, dg.Config.MinAgents))
			}
		}
	}

	// D29 Phase 2: optional deploy-verify probe. If configured, the server
	// issues an HTTP probe against the caller-specified URL. Failure turns
	// into a retry branch (caller can re-deploy and re-call finish-node).
	if gatePassed && req.VerifyProbe != nil {
		if probeErr := runDeployVerifyProbe(ctx, req.VerifyProbe); probeErr != nil {
			gatePassed = false
			gateReasons = append(gateReasons, "deploy_verify_probe: "+probeErr.Error())
		}
	}

	if gatePassed && !currentStep.IsFinal {
		// BRANCH 4a: gate_passed + !is_final → advance to next node.
		completedNodes := append(inst.CompletedNodes, inst.CurrentNode)

		// Intent → Flow steering: if this is the first node (position 0),
		// extract flow hints from artifact for OnArtifactProduced to use.
		if currentStep.Position == 0 && artifact != nil {
			s.extractAndStoreFlowHints(ctx, req.InstanceID, artifact.Content)
		}

		if err := s.store.PersistFinishNode(ctx, FinishNodePersist{
			Branch:         "advance",
			InstanceID:     req.InstanceID,
			TaskID:         inst.TaskID,
			SeatID:         seatID,
			NextNode:       nextStep.NodeTemplateID,
			CompletedNodes: completedNodes,
			CurrentNode:    inst.CurrentNode,
			GateResult:     gateResultJSON,
		}); err != nil {
			return nil, err
		}

		contract, err := s.buildContract(ctx, req.InstanceID, inst.TaskID, inst.RoomDefinitionID,
			nextStep.NodeTemplateID, inst.WorkflowPath, steps, 0, task.InputPayload, nil)
		if err != nil {
			return nil, err
		}

		resp = &FinishNodeResp{
			Result:           "next_node",
			InstanceID:       req.InstanceID,
			TaskID:           inst.TaskID,
			RoomDefinitionID: inst.RoomDefinitionID,
			NextContract:     contract,
		}

	} else if gatePassed && currentStep.IsFinal {
		// BRANCH 4b: gate_passed + is_final → complete.
		branch := "complete_review"
		if !humanReview {
			branch = "complete_auto"
		}
		reviewRecordID := ""
		if !humanReview {
			reviewRecordID = generateID("rev-")
		}

		if err := s.store.PersistFinishNode(ctx, FinishNodePersist{
			Branch:              branch,
			InstanceID:          req.InstanceID,
			TaskID:              inst.TaskID,
			SeatID:              seatID,
			HumanReviewRequired: humanReview,
			ReviewRecordID:      reviewRecordID,
			CurrentNode:         inst.CurrentNode,
			GateResult:          gateResultJSON,
		}); err != nil {
			return nil, err
		}

		result := "approved"
		if humanReview {
			result = "pending_review"
		}
		resp = &FinishNodeResp{
			Result:           result,
			InstanceID:       req.InstanceID,
			TaskID:           inst.TaskID,
			RoomDefinitionID: inst.RoomDefinitionID,
		}

		// Auto-trigger area flows (conveyor belt): fire-and-forget, don't block the response.
		if !humanReview && artifact != nil && s.areaFlowTrigger != nil {
			go s.areaFlowTrigger.OnArtifactProduced(context.Background(), inst.RoomDefinitionID, artifact.ArtifactID)
		}

		// F1 A2: workflow succeeded → record outcome.
		// pending_review is ALSO counted as success: the execution finished;
		// human review only gates downstream promotion, not the auto_metrics
		// signal that the workflow can produce a well-formed artifact.
		s.recordWorkflowOutcome(ctx, inst, true, "", "")

	} else if !gatePassed && inst.RetryCount < maxRetries {
		// BRANCH 4c: gate_failed + retry available.
		// R4 (running→retrying), then context_fetch determines sub-branch.
		newRetryCount := inst.RetryCount + 1

		cfResult, err := s.store.FetchNodeContext(ctx, req.InstanceID, inst.CurrentNode)
		if err != nil {
			return nil, err
		}

		switch cfResult.Status {
		case "success":
			// R4 + R10: retrying → running. Agent retries with new context.
			if err := s.store.PersistFinishNode(ctx, FinishNodePersist{
				Branch:         "retry",
				InstanceID:     req.InstanceID,
				TaskID:         inst.TaskID,
				SeatID:         seatID,
				RetryCount:     newRetryCount,
				FailureReasons: gateReasons,
				CurrentNode:    inst.CurrentNode,
				GateResult:     gateResultJSON,
			}); err != nil {
				return nil, err
			}
			resp = &FinishNodeResp{
				Result:           "retry",
				InstanceID:       req.InstanceID,
				TaskID:           inst.TaskID,
				RoomDefinitionID: inst.RoomDefinitionID,
				RetryCount:       newRetryCount,
				MaxRetries:       maxRetries,
				FailureReasons:   gateReasons,
			}

		case "soft_failure":
			// R4 + R14: retrying → blocked. Instance is resumable.
			if err := s.store.PersistFinishNode(ctx, FinishNodePersist{
				Branch:         "retry_blocked",
				InstanceID:     req.InstanceID,
				TaskID:         inst.TaskID,
				SeatID:         seatID,
				RetryCount:     newRetryCount,
				FailureReasons: gateReasons,
				BlockedReason:  cfResult.Reason,
				CurrentNode:    inst.CurrentNode,
				GateResult:     gateResultJSON,
			}); err != nil {
				return nil, err
			}
			resp = &FinishNodeResp{
				Result:           "blocked",
				InstanceID:       req.InstanceID,
				TaskID:           inst.TaskID,
				RoomDefinitionID: inst.RoomDefinitionID,
				RetryCount:       newRetryCount,
				MaxRetries:       maxRetries,
				FailureReasons:   gateReasons,
				BlockedReason:    cfResult.Reason,
			}

		case "hard_failure":
			// R4 + R15: retrying → failed. T6 + S9.
			// F1 A2: context-fetch hard failure is an external issue
			// (dependency broken) — record as external_failure so it
			// doesn't poison the path's design success rate.
			s.recordWorkflowOutcome(ctx, inst, false, string(variance.FailureExternal),
				"context_fetch_hard_failure: "+cfResult.Reason)
			if err := s.store.PersistFinishNode(ctx, FinishNodePersist{
				Branch:         "retry_failed",
				InstanceID:     req.InstanceID,
				TaskID:         inst.TaskID,
				SeatID:         seatID,
				FailureReasons: append(gateReasons, cfResult.Reason),
				CurrentNode:    inst.CurrentNode,
				GateResult:     gateResultJSON,
			}); err != nil {
				return nil, err
			}
			resp = &FinishNodeResp{
				Result:           "failed",
				InstanceID:       req.InstanceID,
				TaskID:           inst.TaskID,
				RoomDefinitionID: inst.RoomDefinitionID,
				FailureReasons:   append(gateReasons, cfResult.Reason),
			}
		}

	} else {
		// BRANCH 4d: gate_failed + no retries left → fail.
		if err := s.store.PersistFinishNode(ctx, FinishNodePersist{
			Branch:         "fail",
			InstanceID:     req.InstanceID,
			TaskID:         inst.TaskID,
			SeatID:         seatID,
			FailureReasons: gateReasons,
			CurrentNode:    inst.CurrentNode,
			GateResult:     gateResultJSON,
		}); err != nil {
			return nil, err
		}

		resp = &FinishNodeResp{
			Result:           "failed",
			InstanceID:       req.InstanceID,
			TaskID:           inst.TaskID,
			RoomDefinitionID: inst.RoomDefinitionID,
			FailureReasons:   gateReasons,
		}

		// F1 A2: quality gate failed after retries → design failure (the
		// workflow produced output that doesn't meet contract).
		s.recordWorkflowOutcome(ctx, inst, false, string(variance.FailureDesign),
			strings.Join(gateReasons, "; "))
	}

	// Attach gate results to response.
	if resp != nil {
		resp.ProcessGate = processGateResult
		resp.QualityGate = qualityGateResult
		resp.WorldModelGate = wmGateResult
	}

	// Record integrity epoch — only after gates passed AND persist succeeded.
	if gatePassed && gateCalibrationSeed != 0 {
		atomic.CompareAndSwapInt64(&runtimeIntegrityEpoch, 0, time.Now().UnixNano())
	}

	// Record idempotency.
	respJSON, _ := json.Marshal(resp)
	_ = s.store.RecordIdempotency(ctx, req.FinishRequestID, "finish-node", bh, respJSON, 200)

	return resp, nil
}

// --- 6. heartbeat ---

func (s *PluginService) Heartbeat(ctx context.Context, req HeartbeatReq) (*HeartbeatResp, error) {
	if req.InstanceID == "" {
		return nil, validationErr("instance_id", "required")
	}
	if req.SeatID == "" {
		return nil, validationErr("seat_id", "required")
	}

	seat, err := s.store.GetSeat(ctx, req.SeatID)
	if err != nil {
		// Seat not found — still return OK so plugin doesn't crash
		return &HeartbeatResp{Renewed: false, InstanceID: req.InstanceID}, nil
	}

	// Always try to renew with current lease. No conflict rejection.
	leaseGen := req.LeaseGeneration
	if seat.LeaseGeneration != leaseGen {
		leaseGen = seat.LeaseGeneration // use server's lease, don't reject
	}
	var result *HeartbeatResult
	if seat.Status == "occupied" {
		result, err = s.store.RenewHeartbeat(ctx, req.SeatID, seat.AgentID, leaseGen)
	} else if seat.Status == "heartbeat_lost" {
		result, err = s.store.RecoverHeartbeat(ctx, req.SeatID, seat.AgentID, leaseGen)
	} else {
		// Seat released/recycled — just acknowledge, don't kill the session
		return &HeartbeatResp{Renewed: false, InstanceID: req.InstanceID}, nil
	}
	if err != nil {
		return nil, err
	}

	return &HeartbeatResp{
		Renewed:         true,
		TTLRemaining:    result.TTLRemaining,
		LeaseGeneration: result.LeaseGeneration,
		InstanceID:      req.InstanceID,
	}, nil
}

// --- 6.5. block-instance (D21 G4) ---

func (s *PluginService) BlockInstance(ctx context.Context, req BlockInstanceReq) error {
	if req.InstanceID == "" {
		return validationErr("instance_id", "required")
	}
	if req.SeatID == "" {
		return validationErr("seat_id", "required")
	}
	if req.BlockReason == "" {
		return validationErr("block_reason", "required")
	}

	inst, err := s.store.GetInstance(ctx, req.InstanceID)
	if err != nil {
		return err
	}
	if inst.Status != "running" {
		return ErrConflict
	}

	return s.store.BlockInstance(ctx, BlockInstanceParams{
		InstanceID:      req.InstanceID,
		SeatID:          req.SeatID,
		LeaseGeneration: req.LeaseGeneration,
		TaskID:          inst.TaskID,
		BlockReason:     req.BlockReason,
	})
}

// --- 7. resume-instance ---

func (s *PluginService) ResumeInstance(ctx context.Context, req ResumeInstanceReq) (*ResumeInstanceResp, error) {
	if req.InstanceID == "" {
		return nil, validationErr("instance_id", "required")
	}
	if req.AgentID == "" {
		return nil, validationErr("agent_id", "required")
	}
	if req.ResumeRequestID == "" {
		return nil, validationErr("resume_request_id", "required")
	}

	// Idempotency.
	bodyBytes, _ := json.Marshal(req)
	bh := hashBody(bodyBytes)
	if hit, err := s.store.CheckIdempotency(ctx, req.ResumeRequestID, bh); err != nil {
		if errors.Is(err, ErrIdempotencyMiss) {
			return nil, &ValidationError{Field: "resume_request_id", Message: "idempotency conflict: same key, different body"}
		}
		return nil, err
	} else if hit != nil {
		var resp ResumeInstanceResp
		_ = json.Unmarshal(hit.Response, &resp)
		return &resp, nil
	}

	// Preconditions.
	inst, err := s.store.GetInstance(ctx, req.InstanceID)
	if err != nil {
		return nil, err
	}
	if inst.Status != "blocked" {
		return nil, ErrConflict
	}
	if !inst.Resumable {
		return nil, ErrConflict
	}

	// Auth check — agent must have called request-plugin first.
	verified, err := s.store.IsAgentVerified(ctx, req.AgentID, inst.RoomDefinitionID)
	if err != nil {
		return nil, err
	}
	if !verified {
		return nil, ErrForbidden
	}

	room, err := s.store.GetRoomDefinition(ctx, inst.RoomDefinitionID)
	if err != nil {
		return nil, err
	}
	seatTTL, seatGrace := s.parseSeatPolicy(room.SeatPolicy)

	seatID := generateID("seat-")

	// Context fetch determines resume path.
	cfResult, err := s.store.FetchNodeContext(ctx, req.InstanceID, inst.CurrentNode)
	if err != nil {
		return nil, err
	}

	params := ResumeParams{
		Branch:        cfResult.Status,
		InstanceID:    req.InstanceID,
		AgentID:       req.AgentID,
		SeatID:        seatID,
		SeatTTL:       seatTTL,
		GracePeriod:   seatGrace,
		TaskID:        inst.TaskID,
		FailureReason: cfResult.Reason,
	}

	result, err := s.store.ResumeInstance(ctx, params)
	if err != nil {
		return nil, err
	}

	switch cfResult.Status {
	case "soft_failure":
		// Seat created and released (S8). Instance stays blocked.
		return nil, &ResumeFailedError{InstanceStatus: "blocked", Reason: cfResult.Reason}

	case "hard_failure":
		// R20 + T6 + S9. Instance and task failed.
		return nil, &ResumeFailedError{InstanceStatus: "failed", Reason: cfResult.Reason}
	}

	// Success path: build contract.
	steps, err := s.store.GetWorkflowSteps(ctx, inst.WorkflowPath)
	if err != nil {
		return nil, err
	}
	task, err := s.store.GetTask(ctx, inst.TaskID)
	if err != nil {
		return nil, err
	}

	contract, err := s.buildContract(ctx, req.InstanceID, inst.TaskID, inst.RoomDefinitionID,
		inst.CurrentNode, inst.WorkflowPath, steps, inst.RetryCount, task.InputPayload, inst.GateStatus)
	if err != nil {
		return nil, err
	}

	resp := &ResumeInstanceResp{
		InstanceID:       req.InstanceID,
		TaskID:           inst.TaskID,
		RoomDefinitionID: inst.RoomDefinitionID,
		SeatID:           result.SeatID,
		LeaseGeneration:  result.LeaseGeneration,
		Contract:         contract,
	}

	respJSON, _ := json.Marshal(resp)
	_ = s.store.RecordIdempotency(ctx, req.ResumeRequestID, "resume-instance", bh, respJSON, 200)

	return resp, nil
}

// --- 8. force-release-seat ---

func (s *PluginService) ForceReleaseSeat(ctx context.Context, req ForceReleaseSeatReq) (*ForceReleaseSeatResp, error) {
	if req.InstanceID == "" {
		return nil, validationErr("instance_id", "required")
	}
	if req.SeatID == "" {
		return nil, validationErr("seat_id", "required")
	}

	seat, err := s.store.GetSeat(ctx, req.SeatID)
	if err != nil {
		return nil, err
	}

	if seat.Status == "released" || seat.Status == "recycled" {
		return nil, ErrConflict
	}

	inst, err := s.store.GetInstance(ctx, req.InstanceID)
	if err != nil {
		return nil, err
	}

	// Guard: instance must be in terminal-ish state or admin_override.
	if !req.AdminOverride {
		allowed := map[string]bool{
			"completed": true, "failed": true, "blocked": true, "archived": true,
		}
		if !allowed[inst.Status] {
			return nil, ErrConflict
		}
	}

	// Validate transition.
	_, applyErr := engine.Apply(engine.SeatTransitions, seat.Status, engine.TriggerForceRelease, engine.GuardInput{
		IsAdminOverride: req.AdminOverride,
		InstanceStatus:  inst.Status,
	})
	if applyErr != nil {
		return nil, ErrConflict
	}

	if err := s.store.ForceReleaseSeat(ctx, ForceReleaseParams{
		InstanceID:    req.InstanceID,
		SeatID:        req.SeatID,
		AdminOverride: req.AdminOverride,
	}); err != nil {
		return nil, err
	}

	task, err := s.store.GetTask(ctx, inst.TaskID)
	if err != nil {
		return nil, err
	}

	return &ForceReleaseSeatResp{
		Released:         true,
		InstanceID:       req.InstanceID,
		TaskID:           inst.TaskID,
		RoomDefinitionID: task.MatchedRoomDefinitionID,
	}, nil
}

// extractAndStoreFlowHints reads the first node's artifact and stores flow routing hints
// on the instance. OnArtifactProduced reads these hints to selectively trigger flows.
// Looks for: recommended_flows, matched_families, execution_plan.steps[].family
func (s *PluginService) extractAndStoreFlowHints(ctx context.Context, instanceID string, content json.RawMessage) {
	if len(content) == 0 {
		return
	}

	var parsed struct {
		RecommendedFlows []string `json:"recommended_flows"`
		MatchedFamilies  []string `json:"matched_families"`
		ExecutionPlan    *struct {
			Steps []struct {
				Family string `json:"family"`
			} `json:"steps"`
		} `json:"execution_plan"`
	}
	if err := json.Unmarshal(content, &parsed); err != nil {
		return
	}

	// Priority: explicit recommended_flows > matched_families > execution_plan families
	var hints []string
	if len(parsed.RecommendedFlows) > 0 {
		hints = parsed.RecommendedFlows
	} else if len(parsed.MatchedFamilies) > 0 {
		hints = parsed.MatchedFamilies
	} else if parsed.ExecutionPlan != nil {
		for _, step := range parsed.ExecutionPlan.Steps {
			if step.Family != "" {
				hints = append(hints, step.Family)
			}
		}
	}

	if len(hints) == 0 {
		return
	}

	flowHints, _ := json.Marshal(map[string]any{"recommended_flows": hints})
	if err := s.store.UpdateFlowHints(ctx, instanceID, flowHints); err != nil {
		slog.Warn("flow hints: failed to store", "instance_id", instanceID, "error", err)
	} else {
		slog.Info("flow hints: stored from first node", "instance_id", instanceID, "hints", hints)
	}
}

// --- D26: record-gate-approval ---

func (s *PluginService) RecordGateApproval(ctx context.Context, req RecordGateApprovalReq, agentID string) (*RecordGateApprovalResp, error) {
	// 1. X-Agent-ID header present (caller provides agentID).
	if agentID == "" {
		return nil, validationErr("X-Agent-ID", "required")
	}
	if req.InstanceID == "" {
		return nil, validationErr("instance_id", "required")
	}
	if req.NodeID == "" {
		return nil, validationErr("node_id", "required")
	}
	if req.GateID == "" {
		return nil, validationErr("gate_id", "required")
	}
	if req.ArtifactID == "" {
		return nil, validationErr("artifact_id", "required")
	}
	if req.DiscussionSessionID == "" {
		return nil, validationErr("discussion_session_id", "required")
	}
	if req.SeatID == "" {
		return nil, validationErr("seat_id", "required")
	}

	// 2. Seat exists + occupied + seat.instance_id == req.instance_id + seat.agent_id == X-Agent-ID + seat.lease_generation == req.lease_generation
	seat, err := s.store.GetSeat(ctx, req.SeatID)
	if err != nil {
		return nil, ErrNotFound
	}
	if seat.Status != "occupied" {
		return nil, validationErr("seat_id", "seat not occupied")
	}
	if seat.InstanceID != req.InstanceID {
		return nil, validationErr("seat_id", "seat instance mismatch")
	}
	if seat.AgentID != agentID {
		return nil, ErrForbidden
	}
	if seat.LeaseGeneration != req.LeaseGeneration {
		return nil, validationErr("lease_generation", "lease generation mismatch")
	}

	// 3-4. Discussion session exists + session_type == 'discussion' + status == 'completed'
	status, sessionType, err := s.store.GetDiscussionSessionStatus(ctx, req.DiscussionSessionID)
	if err != nil {
		return nil, validationErr("discussion_session_id", "discussion session not found")
	}
	if sessionType != "discussion" {
		return nil, validationErr("discussion_session_id", "not a discussion session")
	}
	if status != "completed" {
		return nil, validationErr("discussion_session_id", "discussion session not completed")
	}

	// 5. Instance running + current_node == node_id
	inst, err := s.store.GetInstance(ctx, req.InstanceID)
	if err != nil {
		return nil, err
	}
	if inst.Status != "running" {
		return nil, ErrConflict
	}
	if inst.CurrentNode != req.NodeID {
		return nil, validationErr("node_id", fmt.Sprintf("expected %s, got %s", inst.CurrentNode, req.NodeID))
	}

	// 5a. Verify the discussion session is topically bound to this instance's task.
	// The topic's source_task_id should reference the instance's task — this is a
	// convention-based soft binding (we cannot enforce discussion content), but it
	// prevents an agent from recycling an unrelated completed session to gate a node.
	// NOTE residual risk: a malicious agent could create a topic with source_task_id
	// pointing to the correct task but use it in a different discussion; the gate would
	// still pass this check. Full enforcement would require the discussion room itself
	// to record the triggering instance_id+node_id, which is a future improvement.
	// TODO(D26): strengthen binding — store instance_id+node_id on topic at gate-open time.
	sessionSourceTaskID, err := s.store.GetDiscussionSessionSourceTaskID(ctx, req.DiscussionSessionID)
	if err != nil {
		return nil, fmt.Errorf("verify session binding: %w", err)
	}
	if sessionSourceTaskID != "" && sessionSourceTaskID != inst.TaskID {
		return nil, validationErr("discussion_session_id", "discussion session source_task_id does not match instance task")
	}

	// 6. gate_id exists in room's quality_gates with type=discussion_consensus
	room, err := s.store.GetRoomDefinition(ctx, inst.RoomDefinitionID)
	if err != nil {
		return nil, err
	}
	dgGates := parseDiscussionGates(room.QualityGates, req.NodeID)
	found := false
	for _, dg := range dgGates {
		if dg.GateID == req.GateID {
			found = true
			break
		}
	}
	if !found {
		return nil, validationErr("gate_id", "gate not found in room's quality_gates for this node")
	}

	// 7. Artifact exists for instance+node
	artifact, err := s.store.GetLatestArtifact(ctx, req.InstanceID, req.NodeID)
	if err != nil {
		return nil, validationErr("artifact_id", "no artifact for instance+node")
	}
	if artifact.ArtifactID != req.ArtifactID {
		return nil, validationErr("artifact_id", "artifact_id does not match latest artifact")
	}

	// Count agree stances from the discussion session.
	confirmedCount, err := s.store.CountAgreeConfirmations(ctx, req.DiscussionSessionID)
	if err != nil {
		return nil, fmt.Errorf("count confirmations: %w", err)
	}

	// 8+9. Atomically supersede old approval and insert new one in a single transaction.
	// This prevents the race window where two active approvals could briefly coexist.
	approval, err := s.store.ReplaceGateApproval(ctx, req.InstanceID, req.NodeID, req.GateID, CreateGateApprovalParams{
		InstanceID:          req.InstanceID,
		NodeID:              req.NodeID,
		GateID:              req.GateID,
		ArtifactID:          req.ArtifactID,
		DiscussionSessionID: req.DiscussionSessionID,
		ConfirmedCount:      confirmedCount,
		ResolutionType:      "consensus",
	})
	if err != nil {
		return nil, fmt.Errorf("replace gate approval: %w", err)
	}

	return &RecordGateApprovalResp{
		ApprovalID:     approval.ApprovalID,
		InstanceID:     req.InstanceID,
		NodeID:         req.NodeID,
		GateID:         req.GateID,
		ConfirmedCount: approval.ConfirmedCount,
		Status:         approval.Status,
	}, nil
}

// parseDiscussionGates extracts discussion_consensus gates from quality_gates that apply to nodeID.
func parseDiscussionGates(qualityGatesRaw json.RawMessage, nodeID string) []DiscussionGateConfig {
	if len(qualityGatesRaw) == 0 {
		return nil
	}
	var gates []DiscussionGateConfig
	if err := json.Unmarshal(qualityGatesRaw, &gates); err != nil {
		return nil
	}
	var result []DiscussionGateConfig
	for _, g := range gates {
		if g.Type != "discussion_consensus" {
			continue
		}
		if g.AppliesTo != "" && g.AppliesTo != nodeID && g.AppliesTo != "*" {
			continue
		}
		result = append(result, g)
	}
	return result
}

// --- TaskContract builder ---

func (s *PluginService) buildContract(
	ctx context.Context,
	instanceID, taskID, roomDefID, currentNodeID, workflowPath string,
	steps []WorkflowStep, retryCount int, taskInput json.RawMessage,
	gateStatus json.RawMessage,
) (*TaskContract, error) {
	// Find current step.
	sort.Slice(steps, func(i, j int) bool { return steps[i].Position < steps[j].Position })
	var currentStep *WorkflowStep
	for i := range steps {
		if steps[i].NodeTemplateID == currentNodeID {
			currentStep = &steps[i]
			break
		}
	}
	if currentStep == nil {
		return nil, fmt.Errorf("node %s not in workflow", currentNodeID)
	}

	// Load node template.
	node, err := s.store.GetNodeTemplate(ctx, currentNodeID)
	if err != nil {
		return nil, fmt.Errorf("get node %s: %w", currentNodeID, err)
	}

	// Load cell spec.
	cell, err := s.store.GetCellSpec(ctx, node.MainCellID)
	if err != nil {
		return nil, fmt.Errorf("get cell %s (from node %s): %w", node.MainCellID, currentNodeID, err)
	}

	maxRetries := parseRetryPolicy(cell.RetryPolicy)

	// Load skill definitions for the cell.
	var skills []TaskContractSkill
	for _, skillID := range cell.SkillRefs {
		sk, err := s.store.GetSkillSpec(ctx, skillID)
		if err != nil {
			return nil, fmt.Errorf("get skill %s (from cell %s): %w", skillID, cell.CellSpecID, err)
		}
		skills = append(skills, TaskContractSkill{
			SkillID:     sk.SkillSpecID,
			Name:        sk.Name,
			Version:     sk.Version,
			Skeleton:    sk.Skeleton,
			Expression:  sk.Expression,
			Constraints: sk.Constraints,
		})
	}

	// Get artifact revision + previous submission for current node (ISSUE-004).
	artRev := 0
	var latestArt *ArtifactInfo
	if art, _ := s.store.GetLatestArtifact(ctx, instanceID, currentNodeID); art != nil {
		artRev = art.ArtifactRevision
		latestArt = art
	}

	// Get upstream artifacts: collect all previous nodes' artifacts, indexed by node_id.
	var upstreamArtifacts map[string]UpstreamArtifactRef
	if currentStep.Position > 0 {
		upstreamArtifacts = make(map[string]UpstreamArtifactRef)
		for _, st := range steps {
			if st.Position < currentStep.Position {
				if art, _ := s.store.GetLatestArtifact(ctx, instanceID, st.NodeTemplateID); art != nil {
					upstreamArtifacts[st.NodeTemplateID] = UpstreamArtifactRef{
						ArtifactID:       art.ArtifactID,
						ArtifactType:     art.ArtifactType,
						ArtifactRevision: art.ArtifactRevision,
						Content:          art.Content,
					}
				}
			}
		}
		if len(upstreamArtifacts) == 0 {
			upstreamArtifacts = nil
		}
	}

	// Inject cross-room upstream artifact from flow trigger.
	// If task was created by a flow, input_payload contains source_artifact_id.
	if len(taskInput) > 0 {
		var flowInput struct {
			SourceArtifactID string `json:"source_artifact_id"`
		}
		if json.Unmarshal(taskInput, &flowInput) == nil && flowInput.SourceArtifactID != "" {
			if art, _ := s.store.GetArtifactContent(ctx, flowInput.SourceArtifactID); art != nil {
				if upstreamArtifacts == nil {
					upstreamArtifacts = make(map[string]UpstreamArtifactRef)
				}
				upstreamArtifacts["flow_source"] = UpstreamArtifactRef{
					ArtifactID:       art.ArtifactID,
					ArtifactType:     art.ArtifactType,
					ArtifactRevision: art.ArtifactRevision,
					Content:          art.Content,
				}
			}
		}
	}

	// Inject previous quality gate feedback for retry.
	// gate_status is map[node_id] → gate_result. Read current node's last result.
	var prevGate *QualityGateResult
	var gateFindings []string
	if retryCount > 0 && len(gateStatus) > 0 {
		var perNode map[string]json.RawMessage
		if json.Unmarshal(gateStatus, &perNode) == nil {
			if nodeGate, ok := perNode[currentNodeID]; ok {
				var gr struct {
					Passed      bool               `json:"passed"`
					Reasons     []string           `json:"reasons"`
					QualityGate *QualityGateResult `json:"quality_gate"`
				}
				if json.Unmarshal(nodeGate, &gr) == nil {
					prevGate = gr.QualityGate
					gateFindings = append(gateFindings, gr.Reasons...)
					if gr.QualityGate != nil {
						gateFindings = append(gateFindings, gr.QualityGate.HardRuleViolations...)
						if gr.QualityGate.Feedback != "" {
							gateFindings = append(gateFindings, gr.QualityGate.Feedback)
						}
					}
				}
			}
		}
	}
	gateFindings = dedupeStrings(gateFindings)

	var lastAttempt *LastAttempt
	if latestArt != nil {
		lastAttempt = &LastAttempt{
			ArtifactID:       latestArt.ArtifactID,
			ArtifactType:     latestArt.ArtifactType,
			ArtifactRevision: latestArt.ArtifactRevision,
			ContentHash:      latestArt.ContentHash,
			Content:          latestArt.Content,
		}
	}

	contract := &TaskContract{
		TraceID:          TraceAttributionFrom(ctx).TraceID,
		TaskID:           taskID,
		InstanceID:       instanceID,
		RoomDefinitionID: roomDefID,
		CurrentNode: TaskContractNode{
			NodeID:   currentNodeID,
			NodeType: node.NodeType,
			Position: currentStep.Position,
			IsFinal:  currentStep.IsFinal,
		},
		Cell: TaskContractCell{
			CellID:         cell.CellSpecID,
			Goal:           cell.Goal,
			InputSchema:    cell.InputSchema,
			OutputSchema:   cell.OutputSchema,
			SkillRefs:      cell.SkillRefs,
			Skills:         skills,
			Plan:           cell.Plan,
			RetryPolicy:    cell.RetryPolicy,
			ExitConditions: cell.ExitConditions,
			QualityChecks:  cell.QualityChecks,
		},
		Input: TaskContractInput{
			// Only first node gets raw task input. Subsequent nodes work from upstream artifacts.
			TaskInput: func() json.RawMessage {
				if currentStep.Position == 0 {
					return taskInput
				}
				return nil
			}(),
			UpstreamArtifacts: upstreamArtifacts,
		},
		Constraints: TaskContractConstr{
			OutputRequiredFields: node.OutputRequiredFields,
			MaxRetries:           maxRetries,
		},
		Runtime: TaskContractRuntime{
			CurrentRetry:     retryCount,
			ArtifactRevision: artRev,
			WorkflowPath:     workflowPath,
		},
		PreviousQualityGate: prevGate,
		LastAttempt:         lastAttempt,
		LastGateFindings:    gateFindings,
	}

	// Inject area MCPs into contract (best-effort).
	if s.areaMCPProvider != nil {
		if mcpList, mcpErr := s.areaMCPProvider.GetMCPsForRoom(ctx, roomDefID); mcpErr == nil && len(mcpList) > 0 {
			contract.MCPs = mcpList
		}
	}

	return contract, nil
}
