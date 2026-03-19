package pgstore

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/service"
)

// ReviewStore implements service.ReviewStore backed by PostgreSQL.
type ReviewStore struct {
	pool Pool
	repo *Repository
}

func NewReviewStore(pool Pool, repo *Repository) *ReviewStore {
	return &ReviewStore{pool: pool, repo: repo}
}

// --- Auth ---

func (s *ReviewStore) CheckReviewerACL(ctx context.Context, reviewerID, roomDefID string) error {
	q := New(s.pool)
	_, err := q.CheckReviewerACL(ctx, CheckReviewerACLParams{
		ReviewerID:       reviewerID,
		RoomDefinitionID: roomDefID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	return err
}

// --- Lookups (delegate to shared queries) ---

func (s *ReviewStore) GetTask(ctx context.Context, taskID string) (*service.TaskInfo, error) {
	q := New(s.pool)
	t, err := q.GetTask(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	matchedRoom := ""
	if t.MatchedRoomDefinitionID.Valid {
		matchedRoom = t.MatchedRoomDefinitionID.String
	}
	return &service.TaskInfo{
		TaskID:                  t.TaskID,
		TaskType:                t.TaskType,
		RequesterID:             t.RequesterID,
		Status:                  string(t.Status),
		MatchedRoomDefinitionID: matchedRoom,
		InputPayload:            t.InputPayload,
		CurrentRevision:         int(t.CurrentRevision),
	}, nil
}

func (s *ReviewStore) GetRoomDefinition(ctx context.Context, id string) (*service.RoomDefInfo, error) {
	q := New(s.pool)
	room, err := q.GetRoomDefinition(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.RoomDefInfo{
		RoomDefinitionID: room.RoomDefinitionID,
		RoomKey:          room.RoomKey,
		InstancePolicy:   room.InstancePolicy,
	}, nil
}

func (s *ReviewStore) GetInstance(ctx context.Context, instanceID string) (*service.InstanceInfo, error) {
	q := New(s.pool)
	inst, err := q.GetRoomInstance(ctx, instanceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.InstanceInfo{
		InstanceID:       inst.InstanceID,
		RoomDefinitionID: inst.RoomDefinitionID,
		TaskID:           inst.TaskID,
		Revision:         int(inst.Revision),
		Status:           string(inst.Status),
	}, nil
}

func (s *ReviewStore) GetLatestCompletedInstance(ctx context.Context, taskID string) (*service.InstanceInfo, error) {
	q := New(s.pool)
	instances, err := q.ListRoomInstancesByTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	// Find latest completed instance (highest revision with status=completed).
	var best *RoomInstance
	for i := range instances {
		if instances[i].Status == RoomInstanceStatusCompleted {
			if best == nil || instances[i].Revision > best.Revision {
				best = &instances[i]
			}
		}
	}
	if best == nil {
		return nil, service.ErrNotFound
	}
	return &service.InstanceInfo{
		InstanceID:       best.InstanceID,
		RoomDefinitionID: best.RoomDefinitionID,
		TaskID:           best.TaskID,
		Revision:         int(best.Revision),
		Status:           string(best.Status),
		WorkflowPath:     best.WorkflowPath,
	}, nil
}

func (s *ReviewStore) ListArtifactsByInstance(ctx context.Context, instanceID string) ([]service.ArtifactSummary, error) {
	q := New(s.pool)
	arts, err := q.ListArtifactsByInstance(ctx, instanceID)
	if err != nil {
		return nil, err
	}
	result := make([]service.ArtifactSummary, len(arts))
	for i, a := range arts {
		result[i] = service.ArtifactSummary{
			ArtifactID:       a.ArtifactID,
			NodeID:           a.NodeID,
			ArtifactType:     a.ArtifactType,
			ArtifactRevision: int(a.ArtifactRevision),
			ContentHash:      a.ContentHash,
		}
	}
	return result, nil
}

func (s *ReviewStore) ListReviewsByTask(ctx context.Context, taskID string) ([]service.ReviewInfo, error) {
	q := New(s.pool)
	reviews, err := q.ListReviewsByTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	result := make([]service.ReviewInfo, len(reviews))
	for i, r := range reviews {
		var score *float64
		if r.Score.Valid {
			score = &r.Score.Float64
		}
		result[i] = service.ReviewInfo{
			ReviewID:   r.ReviewID,
			Round:      int(r.Round),
			Decision:   string(r.Decision),
			ReviewerID: r.ReviewerID,
			Score:      score,
			CreatedAt:  r.CreatedAt,
		}
	}
	return result, nil
}

func (s *ReviewStore) HasReviewRecord(ctx context.Context, taskID string) (bool, error) {
	q := New(s.pool)
	_, err := q.GetLatestReview(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *ReviewStore) MaxRevision(ctx context.Context, taskID string) (int, error) {
	q := New(s.pool)
	instances, err := q.ListRoomInstancesByTask(ctx, taskID)
	if err != nil {
		return 0, err
	}
	maxRev := 0
	for _, inst := range instances {
		if int(inst.Revision) > maxRev {
			maxRev = int(inst.Revision)
		}
	}
	return maxRev, nil
}

// --- Idempotency ---

func (s *ReviewStore) CheckIdempotency(ctx context.Context, key, bodyHash string) (*service.IdempotencyHit, error) {
	rec, isRepeat, err := s.repo.CheckIdempotency(ctx, key, bodyHash)
	if err != nil {
		if errors.Is(err, ErrIdempotencyConflict) {
			return nil, service.ErrIdempotencyMiss
		}
		return nil, err
	}
	if isRepeat {
		return &service.IdempotencyHit{
			Response:   rec.Response,
			StatusCode: int(rec.StatusCode),
		}, nil
	}
	return nil, nil
}

func (s *ReviewStore) RecordIdempotency(ctx context.Context, key, endpoint, bodyHash string, response json.RawMessage, statusCode int) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := s.repo.RecordIdempotency(ctx, tx, key, endpoint, bodyHash, response, int32(statusCode)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// --- Transactional: PersistReviewSubmit ---

func (s *ReviewStore) PersistReviewSubmit(ctx context.Context, p service.ReviewSubmitPersist) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// Create ReviewRecord.
	decision := ReviewDecision(p.Decision)
	_, err = q.CreateReviewRecord(ctx, CreateReviewRecordParams{
		ReviewID:           p.ReviewID,
		TaskID:             p.TaskID,
		InstanceID:         pgtype.Text{String: p.InstanceID, Valid: true},
		Round:              int32(p.Round),
		Decision:           decision,
		ReviewerID:         p.ReviewerID,
		Score:              pgtype.Float8{Float64: derefFloat(p.Score), Valid: p.Score != nil},
		Feedback:           pgtype.Text{String: p.Feedback, Valid: p.Feedback != ""},
		SelectedArtifactID: pgtype.Text{String: p.SelectedArtifactID, Valid: p.SelectedArtifactID != ""},
	})
	if err != nil {
		return fmt.Errorf("create review record: %w", err)
	}

	// Update Task.current_review_ref.
	if err := q.UpdateTaskReviewRef(ctx, UpdateTaskReviewRefParams{
		TaskID:           p.TaskID,
		CurrentReviewRef: pgtype.Text{String: p.ReviewID, Valid: true},
	}); err != nil {
		return fmt.Errorf("update review ref: %w", err)
	}

	instanceID := p.InstanceID

	switch p.Branch {
	case "approved":
		// T8: pending_review → approved.
		_, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusApproved,
		})
		if err != nil {
			return fmt.Errorf("T8: %w", err)
		}
		if err := s.writeEventLog(ctx, q, instanceID, p.TaskID, "task", "T8", "pending_review", "approved"); err != nil {
			return err
		}

	case "rejected":
		// T10: pending_review → rejected.
		_, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusRejected,
		})
		if err != nil {
			return fmt.Errorf("T10: %w", err)
		}
		if err := s.writeEventLog(ctx, q, instanceID, p.TaskID, "task", "T10", "pending_review", "rejected"); err != nil {
			return err
		}

		// T12: rejected → accepted (instant transition).
		_, err = q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusAccepted,
		})
		if err != nil {
			return fmt.Errorf("T12: %w", err)
		}
		if err := s.writeEventLog(ctx, q, instanceID, p.TaskID, "task", "T12", "rejected", "accepted"); err != nil {
			return err
		}

	case "force_select":
		// T9: pending_review → approved.
		_, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusApproved,
		})
		if err != nil {
			return fmt.Errorf("T9: %w", err)
		}
		if err := s.writeEventLog(ctx, q, instanceID, p.TaskID, "task", "T9", "pending_review", "approved"); err != nil {
			return err
		}

	default:
		return fmt.Errorf("unknown review-submit branch: %s", p.Branch)
	}

	return tx.Commit(ctx)
}

