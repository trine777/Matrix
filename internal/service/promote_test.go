package service

import (
	"context"
	"fmt"
	"testing"
)

// mockPromoteStore implements PromoteStore for testing.
type mockPromoteStore struct {
	releases map[string]*ReleaseView // releaseID → release
	created  []CreateReleaseParams   // track created releases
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

func (m *mockPromoteStore) UpdateReleaseStatus(_ context.Context, releaseID, status, failureReason string) error {
	r, ok := m.releases[releaseID]
	if !ok {
		return ErrNotFound
	}
	r.Status = status
	return nil
}

func (m *mockPromoteStore) CreateRelease(_ context.Context, p CreateReleaseParams) error {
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
	return nil
}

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

	if result.PromotedReleaseID != "rel-new" {
		t.Errorf("promoted = %s, want rel-new", result.PromotedReleaseID)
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

func TestRollback_CreatesNewRelease(t *testing.T) {
	store := newMockPromoteStore()
	store.addRelease(ReleaseView{
		ReleaseID: "rel-active", TargetEnv: "prod", BundleKey: "seo",
		Status: "active", BundleID: "bundle-1", BundleVersion: "2.0.0",
		PublishProfile: "content_room_profile",
	})

	svc := NewPromoteService(store)
	result, err := svc.Rollback(context.Background(), RollbackReq{
		TargetEnv:      "prod",
		BundleKey:      "seo",
		NewReleaseID:   "rel-rollback",
		RollbackReason: "regression in v2",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.RolledBackReleaseID != "rel-active" {
		t.Errorf("rolled_back = %s, want rel-active", result.RolledBackReleaseID)
	}
	if result.NewActiveReleaseID != "rel-rollback" {
		t.Errorf("new_active = %s, want rel-rollback", result.NewActiveReleaseID)
	}

	// Old active should be rolled_back.
	if store.releases["rel-active"].Status != "rolled_back" {
		t.Errorf("old status = %s, want rolled_back", store.releases["rel-active"].Status)
	}

	// New release should be active.
	newRel := store.releases["rel-rollback"]
	if newRel == nil {
		t.Fatal("rollback release not created")
	}
	if newRel.Status != "active" {
		t.Errorf("new release status = %s, want active", newRel.Status)
	}
	if newRel.LifecycleAction != "rollback" {
		t.Errorf("lifecycle_action = %s, want rollback", newRel.LifecycleAction)
	}

	// Verify CreateRelease was called with rollback_of_release_id.
	if len(store.created) != 1 {
		t.Fatalf("expected 1 create, got %d", len(store.created))
	}
	cp := store.created[0]
	if cp.RollbackOfReleaseID != "rel-active" {
		t.Errorf("rollback_of = %s, want rel-active", cp.RollbackOfReleaseID)
	}
	if cp.PublishProfile != "content_room_profile" {
		t.Errorf("publish_profile = %s, want content_room_profile", cp.PublishProfile)
	}
}

func TestRollback_NoActiveRelease(t *testing.T) {
	store := newMockPromoteStore()

	svc := NewPromoteService(store)
	_, err := svc.Rollback(context.Background(), RollbackReq{
		TargetEnv:    "prod",
		BundleKey:    "seo",
		NewReleaseID: "rel-rollback",
	})
	if err == nil {
		t.Fatal("expected error when no active release exists")
	}
}

func TestPromote_DifferentEnvIsolation(t *testing.T) {
	store := newMockPromoteStore()
	// Active in staging env.
	store.addRelease(ReleaseView{
		ReleaseID: "rel-staging", TargetEnv: "staging", BundleKey: "seo",
		Status: "active", BundleVersion: "1.0.0",
	})
	// Staged in prod env.
	store.addRelease(ReleaseView{
		ReleaseID: "rel-prod", TargetEnv: "prod", BundleKey: "seo",
		Status: "staged", BundleVersion: "2.0.0",
	})

	svc := NewPromoteService(store)
	result, err := svc.Promote(context.Background(), PromoteReq{ReleaseID: "rel-prod"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should NOT supersede the staging release — different env.
	if result.SupersededReleaseID != "" {
		t.Errorf("superseded = %s, want empty (different env)", result.SupersededReleaseID)
	}
	if store.releases["rel-staging"].Status != "active" {
		t.Errorf("staging release status changed to %s, should remain active", store.releases["rel-staging"].Status)
	}

	fmt.Printf("promote env isolation: ok\n")
}
