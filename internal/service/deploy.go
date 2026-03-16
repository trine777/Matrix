package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// DeployRoomReq is the request to deploy a room bundle end-to-end.
type DeployRoomReq struct {
	BundleDir string
	TargetEnv string
	ReleaseID string
}

// DeployStepResult records the outcome of a single deployment step.
type DeployStepResult struct {
	Step    string `json:"step"`
	Passed  bool   `json:"passed"`
	Skipped bool   `json:"skipped,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// DeployRoomResult holds the full deployment outcome.
type DeployRoomResult struct {
	ReleaseID string             `json:"release_id"`
	Active    bool               `json:"active"`
	Steps     []DeployStepResult `json:"steps"`
}

// DeployService orchestrates validate → staged publish → smoke test → promote.
type DeployService struct {
	publish *PublishService
	smoke   *SmokeTestService
	promote *PromoteService
}

// NewDeployService creates a deploy orchestrator.
func NewDeployService(publish *PublishService, smoke *SmokeTestService, promote *PromoteService) *DeployService {
	return &DeployService{publish: publish, smoke: smoke, promote: promote}
}

// DeployRoom runs the full deployment pipeline for a room bundle.
func (s *DeployService) DeployRoom(ctx context.Context, req DeployRoomReq) (*DeployRoomResult, error) {
	result := &DeployRoomResult{ReleaseID: req.ReleaseID}

	// Step 1: Validate bundle.
	manifest, err := validateBundle(req.BundleDir)
	if err != nil {
		result.Steps = append(result.Steps, DeployStepResult{Step: "validate", Passed: false, Detail: err.Error()})
		skipRemaining(result, "publish", "smoke", "promote")
		return result, nil
	}
	result.Steps = append(result.Steps, DeployStepResult{Step: "validate", Passed: true})

	// Step 2: Staged publish.
	publishResult, err := s.publish.StagedPublish(ctx, StagedPublishReq{
		BundleDir: req.BundleDir,
		TargetEnv: req.TargetEnv,
		ReleaseID: req.ReleaseID,
	})
	if err != nil {
		result.Steps = append(result.Steps, DeployStepResult{Step: "publish", Passed: false, Detail: err.Error()})
		skipRemaining(result, "smoke", "promote")
		return result, nil
	}
	if publishResult.Status != "staged" {
		detail := publishFailureSummary(publishResult)
		result.Steps = append(result.Steps, DeployStepResult{Step: "publish", Passed: false, Detail: detail})
		skipRemaining(result, "smoke", "promote")
		return result, nil
	}
	result.Steps = append(result.Steps, DeployStepResult{Step: "publish", Passed: true,
		Detail: fmt.Sprintf("%d assets registered", len(publishResult.Results))})

	// Step 3: Smoke test.
	roomDefID, taskType, err := extractRoomInfo(req.BundleDir, manifest)
	if err != nil {
		result.Steps = append(result.Steps, DeployStepResult{Step: "smoke", Passed: false, Detail: err.Error()})
		skipRemaining(result, "promote")
		return result, nil
	}
	smokeResult, err := s.smoke.RunSmokeTest(ctx, SmokeTestReq{
		ReleaseID:        req.ReleaseID,
		RoomDefinitionID: roomDefID,
		TaskType:         taskType,
		PublishProfile:   manifest.Publish.PublishProfile,
	})
	if err != nil {
		result.Steps = append(result.Steps, DeployStepResult{Step: "smoke", Passed: false, Detail: err.Error()})
		skipRemaining(result, "promote")
		return result, nil
	}
	if !smokeResult.Passed {
		detail := smokeFailureSummary(smokeResult)
		result.Steps = append(result.Steps, DeployStepResult{Step: "smoke", Passed: false, Detail: detail})
		skipRemaining(result, "promote")
		return result, nil
	}
	result.Steps = append(result.Steps, DeployStepResult{Step: "smoke", Passed: true,
		Detail: fmt.Sprintf("%d steps passed", len(smokeResult.Steps))})

	// Step 4: Promote.
	_, err = s.promote.Promote(ctx, PromoteReq{ReleaseID: req.ReleaseID})
	if err != nil {
		result.Steps = append(result.Steps, DeployStepResult{Step: "promote", Passed: false, Detail: err.Error()})
		return result, nil
	}
	result.Steps = append(result.Steps, DeployStepResult{Step: "promote", Passed: true})
	result.Active = true

	return result, nil
}

// --- W1: Bundle validation (Go-native) ---

// validateBundle performs offline bundle validation:
// manifest structure, asset file existence, cross-reference integrity.
func validateBundle(bundleDir string) (*BundleManifest, error) {
	manifest, err := loadManifest(bundleDir)
	if err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}

	// Required manifest fields.
	if manifest.Bundle.BundleID == "" {
		return nil, fmt.Errorf("manifest: bundle.bundle_id required")
	}
	if manifest.Bundle.BundleKey == "" {
		return nil, fmt.Errorf("manifest: bundle.bundle_key required")
	}
	if manifest.Bundle.BundleVersion == "" {
		return nil, fmt.Errorf("manifest: bundle.bundle_version required")
	}
	if len(manifest.Assets.Room) == 0 {
		return nil, fmt.Errorf("manifest: at least one room asset required")
	}

	// Verify all asset files exist.
	var allFiles []string
	allFiles = append(allFiles, manifest.Assets.Skills...)
	allFiles = append(allFiles, manifest.Assets.Cells...)
	allFiles = append(allFiles, manifest.Assets.Nodes...)
	allFiles = append(allFiles, manifest.Assets.Workflows...)
	allFiles = append(allFiles, manifest.Assets.Room...)
	for _, f := range allFiles {
		path := filepath.Join(bundleDir, f)
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("asset file missing: %s", f)
		}
	}

	// Cross-reference integrity: load all assets and check references.
	if err := checkBundleReferences(bundleDir, manifest); err != nil {
		return nil, err
	}

	return manifest, nil
}

// checkBundleReferences verifies that node→cell, workflow→node, room→workflow references
// are resolvable within the bundle.
func checkBundleReferences(bundleDir string, manifest *BundleManifest) error {
	cellIDs := make(map[string]bool)
	for _, f := range manifest.Assets.Cells {
		id, err := extractID(bundleDir, f, "cell_spec_id")
		if err != nil {
			return fmt.Errorf("cell %s: %w", f, err)
		}
		cellIDs[id] = true
	}

	nodeIDs := make(map[string]bool)
	for _, f := range manifest.Assets.Nodes {
		raw, err := loadYAMLMap(bundleDir, f)
		if err != nil {
			return fmt.Errorf("node %s: %w", f, err)
		}
		id, _ := raw["node_template_id"].(string)
		if id == "" {
			return fmt.Errorf("node %s: node_template_id required", f)
		}
		mainCell, _ := raw["main_cell_id"].(string)
		if mainCell != "" && !cellIDs[mainCell] {
			return fmt.Errorf("node %s: main_cell_id %q not found in bundle", f, mainCell)
		}
		nodeIDs[id] = true
	}

	wfIDs := make(map[string]bool)
	for _, f := range manifest.Assets.Workflows {
		raw, err := loadYAMLMap(bundleDir, f)
		if err != nil {
			return fmt.Errorf("workflow %s: %w", f, err)
		}
		id, _ := raw["workflow_template_id"].(string)
		if id == "" {
			return fmt.Errorf("workflow %s: workflow_template_id required", f)
		}
		if steps, ok := raw["steps"].([]interface{}); ok {
			for _, s := range steps {
				if step, ok := s.(map[string]interface{}); ok {
					nodeRef, _ := step["node_template_id"].(string)
					if nodeRef != "" && !nodeIDs[nodeRef] {
						return fmt.Errorf("workflow %s: step references node %q not found in bundle", f, nodeRef)
					}
				}
			}
		}
		wfIDs[id] = true
	}

	for _, f := range manifest.Assets.Room {
		raw, err := loadYAMLMap(bundleDir, f)
		if err != nil {
			return fmt.Errorf("room %s: %w", f, err)
		}
		if paths, ok := raw["workflow_paths"].([]interface{}); ok {
			for _, p := range paths {
				if path, ok := p.(map[string]interface{}); ok {
					wfRef, _ := path["workflow_template_id"].(string)
					if wfRef != "" && !wfIDs[wfRef] {
						return fmt.Errorf("room %s: workflow_path references %q not found in bundle", f, wfRef)
					}
				}
			}
		}
	}

	return nil
}

// --- Helpers ---

func extractID(bundleDir, relPath, field string) (string, error) {
	raw, err := loadYAMLMap(bundleDir, relPath)
	if err != nil {
		return "", err
	}
	id, _ := raw[field].(string)
	if id == "" {
		return "", fmt.Errorf("%s required", field)
	}
	return id, nil
}

func loadYAMLMap(bundleDir, relPath string) (map[string]interface{}, error) {
	data, err := os.ReadFile(filepath.Join(bundleDir, relPath))
	if err != nil {
		return nil, err
	}
	var raw map[string]interface{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func extractRoomInfo(bundleDir string, manifest *BundleManifest) (roomDefID, taskType string, err error) {
	if len(manifest.Assets.Room) == 0 {
		return "", "", fmt.Errorf("no room assets in manifest")
	}
	data, err := os.ReadFile(filepath.Join(bundleDir, manifest.Assets.Room[0]))
	if err != nil {
		return "", "", err
	}
	var raw struct {
		RoomDefinitionID  string   `yaml:"room_definition_id"`
		AcceptedTaskTypes []string `yaml:"accepted_task_types"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return "", "", err
	}
	if raw.RoomDefinitionID == "" {
		return "", "", fmt.Errorf("room_definition_id is empty")
	}
	if len(raw.AcceptedTaskTypes) == 0 {
		return "", "", fmt.Errorf("accepted_task_types is empty")
	}
	return raw.RoomDefinitionID, raw.AcceptedTaskTypes[0], nil
}

func skipRemaining(result *DeployRoomResult, steps ...string) {
	for _, s := range steps {
		result.Steps = append(result.Steps, DeployStepResult{Step: s, Skipped: true})
	}
}

func publishFailureSummary(r *StagedPublishResult) string {
	for _, a := range r.Results {
		if a.Result == "failed" {
			return fmt.Sprintf("%s %s: %s", a.AssetType, a.AssetID, a.Message)
		}
	}
	return "publish failed"
}

func smokeFailureSummary(r *SmokeTestResult) string {
	var failed []string
	for _, s := range r.Steps {
		if !s.Passed {
			failed = append(failed, fmt.Sprintf("%s: %s", s.Name, s.Detail))
		}
	}
	if len(failed) > 0 {
		return strings.Join(failed, "; ")
	}
	return "smoke test failed"
}
