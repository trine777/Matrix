package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// Domain errors returned by AdminService methods.
var (
	ErrAlreadyExists   = errors.New("already exists")
	ErrNotFound        = errors.New("not found")
	ErrTaskIDConflict  = errors.New("task_id already exists")
	ErrPayloadMismatch = errors.New("idempotency_key reused with different payload")
)

// ValidationError indicates a client-supplied value is invalid.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field != "" {
		return e.Field + ": " + e.Message
	}
	return e.Message
}

func validationErr(field, msg string) error {
	return &ValidationError{Field: field, Message: msg}
}

// AdminStore abstracts persistence for definition asset registration.
// Exists methods return nil if found, ErrNotFound if missing.
// Create methods return ErrAlreadyExists on duplicate primary key.
type AdminStore interface {
	SkillExists(ctx context.Context, id string) error
	CellExists(ctx context.Context, id string) error
	NodeTemplateExists(ctx context.Context, id string) error
	WorkflowExists(ctx context.Context, id string) error
	RoomExists(ctx context.Context, id string) error

	CreateSkill(ctx context.Context, req RegisterSkillReq) error
	CreateCell(ctx context.Context, req RegisterCellReq) error
	CreateNodeTemplate(ctx context.Context, req RegisterNodeTemplateReq) error
	CreateWorkflow(ctx context.Context, req RegisterWorkflowReq) error

	// RegisterRoom creates room + auth entries + review ACL atomically.
	RegisterRoom(ctx context.Context, req RegisterRoomReq, auth []AuthEntry, acl []ReviewACLEntry) error
	UpdateRoom(ctx context.Context, p UpdateRoomParams) error

	// Task lifecycle.
	CreateTask(ctx context.Context, req CreateTaskReq) error
	GetTask(ctx context.Context, taskID string) (*TaskSummary, error)
	GetTaskByIdempotencyKey(ctx context.Context, key string) (*TaskSummary, error)
	GetRoomAcceptedTaskTypes(ctx context.Context, roomDefinitionID string) ([]string, error)
	AcceptTask(ctx context.Context, taskID, roomDefinitionID string) error

	// ResetTask atomically: task→accepted + instances→failed + seats→released + event log.
	ResetTask(ctx context.Context, params ResetTaskParams) (*ResetTaskResult, error)

	// Query methods.
	ListRooms(ctx context.Context, limit, offset int) ([]RoomSummary, error)
	ListTasks(ctx context.Context, status string, limit, offset int) ([]TaskListItem, error)
	ListTasksByExecutor(ctx context.Context, executor, status string, limit, offset int) ([]TaskListItem, error)
	GetTaskDetail(ctx context.Context, taskID string) (*TaskDetail, error)
}

// --- Reset Task Types ---

type ResetTaskReq struct {
	TaskID     string `json:"task_id"`
	OperatorID string `json:"operator_id"`
	Reason     string `json:"reason,omitempty"`
}

type ResetTaskResp struct {
	TaskID           string `json:"task_id"`
	PreviousStatus   string `json:"previous_status"`
	NewStatus        string `json:"new_status"`
	InstancesCleaned int    `json:"instances_cleaned"`
	SeatsReleased    int    `json:"seats_released"`
}

type ResetTaskParams struct {
	TaskID     string
	OperatorID string
	Reason     string
}

type ResetTaskResult struct {
	PreviousStatus   string
	InstancesCleaned int
	SeatsReleased    int
}

// --- Request Types ---

type RegisterSkillReq struct {
	SkillSpecID  string          `json:"skill_spec_id"`
	SkillKey     string          `json:"skill_key"`
	Version      int             `json:"version"`
	SupersedesID string          `json:"supersedes_id,omitempty"`
	Name         string          `json:"name"`
	Skeleton     json.RawMessage `json:"skeleton"`
	Expression   json.RawMessage `json:"expression"`
	Constraints  json.RawMessage `json:"constraints"`
}

