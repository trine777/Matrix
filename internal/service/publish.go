package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"gopkg.in/yaml.v3"
)

// PublishStore abstracts release ledger and registry read operations.
type PublishStore interface {
	// Release ledger
	CreateRelease(ctx context.Context, p CreateReleaseParams) error
	UpdateReleaseStatus(ctx context.Context, releaseID, status, failureReason string) error
	RecordPublishResult(ctx context.Context, p RecordPublishResultParams) error

	// Asset content reads for replay detection.
	// Returns ErrNotFound if the asset does not exist.
	GetSkillContent(ctx context.Context, id string) (RegisterSkillReq, error)
	GetCellContent(ctx context.Context, id string) (RegisterCellReq, error)
	GetNodeTemplateContent(ctx context.Context, id string) (RegisterNodeTemplateReq, error)
	GetWorkflowContent(ctx context.Context, id string) (RegisterWorkflowReq, error)
	GetRoomContent(ctx context.Context, id string) (RegisterRoomReq, error)
}

// CreateReleaseParams holds parameters for creating a release record.
type CreateReleaseParams struct {
	ReleaseID           string
	TargetEnv           string
	BundleID            string
	BundleKey           string
	BundleVersion       string
	Status              string
	LifecycleAction     string
	PublishProfile      string
	SupersedesReleaseID string
	RollbackOfReleaseID string
}

// RecordPublishResultParams holds parameters for recording a per-asset publish result.
type RecordPublishResultParams struct {
	PublishResultID string
	ReleaseID       string
	AssetType       string
	AssetID         string
	AssetKey        string
	AssetVersion    int
	Action          string // create, replay, skip, reject, supersede
	Result          string // created, replayed, skipped, failed
	Message         string
}

// BundleManifest represents the parsed manifest.yaml of a RoomBundle.
type BundleManifest struct {
	Bundle struct {
		BundleKey     string `json:"bundle_key"`
		BundleVersion string `json:"bundle_version"`
		BundleID      string `json:"bundle_id"`
	} `json:"bundle"`
	Assets struct {
		Skills    []string `json:"skills"`
		Cells     []string `json:"cells"`
		Nodes     []string `json:"nodes"`
		Workflows []string `json:"workflows"`
		Room      []string `json:"room"`
	} `json:"assets"`
	Publish struct {
		PublishProfile    string   `json:"publish_profile"`
		RegistrationOrder []string `json:"registration_order"`
	} `json:"publish"`
}

// bundleAsset is an asset loaded from a bundle directory.
type bundleAsset struct {
	assetType string // singular: skill, cell, node, workflow, room
	filePath  string
	raw       map[string]interface{}
}

// StagedPublishReq is the request to perform a staged publish.
type StagedPublishReq struct {
	BundleDir string
	TargetEnv string
	ReleaseID string
}

// StagedPublishResult is the result of a staged publish.
type StagedPublishResult struct {
	ReleaseID string        `json:"release_id"`
	Status    string        `json:"status"` // staged | failed
	Results   []AssetResult `json:"results"`
}

// AssetResult records the per-asset outcome of a staged publish.
type AssetResult struct {
	AssetType    string `json:"asset_type"`
	AssetID      string `json:"asset_id"`
	AssetKey     string `json:"asset_key"`
	AssetVersion int    `json:"asset_version"`
	Action       string `json:"action"` // create, replay, skip, reject, supersede
	Result       string `json:"result"` // created, replayed, skipped, failed
	Message      string `json:"message,omitempty"`
}

var defaultRegistrationOrder = []string{"skills", "cells", "nodes", "workflows", "room"}

// PublishService executes staged publishes of RoomBundles.
type PublishService struct {
	admin *AdminService
	store PublishStore
}

// NewPublishService creates a publish service backed by an AdminService and PublishStore.
func NewPublishService(admin *AdminService, store PublishStore) *PublishService {
	return &PublishService{admin: admin, store: store}
}

