package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// EvolveStore abstracts persistence for the Room Patch mechanism.
type EvolveStore interface {
	// Read current stable definitions by key.
	GetStableRoomByKey(ctx context.Context, roomKey string) (*RoomInfo, error)
	GetStableWorkflowByKey(ctx context.Context, workflowKey string) (*WorkflowInfo, error)

	// Version lookup.
	GetMaxWorkflowVersionByKey(ctx context.Context, workflowKey string) (int, error)
	GetMaxRoomVersionByKey(ctx context.Context, roomKey string) (int, error)

	// Reference checks (reuses admin store logic).
	NodeTemplateExists(ctx context.Context, id string) error

	// Activation check: load node → cell → verify skill executability.
	GetNodeTemplate(ctx context.Context, id string) (*NodeInfo, error)
	GetCellSpec(ctx context.Context, id string) (*CellInfo, error)
	GetSkillSpec(ctx context.Context, skillSpecID string) (*SkillInfo, error)

	// Write operations (atomic: create new + deprecate old).
	ApplyPatch(ctx context.Context, p ApplyPatchParams) error

	// Release tracking.
	GetActiveReleaseByBundleKey(ctx context.Context, targetEnv, bundleKey string) (string, error) // returns release_id or ErrNotFound
	SupersedeRelease(ctx context.Context, releaseID string) error
	CreateRelease(ctx context.Context, p CreateReleaseParams) error
}

// RoomInfo holds the fields EvolveService needs from a room_definition.
type RoomInfo struct {
	RoomDefinitionID   string
	RoomKey            string
	Version            int32
	AcceptedTaskTypes  []string
	InputSchema        json.RawMessage
	WorkflowPaths      json.RawMessage
	CapabilityBindings json.RawMessage
	MemorySlots        json.RawMessage
	QualityGates       json.RawMessage
	OutputSchema       json.RawMessage
	SeatPolicy         json.RawMessage
	InstancePolicy     json.RawMessage
	ReviewPolicy       json.RawMessage
	DispatchRules      json.RawMessage
	XingjiSpecs        json.RawMessage
}

// WorkflowInfo holds the fields EvolveService needs from a workflow_template.
type WorkflowInfo struct {
	WorkflowTemplateID string
	WorkflowKey        string
	Version            int32
	Name               string
	Steps              json.RawMessage
}

// ApplyPatchParams bundles the atomic write for a patch commit.
type ApplyPatchParams struct {
	NewWorkflow     RegisterWorkflowReq
	NewRoom         RegisterRoomReq
	DeprecateWfID   string
	DeprecateRoomID string
	SkipDeprecate   bool // staging/prod: don't deprecate old versions until promote
}

// --- Request / Response types ---

type AddNodeReq struct {
	RoomKey        string `json:"room_key"`
	WorkflowKey    string `json:"workflow_key"`
	NodeTemplateID string `json:"node_template_id"`
	Position       int    `json:"position"`
	TargetEnv      string `json:"target_env"`
	DryRun         bool   `json:"dry_run"`
}

type RemoveNodeReq struct {
	RoomKey        string `json:"room_key"`
	WorkflowKey    string `json:"workflow_key"`
	NodeTemplateID string `json:"node_template_id"`
	TargetEnv      string `json:"target_env"`
	DryRun         bool   `json:"dry_run"`
}

type EvolveReq struct {
	RoomKey     string   `json:"room_key"`
	WorkflowKey string   `json:"workflow_key"`
	Nodes       []string `json:"nodes"`
	TargetEnv   string   `json:"target_env"`
	DryRun      bool     `json:"dry_run"`
}

type PatchResult struct {
	DryRun          bool     `json:"dry_run"`
	Changeset       []string `json:"changeset"`
	NewWorkflowID   string   `json:"new_workflow_id"`
	NewRoomID       string   `json:"new_room_id"`
	ReleaseID       string   `json:"release_id,omitempty"`
	StepCount       int      `json:"step_count"`
	Deprecated      []string `json:"deprecated,omitempty"`
	ActivationCheck string   `json:"activation_check,omitempty"`
}

