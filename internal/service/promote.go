package service

import (
	"context"
	"fmt"
)

// PromoteStore abstracts release queries needed for promote/rollback.
type PromoteStore interface {
	GetRelease(ctx context.Context, releaseID string) (*ReleaseView, error)
	GetActiveRelease(ctx context.Context, targetEnv, bundleKey string) (*ReleaseView, error)
	UpdateReleaseStatus(ctx context.Context, releaseID, status, failureReason string) error
	CreateRelease(ctx context.Context, p CreateReleaseParams) error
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
	PromotedReleaseID  string `json:"promoted_release_id"`
	SupersededReleaseID string `json:"superseded_release_id,omitempty"`
}

// RollbackReq is the request to roll back the active release.
type RollbackReq struct {
	TargetEnv        string
	BundleKey        string
	NewReleaseID     string // caller-provided ID for the new rollback release
	RollbackReason   string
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
	active, err := s.store.GetActiveRelease(ctx, release.TargetEnv, release.BundleKey)
	if err != nil && err != ErrNotFound {
		return nil, fmt.Errorf("get active release: %w", err)
	}

	// Supersede the current active release.
	if active != nil {
		if err := s.store.UpdateReleaseStatus(ctx, active.ReleaseID, "superseded", ""); err != nil {
			return nil, fmt.Errorf("supersede active release %s: %w", active.ReleaseID, err)
		}
		result.SupersededReleaseID = active.ReleaseID
	}

	// Activate the staged release.
	if err := s.store.UpdateReleaseStatus(ctx, req.ReleaseID, "active", ""); err != nil {
		return nil, fmt.Errorf("activate release %s: %w", req.ReleaseID, err)
	}

	return result, nil
}

// Rollback creates a new rollback release that takes over from the current active release.
// This implements Option B from the spec: create a new release with rollback_of_release_id,
// rather than reactivating a previous release, for cleaner audit trail.
func (s *PromoteService) Rollback(ctx context.Context, req RollbackReq) (*RollbackResult, error) {
	// Find the current active release.
	active, err := s.store.GetActiveRelease(ctx, req.TargetEnv, req.BundleKey)
	if err != nil {
		if err == ErrNotFound {
			return nil, fmt.Errorf("no active release for env=%s bundle=%s", req.TargetEnv, req.BundleKey)
		}
		return nil, fmt.Errorf("get active release: %w", err)
	}

	// Create the new rollback release pointing at the same bundle.
	if err := s.store.CreateRelease(ctx, CreateReleaseParams{
		ReleaseID:           req.NewReleaseID,
		TargetEnv:           req.TargetEnv,
		BundleID:            active.BundleID,
		BundleKey:           active.BundleKey,
		BundleVersion:       active.BundleVersion,
		Status:              "active",
		LifecycleAction:     "rollback",
		PublishProfile:      active.PublishProfile,
		RollbackOfReleaseID: active.ReleaseID,
	}); err != nil {
		return nil, fmt.Errorf("create rollback release: %w", err)
	}

	// Mark the old active release as rolled_back.
	if err := s.store.UpdateReleaseStatus(ctx, active.ReleaseID, "rolled_back", req.RollbackReason); err != nil {
		return nil, fmt.Errorf("mark release %s as rolled_back: %w", active.ReleaseID, err)
	}

	return &RollbackResult{
		RolledBackReleaseID: active.ReleaseID,
		NewActiveReleaseID:  req.NewReleaseID,
	}, nil
}