type RegisterCellReq struct {
	CellSpecID     string          `json:"cell_spec_id"`
	CellKey        string          `json:"cell_key"`
	Version        int             `json:"version"`
	SupersedesID   string          `json:"supersedes_id,omitempty"`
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

type RegisterNodeTemplateReq struct {
	NodeTemplateID       string   `json:"node_template_id"`
	NodeKey              string   `json:"node_key"`
	Version              int      `json:"version"`
	SupersedesID         string   `json:"supersedes_id,omitempty"`
	Name                 string   `json:"name"`
	NodeType             string   `json:"node_type"`
	MainCellID           string   `json:"main_cell_id"`
	FallbackCellID       string   `json:"fallback_cell_id,omitempty"`
	OutputRequiredFields []string `json:"output_required_fields"`
}

type WorkflowStepReq struct {
	Position       int    `json:"position"`
	NodeTemplateID string `json:"node_template_id"`
	IsFinal        bool   `json:"is_final"`
}

type RegisterWorkflowReq struct {
	WorkflowTemplateID string            `json:"workflow_template_id"`
	WorkflowKey        string            `json:"workflow_key"`
	Version            int               `json:"version"`
	SupersedesID       string            `json:"supersedes_id,omitempty"`
	Name               string            `json:"name"`
	Steps              []WorkflowStepReq `json:"steps"`
}

type AuthorizedAgentReq struct {
	AgentID        string `json:"agent_id"`
	CredentialHash string `json:"credential_hash"`
}

type WorkflowPathRef struct {
	WorkflowTemplateID string `json:"workflow_template_id"`
}

type RegisterRoomReq struct {
	RoomDefinitionID   string             `json:"room_definition_id"`
	RoomKey            string             `json:"room_key"`
	OwnerID            string             `json:"owner_id,omitempty"`
	Version            int                `json:"version"`
	SupersedesID       string             `json:"supersedes_id,omitempty"`
	AcceptedTaskTypes  []string           `json:"accepted_task_types"`
	InputSchema        json.RawMessage    `json:"input_schema"`
	WorkflowPaths      json.RawMessage    `json:"workflow_paths"`
	CapabilityBindings json.RawMessage    `json:"capability_bindings"`
	MemorySlots        json.RawMessage    `json:"memory_slots"`
	QualityGates       json.RawMessage    `json:"quality_gates"`
	OutputSchema       json.RawMessage    `json:"output_schema"`
	SeatPolicy         json.RawMessage    `json:"seat_policy"`
	InstancePolicy     json.RawMessage    `json:"instance_policy"`
	ReviewPolicy       json.RawMessage    `json:"review_policy,omitempty"`
	DispatchRules      json.RawMessage    `json:"dispatch_rules"`
	XingjiSpecs        json.RawMessage    `json:"xingji_specs"`
	AuthorizedAgents   []AuthorizedAgentReq `json:"authorized_agents,omitempty"`
}

type UpdateRoomParams struct {
	RoomDefinitionID   string          `json:"room_definition_id"`
	WorkflowPaths      json.RawMessage `json:"workflow_paths,omitempty"`
	QualityGates       json.RawMessage `json:"quality_gates,omitempty"`
	CapabilityBindings json.RawMessage `json:"capability_bindings,omitempty"`
	AcceptedTaskTypes  []string        `json:"accepted_task_types,omitempty"`
	// F1 A4.1: caller opt-in to preserve auto_metrics/feedback_metrics per
	// path_id when replacing workflow_paths. env MATRIX_VARIANCE_PRESERVE_
	// METRICS_ON_UPDATE=true can flip this on globally for rollout/rollback.
	PreserveMetrics    bool            `json:"preserve_metrics,omitempty"`
}

// AuthEntry is passed to the store for auth_registry insertion.
type AuthEntry struct {
	AgentID        string
	CredentialHash string
}

// ReviewACLEntry is passed to the store for review_acl insertion.
type ReviewACLEntry struct {
	ReviewerID string
}

// instancePolicyParsed is used internally to check human_review_required.
type instancePolicyParsed struct {
	HumanReviewRequired bool `json:"human_review_required"`
}

// reviewPolicyParsed is used internally to extract allowed_reviewers.
type reviewPolicyParsed struct {
	AllowedReviewers []string `json:"allowed_reviewers"`
}

// --- Service ---

// AdminService handles definition asset registration with validation.
type AdminService struct {
	store AdminStore
}

// NewAdminService creates a service backed by the given store.
func NewAdminService(store AdminStore) *AdminService {
	return &AdminService{store: store}
}

// RegisterSkill validates and persists a new SkillSpec.
func (s *AdminService) RegisterSkill(ctx context.Context, req RegisterSkillReq) error {
	if req.SkillSpecID == "" {
		return validationErr("skill_spec_id", "required")
	}
	if req.SkillKey == "" {
		return validationErr("skill_key", "required")
	}
	if req.Version < 1 {
		return validationErr("version", "must be >= 1")
	}
	if req.Name == "" {
		return validationErr("name", "required")
	}

	if req.SupersedesID != "" {
		if err := s.store.SkillExists(ctx, req.SupersedesID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return validationErr("supersedes_id", fmt.Sprintf("skill %q not found", req.SupersedesID))
			}
			return err
		}
	}

	return s.store.CreateSkill(ctx, req)
}