// StagedPublish reads a bundle directory and registers all assets in registration_order,
// recording per-asset results in the release ledger. On mid-failure, remaining assets
// are recorded as skipped.
func (s *PublishService) StagedPublish(ctx context.Context, req StagedPublishReq) (*StagedPublishResult, error) {
	manifest, err := loadManifest(req.BundleDir)
	if err != nil {
		return nil, fmt.Errorf("load manifest: %w", err)
	}

	err = s.store.CreateRelease(ctx, CreateReleaseParams{
		ReleaseID:      req.ReleaseID,
		TargetEnv:      req.TargetEnv,
		BundleID:       manifest.Bundle.BundleID,
		BundleKey:      manifest.Bundle.BundleKey,
		BundleVersion:  manifest.Bundle.BundleVersion,
		Status:         "built",
		PublishProfile: manifest.Publish.PublishProfile,
	})
	if err != nil {
		return nil, fmt.Errorf("create release: %w", err)
	}

	order := manifest.Publish.RegistrationOrder
	if len(order) == 0 {
		order = defaultRegistrationOrder
	}

	assets, err := loadBundleAssets(req.BundleDir, manifest, order)
	if err != nil {
		_ = s.store.UpdateReleaseStatus(ctx, req.ReleaseID, "failed", err.Error())
		return nil, fmt.Errorf("load assets: %w", err)
	}

	var results []AssetResult
	failed := false
	var failReason string

	for i, asset := range assets {
		resultID := fmt.Sprintf("%s-pr-%03d", req.ReleaseID, i+1)

		var ar AssetResult
		if failed {
			ar = makeSkipResult(asset)
		} else {
			ar = s.publishOneAsset(ctx, asset)
			if ar.Result == "failed" {
				failed = true
				failReason = fmt.Sprintf("%s %s: %s", ar.AssetType, ar.AssetID, ar.Message)
			}
		}

		results = append(results, ar)
		_ = s.store.RecordPublishResult(ctx, RecordPublishResultParams{
			PublishResultID: resultID,
			ReleaseID:       req.ReleaseID,
			AssetType:       ar.AssetType,
			AssetID:         ar.AssetID,
			AssetKey:        ar.AssetKey,
			AssetVersion:    ar.AssetVersion,
			Action:          ar.Action,
			Result:          ar.Result,
			Message:         ar.Message,
		})
	}

	status := "staged"
	if failed {
		status = "failed"
	}

	// Closure validation: verify node→cell→skill chain is complete before staging.
	if status == "staged" {
		var workflowIDs []string
		for _, a := range assets {
			if a.assetType == "workflow" {
				if id, ok := a.raw["workflow_template_id"].(string); ok {
					workflowIDs = append(workflowIDs, id)
				}
			}
		}
		gaps := s.validateClosure(ctx, workflowIDs)
		if len(gaps) > 0 {
			status = "failed"
			gapJSON, _ := json.Marshal(gaps)
			failReason = fmt.Sprintf("closure validation failed: %s", gapJSON)
		}
	}

	if err := s.store.UpdateReleaseStatus(ctx, req.ReleaseID, status, failReason); err != nil {
		return nil, fmt.Errorf("update release status to %s: %w", status, err)
	}

	return &StagedPublishResult{
		ReleaseID: req.ReleaseID,
		Status:    status,
		Results:   results,
	}, nil
}

// publishOneAsset attempts to register a single asset and determines the outcome.
func (s *PublishService) publishOneAsset(ctx context.Context, asset bundleAsset) AssetResult {
	id, key, version := assetIdentity(asset)
	base := AssetResult{
		AssetType: asset.assetType, AssetID: id,
		AssetKey: key, AssetVersion: version,
	}

	supersedes, _ := asset.raw["supersedes_id"].(string)

	err := s.registerAsset(ctx, asset)
	if err == nil {
		base.Action = "create"
		if supersedes != "" {
			base.Action = "supersede"
		}
		base.Result = "created"
		return base
	}

	if !errors.Is(err, ErrAlreadyExists) {
		base.Action = "create"
		if supersedes != "" {
			base.Action = "supersede"
		}
		base.Result = "failed"
		base.Message = err.Error()
		return base
	}

	// Asset already exists — compare content for replay vs reject.
	match, checkErr := s.isReplay(ctx, asset)
	if checkErr != nil {
		base.Action = "replay"
		base.Result = "failed"
		base.Message = fmt.Sprintf("replay check: %v", checkErr)
		return base
	}

	if match {
		base.Action = "replay"
		base.Result = "replayed"
		return base
	}

	base.Action = "reject"
	base.Result = "failed"
	base.Message = "same id, different content"
	return base
}

