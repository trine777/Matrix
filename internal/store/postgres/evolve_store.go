package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/service"
)

// EvolveStore implements service.EvolveStore backed by PostgreSQL.
type EvolveStore struct {
	pool Pool
}

func NewEvolveStore(pool Pool) *EvolveStore {
	return &EvolveStore{pool: pool}
}

func (s *EvolveStore) GetStableRoomByKey(ctx context.Context, roomKey string) (*service.RoomInfo, error) {
	r, err := New(s.pool).GetStableRoomByKey(ctx, roomKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.RoomInfo{
		RoomDefinitionID:   r.RoomDefinitionID,
		RoomKey:            r.RoomKey,
		Version:            r.Version,
		AcceptedTaskTypes:  r.AcceptedTaskTypes,
		InputSchema:        r.InputSchema,
		WorkflowPaths:      r.WorkflowPaths,
		CapabilityBindings: r.CapabilityBindings,
		MemorySlots:        r.MemorySlots,
		QualityGates:       r.QualityGates,
		OutputSchema:       r.OutputSchema,
		SeatPolicy:         r.SeatPolicy,
		InstancePolicy:     r.InstancePolicy,
		ReviewPolicy:       r.ReviewPolicy,
		DispatchRules:      r.DispatchRules,
		XingjiSpecs:        r.XingjiSpecs,
	}, nil
}

func (s *EvolveStore) GetStableWorkflowByKey(ctx context.Context, workflowKey string) (*service.WorkflowInfo, error) {
	w, err := New(s.pool).GetStableWorkflowByKey(ctx, workflowKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.WorkflowInfo{
		WorkflowTemplateID: w.WorkflowTemplateID,
		WorkflowKey:        w.WorkflowKey,
		Version:            w.Version,
		Name:               w.Name,
		Steps:              w.Steps,
	}, nil
}

func (s *EvolveStore) GetMaxWorkflowVersionByKey(ctx context.Context, workflowKey string) (int, error) {
	v, err := New(s.pool).GetMaxWorkflowVersionByKey(ctx, workflowKey)
	return int(v), err
}

func (s *EvolveStore) GetMaxRoomVersionByKey(ctx context.Context, roomKey string) (int, error) {
	v, err := New(s.pool).GetMaxRoomVersionByKey(ctx, roomKey)
	return int(v), err
}

func (s *EvolveStore) NodeTemplateExists(ctx context.Context, id string) error {
	_, err := New(s.pool).GetNodeTemplate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	return err
}

func (s *EvolveStore) GetNodeTemplate(ctx context.Context, id string) (*service.NodeInfo, error) {
	n, err := New(s.pool).GetNodeTemplate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.NodeInfo{
		NodeTemplateID:       n.NodeTemplateID,
		Name:                 n.Name,
		NodeType:             string(n.NodeType),
		MainCellID:           n.MainCellID,
		FallbackCellID:       n.FallbackCellID.String,
		OutputRequiredFields: n.OutputRequiredFields,
	}, nil
}

func (s *EvolveStore) GetCellSpec(ctx context.Context, id string) (*service.CellInfo, error) {
	c, err := New(s.pool).GetCellSpec(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.CellInfo{
		CellSpecID:     c.CellSpecID,
		Goal:           c.Goal,
		InputSchema:    c.InputSchema,
		OutputSchema:   c.OutputSchema,
		SkillRefs:      c.SkillRefs,
		Plan:           c.Plan,
		RetryPolicy:    c.RetryPolicy,
		ExitConditions: c.ExitConditions,
		QualityChecks:  c.QualityChecks,
	}, nil
}

func (s *EvolveStore) GetSkillSpec(ctx context.Context, skillSpecID string) (*service.SkillInfo, error) {
	sk, err := New(s.pool).GetSkillSpec(ctx, skillSpecID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.SkillInfo{
		SkillSpecID: sk.SkillSpecID,
		Name:        sk.Name,
		Version:     int(sk.Version),
		Skeleton:    sk.Skeleton,
		Expression:  sk.Expression,
		Constraints: sk.Constraints,
	}, nil
}

// ApplyPatch atomically creates new workflow + room and deprecates old versions.
func (s *EvolveStore) ApplyPatch(ctx context.Context, p service.ApplyPatchParams) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// Create new workflow.
	stepsJSON, err := json.Marshal(p.NewWorkflow.Steps)
	if err != nil {
		return fmt.Errorf("marshal steps: %w", err)
	}
	if _, err := q.CreateWorkflowTemplate(ctx, CreateWorkflowTemplateParams{
		WorkflowTemplateID: p.NewWorkflow.WorkflowTemplateID,
		WorkflowKey:        p.NewWorkflow.WorkflowKey,
		Version:            int32(p.NewWorkflow.Version),
		Status:             AssetStatusStable,
		SupersedesID:       optText(p.NewWorkflow.SupersedesID),
		Name:               p.NewWorkflow.Name,
		Steps:              stepsJSON,
	}); err != nil {
		return fmt.Errorf("create workflow %s: %w", p.NewWorkflow.WorkflowTemplateID, err)
	}

	// Create new room definition.
	if _, err := q.CreateRoomDefinition(ctx, CreateRoomDefinitionParams{
		RoomDefinitionID:   p.NewRoom.RoomDefinitionID,
		RoomKey:            p.NewRoom.RoomKey,
		Version:            int32(p.NewRoom.Version),
		Status:             AssetStatusStable,
		SupersedesID:       optText(p.NewRoom.SupersedesID),
		AcceptedTaskTypes:  p.NewRoom.AcceptedTaskTypes,
		InputSchema:        p.NewRoom.InputSchema,
		WorkflowPaths:      p.NewRoom.WorkflowPaths,
		CapabilityBindings: p.NewRoom.CapabilityBindings,
		MemorySlots:        p.NewRoom.MemorySlots,
		QualityGates:       p.NewRoom.QualityGates,
		OutputSchema:       p.NewRoom.OutputSchema,
		SeatPolicy:         p.NewRoom.SeatPolicy,
		InstancePolicy:     p.NewRoom.InstancePolicy,
		ReviewPolicy:       nullableJSON(p.NewRoom.ReviewPolicy),
		DispatchRules:      p.NewRoom.DispatchRules,
		XingjiSpecs:        p.NewRoom.XingjiSpecs,
	}); err != nil {
		return fmt.Errorf("create room %s: %w", p.NewRoom.RoomDefinitionID, err)
	}

	// Deprecate old versions only if not staging/prod (where promote handles deprecation).
	if !p.SkipDeprecate {
		if err := q.UpdateWorkflowTemplateStatus(ctx, UpdateWorkflowTemplateStatusParams{
			WorkflowTemplateID: p.DeprecateWfID,
			Status:             AssetStatusDeprecated,
		}); err != nil {
			return fmt.Errorf("deprecate workflow %s: %w", p.DeprecateWfID, err)
		}
		if err := q.UpdateRoomDefinitionStatus(ctx, UpdateRoomDefinitionStatusParams{
			RoomDefinitionID: p.DeprecateRoomID,
			Status:           AssetStatusDeprecated,
		}); err != nil {
			return fmt.Errorf("deprecate room %s: %w", p.DeprecateRoomID, err)
		}
	}

	return tx.Commit(ctx)
}

func (s *EvolveStore) GetActiveReleaseByBundleKey(ctx context.Context, targetEnv, bundleKey string) (string, error) {
	r, err := New(s.pool).GetActiveRelease(ctx, GetActiveReleaseParams{
		TargetEnv: targetEnv,
		BundleKey: bundleKey,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", service.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return r.ReleaseID, nil
}

func (s *EvolveStore) SupersedeRelease(ctx context.Context, releaseID string) error {
	_, err := New(s.pool).UpdateReleaseStatus(ctx, UpdateReleaseStatusParams{
		ReleaseID:     releaseID,
		Status:        ReleaseStatusSuperseded,
		FailureReason: pgtype.Text{},
	})
	return err
}

func (s *EvolveStore) CreateRelease(ctx context.Context, p service.CreateReleaseParams) error {
	_, err := New(s.pool).CreateRelease(ctx, CreateReleaseParams{
		ReleaseID:           p.ReleaseID,
		TargetEnv:           p.TargetEnv,
		BundleID:            p.BundleID,
		BundleKey:           p.BundleKey,
		BundleVersion:       p.BundleVersion,
		Status:              ReleaseStatus(p.Status),
		LifecycleAction:     NullLifecycleAction{LifecycleAction: LifecycleAction(p.LifecycleAction), Valid: p.LifecycleAction != ""},
		PublishProfile:      pgtype.Text{String: "room_patch", Valid: true},
		SupersedesReleaseID: optText(p.SupersedesReleaseID),
		RollbackOfReleaseID: pgtype.Text{},
	})
	return err
}