// RegisterCell validates skill references and persists a new CellSpec.
func (s *AdminService) RegisterCell(ctx context.Context, req RegisterCellReq) error {
	if req.CellSpecID == "" {
		return validationErr("cell_spec_id", "required")
	}
	if req.CellKey == "" {
		return validationErr("cell_key", "required")
	}
	if req.Version < 1 {
		return validationErr("version", "must be >= 1")
	}
	if req.Goal == "" {
		return validationErr("goal", "required")
	}

	// Reference integrity: all skill_refs must exist.
	for _, sid := range req.SkillRefs {
		if err := s.store.SkillExists(ctx, sid); err != nil {
			if errors.Is(err, ErrNotFound) {
				return validationErr("skill_refs", fmt.Sprintf("skill %q not found", sid))
			}
			return err
		}
	}

	if req.SupersedesID != "" {
		if err := s.store.CellExists(ctx, req.SupersedesID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return validationErr("supersedes_id", fmt.Sprintf("cell %q not found", req.SupersedesID))
			}
			return err
		}
	}

	return s.store.CreateCell(ctx, req)
}

// RegisterNodeTemplate validates cell references and persists a new NodeTemplate.
func (s *AdminService) RegisterNodeTemplate(ctx context.Context, req RegisterNodeTemplateReq) error {
	if req.NodeTemplateID == "" {
		return validationErr("node_template_id", "required")
	}
	if req.NodeKey == "" {
		return validationErr("node_key", "required")
	}
	if req.Version < 1 {
		return validationErr("version", "must be >= 1")
	}
	if req.Name == "" {
		return validationErr("name", "required")
	}

	switch req.NodeType {
	case "production", "validation", "alignment":
	default:
		return validationErr("node_type", fmt.Sprintf("must be production|validation|alignment, got %q", req.NodeType))
	}

	if req.MainCellID == "" {
		return validationErr("main_cell_id", "required")
	}
	if err := s.store.CellExists(ctx, req.MainCellID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return validationErr("main_cell_id", fmt.Sprintf("cell %q not found", req.MainCellID))
		}
		return err
	}

	if req.FallbackCellID != "" {
		if err := s.store.CellExists(ctx, req.FallbackCellID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return validationErr("fallback_cell_id", fmt.Sprintf("cell %q not found", req.FallbackCellID))
			}
			return err
		}
	}

	if req.SupersedesID != "" {
		if err := s.store.NodeTemplateExists(ctx, req.SupersedesID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return validationErr("supersedes_id", fmt.Sprintf("node template %q not found", req.SupersedesID))
			}
			return err
		}
	}

	return s.store.CreateNodeTemplate(ctx, req)
}

