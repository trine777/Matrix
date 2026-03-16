package service

import (
	"context"
	"fmt"
)

// PromoteStore abstracts release queries needed for promote/rollback.
// PromoteRelease and RollbackRelease MUST execute atomically (single transaction).
type PromoteStore interface {
	GetRelease(ctx context.Context, releaseID string) (*ReleaseView, error)
	GetActiveRelease(ctx context.Context, targetEnv, bundleKey string) (*ReleaseView, error)

	// PromoteRelease atomically: old active → superseded, staged → active.
	// supersededReleaseID may be empty if there is no current active release.
	PromoteRelease(ctx context.Context, stagedReleaseID, supersededReleaseID string) error

	// RollbackRelease atomically: create new rollback release as active, old active → rolled_back.
	RollbackRelease(ctx context.Context, p CreateReleaseParams, rolledBackReleaseID, rollbackReason string) error
}

// ReleaseView is a minimal release projection used by promote/rollback logic.
type ReleaseView struct {
	ReleaseID       string
	TargetEnv       string
	BundleID        string
	BundleKey       string
	BundleVersion   string
	Status          string
	LifecycleAction string
	PublishProfile  string
}

// PromoteReq is the request to promote a staged release to active.
type PromoteReq struct {
	ReleaseID string
}

// PromoteResult is the outcome of a promote operation.
type PromoteResult struct {
	PromotedReleaseID   string `json:"promoted_release_id"`
	SupersededReleaseID string `json:"superseded_release_id,omitempty"`
}

// RollbackReq is the request to roll back the active release to a historical release's bundle.
type RollbackReq struct {
	TargetEnv           string
	BundleKey           string
	RollbackToReleaseID string // which historical release's bundle to restore
	NewReleaseID        string // caller-provided ID for the new rollback release
	RollbackReason      string
}

// RollbackResult is the outcome of a rollback operation.
type RollbackResult struct {
	RolledBackReleaseID string `json:"rolled_back_release_id"`
	NewActiveReleaseID  string `json:"new_active_release_id"`
}

// PromoteService handles release promotion and rollback.
type PromoteService struct {
	store PromoteStore
}

// NewPromoteService creates a promote service.
func NewPromoteService(store PromoteStore) *PromoteService {
	return &PromoteService{store: store}
}

// Promote transitions a staged release to active and supersedes the current active release.
// The status switch is atomic — either both updates succeed or neither does.
func (s *PromoteService) Promote(ctx context.Context, req PromoteReq) (*PromoteResult, error) {
	release, err := s.store.GetRelease(ctx, req.ReleaseID)
	if err != nil {
		return nil, fmt.Errorf("get release: %w", err)
	}
	if release.Status != "staged" {
		return nil, fmt.Errorf("release %s is %q, expected staged", req.ReleaseID, release.Status)
	}

	result := &PromoteResult{PromotedReleaseID: req.ReleaseID}

	// Find current active release for this env+bundle, if any.
	var supersededID string
	active, err := s.store.GetActiveRelease(ctx, release.TargetEnv, release.BundleKey)
	if err != nil && err != ErrNotFound {
		return nil, fmt.Errorf("get active release: %w", err)
	}
	if active != nil {
		supersededID = active.ReleaseID
		result.SupersededReleaseID = supersededID
	}

	// Atomic switch: old active → superseded, staged → active.
	if err := s.store.PromoteRelease(ctx, req.ReleaseID, supersededID); err != nil {
		return nil, fmt.Errorf("promote release: %w", err)
	}

	return result, nil
}

// Rollback creates a new release that restores a historical release's bundle,
// and marks the current active release as rolled_back.
// This implements Option B from the spec: new release with rollback_of_release_id
// pointing at the rolled-back release, bundle info from the rollback target.
// The entire operation is atomic.
func (s *PromoteService) Rollback(ctx context.Context, req RollbackReq) (*RollbackResult, error) {
	if req.RollbackToReleaseID == "" {
		return nil, fmt.Errorf("rollback_to_release_id is required")
	}

	// Look up the rollback target to get its bundle info.
	target, err := s.store.GetRelease(ctx, req.RollbackToReleaseID)
	if err != nil {
		if err == ErrNotFound {
			return nil, fmt.Errorf("rollback target release %s not found", req.RollbackToReleaseID)
		}
		return nil, fmt.Errorf("get rollback target: %w", err)
	}

	// Validate rollback target belongs to the same bundle line and environment.
	if target.BundleKey != req.BundleKey {
		return nil, fmt.Errorf("rollback target %s has bundle_key %q, expected %q",
			req.RollbackToReleaseID, target.BundleKey, req.BundleKey)
	}
	if target.TargetEnv != req.TargetEnv {
		return nil, fmt.Errorf("rollback target %s has target_env %q, expected %q",
			req.RollbackToReleaseID, target.TargetEnv, req.TargetEnv)
	}

	// Find the current active release.
	active, err := s.store.GetActiveRelease(ctx, req.TargetEnv, req.BundleKey)
	if err != nil {
		if err == ErrNotFound {
			return nil, fmt.Errorf("no active release for env=%s bundle=%s", req.TargetEnv, req.BundleKey)
		}
		return nil, fmt.Errorf("get active release: %w", err)
	}

	// Atomic: create rollback release (with target's bundle) + mark old active as rolled_back.
	if err := s.store.RollbackRelease(ctx, CreateReleaseParams{
		ReleaseID:           req.NewReleaseID,
		TargetEnv:           req.TargetEnv,
		BundleID:            target.BundleID,
		BundleKey:           target.BundleKey,
		BundleVersion:       target.BundleVersion,
		Status:              "active",
		LifecycleAction:     "rollback",
		PublishProfile:      target.PublishProfile,
		RollbackOfReleaseID: active.ReleaseID,
	}, active.ReleaseID, req.RollbackReason); err != nil {
		return nil, fmt.Errorf("rollback release: %w", err)
	}

	return &RollbackResult{
		RolledBackReleaseID: active.ReleaseID,
		NewActiveReleaseID:  req.NewReleaseID,
	}, nil
}