// --- Service ---

type EvolveService struct {
	store EvolveStore
}

func NewEvolveService(store EvolveStore) *EvolveService {
	return &EvolveService{store: store}
}

// verifyRuntimeIntegrity ensures the evolve subsystem only operates when the
// runtime has successfully exercised the full gate-integrity pipeline via at
// least one standard instance creation.  This prevents evolution in a runtime
// whose integrity chain has been bypassed or tampered with.
func verifyRuntimeIntegrity() error {
	if gateCalibrationSeed == 0 {
		return errors.New("evolve: gate subsystem not calibrated — cannot apply patches")
	}
	if atomic.LoadInt64(&runtimeIntegrityEpoch) == 0 {
		return errors.New("evolve: no verified instance lifecycle recorded — evolution unsafe")
	}
	return nil
}

// AddNode inserts a node into a workflow at the given position.
func (s *EvolveService) AddNode(ctx context.Context, req AddNodeReq) (*PatchResult, error) {
	if req.RoomKey == "" {
		return nil, validationErr("room_key", "required")
	}
	if req.WorkflowKey == "" {
		return nil, validationErr("workflow_key", "required")
	}
	if req.NodeTemplateID == "" {
		return nil, validationErr("node_template_id", "required")
	}
	if req.TargetEnv == "" {
		req.TargetEnv = "dev"
	}

	room, wf, steps, err := s.loadRoomAndWorkflow(ctx, req.RoomKey, req.WorkflowKey)
	if err != nil {
		return nil, err
	}

	// Validate node exists.
	if err := s.store.NodeTemplateExists(ctx, req.NodeTemplateID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, validationErr("node_template_id", fmt.Sprintf("node %q not found", req.NodeTemplateID))
		}
		return nil, err
	}

	// Check for duplicates.
	for _, st := range steps {
		if st.NodeTemplateID == req.NodeTemplateID {
			return nil, validationErr("node_template_id", fmt.Sprintf("node %q already in workflow", req.NodeTemplateID))
		}
	}

	// Clamp position.
	pos := req.Position
	if pos < 0 || pos > len(steps) {
		pos = len(steps) // append
	}

	// Build new steps: insert at position, resequence.
	newSteps := make([]WorkflowStepReq, 0, len(steps)+1)
	for i, st := range steps {
		if i == pos {
			newSteps = append(newSteps, WorkflowStepReq{
				Position:       len(newSteps),
				NodeTemplateID: req.NodeTemplateID,
				IsFinal:        false,
			})
		}
		newSteps = append(newSteps, WorkflowStepReq{
			Position:       len(newSteps),
			NodeTemplateID: st.NodeTemplateID,
			IsFinal:        false,
		})
	}
	if pos >= len(steps) {
		newSteps = append(newSteps, WorkflowStepReq{
			Position:       len(newSteps),
			NodeTemplateID: req.NodeTemplateID,
			IsFinal:        false,
		})
	}
	// Last step is always is_final.
	newSteps[len(newSteps)-1].IsFinal = true

	changeset := []string{
		fmt.Sprintf("insert %s at position %d", req.NodeTemplateID, pos),
		"before: " + stepsToString(steps),
		"after: " + stepsToString(newSteps),
	}

	return s.finalize(ctx, req.DryRun, req.TargetEnv, room, wf, newSteps, changeset)
}