// RegisterWorkflow validates step structure + node references and persists a new WorkflowTemplate.
func (s *AdminService) RegisterWorkflow(ctx context.Context, req RegisterWorkflowReq) error {
	if req.WorkflowTemplateID == "" {
		return validationErr("workflow_template_id", "required")
	}
	if req.WorkflowKey == "" {
		return validationErr("workflow_key", "required")
	}
	if req.Version < 1 {
		return validationErr("version", "must be >= 1")
	}
	if req.Name == "" {
		return validationErr("name", "required")
	}

	if len(req.Steps) == 0 {
		return validationErr("steps", "must have at least one step")
	}

	// Structural validation: exactly 1 is_final at the highest position.
	finalCount := 0
	maxPos := -1
	finalPos := -1
	positions := make(map[int]bool)
	for _, step := range req.Steps {
		if positions[step.Position] {
			return validationErr("steps", fmt.Sprintf("duplicate position %d", step.Position))
		}
		positions[step.Position] = true
		if step.IsFinal {
			finalCount++
			finalPos = step.Position
		}
		if step.Position > maxPos {
			maxPos = step.Position
		}
	}

	if finalCount != 1 {
		return validationErr("steps", fmt.Sprintf("exactly 1 is_final required, got %d", finalCount))
	}
	if finalPos != maxPos {
		return validationErr("steps", "is_final step must be at the highest position")
	}

	// Positions must be sequential.
	sorted := make([]int, 0, len(positions))
	for p := range positions {
		sorted = append(sorted, p)
	}
	sort.Ints(sorted)
	for i := 1; i < len(sorted); i++ {
		if sorted[i] != sorted[i-1]+1 {
			return validationErr("steps", "positions must be sequential")
		}
	}

	// Reference integrity: all node_template_ids must exist.
	for _, step := range req.Steps {
		if step.NodeTemplateID == "" {
			return validationErr("steps", fmt.Sprintf("step at position %d: node_template_id required", step.Position))
		}
		if err := s.store.NodeTemplateExists(ctx, step.NodeTemplateID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return validationErr("steps", fmt.Sprintf("node template %q not found", step.NodeTemplateID))
			}
			return err
		}
	}

	if req.SupersedesID != "" {
		if err := s.store.WorkflowExists(ctx, req.SupersedesID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return validationErr("supersedes_id", fmt.Sprintf("workflow %q not found", req.SupersedesID))
			}
			return err
		}
	}

	return s.store.CreateWorkflow(ctx, req)
}

