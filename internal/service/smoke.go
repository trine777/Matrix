package service

import (
	"context"
	"encoding/json"
	"fmt"
)

// SmokePlugin abstracts the Plugin API operations needed for smoke testing.
type SmokePlugin interface {
	RequestPlugin(ctx context.Context, req RequestPluginReq) (*RequestPluginResp, error)
	EnterRoom(ctx context.Context, req EnterRoomReq) (*EnterRoomResp, error)
	GetContract(ctx context.Context, instanceID string) (*TaskContract, error)
	SubmitArtifact(ctx context.Context, req SubmitArtifactReq) (*SubmitArtifactResp, error)
	FinishNode(ctx context.Context, req FinishNodeReq) (*FinishNodeResp, error)
	Heartbeat(ctx context.Context, req HeartbeatReq) (*HeartbeatResp, error)
	ResumeInstance(ctx context.Context, req ResumeInstanceReq) (*ResumeInstanceResp, error)
}

// SmokeReviewer abstracts the Review API operations needed for smoke testing.
type SmokeReviewer interface {
	ReviewSubmit(ctx context.Context, req ReviewSubmitReq) (*ReviewSubmitResp, error)
	CloseTask(ctx context.Context, req CloseTaskReq) (*CloseTaskResp, error)
}

// SmokeStore abstracts persistence for smoke test setup and teardown.
type SmokeStore interface {
	// Release queries
	GetReleaseInfo(ctx context.Context, releaseID string) (*SmokeRelease, error)
	UpdateReleaseStatus(ctx context.Context, releaseID, status, failureReason string) error

	// Smoke test setup/teardown
	CreateSmokeTask(ctx context.Context, p CreateSmokeTaskParams) error
	RegisterSmokeAgent(ctx context.Context, agentID, roomDefID, credentialHash string) error
	DeleteSmokeResources(ctx context.Context, prefix string) error
}

// SmokeRelease is a minimal release view for smoke test decisions.
type SmokeRelease struct {
	ReleaseID      string
	BundleKey      string
	Status         string
	PublishProfile string
}

// CreateSmokeTaskParams holds parameters for creating a synthetic smoke test task.
type CreateSmokeTaskParams struct {
	TaskID                  string
	TaskType                string
	RequesterID             string
	MatchedRoomDefinitionID string
	InputPayload            json.RawMessage
	IdempotencyKey          string
	Status                  string
}

// SmokeTestReq is the request to run a smoke test on a staged release.
type SmokeTestReq struct {
	ReleaseID        string
	RoomDefinitionID string
	TaskType         string // first accepted_task_type from room
	PublishProfile   string // override; falls back to release's publish_profile
}

// SmokeTestResult is the outcome of a smoke test.
type SmokeTestResult struct {
	ReleaseID string      `json:"release_id"`
	Passed    bool        `json:"passed"`
	Steps     []SmokeStep `json:"steps"`
}

// SmokeStep records one step in the smoke test chain.
type SmokeStep struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

const (
	smokeAgentID  = "smoke-agent"
	smokeCredHash = "smoke-test-hash"
)

// SmokeTestService runs post-publish smoke tests.
type SmokeTestService struct {
	plugin SmokePlugin
	review SmokeReviewer
	store  SmokeStore
}

// NewSmokeTestService creates a smoke test service.
func NewSmokeTestService(plugin SmokePlugin, review SmokeReviewer, store SmokeStore) *SmokeTestService {
	return &SmokeTestService{plugin: plugin, review: review, store: store}
}

