package pgstore

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/service"
)

// PublishStore implements service.PublishStore backed by PostgreSQL.
type PublishStore struct {
	pool Pool
}

// NewPublishStore creates a PublishStore backed by the given pool.
func NewPublishStore(pool Pool) *PublishStore {
	return &PublishStore{pool: pool}
}

// --- Release ledger ---

func (s *PublishStore) CreateRelease(ctx context.Context, p service.CreateReleaseParams) error {
	_, err := New(s.pool).CreateRelease(ctx, CreateReleaseParams{
		ReleaseID:           p.ReleaseID,
		TargetEnv:           p.TargetEnv,
		BundleID:            p.BundleID,
		BundleKey:           p.BundleKey,
		BundleVersion:       p.BundleVersion,
		Status:              ReleaseStatus(p.Status),
		LifecycleAction:     NullLifecycleAction{LifecycleAction: LifecycleAction(p.LifecycleAction), Valid: p.LifecycleAction != ""},
		PublishProfile:      optText(p.PublishProfile),
		SupersedesReleaseID: optText(p.SupersedesReleaseID),
		RollbackOfReleaseID: optText(p.RollbackOfReleaseID),
	})
	return err
}

func (s *PublishStore) UpdateReleaseStatus(ctx context.Context, releaseID, status, failureReason string) error {
	_, err := New(s.pool).UpdateReleaseStatus(ctx, UpdateReleaseStatusParams{
		ReleaseID:     releaseID,
		Status:        ReleaseStatus(status),
		FailureReason: optText(failureReason),
	})
	return err
}

func (s *PublishStore) RecordPublishResult(ctx context.Context, p service.RecordPublishResultParams) error {
	_, err := New(s.pool).CreatePublishResult(ctx, CreatePublishResultParams{
		PublishResultID: p.PublishResultID,
		ReleaseID:       p.ReleaseID,
		AssetType:       p.AssetType,
		AssetID:         p.AssetID,
		AssetKey:        p.AssetKey,
		AssetVersion:    int32(p.AssetVersion),
		Action:          PublishAction(p.Action),
		Result:          PublishOutcome(p.Result),
		Message:         optText(p.Message),
	})
	return err
}

// --- Asset content reads for replay detection ---

func (s *PublishStore) GetSkillContent(ctx context.Context, id string) (service.RegisterSkillReq, error) {
	sk, err := New(s.pool).GetSkillSpec(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.RegisterSkillReq{}, service.ErrNotFound
	}
	if err != nil {
		return service.RegisterSkillReq{}, err
	}
	return service.RegisterSkillReq{
		SkillSpecID:  sk.SkillSpecID,
		SkillKey:     sk.SkillKey,
		Version:      int(sk.Version),
		SupersedesID: textToString(sk.SupersedesID),
		Name:         sk.Name,
		Skeleton:     sk.Skeleton,
		Expression:   sk.Expression,
		Constraints:  sk.Constraints,
	}, nil
}

func (s *PublishStore) GetCellContent(ctx context.Context, id string) (service.RegisterCellReq, error) {
	c, err := New(s.pool).GetCellSpec(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.RegisterCellReq{}, service.ErrNotFound
	}
	if err != nil {
		return service.RegisterCellReq{}, err
	}
	return service.RegisterCellReq{
		CellSpecID:     c.CellSpecID,
		CellKey:        c.CellKey,
		Version:        int(c.Version),
		SupersedesID:   textToString(c.SupersedesID),
		Goal:           c.Goal,
		InputSchema:    c.InputSchema,
		OutputSchema:   c.OutputSchema,
		SkillRefs:      c.SkillRefs,
		Plan:           c.Plan,
		RetryPolicy:    c.RetryPolicy,
		ExitConditions: c.ExitConditions,
		QualityChecks:  bytesToRaw(c.QualityChecks),
		FallbackPolicy: bytesToRaw(c.FallbackPolicy),
	}, nil
}

func (s *PublishStore) GetNodeTemplateContent(ctx context.Context, id string) (service.RegisterNodeTemplateReq, error) {
	n, err := New(s.pool).GetNodeTemplate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.RegisterNodeTemplateReq{}, service.ErrNotFound
	}
	if err != nil {
		return service.RegisterNodeTemplateReq{}, err
	}
	return service.RegisterNodeTemplateReq{
		NodeTemplateID:       n.NodeTemplateID,
		NodeKey:              n.NodeKey,
		Version:              int(n.Version),
		SupersedesID:         textToString(n.SupersedesID),
		Name:                 n.Name,
		NodeType:             string(n.NodeType),
		MainCellID:           n.MainCellID,
		FallbackCellID:       textToString(n.FallbackCellID),
		OutputRequiredFields: n.OutputRequiredFields,
	}, nil
}

func (s *PublishStore) GetWorkflowContent(ctx context.Context, id string) (service.RegisterWorkflowReq, error) {
	w, err := New(s.pool).GetWorkflowTemplate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.RegisterWorkflowReq{}, service.ErrNotFound
	}
	if err != nil {
		return service.RegisterWorkflowReq{}, err
	}
	var steps []service.WorkflowStepReq
	if len(w.Steps) > 0 {
		if err := json.Unmarshal(w.Steps, &steps); err != nil {
			return service.RegisterWorkflowReq{}, err
		}
	}
	return service.RegisterWorkflowReq{
		WorkflowTemplateID: w.WorkflowTemplateID,
		WorkflowKey:        w.WorkflowKey,
		Version:            int(w.Version),
		SupersedesID:       textToString(w.SupersedesID),
		Name:               w.Name,
		Steps:              steps,
	}, nil
}

func (s *PublishStore) GetRoomContent(ctx context.Context, id string) (service.RegisterRoomReq, error) {
	r, err := New(s.pool).GetRoomDefinition(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.RegisterRoomReq{}, service.ErrNotFound
	}
	if err != nil {
		return service.RegisterRoomReq{}, err
	}
	return service.RegisterRoomReq{
		RoomDefinitionID:   r.RoomDefinitionID,
		RoomKey:            r.RoomKey,
		Version:            int(r.Version),
		SupersedesID:       textToString(r.SupersedesID),
		AcceptedTaskTypes:  r.AcceptedTaskTypes,
		InputSchema:        r.InputSchema,
		WorkflowPaths:      r.WorkflowPaths,
		CapabilityBindings: r.CapabilityBindings,
		MemorySlots:        r.MemorySlots,
		QualityGates:       r.QualityGates,
		OutputSchema:       r.OutputSchema,
		SeatPolicy:         r.SeatPolicy,
		InstancePolicy:     r.InstancePolicy,
		ReviewPolicy:       bytesToRaw(r.ReviewPolicy),
		DispatchRules:      r.DispatchRules,
		XingjiSpecs:        r.XingjiSpecs,
	}, nil
}

// --- helpers ---

func textToString(t pgtype.Text) string {
	if t.Valid {
		return t.String
	}
	return ""
}

func bytesToRaw(b []byte) json.RawMessage {
	if len(b) == 0 {
		return nil
	}
	return json.RawMessage(b)
}