// RegisterRoom validates references, policies, and creates room + auth + ACL atomically.
func (s *AdminService) RegisterRoom(ctx context.Context, req RegisterRoomReq) error {
	if req.RoomDefinitionID == "" {
		return validationErr("room_definition_id", "required")
	}
	if req.RoomKey == "" {
		return validationErr("room_key", "required")
	}
	if req.Version < 1 {
		return validationErr("version", "must be >= 1")
	}
	if len(req.AcceptedTaskTypes) == 0 {
		return validationErr("accepted_task_types", "must have at least one entry")
	}

	// D32 fix #2: discussion rooms don't run workflows — their seats are the
	// participation model. Detect via accepted_task_types and accept empty
	// workflow_paths in that case.
	isDiscussion := false
	for _, t := range req.AcceptedTaskTypes {
		if t == "discussion" {
			isDiscussion = true
			break
		}
	}

	// Parse and validate workflow_paths references.
	var pathRefs []WorkflowPathRef
	if len(req.WorkflowPaths) == 0 {
		if isDiscussion {
			// Coerce null/omitted to `[]` so downstream insert is valid JSON.
			req.WorkflowPaths = json.RawMessage(`[]`)
		} else {
			return validationErr("workflow_paths", "required (discussion rooms with accepted_task_types=[\"discussion\"] may omit)")
		}
	} else if err := json.Unmarshal(req.WorkflowPaths, &pathRefs); err != nil {
		return validationErr("workflow_paths", "must be an array of objects with workflow_template_id")
	}
	if !isDiscussion && len(pathRefs) == 0 {
		return validationErr("workflow_paths", "must have at least one workflow path")
	}
	for _, ref := range pathRefs {
		if ref.WorkflowTemplateID == "" {
			return validationErr("workflow_paths", "each entry must have a workflow_template_id")
		}
		if err := s.store.WorkflowExists(ctx, ref.WorkflowTemplateID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return validationErr("workflow_paths", fmt.Sprintf("workflow %q not found", ref.WorkflowTemplateID))
			}
			return err
		}
	}

	// Parse instance_policy to check human_review_required.
	var instPolicy instancePolicyParsed
	if len(req.InstancePolicy) > 0 {
		if err := json.Unmarshal(req.InstancePolicy, &instPolicy); err != nil {
			return validationErr("instance_policy", "invalid format")
		}
	}

	// Parse review_policy.
	var reviewPolicy *reviewPolicyParsed
	if len(req.ReviewPolicy) > 0 {
		reviewPolicy = &reviewPolicyParsed{}
		if err := json.Unmarshal(req.ReviewPolicy, reviewPolicy); err != nil {
			return validationErr("review_policy", "invalid format")
		}
	}

	// human_review_required=true requires allowed_reviewers.
	if instPolicy.HumanReviewRequired {
		if reviewPolicy == nil || len(reviewPolicy.AllowedReviewers) == 0 {
			return validationErr("review_policy", "allowed_reviewers required when human_review_required=true")
		}
	}

	// Build auth entries from authorized_agents.
	var auth []AuthEntry
	for _, a := range req.AuthorizedAgents {
		if a.AgentID == "" || a.CredentialHash == "" {
			return validationErr("authorized_agents", "agent_id and credential_hash required")
		}
		auth = append(auth, AuthEntry{
			AgentID:        a.AgentID,
			CredentialHash: a.CredentialHash,
		})
	}

	// Build review ACL entries from review_policy.allowed_reviewers.
	var acl []ReviewACLEntry
	if reviewPolicy != nil {
		for _, r := range reviewPolicy.AllowedReviewers {
			acl = append(acl, ReviewACLEntry{ReviewerID: r})
		}
	}

	if req.SupersedesID != "" {
		if err := s.store.RoomExists(ctx, req.SupersedesID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return validationErr("supersedes_id", fmt.Sprintf("room %q not found", req.SupersedesID))
			}
			return err
		}
	}

	return s.store.RegisterRoom(ctx, req, auth, acl)
}

// UpdateRoom updates mutable fields of an existing room definition.
func (s *AdminService) UpdateRoom(ctx context.Context, req UpdateRoomParams) error {
	if req.RoomDefinitionID == "" {
		return validationErr("room_definition_id", "required")
	}
	if err := s.store.RoomExists(ctx, req.RoomDefinitionID); err != nil {
		return err
	}
	// Validate workflow references if workflow_paths is being updated.
	if len(req.WorkflowPaths) > 0 {
		var pathRefs []WorkflowPathRef
		if err := json.Unmarshal(req.WorkflowPaths, &pathRefs); err != nil {
			return validationErr("workflow_paths", "invalid format")
		}
		for _, ref := range pathRefs {
			if err := s.store.WorkflowExists(ctx, ref.WorkflowTemplateID); err != nil {
				if errors.Is(err, ErrNotFound) {
					return validationErr("workflow_paths", fmt.Sprintf("workflow %q not found", ref.WorkflowTemplateID))
				}
				return err
			}
		}
	}
	return s.store.UpdateRoom(ctx, req)
}

// --- Task lifecycle ---

type CreateTaskReq struct {
	TaskID           string          `json:"task_id"`
	TaskType         string          `json:"task_type"`
	RequesterID      string          `json:"requester_id"`
	IdempotencyKey   string          `json:"idempotency_key"`
	IntentHint       string          `json:"intent_hint,omitempty"`
	InputPayload     json.RawMessage `json:"input_payload"`
	RequestedRoomKey string          `json:"requested_room_key,omitempty"`

	// Executor routing: "claude-code" | "codex" | "gemini" | "human" | "any" | "" (=any).
	// ExecutorMode: "preferred" (soft — foreign agents can claim after grace) or
	// "required" (hard — enterRoom rejects mismatched agents with 412).
	// Both optional; blank means "any agent, soft" (back-compat default).
	Executor     string `json:"executor,omitempty"`
	ExecutorMode string `json:"executor_mode,omitempty"`

	// Dispatch strategy: "poll" (worker pulls) or "invoke" (Matrix pushes).
	// Blank == "poll" for back-compat. "invoke" is a reservation — the push
	// runtime lands in a follow-up PR.
	Dispatch string `json:"dispatch,omitempty"`
}

