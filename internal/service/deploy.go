package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// DeployRoomReq is the request to deploy a room bundle end-to-end.
type DeployRoomReq struct {
	BundleDir string `json:"bundle_dir"`
	TargetEnv string `json:"target_env"`
	ReleaseID string `json:"release_id"`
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

// --- BundleValidator (W1 interface) ---

// BundleValidator validates a bundle directory offline.
// Production implementation calls the Python validate_room_bundle.py script.
type BundleValidator interface {
	Validate(ctx context.Context, bundleDir string) (*BundleValidationResult, error)
}

// BundleValidationResult is the structured output of bundle validation.
type BundleValidationResult struct {
	Passed   bool
	Errors   []BundleValidationError
	Warnings []BundleValidationError
}

// BundleValidationError describes a single validation check failure.
type BundleValidationError struct {
	CheckID     string
	Description string
	Detail      string
}

// W1Validator calls the Python validate_room_bundle.py script and parses its report.
type W1Validator struct {
	ScriptPath string
}

// NewW1Validator creates a W1Validator. Uses MATRIX_W1_SCRIPT env var if set,
// otherwise defaults to scripts/validate_room_bundle.py (relative to working dir).
func NewW1Validator() *W1Validator {
	path := os.Getenv("MATRIX_W1_SCRIPT")
	if path == "" {
		path = "scripts/validate_room_bundle.py"
	}
	return &W1Validator{ScriptPath: path}
}

// Validate runs the W1 Python validator and returns the structured result.
func (v *W1Validator) Validate(ctx context.Context, bundleDir string) (*BundleValidationResult, error) {
	// Remove any stale report before running so we never read a leftover result.
	reportPath := filepath.Join(bundleDir, "validation", "bundle-validation.yaml")
	os.Remove(reportPath)

	cmd := exec.CommandContext(ctx, "python3", v.ScriptPath, bundleDir)
	_, runErr := cmd.CombinedOutput()

	// The script writes validation/bundle-validation.yaml regardless of pass/fail
	// (exit 0 = passed, exit 1 = failed). Only a hard execution error with no
	// report is fatal.
	data, readErr := os.ReadFile(reportPath)
	if readErr != nil {
		if runErr != nil {
			return nil, fmt.Errorf("W1 validator: %w", runErr)
		}
		return nil, fmt.Errorf("W1 report not found: %w", readErr)
	}

	var report w1Report
	if err := yaml.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("parse W1 report: %w", err)
	}

	result := &BundleValidationResult{Passed: report.Status == "passed"}
	for _, e := range report.Errors {
		result.Errors = append(result.Errors, BundleValidationError{
			CheckID: e.CheckID, Description: e.Description, Detail: e.Detail,
		})
	}
	for _, w := range report.Warnings {
		result.Warnings = append(result.Warnings, BundleValidationError{
			CheckID: w.CheckID, Description: w.Description, Detail: w.Detail,
		})
	}
	return result, nil
}

type w1Report struct {
	Status   string `yaml:"status"`
	Errors   []struct {
		CheckID     string `yaml:"check_id"`
		Description string `yaml:"description"`
		Detail      string `yaml:"detail"`
	} `yaml:"errors"`
	Warnings []struct {
		CheckID     string `yaml:"check_id"`
		Description string `yaml:"description"`
		Detail      string `yaml:"detail"`
	} `yaml:"warnings"`
}

// --- DeployService ---

// DeployService orchestrates validate → staged publish → smoke test → promote.
type DeployService struct {
	validator BundleValidator
	publish   *PublishService
	smoke     *SmokeTestService
	promote   *PromoteService
}

// NewDeployService creates a deploy orchestrator.
func NewDeployService(validator BundleValidator, publish *PublishService, smoke *SmokeTestService, promote *PromoteService) *DeployService {
	return &DeployService{validator: validator, publish: publish, smoke: smoke, promote: promote}
}

// DeployRoom runs the full deployment pipeline for a room bundle.
// On step failure, returns both the structured result AND a non-nil error.
func (s *DeployService) DeployRoom(ctx context.Context, req DeployRoomReq) (*DeployRoomResult, error) {
	result := &DeployRoomResult{ReleaseID: req.ReleaseID}

	// Step 1: Validate bundle (calls existing W1 validator).
	valResult, err := s.validator.Validate(ctx, req.BundleDir)
	if err != nil {
		return failStep(result, "validate", err.Error(), "publish", "smoke", "promote")
	}
	if !valResult.Passed {
		return failStep(result, "validate", validationFailureSummary(valResult), "publish", "smoke", "promote")
	}
	result.Steps = append(result.Steps, DeployStepResult{Step: "validate", Passed: true})

	// Step 2: Staged publish.
	publishResult, err := s.publish.StagedPublish(ctx, StagedPublishReq{
		BundleDir: req.BundleDir,
		TargetEnv: req.TargetEnv,
		ReleaseID: req.ReleaseID,
	})
	if err != nil {
		return failStep(result, "publish", err.Error(), "smoke", "promote")
	}
	if publishResult.Status != "staged" {
		return failStep(result, "publish", publishFailureSummary(publishResult), "smoke", "promote")
	}
	result.Steps = append(result.Steps, DeployStepResult{Step: "publish", Passed: true,
		Detail: fmt.Sprintf("%d assets registered", len(publishResult.Results))})

	// Step 3: Smoke test.
	manifest, err := loadManifest(req.BundleDir)
	if err != nil {
		return failStep(result, "smoke", err.Error(), "promote")
	}
	roomDefID, taskType, err := extractRoomInfo(req.BundleDir, manifest)
	if err != nil {
		return failStep(result, "smoke", err.Error(), "promote")
	}
	smokeResult, err := s.smoke.RunSmokeTest(ctx, SmokeTestReq{
		ReleaseID:        req.ReleaseID,
		RoomDefinitionID: roomDefID,
		TaskType:         taskType,
		PublishProfile:   manifest.Publish.PublishProfile,
	})
	if err != nil {
		return failStep(result, "smoke", err.Error(), "promote")
	}
	if !smokeResult.Passed {
		return failStep(result, "smoke", smokeFailureSummary(smokeResult), "promote")
	}
	result.Steps = append(result.Steps, DeployStepResult{Step: "smoke", Passed: true,
		Detail: fmt.Sprintf("%d steps passed", len(smokeResult.Steps))})

	// Step 4: Promote.
	_, err = s.promote.Promote(ctx, PromoteReq{ReleaseID: req.ReleaseID})
	if err != nil {
		return failStep(result, "promote", err.Error())
	}
	result.Steps = append(result.Steps, DeployStepResult{Step: "promote", Passed: true})
	result.Active = true

	return result, nil
}

// failStep records a failed step, marks remaining steps as skipped, and returns
// both the structured result and a non-nil error (spec §6.4: 不吞错误).
func failStep(result *DeployRoomResult, step, detail string, remaining ...string) (*DeployRoomResult, error) {
	result.Steps = append(result.Steps, DeployStepResult{Step: step, Passed: false, Detail: detail})
	skipRemaining(result, remaining...)
	return result, fmt.Errorf("deploy failed at step %s: %s", step, detail)
}

// --- Helpers ---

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

func validationFailureSummary(r *BundleValidationResult) string {
	var details []string
	for _, e := range r.Errors {
		details = append(details, fmt.Sprintf("%s: %s", e.CheckID, e.Detail))
	}
	if len(details) > 0 {
		return strings.Join(details, "; ")
	}
	return "bundle validation failed"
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