func (s *PublishService) registerAsset(ctx context.Context, asset bundleAsset) error {
	switch asset.assetType {
	case "skill":
		var req RegisterSkillReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return err
		}
		return s.admin.RegisterSkill(ctx, req)
	case "cell":
		var req RegisterCellReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return err
		}
		return s.admin.RegisterCell(ctx, req)
	case "node":
		var req RegisterNodeTemplateReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return err
		}
		return s.admin.RegisterNodeTemplate(ctx, req)
	case "workflow":
		var req RegisterWorkflowReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return err
		}
		return s.admin.RegisterWorkflow(ctx, req)
	case "room":
		var req RegisterRoomReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return err
		}
		return s.admin.RegisterRoom(ctx, req)
	default:
		return fmt.Errorf("unknown asset type: %s", asset.assetType)
	}
}

func (s *PublishService) isReplay(ctx context.Context, asset bundleAsset) (bool, error) {
	id, _, _ := assetIdentity(asset)

	switch asset.assetType {
	case "skill":
		var req RegisterSkillReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return false, err
		}
		stored, err := s.store.GetSkillContent(ctx, id)
		if err != nil {
			return false, err
		}
		return contentEqual(req, stored), nil
	case "cell":
		var req RegisterCellReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return false, err
		}
		stored, err := s.store.GetCellContent(ctx, id)
		if err != nil {
			return false, err
		}
		return contentEqual(req, stored), nil
	case "node":
		var req RegisterNodeTemplateReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return false, err
		}
		stored, err := s.store.GetNodeTemplateContent(ctx, id)
		if err != nil {
			return false, err
		}
		return contentEqual(req, stored), nil
	case "workflow":
		var req RegisterWorkflowReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return false, err
		}
		stored, err := s.store.GetWorkflowContent(ctx, id)
		if err != nil {
			return false, err
		}
		return contentEqual(req, stored), nil
	case "room":
		var req RegisterRoomReq
		if err := mapToStruct(asset.raw, &req); err != nil {
			return false, err
		}
		stored, err := s.store.GetRoomContent(ctx, id)
		if err != nil {
			return false, err
		}
		// Exclude authorized_agents from comparison — stored separately.
		req.AuthorizedAgents = nil
		stored.AuthorizedAgents = nil
		return contentEqual(req, stored), nil
	}

	return false, fmt.Errorf("unknown asset type: %s", asset.assetType)
}

// --- Bundle loading helpers ---

var singularType = map[string]string{
	"skills": "skill", "cells": "cell", "nodes": "node",
	"workflows": "workflow", "room": "room",
}