// --- Transactional: PersistCloseTask ---

func (s *ReviewStore) PersistCloseTask(ctx context.Context, p service.CloseTaskPersist) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// T13: approved → closed.
	_, err = q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
		TaskID: p.TaskID,
		Status: TaskStatusClosed,
	})
	if err != nil {
		return fmt.Errorf("T13: %w", err)
	}

	// Get an instance for the event log.
	instances, err := q.ListRoomInstancesByTask(ctx, p.TaskID)
	if err != nil {
		return err
	}
	instanceID := ""
	if len(instances) > 0 {
		instanceID = instances[len(instances)-1].InstanceID
	}

	if err := s.writeEventLog(ctx, q, instanceID, p.TaskID, "task", "T13", "approved", "closed"); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// --- Transactional: PersistAbandonTask ---

func (s *ReviewStore) PersistAbandonTask(ctx context.Context, p service.AbandonTaskPersist) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// T11: pending_review → failed.
	_, err = q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
		TaskID: p.TaskID,
		Status: TaskStatusFailed,
	})
	if err != nil {
		return fmt.Errorf("T11: %w", err)
	}

	instanceID := p.InstanceID
	if instanceID == "" {
		instanceID = "unknown"
	}

	if err := s.writeEventLog(ctx, q, instanceID, p.TaskID, "task", "T11", "pending_review", "failed"); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// --- Deliverable lookups ---