// KnownExecutors is the set of recognised routing targets. Unknown values
// are rejected at create-task. Adding new values requires no migration.
var KnownExecutors = map[string]bool{
	"":            true, // unset
	"any":         true,
	"claude-code": true,
	"codex":       true,
	"gemini":      true,
	"human":       true,
}

// KnownExecutorModes: preferred (soft) or required (hard). Blank == preferred.
var KnownExecutorModes = map[string]bool{
	"":          true,
	"preferred": true,
	"required":  true,
}

// KnownDispatchStrategies: "poll" (worker pulls) or "invoke" (Matrix pushes).
var KnownDispatchStrategies = map[string]bool{
	"":       true,
	"poll":   true,
	"invoke": true,
}

type CreateTaskResp struct {
	TaskID string `json:"task_id"`
	Status string `json:"status"`
}

type AcceptTaskReq struct {
	TaskID           string `json:"task_id"`
	RoomDefinitionID string `json:"room_definition_id"`
}

type AcceptTaskResp struct {
	TaskID string `json:"task_id"`
	Status string `json:"status"`
}

type TaskSummary struct {
	TaskID                  string          `json:"task_id"`
	TaskType                string          `json:"task_type"`
	Status                  string          `json:"status"`
	IdempotencyKey          string          `json:"idempotency_key,omitempty"`
	RequesterID             string          `json:"-"` // internal: populated by GetTaskByIdempotencyKey
	IntentHint              string          `json:"-"` // internal: populated by GetTaskByIdempotencyKey
	RequestedRoomKey        string          `json:"-"` // internal: populated by GetTaskByIdempotencyKey
	InputPayload            json.RawMessage `json:"-"` // internal: populated by GetTaskByIdempotencyKey
	MatchedRoomDefinitionID string          `json:"matched_room_definition_id,omitempty"`
	Executor                string          `json:"executor,omitempty"`
	ExecutorMode            string          `json:"executor_mode,omitempty"`
}

func (s *AdminService) CreateTask(ctx context.Context, req CreateTaskReq) (*CreateTaskResp, error) {
	if req.TaskID == "" {
		return nil, validationErr("task_id", "required")
	}
	if req.TaskType == "" {
		return nil, validationErr("task_type", "required")
	}
	if req.RequesterID == "" {
		return nil, validationErr("requester_id", "required")
	}
	if req.IdempotencyKey == "" {
		return nil, validationErr("idempotency_key", "required")
	}
	if len(req.InputPayload) == 0 {
		return nil, validationErr("input_payload", "required")
	}

	// input_payload must be a JSON object, not array/string/number/null.
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(req.InputPayload, &obj); err != nil || obj == nil {
		return nil, validationErr("input_payload", "must be a JSON object")
	}

	if !KnownExecutors[req.Executor] {
		return nil, validationErr("executor", "must be one of: claude-code, codex, gemini, human, any")
	}
	if !KnownExecutorModes[req.ExecutorMode] {
		return nil, validationErr("executor_mode", "must be preferred or required")
	}
	// executor_mode only meaningful when executor is pinned.
	if req.ExecutorMode != "" && (req.Executor == "" || req.Executor == "any") {
		return nil, validationErr("executor_mode", "requires a specific executor")
	}
	if !KnownDispatchStrategies[req.Dispatch] {
		return nil, validationErr("dispatch", "must be poll or invoke")
	}

	err := s.store.CreateTask(ctx, req)
	if errors.Is(err, ErrTaskIDConflict) {
		return nil, ErrConflict
	}
	if errors.Is(err, ErrAlreadyExists) {
		// Idempotency key already used — verify full request body matches.
		existing, lookupErr := s.store.GetTaskByIdempotencyKey(ctx, req.IdempotencyKey)
		if lookupErr != nil {
			return nil, lookupErr
		}
		if !requestEqual(req, existing) {
			return nil, ErrPayloadMismatch
		}
		return &CreateTaskResp{TaskID: existing.TaskID, Status: existing.Status}, nil
	}
	if err != nil {
		return nil, err
	}
	return &CreateTaskResp{TaskID: req.TaskID, Status: "created"}, nil
}

