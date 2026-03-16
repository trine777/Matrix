package service

import (
	"context"
	"fmt"
	"testing"
)

// mockPromoteStore implements PromoteStore with atomic semantics for testing.
type mockPromoteStore struct {
	releases map[string]*ReleaseView
	created  []CreateReleaseParams
}

func newMockPromoteStore() *mockPromoteStore {
	return &mockPromoteStore{releases: make(map[string]*ReleaseView)}
}

func (m *mockPromoteStore) addRelease(r ReleaseView) {
	m.releases[r.ReleaseID] = &r
}

func (m *mockPromoteStore) GetRelease(_ context.Context, releaseID string) (*ReleaseView, error) {
	r, ok := m.releases[releaseID]
	if !ok {
		return nil, ErrNotFound
	}
	return r, nil
}

func (m *mockPromoteStore) GetActiveRelease(_ context.Context, targetEnv, bundleKey string) (*ReleaseView, error) {
	for _, r := range m.releases {
		if r.TargetEnv == targetEnv && r.BundleKey == bundleKey && r.Status == "active" {
			return r, nil
		}
	}
	return nil, ErrNotFound
}

// PromoteRelease atomically supersedes old active and activates staged.
func (m *mockPromoteStore) PromoteRelease(_ context.Context, stagedReleaseID, supersededReleaseID string) error {
	if supersededReleaseID != "" {
		r, ok := m.releases[supersededReleaseID]
		if !ok {
			return ErrNotFound
		}
		r.Status = "superseded"
	}
	r, ok := m.releases[stagedReleaseID]
	if !ok {
		return ErrNotFound
	}
	r.Status = "active"
	return nil
}

// RollbackRelease atomically creates rollback release and marks old active as rolled_back.
func (m *mockPromoteStore) RollbackRelease(_ context.Context, p CreateReleaseParams, rolledBackReleaseID, rollbackReason string) error {
	m.releases[p.ReleaseID] = &ReleaseView{
		ReleaseID:       p.ReleaseID,
		TargetEnv:       p.TargetEnv,
		BundleID:        p.BundleID,
		BundleKey:       p.BundleKey,
		BundleVersion:   p.BundleVersion,
		Status:          p.Status,
		LifecycleAction: p.LifecycleAction,
		PublishProfile:  p.PublishProfile,
	}
	m.created = append(m.created, p)

	r, ok := m.releases[rolledBackReleaseID]
	if !ok {
		return ErrNotFound
	}
	r.Status = "rolled_back"
	return nil
}

// --- Promote tests ---