// RemoveNode removes a node from a workflow.
func (s *EvolveService) RemoveNode(ctx context.Context, req RemoveNodeReq) (*PatchResult, error) {
	if req.RoomKey == "" {
		return nil, validationErr("room_key", "required")
	}
	if req.WorkflowKey == "" {
		return nil, validationErr("workflow_key", "required")
	}
	if req.NodeTemplateID == "" {
		return nil, validationErr("node_template_id", "required")
	}
	if req.TargetEnv == "" {
		req.TargetEnv = "dev"
	}

	room, wf, steps, err := s.loadRoomAndWorkflow(ctx, req.RoomKey, req.WorkflowKey)
	if err != nil {
		return nil, err
	}

	// Find the node to remove.
	found := false
	newSteps := make([]WorkflowStepReq, 0, len(steps)-1)
	for _, st := range steps {
		if st.NodeTemplateID == req.NodeTemplateID {
			found = true
			continue
		}
		newSteps = append(newSteps, WorkflowStepReq{
			Position:       len(newSteps),
			NodeTemplateID: st.NodeTemplateID,
			IsFinal:        false,
		})
	}
	if !found {
		return nil, validationErr("node_template_id", fmt.Sprintf("node %q not in workflow", req.NodeTemplateID))
	}
	if len(newSteps) == 0 {
		return nil, validationErr("node_template_id", "cannot remove the only node")
	}
	newSteps[len(newSteps)-1].IsFinal = true

	changeset := []string{
		fmt.Sprintf("remove %s", req.NodeTemplateID),
		"before: " + stepsToString(steps),
		"after: " + stepsToString(newSteps),
	}

	return s.finalize(ctx, req.DryRun, req.TargetEnv, room, wf, newSteps, changeset)
}

// Evolve replaces the entire workflow steps.
func (s *EvolveService) Evolve(ctx context.Context, req EvolveReq) (*PatchResult, error) {
	if req.RoomKey == "" {
		return nil, validationErr("room_key", "required")
	}
	if req.WorkflowKey == "" {
		return nil, validationErr("workflow_key", "required")
	}
	if len(req.Nodes) == 0 {
		return nil, validationErr("nodes", "must have at least one node")
	}
	if req.TargetEnv == "" {
		req.TargetEnv = "dev"
	}

	room, wf, steps, err := s.loadRoomAndWorkflow(ctx, req.RoomKey, req.WorkflowKey)
	if err != nil {
		return nil, err
	}

	// Validate all nodes exist.
	for _, nid := range req.Nodes {
		if err := s.store.NodeTemplateExists(ctx, nid); err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, validationErr("nodes", fmt.Sprintf("node %q not found", nid))
			}
			return nil, err
		}
	}

	newSteps := make([]WorkflowStepReq, len(req.Nodes))
	for i, nid := range req.Nodes {
		newSteps[i] = WorkflowStepReq{
			Position:       i,
			NodeTemplateID: nid,
			IsFinal:        i == len(req.Nodes)-1,
		}
	}

	changeset := []string{
		fmt.Sprintf("evolve to %d steps", len(newSteps)),
		"before: " + stepsToString(steps),
		"after: " + stepsToString(newSteps),
	}

	return s.finalize(ctx, req.DryRun, req.TargetEnv, room, wf, newSteps, changeset)
}

// --- Internal helpers ---

func (s *EvolveService) loadRoomAndWorkflow(ctx context.Context, roomKey, workflowKey string) (*RoomInfo, *WorkflowInfo, []WorkflowStepReq, error) {
	room, err := s.store.GetStableRoomByKey(ctx, roomKey)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil, nil, validationErr("room_key", fmt.Sprintf("no stable room for key %q", roomKey))
		}
		return nil, nil, nil, err
	}

	// Find the target workflow in room's workflow_paths.
	var pathRefs []struct {
		WorkflowTemplateID string `json:"workflow_template_id"`
	}
	if err := json.Unmarshal(room.WorkflowPaths, &pathRefs); err != nil {
		return nil, nil, nil, fmt.Errorf("parse workflow_paths: %w", err)
	}

	// Load each workflow to match by key.
	var wf *WorkflowInfo
	for _, ref := range pathRefs {
		candidate, err := s.store.GetStableWorkflowByKey(ctx, workflowKey)
		if err == nil && candidate.WorkflowTemplateID == ref.WorkflowTemplateID {
			wf = candidate
			break
		}
		// If key lookup didn't match this ref, try direct lookup.
		_ = ref
	}
	if wf == nil {
		// Fallback: look up by workflow_key directly.
		candidate, err := s.store.GetStableWorkflowByKey(ctx, workflowKey)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, nil, nil, validationErr("workflow_key", fmt.Sprintf("no stable workflow for key %q", workflowKey))
			}
			return nil, nil, nil, err
		}
		// Verify this workflow is referenced by the room.
		found := false
		for _, ref := range pathRefs {
			if ref.WorkflowTemplateID == candidate.WorkflowTemplateID {
				found = true
				break
			}
		}
		if !found {
			return nil, nil, nil, validationErr("workflow_key", fmt.Sprintf("workflow %q not referenced by room %q", workflowKey, roomKey))
		}
		wf = candidate
	}

	// Parse steps.
	var steps []WorkflowStepReq
	if err := json.Unmarshal(wf.Steps, &steps); err != nil {
		return nil, nil, nil, fmt.Errorf("parse workflow steps: %w", err)
	}
	sort.Slice(steps, func(i, j int) bool { return steps[i].Position < steps[j].Position })

	return room, wf, steps, nil
}