// RunSmokeTest executes a smoke test against a staged release.
// On failure, the release status is updated to smoke_failed.
func (s *SmokeTestService) RunSmokeTest(ctx context.Context, req SmokeTestReq) (*SmokeTestResult, error) {
	release, err := s.store.GetReleaseInfo(ctx, req.ReleaseID)
	if err != nil {
		return nil, fmt.Errorf("get release: %w", err)
	}
	if release.Status != "staged" {
		return nil, fmt.Errorf("release %s is %q, expected staged", req.ReleaseID, release.Status)
	}

	profile := req.PublishProfile
	if profile == "" {
		profile = release.PublishProfile
	}
	if profile == "" {
		profile = "content_room_profile"
	}

	prefix := fmt.Sprintf("smoke-%s", req.ReleaseID)
	taskID := prefix + "-task"
	roomDefID := req.RoomDefinitionID

	// Setup: create task + register smoke agent.
	if err := s.store.CreateSmokeTask(ctx, CreateSmokeTaskParams{
		TaskID:                  taskID,
		TaskType:                req.TaskType,
		RequesterID:             "smoke-test-system",
		MatchedRoomDefinitionID: roomDefID,
		InputPayload:            json.RawMessage(`{"smoke_test":true}`),
		IdempotencyKey:          prefix + "-idem",
		Status:                  "accepted",
	}); err != nil {
		return nil, fmt.Errorf("create smoke task: %w", err)
	}
	defer s.store.DeleteSmokeResources(ctx, prefix)

	if err := s.store.RegisterSmokeAgent(ctx, smokeAgentID, roomDefID, smokeCredHash); err != nil {
		return nil, fmt.Errorf("register smoke agent: %w", err)
	}

	var steps []SmokeStep

	// Run the profile chain.
	switch profile {
	case "content_room_profile":
		steps = s.runContentProfile(ctx, prefix, roomDefID, taskID)
	case "review_room_profile":
		steps = s.runReviewProfile(ctx, prefix, roomDefID, taskID)
	case "resumable_room_profile":
		steps = s.runResumableProfile(ctx, prefix, roomDefID, taskID)
	default:
		return nil, fmt.Errorf("unknown publish_profile: %s", profile)
	}

	passed := true
	for _, st := range steps {
		if !st.Passed {
			passed = false
			break
		}
	}

	if !passed {
		_ = s.store.UpdateReleaseStatus(ctx, req.ReleaseID, "smoke_failed", failedStepSummary(steps))
	}

	return &SmokeTestResult{
		ReleaseID: req.ReleaseID,
		Passed:    passed,
		Steps:     steps,
	}, nil
}

// --- Profile runners ---

// runContentProfile: enter-room → get-contract → (submit-artifact + finish-node) per node.
func (s *SmokeTestService) runContentProfile(ctx context.Context, prefix, roomDefID, taskID string) []SmokeStep {
	var steps []SmokeStep

	// 1. request-plugin
	_, err := s.plugin.RequestPlugin(ctx, RequestPluginReq{
		RoomDefinitionID: roomDefID,
		AgentID:          smokeAgentID,
		Credentials:      smokeCredHash,
	})
	steps = append(steps, step("request-plugin", err))
	if err != nil {
		return steps
	}

	// 2. enter-room
	enterResp, err := s.plugin.EnterRoom(ctx, EnterRoomReq{
		RoomDefinitionID:   roomDefID,
		TaskID:             taskID,
		AgentID:            smokeAgentID,
		EnterRoomRequestID: prefix + "-enter",
	})
	steps = append(steps, step("enter-room", err))
	if err != nil {
		return steps
	}

	// 3. get-contract (already in enter-room response, but verify standalone call)
	contract, err := s.plugin.GetContract(ctx, enterResp.InstanceID)
	steps = append(steps, step("get-contract", err))
	if err != nil {
		return steps
	}

	// 4. Walk nodes: submit-artifact + finish-node for each
	nodeSteps := s.walkAllNodes(ctx, prefix, enterResp, contract)
	steps = append(steps, nodeSteps...)

	return steps
}

// runReviewProfile: content profile + review-submit + close-task.
func (s *SmokeTestService) runReviewProfile(ctx context.Context, prefix, roomDefID, taskID string) []SmokeStep {
	steps := s.runContentProfile(ctx, prefix, roomDefID, taskID)
	if lastFailed(steps) {
		return steps
	}

	// The final finish-node should have returned "pending_review".
	// Submit an approval review.
	_, err := s.review.ReviewSubmit(ctx, ReviewSubmitReq{
		TaskID:          taskID,
		Decision:        "approved",
		ReviewerID:      "smoke-reviewer",
		ReviewRequestID: prefix + "-review",
	})
	steps = append(steps, step("review-submit", err))
	if err != nil {
		return steps
	}

	// Close the task.
	_, err = s.review.CloseTask(ctx, CloseTaskReq{
		TaskID:         taskID,
		CloseRequestID: prefix + "-close",
	})
	steps = append(steps, step("close-task", err))

	return steps
}