func TestPromote_StagedToActive(t *testing.T) {
	store := newMockPromoteStore()
	store.addRelease(ReleaseView{
		ReleaseID: "rel-1", TargetEnv: "prod", BundleKey: "seo",
		Status: "staged", BundleVersion: "1.0.0",
	})

	svc := NewPromoteService(store)
	result, err := svc.Promote(context.Background(), PromoteReq{ReleaseID: "rel-1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.PromotedReleaseID != "rel-1" {
		t.Errorf("promoted = %s, want rel-1", result.PromotedReleaseID)
	}
	if result.SupersededReleaseID != "" {
		t.Errorf("superseded = %s, want empty (no prior active)", result.SupersededReleaseID)
	}
	if store.releases["rel-1"].Status != "active" {
		t.Errorf("status = %s, want active", store.releases["rel-1"].Status)
	}
}

func TestPromote_SupersedesOldActive(t *testing.T) {
	store := newMockPromoteStore()
	store.addRelease(ReleaseView{
		ReleaseID: "rel-old", TargetEnv: "prod", BundleKey: "seo",
		Status: "active", BundleVersion: "1.0.0",
	})
	store.addRelease(ReleaseView{
		ReleaseID: "rel-new", TargetEnv: "prod", BundleKey: "seo",
		Status: "staged", BundleVersion: "2.0.0",
	})

	svc := NewPromoteService(store)
	result, err := svc.Promote(context.Background(), PromoteReq{ReleaseID: "rel-new"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.SupersededReleaseID != "rel-old" {
		t.Errorf("superseded = %s, want rel-old", result.SupersededReleaseID)
	}
	if store.releases["rel-old"].Status != "superseded" {
		t.Errorf("old status = %s, want superseded", store.releases["rel-old"].Status)
	}
	if store.releases["rel-new"].Status != "active" {
		t.Errorf("new status = %s, want active", store.releases["rel-new"].Status)
	}
}

func TestPromote_RejectsNonStaged(t *testing.T) {
	store := newMockPromoteStore()
	store.addRelease(ReleaseView{
		ReleaseID: "rel-1", TargetEnv: "prod", BundleKey: "seo",
		Status: "built",
	})

	svc := NewPromoteService(store)
	_, err := svc.Promote(context.Background(), PromoteReq{ReleaseID: "rel-1"})
	if err == nil {
		t.Fatal("expected error for non-staged release")
	}
}

func TestPromote_DifferentEnvIsolation(t *testing.T) {
	store := newMockPromoteStore()
	store.addRelease(ReleaseView{
		ReleaseID: "rel-staging", TargetEnv: "staging", BundleKey: "seo",
		Status: "active", BundleVersion: "1.0.0",
	})
	store.addRelease(ReleaseView{
		ReleaseID: "rel-prod", TargetEnv: "prod", BundleKey: "seo",
		Status: "staged", BundleVersion: "2.0.0",
	})

	svc := NewPromoteService(store)
	result, err := svc.Promote(context.Background(), PromoteReq{ReleaseID: "rel-prod"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.SupersededReleaseID != "" {
		t.Errorf("superseded = %s, want empty (different env)", result.SupersededReleaseID)
	}
	if store.releases["rel-staging"].Status != "active" {
		t.Errorf("staging release status = %s, should remain active", store.releases["rel-staging"].Status)
	}
}

// --- Rollback tests ---

func TestRollback_RestoresHistoricalBundle(t *testing.T) {
	store := newMockPromoteStore()
	// v1 was the historical release (now superseded).
	store.addRelease(ReleaseView{
		ReleaseID: "rel-v1", TargetEnv: "prod", BundleKey: "seo",
		Status: "superseded", BundleID: "bundle-v1", BundleVersion: "1.0.0",
		PublishProfile: "content_room_profile",
	})
	// v2 is the current active release.
	store.addRelease(ReleaseView{
		ReleaseID: "rel-v2", TargetEnv: "prod", BundleKey: "seo",
		Status: "active", BundleID: "bundle-v2", BundleVersion: "2.0.0",
		PublishProfile: "review_room_profile",
	})

	svc := NewPromoteService(store)
	result, err := svc.Rollback(context.Background(), RollbackReq{
		TargetEnv:           "prod",
		BundleKey:           "seo",
		RollbackToReleaseID: "rel-v1",
		NewReleaseID:        "rel-rollback",
		RollbackReason:      "regression in v2",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.RolledBackReleaseID != "rel-v2" {
		t.Errorf("rolled_back = %s, want rel-v2", result.RolledBackReleaseID)
	}
	if result.NewActiveReleaseID != "rel-rollback" {
		t.Errorf("new_active = %s, want rel-rollback", result.NewActiveReleaseID)
	}

	// Old active should be rolled_back.
	if store.releases["rel-v2"].Status != "rolled_back" {
		t.Errorf("v2 status = %s, want rolled_back", store.releases["rel-v2"].Status)
	}

	// New release should use v1's bundle, NOT v2's.
	newRel := store.releases["rel-rollback"]
	if newRel == nil {
		t.Fatal("rollback release not created")
	}
	if newRel.BundleID != "bundle-v1" {
		t.Errorf("bundle_id = %s, want bundle-v1 (historical)", newRel.BundleID)
	}
	if newRel.BundleVersion != "1.0.0" {
		t.Errorf("bundle_version = %s, want 1.0.0 (historical)", newRel.BundleVersion)
	}
	if newRel.PublishProfile != "content_room_profile" {
		t.Errorf("publish_profile = %s, want content_room_profile (from target)", newRel.PublishProfile)
	}
	if newRel.Status != "active" {
		t.Errorf("new release status = %s, want active", newRel.Status)
	}
	if newRel.LifecycleAction != "rollback" {
		t.Errorf("lifecycle_action = %s, want rollback", newRel.LifecycleAction)
	}

	// Verify CreateRelease params have rollback_of pointing at the rolled-back release.
	if len(store.created) != 1 {
		t.Fatalf("expected 1 create, got %d", len(store.created))
	}
	cp := store.created[0]
	if cp.RollbackOfReleaseID != "rel-v2" {
		t.Errorf("rollback_of = %s, want rel-v2", cp.RollbackOfReleaseID)
	}

	fmt.Printf("rollback restores historical bundle: ok\n")
}

func TestRollback_NoActiveRelease(t *testing.T) {
	store := newMockPromoteStore()
	store.addRelease(ReleaseView{
		ReleaseID: "rel-v1", TargetEnv: "prod", BundleKey: "seo",
		Status: "superseded",
	})

	svc := NewPromoteService(store)
	_, err := svc.Rollback(context.Background(), RollbackReq{
		TargetEnv:           "prod",
		BundleKey:           "seo",
		RollbackToReleaseID: "rel-v1",
		NewReleaseID:        "rel-rollback",
	})
	if err == nil {
		t.Fatal("expected error when no active release exists")
	}
}

func TestRollback_MissingTarget(t *testing.T) {
	store := newMockPromoteStore()

	svc := NewPromoteService(store)
	_, err := svc.Rollback(context.Background(), RollbackReq{
		TargetEnv:    "prod",
		BundleKey:    "seo",
		NewReleaseID: "rel-rollback",
		// RollbackToReleaseID intentionally empty
	})
	if err == nil {
		t.Fatal("expected error when rollback_to_release_id is missing")
	}
}

func TestRollback_TargetNotFound(t *testing.T) {
	store := newMockPromoteStore()
	store.addRelease(ReleaseView{
		ReleaseID: "rel-active", TargetEnv: "prod", BundleKey: "seo",
		Status: "active",
	})

	svc := NewPromoteService(store)
	_, err := svc.Rollback(context.Background(), RollbackReq{
		TargetEnv:           "prod",
		BundleKey:           "seo",
		RollbackToReleaseID: "rel-nonexistent",
		NewReleaseID:        "rel-rollback",
	})
	if err == nil {
		t.Fatal("expected error when rollback target does not exist")
	}
}

func TestRollback_RejectsCrossBundleTarget(t *testing.T) {
	store := newMockPromoteStore()
	store.addRelease(ReleaseView{
		ReleaseID: "rel-active", TargetEnv: "prod", BundleKey: "seo",
		Status: "active", BundleID: "bundle-seo-2", BundleVersion: "2.0.0",
	})
	// Target belongs to a different bundle line.
	store.addRelease(ReleaseView{
		ReleaseID: "rel-other", TargetEnv: "prod", BundleKey: "chat",
		Status: "superseded", BundleID: "bundle-chat-1", BundleVersion: "1.0.0",
	})

	svc := NewPromoteService(store)
	_, err := svc.Rollback(context.Background(), RollbackReq{
		TargetEnv:           "prod",
		BundleKey:           "seo",
		RollbackToReleaseID: "rel-other",
		NewReleaseID:        "rel-rollback",
	})
	if err == nil {
		t.Fatal("expected error when rollback target has different bundle_key")
	}
}

func TestRollback_RejectsCrossEnvTarget(t *testing.T) {
	store := newMockPromoteStore()
	store.addRelease(ReleaseView{
		ReleaseID: "rel-active", TargetEnv: "prod", BundleKey: "seo",
		Status: "active", BundleID: "bundle-seo-2", BundleVersion: "2.0.0",
	})
	// Target belongs to staging, not prod.
	store.addRelease(ReleaseView{
		ReleaseID: "rel-staging-v1", TargetEnv: "staging", BundleKey: "seo",
		Status: "superseded", BundleID: "bundle-seo-1", BundleVersion: "1.0.0",
	})

	svc := NewPromoteService(store)
	_, err := svc.Rollback(context.Background(), RollbackReq{
		TargetEnv:           "prod",
		BundleKey:           "seo",
		RollbackToReleaseID: "rel-staging-v1",
		NewReleaseID:        "rel-rollback",
	})
	if err == nil {
		t.Fatal("expected error when rollback target has different target_env")
	}
}