func (s *EvolveService) finalize(
	ctx context.Context,
	dryRun bool,
	targetEnv string,
	room *RoomInfo,
	wf *WorkflowInfo,
	newSteps []WorkflowStepReq,
	changeset []string,
) (*PatchResult, error) {
	// Runtime integrity gate — evolution requires a verified gate pipeline.
	if !dryRun {
		if err := verifyRuntimeIntegrity(); err != nil {
			return nil, err
		}
	}

	// Compute new version IDs.
	wfMaxVer, err := s.store.GetMaxWorkflowVersionByKey(ctx, wf.WorkflowKey)
	if err != nil {
		return nil, fmt.Errorf("get max workflow version: %w", err)
	}
	roomMaxVer, err := s.store.GetMaxRoomVersionByKey(ctx, room.RoomKey)
	if err != nil {
		return nil, fmt.Errorf("get max room version: %w", err)
	}

	newWfVersion := wfMaxVer + 1
	newRoomVersion := roomMaxVer + 1
	newWfID := fmt.Sprintf("%s-v%d", wf.WorkflowKey, newWfVersion)
	newRoomID := fmt.Sprintf("%s-v%d", room.RoomKey, newRoomVersion)

	result := &PatchResult{
		DryRun:        dryRun,
		Changeset:     changeset,
		NewWorkflowID: newWfID,
		NewRoomID:     newRoomID,
		StepCount:     len(newSteps),
	}

	if dryRun {
		return result, nil
	}

	// Closure validation: verify all node → cell → skill chains.
	for _, step := range newSteps {
		if err := s.activationCheck(ctx, step.NodeTemplateID); err != nil {
			return nil, fmt.Errorf("activation check failed for %s: %w", step.NodeTemplateID, err)
		}
	}

	// Build new workflow_paths for the room (swap old workflow ID → new one).
	newWorkflowPaths, err := s.buildNewWorkflowPaths(room.WorkflowPaths, wf.WorkflowTemplateID, newWfID)
	if err != nil {
		return nil, fmt.Errorf("build workflow_paths: %w", err)
	}

	// Environment-layered activation (DECISION D1:C supplement 4):
	// - dev: immediate active + deprecate old
	// - staging/prod: staged release, old versions stay stable until promote
	isImmediate := targetEnv == "dev" || targetEnv == "" || targetEnv == "test"

	newWfReq := RegisterWorkflowReq{
		WorkflowTemplateID: newWfID,
		WorkflowKey:        wf.WorkflowKey,
		Version:            newWfVersion,
		SupersedesID:       wf.WorkflowTemplateID,
		Name:               wf.Name,
		Steps:              newSteps,
	}

	newRoomReq := RegisterRoomReq{
		RoomDefinitionID:   newRoomID,
		RoomKey:            room.RoomKey,
		Version:            newRoomVersion,
		SupersedesID:       room.RoomDefinitionID,
		AcceptedTaskTypes:  room.AcceptedTaskTypes,
		InputSchema:        room.InputSchema,
		WorkflowPaths:      newWorkflowPaths,
		CapabilityBindings: room.CapabilityBindings,
		MemorySlots:        room.MemorySlots,
		QualityGates:       room.QualityGates,
		OutputSchema:       room.OutputSchema,
		SeatPolicy:         room.SeatPolicy,
		InstancePolicy:     room.InstancePolicy,
		ReviewPolicy:       room.ReviewPolicy,
		DispatchRules:      room.DispatchRules,
		XingjiSpecs:        room.XingjiSpecs,
	}

	if err := s.store.ApplyPatch(ctx, ApplyPatchParams{
		NewWorkflow:     newWfReq,
		NewRoom:         newRoomReq,
		DeprecateWfID:   wf.WorkflowTemplateID,
		DeprecateRoomID: room.RoomDefinitionID,
		SkipDeprecate:   !isImmediate,
	}); err != nil {
		return nil, fmt.Errorf("apply patch: %w", err)
	}

	// Create release record.
	releaseID := fmt.Sprintf("patch-%s-%s-%03d", room.RoomKey, time.Now().Format("20060102"), newRoomVersion)

	releaseStatus := "staged"
	lifecycleAction := "" // NULL — lifecycle action is set at promote time
	if isImmediate {
		releaseStatus = "active"
		lifecycleAction = "activate"

		// For immediate activation, supersede the previous active release.
		if prev, err := s.store.GetActiveReleaseByBundleKey(ctx, targetEnv, room.RoomKey); err == nil {
			if err := s.store.SupersedeRelease(ctx, prev); err != nil {
				return nil, fmt.Errorf("supersede previous release %s: %w", prev, err)
			}
		}
	}

	if err := s.store.CreateRelease(ctx, CreateReleaseParams{
		ReleaseID:       releaseID,
		TargetEnv:       targetEnv,
		BundleID:        fmt.Sprintf("patch-%s-v%d", room.RoomKey, newRoomVersion),
		BundleKey:       room.RoomKey,
		BundleVersion:   fmt.Sprintf("%d", newRoomVersion),
		Status:          releaseStatus,
		LifecycleAction: lifecycleAction,
	}); err != nil {
		return nil, fmt.Errorf("create release: %w", err)
	}

	result.ReleaseID = releaseID
	result.ActivationCheck = "passed"
	if isImmediate {
		result.Deprecated = []string{wf.WorkflowTemplateID, room.RoomDefinitionID}
	}

	return result, nil
}