// runResumableProfile: content profile + heartbeat.
func (s *SmokeTestService) runResumableProfile(ctx context.Context, prefix, roomDefID, taskID string) []SmokeStep {
	var steps []SmokeStep

	// 1. request-plugin
	_, err := s.plugin.RequestPlugin(ctx, RequestPluginReq{
		RoomDefinitionID: roomDefID,
		AgentID:          smokeAgentID,
		Credentials:      smokeCredHash,
	})
	steps = append(steps, step("request-plugin", err))
	if err != nil {
		return steps
	}

	// 2. enter-room
	enterResp, err := s.plugin.EnterRoom(ctx, EnterRoomReq{
		RoomDefinitionID:   roomDefID,
		TaskID:             taskID,
		AgentID:            smokeAgentID,
		EnterRoomRequestID: prefix + "-enter",
	})
	steps = append(steps, step("enter-room", err))
	if err != nil {
		return steps
	}

	// 3. heartbeat
	_, err = s.plugin.Heartbeat(ctx, HeartbeatReq{
		InstanceID:      enterResp.InstanceID,
		SeatID:          enterResp.SeatID,
		LeaseGeneration: enterResp.LeaseGeneration,
	})
	steps = append(steps, step("heartbeat", err))
	if err != nil {
		return steps
	}

	// 4. get-contract + walk nodes
	contract, err := s.plugin.GetContract(ctx, enterResp.InstanceID)
	steps = append(steps, step("get-contract", err))
	if err != nil {
		return steps
	}

	nodeSteps := s.walkAllNodes(ctx, prefix, enterResp, contract)
	steps = append(steps, nodeSteps...)

	return steps
}

// walkAllNodes submits artifacts and finishes nodes until the workflow completes.
func (s *SmokeTestService) walkAllNodes(ctx context.Context, prefix string, enterResp *EnterRoomResp, contract *TaskContract) []SmokeStep {
	var steps []SmokeStep
	nodeNum := 0

	for {
		nodeNum++
		nodeID := contract.CurrentNode.NodeID
		tag := fmt.Sprintf("node-%d(%s)", nodeNum, nodeID)

		// Submit artifact with all required fields.
		content := makeSmokeArtifact(contract.Constraints.OutputRequiredFields)
		_, err := s.plugin.SubmitArtifact(ctx, SubmitArtifactReq{
			InstanceID:      enterResp.InstanceID,
			NodeID:          nodeID,
			ArtifactType:    "smoke_output",
			Content:         content,
			SubmitRequestID: fmt.Sprintf("%s-submit-%d", prefix, nodeNum),
		})
		steps = append(steps, step("submit-artifact:"+tag, err))
		if err != nil {
			return steps
		}

		// Finish node.
		finishResp, err := s.plugin.FinishNode(ctx, FinishNodeReq{
			InstanceID:      enterResp.InstanceID,
			FinishRequestID: fmt.Sprintf("%s-finish-%d", prefix, nodeNum),
		})
		steps = append(steps, step("finish-node:"+tag, err))
		if err != nil {
			return steps
		}

		// Check result.
		switch finishResp.Result {
		case "next_node":
			// Continue with next node's contract.
			contract = finishResp.NextContract
			if contract == nil {
				steps = append(steps, step("next-contract:"+tag, fmt.Errorf("no next contract")))
				return steps
			}
			continue

		case "approved", "pending_review":
			// Workflow complete (auto-approved or needs review).
			return steps

		case "retry", "blocked":
			// Acceptable for smoke — the chain executed.
			steps = append(steps, SmokeStep{
				Name:   "finish-result:" + tag,
				Passed: true,
				Detail: finishResp.Result,
			})
			return steps

		case "failed":
			steps = append(steps, step("finish-result:"+tag,
				fmt.Errorf("node failed: %v", finishResp.FailureReasons)))
			return steps

		default:
			steps = append(steps, step("finish-result:"+tag,
				fmt.Errorf("unexpected result: %s", finishResp.Result)))
			return steps
		}
	}
}

// --- Helpers ---

func step(name string, err error) SmokeStep {
	if err != nil {
		return SmokeStep{Name: name, Passed: false, Detail: err.Error()}
	}
	return SmokeStep{Name: name, Passed: true}
}

func lastFailed(steps []SmokeStep) bool {
	if len(steps) == 0 {
		return false
	}
	return !steps[len(steps)-1].Passed
}

func failedStepSummary(steps []SmokeStep) string {
	for _, s := range steps {
		if !s.Passed {
			return fmt.Sprintf("%s: %s", s.Name, s.Detail)
		}
	}
	return ""
}

// makeSmokeArtifact creates a minimal JSON artifact containing all required fields.
func makeSmokeArtifact(requiredFields []string) json.RawMessage {
	m := make(map[string]interface{})
	for _, f := range requiredFields {
		m[f] = "smoke_test_value"
	}
	if len(m) == 0 {
		m["smoke"] = true
	}
	b, _ := json.Marshal(m)
	return b
}
