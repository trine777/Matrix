package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// DeployRoomReq is the request to deploy a room bundle end-to-end.
type DeployRoomReq struct {
	BundleDir string
	TargetEnv string
	ReleaseID string
}

// DeployRoomResult holds per-step outcomes of a room deployment.
type DeployRoomResult struct {
	Publish *StagedPublishResult `json:"publish"`
	Smoke   *SmokeTestResult     `json:"smoke,omitempty"`
	Promote *PromoteResult       `json:"promote,omitempty"`
}

// DeployService orchestrates staged publish → smoke test → promote.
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
	result := &DeployRoomResult{}

	// 1. Load manifest for metadata needed by later steps.
	manifest, err := loadManifest(req.BundleDir)
	if err != nil {
		return nil, fmt.Errorf("load manifest: %w", err)
	}

	// 2. Staged publish.
	publishResult, err := s.publish.StagedPublish(ctx, StagedPublishReq{
		BundleDir: req.BundleDir,
		TargetEnv: req.TargetEnv,
		ReleaseID: req.ReleaseID,
	})
	if err != nil {
		return nil, fmt.Errorf("staged publish: %w", err)
	}
	result.Publish = publishResult
	if publishResult.Status != "staged" {
		return result, fmt.Errorf("staged publish failed: %s", publishResult.Status)
	}

	// 3. Extract room info for smoke test.
	roomDefID, taskType, err := extractRoomInfo(req.BundleDir, manifest)
	if err != nil {
		return result, fmt.Errorf("extract room info: %w", err)
	}

	// 4. Smoke test.
	smokeResult, err := s.smoke.RunSmokeTest(ctx, SmokeTestReq{
		ReleaseID:        req.ReleaseID,
		RoomDefinitionID: roomDefID,
		TaskType:         taskType,
		PublishProfile:   manifest.Publish.PublishProfile,
	})
	if err != nil {
		return result, fmt.Errorf("smoke test: %w", err)
	}
	result.Smoke = smokeResult
	if !smokeResult.Passed {
		return result, fmt.Errorf("smoke test failed")
	}

	// 5. Promote.
	promoteResult, err := s.promote.Promote(ctx, PromoteReq{ReleaseID: req.ReleaseID})
	if err != nil {
		return result, fmt.Errorf("promote: %w", err)
	}
	result.Promote = promoteResult

	return result, nil
}

// extractRoomInfo parses the first room YAML in the bundle to get room_definition_id
// and the first accepted_task_type.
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
