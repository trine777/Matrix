package pgstore

import (
	"context"
	"errors"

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

func (s *PromoteStore) UpdateReleaseStatus(ctx context.Context, releaseID, status, failureReason string) error {
	_, err := New(s.pool).UpdateReleaseStatus(ctx, UpdateReleaseStatusParams{
		ReleaseID:     releaseID,
		Status:        ReleaseStatus(status),
		FailureReason: optText(failureReason),
	})
	return err
}

func (s *PromoteStore) CreateRelease(ctx context.Context, p service.CreateReleaseParams) error {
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
