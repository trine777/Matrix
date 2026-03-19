package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ReviewStore abstracts persistence for the Review API service layer.
type ReviewStore interface {
	// Auth
	CheckReviewerACL(ctx context.Context, reviewerID, roomDefID string) error

	// Lookups
	GetTask(ctx context.Context, taskID string) (*TaskInfo, error)
	GetRoomDefinition(ctx context.Context, id string) (*RoomDefInfo, error)
	GetInstance(ctx context.Context, instanceID string) (*InstanceInfo, error)
	GetLatestCompletedInstance(ctx context.Context, taskID string) (*InstanceInfo, error)
	ListArtifactsByInstance(ctx context.Context, instanceID string) ([]ArtifactSummary, error)
	ListReviewsByTask(ctx context.Context, taskID string) ([]ReviewInfo, error)
	HasReviewRecord(ctx context.Context, taskID string) (bool, error)
	MaxRevision(ctx context.Context, taskID string) (int, error)

	// Deliverable lookups
	GetLatestReviewFull(ctx context.Context, taskID string) (*ReviewRecordFull, error)
	GetArtifactByID(ctx context.Context, artifactID string) (*ArtifactFull, error)
	GetFinalArtifact(ctx context.Context, instanceID, nodeID string) (*ArtifactFull, error)
	GetWorkflowStepsRaw(ctx context.Context, workflowTemplateID string) (json.RawMessage, error)
	ListCompletedInstances(ctx context.Context, taskID string) ([]InstanceInfo, error)

	// Idempotency
	CheckIdempotency(ctx context.Context, key, bodyHash string) (*IdempotencyHit, error)
	RecordIdempotency(ctx context.Context, key, endpoint, bodyHash string, response json.RawMessage, statusCode int) error

	// Transactional writes
	PersistReviewSubmit(ctx context.Context, p ReviewSubmitPersist) error
	PersistCloseTask(ctx context.Context, p CloseTaskPersist) error
	PersistAbandonTask(ctx context.Context, p AbandonTaskPersist) error
}

// --- Info / DTO types ---

type ArtifactSummary struct {
	ArtifactID       string `json:"artifact_id"`
	NodeID           string `json:"node_id"`
	ArtifactType     string `json:"artifact_type"`
	ArtifactRevision int    `json:"artifact_revision"`
	ContentHash      string `json:"content_hash"`
}

