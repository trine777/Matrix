package pgstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/windborneos/matrix/internal/service"
)

// PromoteStore implements service.PromoteStore backed by PostgreSQL.
type PromoteStore struct {
	pool Pool
}

// NewPromoteStore creates a PromoteStore backed by the given pool.
func NewPromoteStore(pool Pool) *PromoteStore {
	return &PromoteStore{pool: pool}
}

func (s *PromoteStore) GetRelease(ctx context.Context, releaseID string) (*service.ReleaseView, error) {
	r, err := New(s.pool).GetRelease(ctx, releaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return releaseToView(r), nil
}

func (s *PromoteStore) GetActiveRelease(ctx context.Context, targetEnv, bundleKey string) (*service.ReleaseView, error) {
	r, err := New(s.pool).GetActiveRelease(ctx, GetActiveReleaseParams{
		TargetEnv: targetEnv,
		BundleKey: bundleKey,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return releaseToView(r), nil
}

// PromoteRelease atomically switches staged → active and old active → superseded.
func (s *PromoteStore) PromoteRelease(ctx context.Context, stagedReleaseID, supersededReleaseID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// Supersede old active first (if any).
	if supersededReleaseID != "" {
		if _, err := q.UpdateReleaseStatus(ctx, UpdateReleaseStatusParams{
			ReleaseID: supersededReleaseID,
			Status:    ReleaseStatusSuperseded,
		}); err != nil {
			return fmt.Errorf("supersede %s: %w", supersededReleaseID, err)
		}
	}

	// Activate the staged release.
	if _, err := q.UpdateReleaseStatus(ctx, UpdateReleaseStatusParams{
		ReleaseID: stagedReleaseID,
		Status:    ReleaseStatusActive,
	}); err != nil {
		return fmt.Errorf("activate %s: %w", stagedReleaseID, err)
	}

	return tx.Commit(ctx)
}

// RollbackRelease atomically creates a new rollback release and marks the old active as rolled_back.
func (s *PromoteStore) RollbackRelease(ctx context.Context, p service.CreateReleaseParams, rolledBackReleaseID, rollbackReason string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// Demote old active first — clears the partial unique index slot.
	if _, err := q.UpdateReleaseStatus(ctx, UpdateReleaseStatusParams{
		ReleaseID:     rolledBackReleaseID,
		Status:        ReleaseStatusRolledBack,
		FailureReason: optText(rollbackReason),
	}); err != nil {
		return fmt.Errorf("mark %s rolled_back: %w", rolledBackReleaseID, err)
	}

	// Now create the new rollback release as active.
	if _, err := q.CreateRelease(ctx, CreateReleaseParams{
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
	}); err != nil {
		return fmt.Errorf("create rollback release: %w", err)
	}

	return tx.Commit(ctx)
}

func releaseToView(r Release) *service.ReleaseView {
	v := &service.ReleaseView{
		ReleaseID:     r.ReleaseID,
		TargetEnv:     r.TargetEnv,
		BundleID:      r.BundleID,
		BundleKey:     r.BundleKey,
		BundleVersion: r.BundleVersion,
		Status:        string(r.Status),
	}
	if r.LifecycleAction.Valid {
		v.LifecycleAction = string(r.LifecycleAction.LifecycleAction)
	}
	if r.PublishProfile.Valid {
		v.PublishProfile = r.PublishProfile.String
	}
	return v
}