// requestEqual compares all semantically meaningful fields of a CreateTaskReq
// against the stored task to enforce the full idempotency contract:
// same key + same body → replay, same key + different body → conflict.
func requestEqual(req CreateTaskReq, existing *TaskSummary) bool {
	if req.TaskType != existing.TaskType {
		return false
	}
	if req.RequesterID != existing.RequesterID {
		return false
	}
	if req.IntentHint != existing.IntentHint {
		return false
	}
	if req.RequestedRoomKey != existing.RequestedRoomKey {
		return false
	}
	return jsonEqual(req.InputPayload, existing.InputPayload)
}

// jsonEqual compares two JSON values by canonical form.
func jsonEqual(a, b json.RawMessage) bool {
	var va, vb interface{}
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	ca, err1 := json.Marshal(va)
	cb, err2 := json.Marshal(vb)
	if err1 != nil || err2 != nil {
		return false
	}
	return string(ca) == string(cb)
}

func (s *AdminService) AcceptTask(ctx context.Context, req AcceptTaskReq) (*AcceptTaskResp, error) {
	if req.TaskID == "" {
		return nil, validationErr("task_id", "required")
	}
	if req.RoomDefinitionID == "" {
		return nil, validationErr("room_definition_id", "required")
	}

	// Read task for T1 guard (task_type check). The authoritative status
	// check happens inside store.AcceptTask under SELECT ... FOR UPDATE.
	task, err := s.store.GetTask(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}

	// T1 guard: task_type must be in room's accepted_task_types.
	accepted, err := s.store.GetRoomAcceptedTaskTypes(ctx, req.RoomDefinitionID)
	if err != nil {
		return nil, err
	}
	found := false
	for _, tt := range accepted {
		if tt == task.TaskType {
			found = true
			break
		}
	}
	if !found {
		return nil, validationErr("task_type", fmt.Sprintf("%q not in room's accepted_task_types", task.TaskType))
	}

	// AcceptTask checks status == "created" inside a transaction with row lock.
	if err := s.store.AcceptTask(ctx, req.TaskID, req.RoomDefinitionID); err != nil {
		return nil, err
	}
	return &AcceptTaskResp{TaskID: req.TaskID, Status: "accepted"}, nil
}

// ResetTask resets a failed/in_progress task back to accepted.
// --- Query types ---

type RoomSummary struct {
	RoomDefinitionID  string   `json:"room_definition_id"`
	RoomKey           string   `json:"room_key"`
	Version           int      `json:"version"`
	Status            string   `json:"status"`
	AcceptedTaskTypes []string `json:"accepted_task_types"`
	RegisteredAt      string   `json:"registered_at"`
}

type TaskListItem struct {
	TaskID                  string `json:"task_id"`
	TaskType                string `json:"task_type"`
	Status                  string `json:"status"`
	RequestedRoomKey        string `json:"requested_room_key,omitempty"`
	MatchedRoomDefinitionID string `json:"matched_room_definition_id,omitempty"`
	Executor                string `json:"executor,omitempty"`
	ExecutorMode            string `json:"executor_mode,omitempty"`
	CreatedAt               string `json:"created_at"`
	UpdatedAt               string `json:"updated_at"`
}

type TaskInstanceItem struct {
	InstanceID  string `json:"instance_id"`
	Status      string `json:"status"`
	CurrentNode string `json:"current_node"`
	RetryCount  int    `json:"retry_count"`
	CreatedAt   string `json:"created_at"`
}