type ReviewInfo struct {
	ReviewID   string    `json:"review_id"`
	Round      int       `json:"round"`
	Decision   string    `json:"decision"`
	ReviewerID string    `json:"reviewer_id"`
	Score      *float64  `json:"score,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// --- Persist params ---

type ReviewSubmitPersist struct {
	Branch             string // "approved", "rejected", "force_select"
	ReviewID           string
	TaskID             string
	InstanceID         string
	Round              int
	Decision           string
	ReviewerID         string
	Score              *float64
	Feedback           string
	SelectedArtifactID string
}

type CloseTaskPersist struct {
	TaskID          string
	FinalArtifactID string
}

type AbandonTaskPersist struct {
	TaskID     string
	InstanceID string
	Reason     string
}

// --- Request / Response types ---

type ReviewStatusResp struct {
	TaskID           string            `json:"task_id"`
	Status           string            `json:"status"`
	RoomDefinitionID string            `json:"room_definition_id"`
	InstanceID       string            `json:"instance_id,omitempty"`
	Revision         int               `json:"revision"`
	MaxRevisionRounds int              `json:"max_revision_rounds"`
	Artifacts        []ArtifactSummary `json:"artifacts"`
	ReviewHistory    []ReviewInfo      `json:"review_history"`
}

type ReviewSubmitReq struct {
	TaskID             string   `json:"task_id"`
	InstanceID         string   `json:"instance_id"`
	Decision           string   `json:"decision"`
	ReviewerID         string   `json:"reviewer_id"`
	ReviewRequestID    string   `json:"review_request_id"`
	Feedback           string   `json:"feedback,omitempty"`
	Score              *float64 `json:"score,omitempty"`
	SelectedArtifactID string   `json:"selected_artifact_id,omitempty"`
}

type ReviewSubmitResp struct {
	ReviewID         string `json:"review_id"`
	TaskID           string `json:"task_id"`
	InstanceID       string `json:"instance_id"`
	RoomDefinitionID string `json:"room_definition_id"`
	Decision         string `json:"decision"`
	TaskStatus       string `json:"task_status"`
}

type CloseTaskReq struct {
	TaskID         string `json:"task_id"`
	CloseRequestID string `json:"close_request_id"`
}

type CloseTaskResp struct {
	TaskID           string `json:"task_id"`
	InstanceID       string `json:"instance_id"`
	RoomDefinitionID string `json:"room_definition_id"`
	Status           string `json:"status"`
	FinalArtifactID  string `json:"final_artifact_id"`
}

type AbandonTaskReq struct {
	TaskID     string `json:"task_id"`
	ReviewerID string `json:"reviewer_id"`
	Reason     string `json:"reason,omitempty"`
}

type AbandonTaskResp struct {
	TaskID           string `json:"task_id"`
	InstanceID       string `json:"instance_id"`
	RoomDefinitionID string `json:"room_definition_id"`
	Status           string `json:"status"`
}

// --- ReviewService ---

type ReviewService struct {
	store ReviewStore
}

func NewReviewService(store ReviewStore) *ReviewService {
	return &ReviewService{store: store}
}

func parseMaxRevisionRounds(raw json.RawMessage) int {
	var ip struct {
		MaxRevisionRounds int `json:"max_revision_rounds"`
	}
	_ = json.Unmarshal(raw, &ip)
	if ip.MaxRevisionRounds <= 0 {
		return 3
	}
	return ip.MaxRevisionRounds
}

// --- 1. review-status ---

func (s *ReviewService) ReviewStatus(ctx context.Context, taskID string) (*ReviewStatusResp, error) {
	if taskID == "" {
		return nil, validationErr("task_id", "required")
	}

	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}

	// Only pending_review, approved, closed, failed are queryable.
	allowed := map[string]bool{
		"pending_review": true, "approved": true, "closed": true, "failed": true,
	}
	if !allowed[task.Status] {
		return nil, ErrConflict
	}

	room, err := s.store.GetRoomDefinition(ctx, task.MatchedRoomDefinitionID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	maxRevRounds := 3
	if room != nil {
		maxRevRounds = parseMaxRevisionRounds(room.InstancePolicy)
	}

	// Find latest completed instance.
	var instanceID string
	var revision int
	inst, err := s.store.GetLatestCompletedInstance(ctx, taskID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if inst != nil {
		instanceID = inst.InstanceID
		revision = inst.Revision
	}

	// Get artifacts from latest completed instance.
	var artifacts []ArtifactSummary
	if instanceID != "" {
		artifacts, err = s.store.ListArtifactsByInstance(ctx, instanceID)
		if err != nil {
			return nil, err
		}
	}
	if artifacts == nil {
		artifacts = []ArtifactSummary{}
	}

	// Get review history.
	reviews, err := s.store.ListReviewsByTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if reviews == nil {
		reviews = []ReviewInfo{}
	}

	roomDefID := ""
	if task.MatchedRoomDefinitionID != "" {
		roomDefID = task.MatchedRoomDefinitionID
	}

	return &ReviewStatusResp{
		TaskID:            taskID,
		Status:            task.Status,
		RoomDefinitionID:  roomDefID,
		InstanceID:        instanceID,
		Revision:          revision,
		MaxRevisionRounds: maxRevRounds,
		Artifacts:         artifacts,
		ReviewHistory:     reviews,
	}, nil
}

// --- 2. review-submit ---

func (s *ReviewService) ReviewSubmit(ctx context.Context, req ReviewSubmitReq) (*ReviewSubmitResp, error) {
	if req.TaskID == "" {
		return nil, validationErr("task_id", "required")
	}
	if req.InstanceID == "" {
		return nil, validationErr("instance_id", "required")
	}
	if req.Decision == "" {
		return nil, validationErr("decision", "required")
	}
	if req.ReviewerID == "" {
		return nil, validationErr("reviewer_id", "required")
	}
	if req.ReviewRequestID == "" {
		return nil, validationErr("review_request_id", "required")
	}
	validDecisions := map[string]bool{"approved": true, "rejected": true, "force_select": true}
	if !validDecisions[req.Decision] {
		return nil, validationErr("decision", "must be approved, rejected, or force_select")
	}

	// Idempotency.
	bodyBytes, _ := json.Marshal(req)
	bh := hashBody(bodyBytes)
	if hit, err := s.store.CheckIdempotency(ctx, req.ReviewRequestID, bh); err != nil {
		if errors.Is(err, ErrIdempotencyMiss) {
			return nil, validationErr("review_request_id", "idempotency conflict: same key, different body")
		}
		return nil, err
	} else if hit != nil {
		var resp ReviewSubmitResp
		_ = json.Unmarshal(hit.Response, &resp)
		return &resp, nil
	}

	// Preconditions.
	task, err := s.store.GetTask(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}
	if task.Status != "pending_review" {
		return nil, ErrConflict
	}

	// ACL check.
	if err := s.store.CheckReviewerACL(ctx, req.ReviewerID, task.MatchedRoomDefinitionID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrForbidden
		}
		return nil, err
	}

	// Validate instance_id is the latest completed RoomInstance.
	latestInst, err := s.store.GetLatestCompletedInstance(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}
	if latestInst.InstanceID != req.InstanceID {
		return nil, validationErr("instance_id", fmt.Sprintf("must be latest completed instance %s", latestInst.InstanceID))
	}

	room, err := s.store.GetRoomDefinition(ctx, task.MatchedRoomDefinitionID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	maxRevRounds := 3
	if room != nil {
		maxRevRounds = parseMaxRevisionRounds(room.InstancePolicy)
	}

	// Decision-specific guards.
	if req.Decision == "force_select" {
		if req.SelectedArtifactID == "" {
			return nil, validationErr("selected_artifact_id", "required for force_select")
		}
		if task.CurrentRevision < maxRevRounds {
			return nil, validationErr("decision", fmt.Sprintf("force_select requires revision >= max_revision_rounds (%d), current: %d", maxRevRounds, task.CurrentRevision))
		}
	}

	if req.Decision == "rejected" {
		if task.CurrentRevision >= maxRevRounds {
			return nil, validationErr("decision", fmt.Sprintf("cannot reject: revision %d >= max_revision_rounds %d; use force_select", task.CurrentRevision, maxRevRounds))
		}
	}

	reviewID := generateID("rev-")
	var taskStatus string

	switch req.Decision {
	case "approved":
		taskStatus = "approved"
	case "rejected":
		taskStatus = "accepted" // T10 → T12 instant transition
	case "force_select":
		taskStatus = "approved"
	}

	if err := s.store.PersistReviewSubmit(ctx, ReviewSubmitPersist{
		Branch:             req.Decision,
		ReviewID:           reviewID,
		TaskID:             req.TaskID,
		InstanceID:         req.InstanceID,
		Round:              latestInst.Revision,
		Decision:           req.Decision,
		ReviewerID:         req.ReviewerID,
		Score:              req.Score,
		Feedback:           req.Feedback,
		SelectedArtifactID: req.SelectedArtifactID,
	}); err != nil {
		return nil, err
	}

	resp := &ReviewSubmitResp{
		ReviewID:         reviewID,
		TaskID:           req.TaskID,
		InstanceID:       req.InstanceID,
		RoomDefinitionID: task.MatchedRoomDefinitionID,
		Decision:         req.Decision,
		TaskStatus:       taskStatus,
	}

	respJSON, _ := json.Marshal(resp)
	_ = s.store.RecordIdempotency(ctx, req.ReviewRequestID, "review-submit", bh, respJSON, 200)

	return resp, nil
}

// --- 3. close-task ---

func (s *ReviewService) CloseTask(ctx context.Context, req CloseTaskReq) (*CloseTaskResp, error) {
	if req.TaskID == "" {
		return nil, validationErr("task_id", "required")
	}
	if req.CloseRequestID == "" {
		return nil, validationErr("close_request_id", "required")
	}

	// Idempotency.
	bodyBytes, _ := json.Marshal(req)
	bh := hashBody(bodyBytes)
	if hit, err := s.store.CheckIdempotency(ctx, req.CloseRequestID, bh); err != nil {
		if errors.Is(err, ErrIdempotencyMiss) {
			return nil, validationErr("close_request_id", "idempotency conflict: same key, different body")
		}
		return nil, err
	} else if hit != nil {
		var resp CloseTaskResp
		_ = json.Unmarshal(hit.Response, &resp)
		return &resp, nil
	}

	task, err := s.store.GetTask(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}
	if task.Status != "approved" {
		return nil, ErrConflict
	}

	// Guard: ReviewRecord must exist.
	hasReview, err := s.store.HasReviewRecord(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}
	if !hasReview {
		return nil, validationErr("task_id", "no ReviewRecord exists")
	}

	latestInst, err := s.store.GetLatestCompletedInstance(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}

	// Find final artifact (latest from the completed instance).
	artifacts, err := s.store.ListArtifactsByInstance(ctx, latestInst.InstanceID)
	if err != nil {
		return nil, err
	}
	finalArtifactID := ""
	if len(artifacts) > 0 {
		finalArtifactID = artifacts[len(artifacts)-1].ArtifactID
	}

	if err := s.store.PersistCloseTask(ctx, CloseTaskPersist{
		TaskID:          req.TaskID,
		FinalArtifactID: finalArtifactID,
	}); err != nil {
		return nil, err
	}

	resp := &CloseTaskResp{
		TaskID:           req.TaskID,
		InstanceID:       latestInst.InstanceID,
		RoomDefinitionID: task.MatchedRoomDefinitionID,
		Status:           "closed",
		FinalArtifactID:  finalArtifactID,
	}

	respJSON, _ := json.Marshal(resp)
	_ = s.store.RecordIdempotency(ctx, req.CloseRequestID, "close-task", bh, respJSON, 200)

	return resp, nil
}

// --- 4. abandon-task ---

func (s *ReviewService) AbandonTask(ctx context.Context, req AbandonTaskReq) (*AbandonTaskResp, error) {
	if req.TaskID == "" {
		return nil, validationErr("task_id", "required")
	}
	if req.ReviewerID == "" {
		return nil, validationErr("reviewer_id", "required")
	}

	task, err := s.store.GetTask(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}
	if task.Status != "pending_review" {
		return nil, ErrConflict
	}

	// ACL check.
	if err := s.store.CheckReviewerACL(ctx, req.ReviewerID, task.MatchedRoomDefinitionID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrForbidden
		}
		return nil, err
	}

	// Find latest instance for response.
	latestInst, err := s.store.GetLatestCompletedInstance(ctx, req.TaskID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	instanceID := ""
	if latestInst != nil {
		instanceID = latestInst.InstanceID
	}

	if err := s.store.PersistAbandonTask(ctx, AbandonTaskPersist{
		TaskID:     req.TaskID,
		InstanceID: instanceID,
		Reason:     req.Reason,
	}); err != nil {
		return nil, err
	}

	return &AbandonTaskResp{
		TaskID:           req.TaskID,
		InstanceID:       instanceID,
		RoomDefinitionID: task.MatchedRoomDefinitionID,
		Status:           "failed",
	}, nil
}

// --- 5. get-deliverable ---

type ReviewRecordFull struct {
	ReviewID           string
	Round              int
	Decision           string
	ReviewerID         string
	Score              *float64
	Feedback           string
	SelectedArtifactID string
	CreatedAt          time.Time
}

type ArtifactFull struct {
	ArtifactID       string
	InstanceID       string
	NodeID           string
	ArtifactType     string
	ArtifactRevision int
	Content          json.RawMessage
	ContentHash      string
	CreatedAt        time.Time
}

type DeliverableResp struct {
	TaskID        string                    `json:"task_id"`
	Status        string                    `json:"status"`
	FinalArtifact DeliverableArtifact       `json:"final_artifact"`
	ReviewInfo    *DeliverableReviewInfo    `json:"review_info"`
	VersionInfo   DeliverableVersionInfo    `json:"version_info"`
	History       []DeliverableHistoryEntry `json:"history"`
}

type DeliverableArtifact struct {
	ArtifactID       string          `json:"artifact_id"`
	ArtifactType     string          `json:"artifact_type"`
	ArtifactRevision int             `json:"artifact_revision"`
	Content          json.RawMessage `json:"content"`
	ContentHash      string          `json:"content_hash"`
	GeneratedAt      time.Time       `json:"generated_at"`
}

type DeliverableReviewInfo struct {
	Decision   string    `json:"decision"`
	ReviewerID string    `json:"reviewer_id"`
	ApprovedAt time.Time `json:"approved_at"`
	Score      *float64  `json:"score,omitempty"`
}

type DeliverableVersionInfo struct {
	RevisionRound     int `json:"revision_round"`
	MaxRevisionRounds int `json:"max_revision_rounds"`
}

type DeliverableHistoryEntry struct {
	RevisionRound    int       `json:"revision_round"`
	ArtifactID       string    `json:"artifact_id"`
	ArtifactRevision int       `json:"artifact_revision"`
	GeneratedAt      time.Time `json:"generated_at"`
	ReviewDecision   *string   `json:"review_decision"` // null = 未审核
}

func (s *ReviewService) GetDeliverable(ctx context.Context, taskID string) (*DeliverableResp, error) {
	if taskID == "" {
		return nil, validationErr("task_id", "required")
	}

	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.Status != "pending_review" && task.Status != "approved" && task.Status != "closed" {
		return nil, ErrConflict
	}

	// Locate final artifact.
	var finalArtifact *ArtifactFull
	var latestReview *ReviewRecordFull

	// Path A: approved/closed → check selected_artifact_id.
	if task.Status == "approved" || task.Status == "closed" {
		review, err := s.store.GetLatestReviewFull(ctx, taskID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		latestReview = review
		if review != nil && review.SelectedArtifactID != "" {
			art, err := s.store.GetArtifactByID(ctx, review.SelectedArtifactID)
			if err != nil {
				return nil, err
			}
			// Verify artifact belongs to this task's latest completed instance.
			inst, instErr := s.store.GetLatestCompletedInstance(ctx, taskID)
			if instErr != nil && !errors.Is(instErr, ErrNotFound) {
				return nil, instErr
			}
			if inst != nil && art.InstanceID == inst.InstanceID {
				finalArtifact = art
			}
			// If artifact doesn't belong to this task's instance, fall through to Path B.
		}
	}

	// Path B: fallback to is_final node.
	if finalArtifact == nil {
		inst, err := s.store.GetLatestCompletedInstance(ctx, taskID)
		if err != nil {
			return nil, err
		}
		finalNodeID, err := s.resolveFinalNode(ctx, inst.WorkflowPath)
		if err != nil {
			return nil, err
		}
		art, err := s.store.GetFinalArtifact(ctx, inst.InstanceID, finalNodeID)
		if err != nil {
			return nil, err
		}
		finalArtifact = art
	}

	// Build review_info (null when pending_review).
	var reviewInfo *DeliverableReviewInfo
	if task.Status == "approved" || task.Status == "closed" {
		if latestReview == nil {
			r, err := s.store.GetLatestReviewFull(ctx, taskID)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return nil, err
			}
			latestReview = r
		}
		inst, err := s.store.GetLatestCompletedInstance(ctx, taskID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if latestReview != nil && inst != nil && latestReview.Round == inst.Revision {
			reviewInfo = &DeliverableReviewInfo{
				Decision:   latestReview.Decision,
				ReviewerID: latestReview.ReviewerID,
				ApprovedAt: latestReview.CreatedAt,
				Score:      latestReview.Score,
			}
		}
	}

	// Build version_info.
	room, err := s.store.GetRoomDefinition(ctx, task.MatchedRoomDefinitionID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	maxRevRounds := 3
	if room != nil {
		maxRevRounds = parseMaxRevisionRounds(room.InstancePolicy)
	}
	inst, err := s.store.GetLatestCompletedInstance(ctx, taskID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	revisionRound := 1
	if inst != nil {
		revisionRound = inst.Revision
	}

	// Build history.
	history, err := s.buildDeliverableHistory(ctx, taskID)
	if err != nil {
		return nil, err
	}

	return &DeliverableResp{
		TaskID: taskID,
		Status: task.Status,
		FinalArtifact: DeliverableArtifact{
			ArtifactID:       finalArtifact.ArtifactID,
			ArtifactType:     finalArtifact.ArtifactType,
			ArtifactRevision: finalArtifact.ArtifactRevision,
			Content:          finalArtifact.Content,
			ContentHash:      finalArtifact.ContentHash,
			GeneratedAt:      finalArtifact.CreatedAt,
		},
		ReviewInfo: reviewInfo,
		VersionInfo: DeliverableVersionInfo{
			RevisionRound:     revisionRound,
			MaxRevisionRounds: maxRevRounds,
		},
		History: history,
	}, nil
}

func (s *ReviewService) resolveFinalNode(ctx context.Context, workflowTemplateID string) (string, error) {
	stepsJSON, err := s.store.GetWorkflowStepsRaw(ctx, workflowTemplateID)
	if err != nil {
		return "", err
	}
	var steps []struct {
		NodeTemplateID string `json:"node_template_id"`
		IsFinal        bool   `json:"is_final"`
	}
	if err := json.Unmarshal(stepsJSON, &steps); err != nil {
		return "", fmt.Errorf("parse workflow steps: %w", err)
	}
	for _, step := range steps {
		if step.IsFinal {
			return step.NodeTemplateID, nil
		}
	}
	return "", fmt.Errorf("no is_final step in workflow %s", workflowTemplateID)
}

func (s *ReviewService) buildDeliverableHistory(ctx context.Context, taskID string) ([]DeliverableHistoryEntry, error) {
	instances, err := s.store.ListCompletedInstances(ctx, taskID)
	if err != nil {
		return nil, err
	}
	reviews, err := s.store.ListReviewsByTask(ctx, taskID)
	if err != nil {
		return nil, err
	}

	reviewByRound := map[int]string{}
	for _, r := range reviews {
		reviewByRound[r.Round] = r.Decision
	}

	var history []DeliverableHistoryEntry
	for _, inst := range instances {
		finalNodeID, err := s.resolveFinalNode(ctx, inst.WorkflowPath)
		if err != nil {
			continue // workflow parse error → skip this round
		}
		art, err := s.store.GetFinalArtifact(ctx, inst.InstanceID, finalNodeID)
		if errors.Is(err, ErrNotFound) {
			continue // no final artifact for this round → skip
		}
		if err != nil {
			return nil, err // real DB error → abort
		}

		var decision *string
		if d, ok := reviewByRound[inst.Revision]; ok {
			decision = &d
		}
		history = append(history, DeliverableHistoryEntry{
			RevisionRound:    inst.Revision,
			ArtifactID:       art.ArtifactID,
			ArtifactRevision: art.ArtifactRevision,
			GeneratedAt:      art.CreatedAt,
			ReviewDecision:   decision,
		})
	}
	if history == nil {
		history = []DeliverableHistoryEntry{}
	}
	return history, nil
}