func loadManifest(bundleDir string) (*BundleManifest, error) {
	data, err := os.ReadFile(filepath.Join(bundleDir, "manifest.yaml"))
	if err != nil {
		return nil, err
	}
	var raw map[string]interface{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	var m BundleManifest
	if err := mapToStruct(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func loadBundleAssets(bundleDir string, m *BundleManifest, order []string) ([]bundleAsset, error) {
	groups := map[string][]string{
		"skills": m.Assets.Skills, "cells": m.Assets.Cells,
		"nodes": m.Assets.Nodes, "workflows": m.Assets.Workflows,
		"room": m.Assets.Room,
	}

	var out []bundleAsset
	for _, group := range order {
		typ, ok := singularType[group]
		if !ok {
			return nil, fmt.Errorf("unknown asset group: %s", group)
		}
		for _, rel := range groups[group] {
			data, err := os.ReadFile(filepath.Join(bundleDir, rel))
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", rel, err)
			}
			var raw map[string]interface{}
			if err := yaml.Unmarshal(data, &raw); err != nil {
				return nil, fmt.Errorf("parse %s: %w", rel, err)
			}
			out = append(out, bundleAsset{assetType: typ, filePath: rel, raw: raw})
		}
	}
	return out, nil
}

func assetIdentity(a bundleAsset) (id, key string, version int) {
	switch a.assetType {
	case "skill":
		id, _ = a.raw["skill_spec_id"].(string)
		key, _ = a.raw["skill_key"].(string)
	case "cell":
		id, _ = a.raw["cell_spec_id"].(string)
		key, _ = a.raw["cell_key"].(string)
	case "node":
		id, _ = a.raw["node_template_id"].(string)
		key, _ = a.raw["node_key"].(string)
	case "workflow":
		id, _ = a.raw["workflow_template_id"].(string)
		key, _ = a.raw["workflow_key"].(string)
	case "room":
		id, _ = a.raw["room_definition_id"].(string)
		key, _ = a.raw["room_key"].(string)
	}
	switch v := a.raw["version"].(type) {
	case int:
		version = v
	case float64:
		version = int(v)
	}
	return
}

// mapToStruct converts a map (from YAML parse) to a typed struct via JSON round-trip.
// This works because YAML field names match JSON struct tags (both snake_case).
func mapToStruct(m map[string]interface{}, target interface{}) error {
	j, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return json.Unmarshal(j, target)
}

// contentEqual compares two values for content equality via JSON normalization.
func contentEqual(a, b interface{}) bool {
	ja, e1 := json.Marshal(a)
	jb, e2 := json.Marshal(b)
	if e1 != nil || e2 != nil {
		return false
	}
	var va, vb interface{}
	json.Unmarshal(ja, &va)
	json.Unmarshal(jb, &vb)
	return reflect.DeepEqual(va, vb)
}

func makeSkipResult(asset bundleAsset) AssetResult {
	id, key, version := assetIdentity(asset)
	return AssetResult{
		AssetType: asset.assetType, AssetID: id,
		AssetKey: key, AssetVersion: version,
		Action: "skip", Result: "skipped",
		Message: "skipped due to prior failure",
	}
}

// --- Closure validation ---

// ClosureGap describes a missing asset in the node→cell→skill chain.
type ClosureGap struct {
	WorkflowID string `json:"workflow_id"`
	StepPos    int    `json:"step_position"`
	NodeID     string `json:"node_id"`
	Missing    string `json:"missing"`
}

// validateClosure checks that every workflow's node→cell→skill chain is complete in the DB.
func (s *PublishService) validateClosure(ctx context.Context, workflowIDs []string) []ClosureGap {
	var gaps []ClosureGap

	for _, wfID := range workflowIDs {
		wf, err := s.store.GetWorkflowContent(ctx, wfID)
		if err != nil {
			gaps = append(gaps, ClosureGap{WorkflowID: wfID, Missing: "workflow"})
			continue
		}

		for _, step := range wf.Steps {
			nodeID := step.NodeTemplateID
			node, err := s.store.GetNodeTemplateContent(ctx, nodeID)
			if err != nil {
				gaps = append(gaps, ClosureGap{WorkflowID: wfID, StepPos: step.Position, NodeID: nodeID, Missing: "node"})
				continue
			}

			cell, err := s.store.GetCellContent(ctx, node.MainCellID)
			if err != nil {
				gaps = append(gaps, ClosureGap{WorkflowID: wfID, StepPos: step.Position, NodeID: nodeID, Missing: "cell:" + node.MainCellID})
				continue
			}

			for _, skillID := range cell.SkillRefs {
				sk, err := s.store.GetSkillContent(ctx, skillID)
				if err != nil {
					gaps = append(gaps, ClosureGap{WorkflowID: wfID, StepPos: step.Position, NodeID: nodeID, Missing: "skill:" + skillID})
					continue
				}
				if !isExecutableExpression(sk.Expression) {
					gaps = append(gaps, ClosureGap{WorkflowID: wfID, StepPos: step.Position, NodeID: nodeID, Missing: "skill_expression:" + skillID})
				}
			}
		}
	}
	return gaps
}

// isExecutableExpression checks that expression is a non-null JSON object with a "type" field.
// An expression like {} or {"foo":"bar"} without "type" is not executable.
func isExecutableExpression(expr json.RawMessage) bool {
	if len(expr) == 0 || string(expr) == "null" {
		return false
	}
	var m map[string]interface{}
	if json.Unmarshal(expr, &m) != nil {
		return false
	}
	_, ok := m["type"]
	return ok
}
