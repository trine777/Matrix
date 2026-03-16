package pgstore_test

import (
	"testing"

	pgstore "github.com/windborneos/matrix/internal/store/postgres"
)

// TestReleaseSchemaAlignment verifies the generated release ledger types
// match the expected DEVELOPMENT-EXECUTION §9.2 schema.
func TestReleaseSchemaAlignment(t *testing.T) {
	// Release model must have all §9.2 fields
	r := pgstore.Release{}
	_ = r.ReleaseID
	_ = r.TargetEnv
	_ = r.BundleID
	_ = r.BundleKey
	_ = r.BundleVersion
	_ = r.Status
	_ = r.LifecycleAction
	_ = r.PublishProfile
	_ = r.CreatedAt
	_ = r.UpdatedAt
	_ = r.ActivatedAt
	_ = r.SupersedesReleaseID
	_ = r.RollbackOfReleaseID
	_ = r.FailureReason

	// PublishResult model must have all per-asset result fields
	pr := pgstore.PublishResult{}
	_ = pr.PublishResultID
	_ = pr.ReleaseID
	_ = pr.AssetType
	_ = pr.AssetID
	_ = pr.AssetKey
	_ = pr.AssetVersion
	_ = pr.Action
	_ = pr.Result
	_ = pr.Message
	_ = pr.CreatedAt

	// Enum constants must exist
	_ = pgstore.ReleaseStatusBuilt
	_ = pgstore.ReleaseStatusValidated
	_ = pgstore.ReleaseStatusDryRunPassed
	_ = pgstore.ReleaseStatusStaged
	_ = pgstore.ReleaseStatusSmokeFailed
	_ = pgstore.ReleaseStatusActive
	_ = pgstore.ReleaseStatusSuperseded
	_ = pgstore.ReleaseStatusRolledBack
	_ = pgstore.ReleaseStatusFailed

	_ = pgstore.LifecycleActionActivate
	_ = pgstore.LifecycleActionSupersede
	_ = pgstore.LifecycleActionRollback

	_ = pgstore.PublishActionCreate
	_ = pgstore.PublishActionReplay
	_ = pgstore.PublishActionSkip
	_ = pgstore.PublishActionReject
	_ = pgstore.PublishActionSupersede

	_ = pgstore.PublishOutcomeCreated
	_ = pgstore.PublishOutcomeReplayed
	_ = pgstore.PublishOutcomeSkipped
	_ = pgstore.PublishOutcomeFailed

	t.Log("All release ledger types and enums match §9.2 schema")
}