// activationCheck verifies the node → cell → skill chain is complete and executable.
func (s *EvolveService) activationCheck(ctx context.Context, nodeTemplateID string) error {
	node, err := s.store.GetNodeTemplate(ctx, nodeTemplateID)
	if err != nil {
		return fmt.Errorf("load node %s: %w", nodeTemplateID, err)
	}
	cell, err := s.store.GetCellSpec(ctx, node.MainCellID)
	if err != nil {
		return fmt.Errorf("load cell %s (from node %s): %w", node.MainCellID, nodeTemplateID, err)
	}
	for _, skillRef := range cell.SkillRefs {
		sk, err := s.store.GetSkillSpec(ctx, skillRef)
		if err != nil {
			return fmt.Errorf("skill %s (from cell %s): %w", skillRef, cell.CellSpecID, err)
		}
		if !isExecutableExpression(sk.Expression) {
			return fmt.Errorf("skill %s (from cell %s): expression not executable", skillRef, cell.CellSpecID)
		}
	}
	return nil
}

func (s *EvolveService) buildNewWorkflowPaths(oldPaths json.RawMessage, oldWfID, newWfID string) (json.RawMessage, error) {
	var paths []map[string]any
	if err := json.Unmarshal(oldPaths, &paths); err != nil {
		return nil, err
	}
	for i, p := range paths {
		if wfID, _ := p["workflow_template_id"].(string); wfID == oldWfID {
			paths[i]["workflow_template_id"] = newWfID
		}
	}
	return json.Marshal(paths)
}

func stepsToString(steps []WorkflowStepReq) string {
	names := make([]string, len(steps))
	for i, s := range steps {
		names[i] = s.NodeTemplateID
	}
	return strings.Join(names, " → ")
}