// TaskArtifactItem is the D29 P4 read-side projection: every artifact emitted
// for a task, with its full audit_meta so a remote caller can reconstruct the
// engineering trail without a second round-trip.
type TaskArtifactItem struct {
	ArtifactID       string          `json:"artifact_id"`
	InstanceID       string          `json:"instance_id"`
	NodeID           string          `json:"node_id"`
	ArtifactType     string          `json:"artifact_type"`
	Revision         int             `json:"revision"`
	ContentHash      string          `json:"content_hash"`
	CreatedByAgentID string          `json:"created_by_agent_id,omitempty"`
	AuditMeta        json.RawMessage `json:"audit_meta,omitempty"`
	CreatedAt        string          `json:"created_at"`
}

type TaskDetail struct {
	TaskID                  string             `json:"task_id"`
	TaskType                string             `json:"task_type"`
	Status                  string             `json:"status"`
	RequesterID             string             `json:"requester_id"`
	RequestedRoomKey        string             `json:"requested_room_key,omitempty"`
	MatchedRoomDefinitionID string             `json:"matched_room_definition_id,omitempty"`
	Executor                string             `json:"executor,omitempty"`
	ExecutorMode            string             `json:"executor_mode,omitempty"`
	CreatedAt               string             `json:"created_at"`
	UpdatedAt               string             `json:"updated_at"`
	Instances               []TaskInstanceItem `json:"instances"`
	Artifacts               []TaskArtifactItem `json:"artifacts"`
	Warnings                []string           `json:"warnings,omitempty"`
}

// --- Query methods ---

func (s *AdminService) ListRooms(ctx context.Context, limit, offset int) ([]RoomSummary, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return s.store.ListRooms(ctx, limit, offset)
}

var validTaskStatuses = map[string]bool{
	"created": true, "accepted": true, "assigned": true, "in_progress": true,
	"pending_review": true, "approved": true, "rejected": true, "closed": true, "failed": true,
}

func (s *AdminService) ListTasks(ctx context.Context, status string, limit, offset int) ([]TaskListItem, error) {
	if status != "" && !validTaskStatuses[status] {
		return nil, validationErr("status", fmt.Sprintf("invalid status %q", status))
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return s.store.ListTasks(ctx, status, limit, offset)
}

// ListTasksByExecutor is the worker-facing poll endpoint. Returns tasks whose
// executor matches `executor`, plus unpinned tasks (executor NULL or "any").
// Oldest first, so workers pick up FIFO. Status filter optional.
func (s *AdminService) ListTasksByExecutor(ctx context.Context, executor, status string, limit, offset int) ([]TaskListItem, error) {
	if executor == "" {
		return nil, validationErr("executor", "required")
	}
	if !KnownExecutors[executor] {
		return nil, validationErr("executor", "unknown value")
	}
	if status != "" && !validTaskStatuses[status] {
		return nil, validationErr("status", fmt.Sprintf("invalid status %q", status))
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return s.store.ListTasksByExecutor(ctx, executor, status, limit, offset)
}

func (s *AdminService) GetTaskDetail(ctx context.Context, taskID string) (*TaskDetail, error) {
	if taskID == "" {
		return nil, validationErr("task_id", "required")
	}
	return s.store.GetTaskDetail(ctx, taskID)
}

func (s *AdminService) ResetTask(ctx context.Context, req ResetTaskReq) (*ResetTaskResp, error) {
	if req.TaskID == "" {
		return nil, validationErr("task_id", "required")
	}
	if req.OperatorID == "" {
		return nil, validationErr("operator_id", "required")
	}

	result, err := s.store.ResetTask(ctx, ResetTaskParams{
		TaskID:     req.TaskID,
		OperatorID: req.OperatorID,
		Reason:     req.Reason,
	})
	if err != nil {
		return nil, err
	}

	return &ResetTaskResp{
		TaskID:           req.TaskID,
		PreviousStatus:   result.PreviousStatus,
		NewStatus:        "accepted",
		InstancesCleaned: result.InstancesCleaned,
		SeatsReleased:    result.SeatsReleased,
	}, nil
}