func (s *ReviewStore) GetLatestReviewFull(ctx context.Context, taskID string) (*service.ReviewRecordFull, error) {
	q := New(s.pool)
	r, err := q.GetLatestReview(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var score *float64
	if r.Score.Valid {
		score = &r.Score.Float64
	}
	selectedArtifactID := ""
	if r.SelectedArtifactID.Valid {
		selectedArtifactID = r.SelectedArtifactID.String
	}
	return &service.ReviewRecordFull{
		ReviewID:           r.ReviewID,
		Round:              int(r.Round),
		Decision:           string(r.Decision),
		ReviewerID:         r.ReviewerID,
		Score:              score,
		Feedback:           r.Feedback.String,
		SelectedArtifactID: selectedArtifactID,
		CreatedAt:          r.CreatedAt,
	}, nil
}

func (s *ReviewStore) GetArtifactByID(ctx context.Context, artifactID string) (*service.ArtifactFull, error) {
	q := New(s.pool)
	a, err := q.GetArtifact(ctx, artifactID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return mapArtifactFull(a), nil
}

func (s *ReviewStore) GetFinalArtifact(ctx context.Context, instanceID, nodeID string) (*service.ArtifactFull, error) {
	q := New(s.pool)
	a, err := q.GetLatestArtifact(ctx, GetLatestArtifactParams{
		InstanceID: instanceID,
		NodeID:     nodeID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return mapArtifactFull(a), nil
}

func (s *ReviewStore) GetWorkflowStepsRaw(ctx context.Context, workflowTemplateID string) (json.RawMessage, error) {
	q := New(s.pool)
	wf, err := q.GetWorkflowTemplate(ctx, workflowTemplateID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return wf.Steps, nil
}

func (s *ReviewStore) ListCompletedInstances(ctx context.Context, taskID string) ([]service.InstanceInfo, error) {
	q := New(s.pool)
	instances, err := q.ListCompletedInstancesByTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	result := make([]service.InstanceInfo, len(instances))
	for i, inst := range instances {
		result[i] = service.InstanceInfo{
			InstanceID:       inst.InstanceID,
			RoomDefinitionID: inst.RoomDefinitionID,
			TaskID:           inst.TaskID,
			Revision:         int(inst.Revision),
			Status:           string(inst.Status),
			WorkflowPath:     inst.WorkflowPath,
		}
	}
	return result, nil
}

func mapArtifactFull(a Artifact) *service.ArtifactFull {
	return &service.ArtifactFull{
		ArtifactID:       a.ArtifactID,
		InstanceID:       a.InstanceID,
		NodeID:           a.NodeID,
		ArtifactType:     a.ArtifactType,
		ArtifactRevision: int(a.ArtifactRevision),
		Content:          a.Content,
		ContentHash:      a.ContentHash,
		CreatedAt:        a.CreatedAt,
	}
}

// --- Helpers ---

func derefFloat(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func (s *ReviewStore) writeEventLog(ctx context.Context, q *Queries, instanceID, taskID, entity, transitionID, fromState, toState string) error {
	b := make([]byte, 8)
	_, _ = crand.Read(b)
	eventID := "evt-" + hex.EncodeToString(b)
	_, err := q.CreateEventLog(ctx, CreateEventLogParams{
		EventID:      eventID,
		InstanceID:   instanceID,
		TaskID:       taskID,
		EventType:    "state_transition",
		Entity:       EventEntity(entity),
		FromState:    pgtype.Text{String: fromState, Valid: true},
		ToState:      pgtype.Text{String: toState, Valid: true},
		TransitionID: pgtype.Text{String: transitionID, Valid: true},
		EmittedBy:    EventEmitterReviewer,
	})
	return err
}
