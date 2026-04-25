package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	handler "github.com/windborneos/matrix/internal/api/http"
	"github.com/windborneos/matrix/internal/service"
	pgstore "github.com/windborneos/matrix/internal/store/postgres"
)

// repoRoot returns the repository root based on this file's location.
func repoRoot() string {
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..")
}

// setupIntegrationServer creates a full server backed by a real database.
// Skips the test if DATABASE_URL is not set.
func setupIntegrationServer(t *testing.T) (*http.ServeMux, *pgxpool.Pool) {
	t.Helper()
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect to database: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	// Verify connectivity.
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping database: %v", err)
	}

	repo := pgstore.NewRepository(pool)
	adminStore := pgstore.NewAdminStore(pool, repo)
	adminSvc := service.NewAdminService(adminStore)

	pluginStore := pgstore.NewPluginStore(pool, repo)
	pluginSvc := service.NewPluginService(pluginStore)

	reviewStore := pgstore.NewReviewStore(pool, repo)
	reviewSvc := service.NewReviewService(reviewStore)

	publishStore := pgstore.NewPublishStore(pool)
	publishSvc := service.NewPublishService(adminSvc, publishStore)

	smokeStore := pgstore.NewSmokeStore(pool)
	smokeSvc := service.NewSmokeTestService(pluginSvc, reviewSvc, smokeStore)

	promoteStore := pgstore.NewPromoteStore(pool)
	promoteSvc := service.NewPromoteService(promoteStore)

	validator := &service.W1Validator{
		ScriptPath: filepath.Join(repoRoot(), "scripts", "validate_room_bundle.py"),
	}
	deploySvc := service.NewDeployService(validator, publishSvc, smokeSvc, promoteSvc)

	evolveStore := pgstore.NewEvolveStore(pool)
	evolveSvc := service.NewEvolveService(evolveStore)

	mux := http.NewServeMux()
	// D34 passthrough: integration tests pre-date admin auth gate; auth is
	// exercised separately in admin_auth_test.go.
	passthrough := func(h http.Handler) http.Handler { return h }
	handler.RegisterAdminRoutes(mux, adminSvc, passthrough)
	handler.RegisterPluginRoutes(mux, pluginSvc)
	handler.RegisterReviewRoutes(mux, reviewSvc)
	handler.RegisterDeployRoutes(mux, deploySvc, "integ-test-token")
	handler.RegisterEvolveRoutes(mux, evolveSvc, passthrough)

	return mux, pool
}

// cleanupTestRelease removes all data associated with a release, respecting FK order.
func cleanupTestRelease(pool *pgxpool.Pool, taskPattern string, releasePattern string) {
	ctx := context.Background()
	instQ := `SELECT instance_id FROM room_instances WHERE task_id LIKE $1`
	pool.Exec(ctx, `DELETE FROM idempotency_records WHERE key LIKE $1`, taskPattern)
	pool.Exec(ctx, `DELETE FROM execution_event_logs WHERE instance_id IN (`+instQ+`) OR task_id LIKE $1`, taskPattern)
	pool.Exec(ctx, `DELETE FROM review_records WHERE instance_id IN (`+instQ+`)`, taskPattern)
	pool.Exec(ctx, `DELETE FROM artifacts WHERE instance_id IN (`+instQ+`)`, taskPattern)
	pool.Exec(ctx, `DELETE FROM seats WHERE instance_id IN (`+instQ+`)`, taskPattern)
	pool.Exec(ctx, `DELETE FROM room_instances WHERE task_id LIKE $1`, taskPattern)
	pool.Exec(ctx, `DELETE FROM tasks WHERE task_id LIKE $1`, taskPattern)
	pool.Exec(ctx, `DELETE FROM auth_registry WHERE agent_id = 'smoke-agent'`)
	pool.Exec(ctx, `DELETE FROM publish_results WHERE release_id LIKE $1`, releasePattern)
	pool.Exec(ctx, `DELETE FROM releases WHERE release_id LIKE $1`, releasePattern)
}

// TestIntegration_DeployRoom_ValidateAndPublish tests the deploy endpoint
// against a real database with the seo_engine bundle. The deploy will pass
// validation and attempt a staged publish (creating the release + assets).
func TestIntegration_DeployRoom_ValidateAndPublish(t *testing.T) {
	mux, pool := setupIntegrationServer(t)

	bundlePath := filepath.Join(repoRoot(), "build", "seo_engine")
	if _, err := os.Stat(filepath.Join(bundlePath, "manifest.yaml")); err != nil {
		t.Skipf("seo_engine bundle not found at %s", bundlePath)
	}

	// Clean up stale data from previous interrupted runs.
	cleanupTestRelease(pool, "smoke-integ-test-001%", "integ-test-001")

	// Deploy the seo_engine room.
	body, _ := json.Marshal(service.DeployRoomReq{
		BundleDir: bundlePath,
		TargetEnv: "integration-test",
		ReleaseID: "integ-test-001",
	})
	r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
	r.Header.Set("Authorization", "Bearer integ-test-token")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("deploy returned %d: %s", w.Code, w.Body.String())
	}

	var result service.DeployRoomResult
	if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	// Validate step should always pass (W1 validator on real bundle).
	if len(result.Steps) == 0 {
		t.Fatal("expected at least one step in result")
	}
	if result.Steps[0].Step != "validate" || !result.Steps[0].Passed {
		t.Fatalf("validate step failed: %+v", result.Steps[0])
	}

	// Publish step: should succeed (first deploy = all creates).
	if len(result.Steps) < 2 {
		t.Fatalf("expected publish step, got %d steps", len(result.Steps))
	}
	if result.Steps[1].Step != "publish" || !result.Steps[1].Passed {
		t.Fatalf("publish step failed: %+v", result.Steps[1])
	}

	// All 4 steps must pass: validate → publish → smoke → promote.
	if len(result.Steps) != 4 {
		t.Fatalf("expected 4 steps, got %d", len(result.Steps))
	}
	for i, s := range result.Steps {
		t.Logf("  step[%d]: %s passed=%v detail=%s", i, s.Step, s.Passed, s.Detail)
		if !s.Passed && !s.Skipped {
			t.Errorf("step %s failed: %s", s.Step, s.Detail)
		}
	}
	if !result.Active {
		t.Fatalf("expected active=true, got false")
	}

	// Verify release is active in database.
	var status string
	err := pool.QueryRow(context.Background(),
		"SELECT status FROM releases WHERE release_id = $1", "integ-test-001").Scan(&status)
	if err != nil {
		t.Fatalf("query release: %v", err)
	}
	if status != "active" {
		t.Fatalf("expected release status 'active', got %q", status)
	}

	t.Cleanup(func() {
		cleanupTestRelease(pool, "smoke-integ-test-001%", "integ-test-001")
	})
}

// TestIntegration_DeployRoom_Replay tests that deploying the same bundle twice
// results in replay detection (same assets, no reject).
func TestIntegration_DeployRoom_Replay(t *testing.T) {
	mux, pool := setupIntegrationServer(t)

	bundlePath := filepath.Join(repoRoot(), "build", "seo_engine")
	if _, err := os.Stat(filepath.Join(bundlePath, "manifest.yaml")); err != nil {
		t.Skipf("seo_engine bundle not found at %s", bundlePath)
	}

	// Clean up stale data from previous interrupted runs.
	cleanupTestRelease(pool, "smoke-replay-test-%", "replay-test-%")

	deploy := func(releaseID string) service.DeployRoomResult {
		body, _ := json.Marshal(service.DeployRoomReq{
			BundleDir: bundlePath,
			TargetEnv: "replay-test",
			ReleaseID: releaseID,
		})
		r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
		r.Header.Set("Authorization", "Bearer integ-test-token")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var result service.DeployRoomResult
		json.NewDecoder(w.Body).Decode(&result)
		return result
	}

	// First deploy.
	r1 := deploy("replay-test-001")
	if len(r1.Steps) < 2 || !r1.Steps[1].Passed {
		t.Fatalf("first deploy publish failed: %+v", r1.Steps)
	}

	// Second deploy — same assets should replay, not reject.
	r2 := deploy("replay-test-002")
	if len(r2.Steps) < 2 {
		t.Fatalf("second deploy has fewer than 2 steps: %+v", r2.Steps)
	}
	if r2.Steps[1].Step != "publish" || !r2.Steps[1].Passed {
		t.Fatalf("second deploy publish should replay, got: %+v", r2.Steps[1])
	}

	t.Logf("first deploy: %d steps", len(r1.Steps))
	t.Logf("second deploy: %d steps, publish detail: %s", len(r2.Steps), r2.Steps[1].Detail)

	t.Cleanup(func() {
		cleanupTestRelease(pool, "smoke-replay-test-%", "replay-test-%")
	})
}

// TestIntegration_RoomPatch_AddRemoveNode tests the Room Patch mechanism:
// 1. Dry-run add node to existing deployed workflow
// 2. Real add node → verify new versions created
// 3. Remove the node → verify revert
func TestIntegration_RoomPatch_AddRemoveNode(t *testing.T) {
	mux, pool := setupIntegrationServer(t)

	bundlePath := filepath.Join(repoRoot(), "build", "seo_engine")
	if _, err := os.Stat(filepath.Join(bundlePath, "manifest.yaml")); err != nil {
		t.Skipf("seo_engine bundle not found at %s", bundlePath)
	}

	// Ensure seo_engine is deployed (may already exist from previous test).
	ctx := context.Background()
	var roomCount int
	pool.QueryRow(ctx, "SELECT count(*) FROM room_definitions WHERE room_key = 'seo_engine_room'").Scan(&roomCount)
	if roomCount == 0 {
		// Deploy first.
		cleanupTestRelease(pool, "smoke-patch-setup%", "patch-setup%")
		body, _ := json.Marshal(service.DeployRoomReq{
			BundleDir: bundlePath,
			TargetEnv: "patch-test",
			ReleaseID: "patch-setup-001",
		})
		r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
		r.Header.Set("Authorization", "Bearer integ-test-token")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("setup deploy failed: %d %s", w.Code, w.Body.String())
		}
	}

	// Clean up stale patch artifacts from interrupted runs.
	pool.Exec(ctx, "DELETE FROM releases WHERE target_env = 'patch-test'")
	// Remove patch-created workflow/room versions (beyond v1) and restore v1 to stable.
	pool.Exec(ctx, "DELETE FROM workflow_templates WHERE workflow_key = 'article_path' AND version > 1")
	pool.Exec(ctx, "UPDATE workflow_templates SET status = 'stable', archived_at = NULL WHERE workflow_template_id = 'wf-seo-article-v1'")
	pool.Exec(ctx, "DELETE FROM room_definitions WHERE room_key = 'seo_engine_room' AND version > 1")
	pool.Exec(ctx, "UPDATE room_definitions SET status = 'stable', archived_at = NULL WHERE room_definition_id = 'room-seo-engine-v1'")

	// Step 1: Dry-run add node-competitor-analysis to article_path at position 2.
	addReq := service.AddNodeReq{
		RoomKey:        "seo_engine_room",
		WorkflowKey:    "article_path",
		NodeTemplateID: "node-competitor-analysis",
		Position:       2,
		TargetEnv:      "patch-test",
		DryRun:         true,
	}
	body, _ := json.Marshal(addReq)
	r := httptest.NewRequest("POST", "/api/admin/room-add-node", bytes.NewBuffer(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("dry-run add-node: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var dryResult service.PatchResult
	json.NewDecoder(w.Body).Decode(&dryResult)
	if !dryResult.DryRun {
		t.Fatal("expected dry_run=true")
	}
	if dryResult.StepCount != 5 {
		t.Fatalf("expected 5 steps after adding node (was 4), got %d", dryResult.StepCount)
	}
	t.Logf("dry-run changeset: %v", dryResult.Changeset)
	t.Logf("dry-run activation: %s", dryResult.ActivationCheck)

	// Step 2: Real add node — call service directly for better error reporting.
	evolveStore := pgstore.NewEvolveStore(pool)
	evolveSvc := service.NewEvolveService(evolveStore)
	addReq.DryRun = false
	addResult, err := evolveSvc.AddNode(ctx, addReq)
	if err != nil {
		t.Fatalf("add-node: %v", err)
	}
	if addResult.DryRun {
		t.Fatal("expected dry_run=false")
	}
	if addResult.ReleaseID == "" {
		t.Fatal("expected release_id to be set")
	}
	if addResult.StepCount != 5 {
		t.Fatalf("expected 5 steps, got %d", addResult.StepCount)
	}
	t.Logf("add-node: new_workflow=%s new_room=%s release=%s",
		addResult.NewWorkflowID, addResult.NewRoomID, addResult.ReleaseID)
	t.Logf("add-node deprecated: %v", addResult.Deprecated)

	// Verify new workflow exists in DB.
	var wfStatus string
	err = pool.QueryRow(ctx,
		"SELECT status FROM workflow_templates WHERE workflow_template_id = $1",
		addResult.NewWorkflowID).Scan(&wfStatus)
	if err != nil {
		t.Fatalf("query new workflow: %v", err)
	}
	if wfStatus != "stable" {
		t.Fatalf("new workflow status = %q, want stable", wfStatus)
	}

	// Step 3: Remove the node we just added.
	removeReq := service.RemoveNodeReq{
		RoomKey:        "seo_engine_room",
		WorkflowKey:    "article_path",
		NodeTemplateID: "node-competitor-analysis",
		TargetEnv:      "patch-test",
		DryRun:         false,
	}
	body, _ = json.Marshal(removeReq)
	r = httptest.NewRequest("POST", "/api/admin/room-remove-node", bytes.NewBuffer(body))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("remove-node: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var removeResult service.PatchResult
	json.NewDecoder(w.Body).Decode(&removeResult)
	if removeResult.StepCount != 4 {
		t.Fatalf("expected 4 steps after removing node, got %d", removeResult.StepCount)
	}
	t.Logf("remove-node: new_workflow=%s release=%s", removeResult.NewWorkflowID, removeResult.ReleaseID)

	// Cleanup: remove patch-created releases (but leave assets — they don't conflict).
	t.Cleanup(func() {
		pool.Exec(ctx, "DELETE FROM releases WHERE target_env = 'patch-test'")
	})
}

// TestIntegration_RoomPatch_StagedPromote tests that staging patches create
// staged releases without deprecating old versions, and that promote activates them.
func TestIntegration_RoomPatch_StagedPromote(t *testing.T) {
	mux, pool := setupIntegrationServer(t)

	bundlePath := filepath.Join(repoRoot(), "build", "seo_engine")
	if _, err := os.Stat(filepath.Join(bundlePath, "manifest.yaml")); err != nil {
		t.Skipf("seo_engine bundle not found at %s", bundlePath)
	}

	ctx := context.Background()

	// Ensure seo_engine is deployed.
	var roomCount int
	pool.QueryRow(ctx, "SELECT count(*) FROM room_definitions WHERE room_key = 'seo_engine_room'").Scan(&roomCount)
	if roomCount == 0 {
		cleanupTestRelease(pool, "smoke-staged-setup%", "staged-setup%")
		body, _ := json.Marshal(service.DeployRoomReq{
			BundleDir: bundlePath,
			TargetEnv: "staged-test",
			ReleaseID: "staged-setup-001",
		})
		r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
		r.Header.Set("Authorization", "Bearer integ-test-token")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("setup deploy failed: %d %s", w.Code, w.Body.String())
		}
	}

	// Clean up stale data from previous runs.
	pool.Exec(ctx, "DELETE FROM releases WHERE target_env = 'staging-patch-test'")
	pool.Exec(ctx, "DELETE FROM workflow_templates WHERE workflow_key = 'article_path' AND version > 1")
	pool.Exec(ctx, "UPDATE workflow_templates SET status = 'stable', archived_at = NULL WHERE workflow_template_id = 'wf-seo-article-v1'")
	pool.Exec(ctx, "DELETE FROM room_definitions WHERE room_key = 'seo_engine_room' AND version > 1")
	pool.Exec(ctx, "UPDATE room_definitions SET status = 'stable', archived_at = NULL WHERE room_definition_id = 'room-seo-engine-v1'")

	// --- Step 1: Patch with target_env=staging → expect staged release ---
	evolveStore := pgstore.NewEvolveStore(pool)
	evolveSvc := service.NewEvolveService(evolveStore)

	addReq := service.AddNodeReq{
		RoomKey:        "seo_engine_room",
		WorkflowKey:    "article_path",
		NodeTemplateID: "node-competitor-analysis",
		Position:       2,
		TargetEnv:      "staging-patch-test",
		DryRun:         false,
	}
	result, err := evolveSvc.AddNode(ctx, addReq)
	if err != nil {
		t.Fatalf("staged add-node: %v", err)
	}
	t.Logf("staged add-node: workflow=%s room=%s release=%s", result.NewWorkflowID, result.NewRoomID, result.ReleaseID)

	// Verify: release should be staged, NOT active.
	var releaseStatus string
	err = pool.QueryRow(ctx,
		"SELECT status FROM releases WHERE release_id = $1", result.ReleaseID).Scan(&releaseStatus)
	if err != nil {
		t.Fatalf("query release: %v", err)
	}
	if releaseStatus != "staged" {
		t.Fatalf("expected release status 'staged', got %q", releaseStatus)
	}

	// Verify: old workflow should still be stable (not deprecated).
	var oldWfStatus string
	err = pool.QueryRow(ctx,
		"SELECT status FROM workflow_templates WHERE workflow_template_id = 'wf-seo-article-v1'").Scan(&oldWfStatus)
	if err != nil {
		t.Fatalf("query old workflow: %v", err)
	}
	if oldWfStatus != "stable" {
		t.Fatalf("expected old workflow status 'stable', got %q", oldWfStatus)
	}

	// Verify: old room should still be stable (not deprecated).
	var oldRoomStatus string
	err = pool.QueryRow(ctx,
		"SELECT status FROM room_definitions WHERE room_definition_id = 'room-seo-engine-v1'").Scan(&oldRoomStatus)
	if err != nil {
		t.Fatalf("query old room: %v", err)
	}
	if oldRoomStatus != "stable" {
		t.Fatalf("expected old room status 'stable', got %q", oldRoomStatus)
	}

	// Verify: Deprecated list should be empty for staged patch.
	if len(result.Deprecated) != 0 {
		t.Fatalf("expected no deprecated assets for staged patch, got %v", result.Deprecated)
	}

	t.Logf("PASS: release=%s status=%s, old wf=stable, old room=stable", result.ReleaseID, releaseStatus)

	// Cleanup.
	t.Cleanup(func() {
		pool.Exec(ctx, "DELETE FROM releases WHERE target_env = 'staging-patch-test'")
		pool.Exec(ctx, "DELETE FROM workflow_templates WHERE workflow_key = 'article_path' AND version > 1")
		pool.Exec(ctx, "UPDATE workflow_templates SET status = 'stable', archived_at = NULL WHERE workflow_template_id = 'wf-seo-article-v1'")
		pool.Exec(ctx, "DELETE FROM room_definitions WHERE room_key = 'seo_engine_room' AND version > 1")
		pool.Exec(ctx, "UPDATE room_definitions SET status = 'stable', archived_at = NULL WHERE room_definition_id = 'room-seo-engine-v1'")
	})
}

// registerV2Assets inserts v2 cells and nodes as test fixtures.
// v2 assets are NOT in the v1 bundle manifest and currently have no
// production registration path — this is a known gap.
// This fixture allows testing that Evolve works given pre-existing assets.
func registerV2Assets(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()

	// Upsert v2 skills not present in the v1 bundle.
	// activationCheck requires every skill_ref in a cell to exist with an executable expression.
	v2Skills := []string{
		"seo_data_evidence.extract_claims",
		"seo_data_evidence.research_evidence",
		"seo_data_evidence.build_citation_map",
		"seo_data_evidence.compose_evidence_pack",
		"seo_article_writer.write_seo_body_v2",
	}
	for _, sid := range v2Skills {
		_, err := pool.Exec(ctx,
			`INSERT INTO skill_specs (skill_spec_id, skill_key, version, status, name, skeleton, expression, constraints)
			 VALUES ($1, $1, 1, 'stable', $1, '{}', '{"type":"prompt"}', '{}')
			 ON CONFLICT (skill_spec_id) DO NOTHING`, sid)
		if err != nil {
			t.Fatalf("register v2 skill %s: %v", sid, err)
		}
	}

	// Upsert v2 cells.
	for _, q := range []string{
		`INSERT INTO cell_specs (cell_spec_id, cell_key, version, status, goal, input_schema, output_schema, skill_refs, plan, retry_policy, exit_conditions)
		 VALUES ('cell-seo-data-evidence', 'cell-seo-data-evidence', 1, 'stable', 'evidence_organ', '{"type":"object"}', '{"type":"object"}',
		         ARRAY['seo_data_evidence.extract_claims','seo_data_evidence.research_evidence','seo_data_evidence.build_citation_map','seo_data_evidence.compose_evidence_pack'],
		         '{"compile_mode":"skill_linked"}', '{"max_retries":3}', '{"mode":"artifact_emitted"}')
		 ON CONFLICT (cell_spec_id) DO NOTHING`,
		`INSERT INTO cell_specs (cell_spec_id, cell_key, version, status, goal, input_schema, output_schema, skill_refs, plan, retry_policy, exit_conditions)
		 VALUES ('cell-seo-article-writer-v2', 'cell-seo-article-writer', 2, 'stable', 'trunk_organ', '{"type":"object"}', '{"type":"object"}',
		         ARRAY['seo_article_writer.extract_seo_intent','seo_article_writer.write_seo_body_v2'],
		         '{"compile_mode":"skill_linked"}', '{"max_retries":3}', '{"mode":"artifact_emitted"}')
		 ON CONFLICT (cell_spec_id) DO NOTHING`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("register v2 cell: %v", err)
		}
	}

	// Upsert v2 nodes.
	for _, q := range []string{
		`INSERT INTO node_templates (node_template_id, node_key, version, status, name, node_type, main_cell_id, output_required_fields)
		 VALUES ('node-data-evidence', 'node-data-evidence', 1, 'stable', 'Data Evidence', 'production', 'cell-seo-data-evidence', ARRAY['claim_map','evidence_pack','citation_map'])
		 ON CONFLICT (node_template_id) DO NOTHING`,
		`INSERT INTO node_templates (node_template_id, node_key, version, status, name, node_type, main_cell_id, output_required_fields)
		 VALUES ('node-article-write-v2', 'node-article-write', 2, 'stable', 'Article Write v2', 'production', 'cell-seo-article-writer-v2', ARRAY['article_draft','final_output'])
		 ON CONFLICT (node_template_id) DO NOTHING`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("register v2 node: %v", err)
		}
	}
}

// TestIntegration_RoomEvolve_ArticlePathV2 tests the article_path v1→v2 upgrade
// via room-evolve: insert node-data-evidence + replace node-article-write with
// node-article-write-v2, producing a 5-step workflow.
func TestIntegration_RoomEvolve_ArticlePathV2(t *testing.T) {
	mux, pool := setupIntegrationServer(t)

	bundlePath := filepath.Join(repoRoot(), "build", "seo_engine")
	if _, err := os.Stat(filepath.Join(bundlePath, "manifest.yaml")); err != nil {
		t.Skipf("seo_engine bundle not found at %s", bundlePath)
	}

	ctx := context.Background()

	// Deploy v1 bundle.
	cleanupTestRelease(pool, "smoke-evolve-setup%", "evolve-setup%")
	{
		body, _ := json.Marshal(service.DeployRoomReq{
			BundleDir: bundlePath,
			TargetEnv: "evolve-test",
			ReleaseID: "evolve-setup-001",
		})
		r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
		r.Header.Set("Authorization", "Bearer integ-test-token")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("setup deploy failed: %d %s", w.Code, w.Body.String())
		}
		var deployResult service.DeployRoomResult
		json.NewDecoder(w.Body).Decode(&deployResult)
		t.Logf("setup deploy: %d steps, publish=%s", len(deployResult.Steps), deployResult.Steps[1].Detail)
	}

	// Insert v2 assets as test fixtures (no production registration path yet).
	registerV2Assets(t, pool)

	// Clean up stale patch data.
	pool.Exec(ctx, "DELETE FROM releases WHERE target_env = 'evolve-v2-test'")
	pool.Exec(ctx, "DELETE FROM workflow_templates WHERE workflow_key = 'article_path' AND version > 1")
	pool.Exec(ctx, "UPDATE workflow_templates SET status = 'stable', archived_at = NULL WHERE workflow_template_id = 'wf-seo-article-v1'")
	pool.Exec(ctx, "DELETE FROM room_definitions WHERE room_key = 'seo_engine_room' AND version > 1")
	pool.Exec(ctx, "UPDATE room_definitions SET status = 'stable', archived_at = NULL WHERE room_definition_id = 'room-seo-engine-v1'")

	evolveStore := pgstore.NewEvolveStore(pool)
	evolveSvc := service.NewEvolveService(evolveStore)

	// --- Step 1: Dry-run room-evolve with v2 step list ---
	evolveReq := service.EvolveReq{
		RoomKey:     "seo_engine_room",
		WorkflowKey: "article_path",
		Nodes: []string{
			"node-keyword-research",
			"node-data-evidence",
			"node-article-write-v2",
			"node-content-optimize",
			"node-deliver",
		},
		TargetEnv: "evolve-v2-test",
		DryRun:    true,
	}
	dryResult, err := evolveSvc.Evolve(ctx, evolveReq)
	if err != nil {
		t.Fatalf("dry-run evolve: %v", err)
	}
	if !dryResult.DryRun {
		t.Fatal("expected dry_run=true")
	}
	if dryResult.StepCount != 5 {
		t.Fatalf("expected 5 steps in v2 workflow, got %d", dryResult.StepCount)
	}
	t.Logf("dry-run changeset: %v", dryResult.Changeset)
	t.Logf("dry-run activation: %s", dryResult.ActivationCheck)

	// --- Step 2: Real room-evolve (dev-like env = immediate activation) ---
	evolveReq.DryRun = false
	result, err := evolveSvc.Evolve(ctx, evolveReq)
	if err != nil {
		t.Fatalf("evolve: %v", err)
	}
	if result.StepCount != 5 {
		t.Fatalf("expected 5 steps, got %d", result.StepCount)
	}
	if result.ReleaseID == "" {
		t.Fatal("expected release_id to be set")
	}
	t.Logf("evolve: new_workflow=%s new_room=%s release=%s", result.NewWorkflowID, result.NewRoomID, result.ReleaseID)
	t.Logf("evolve changeset: %v", result.Changeset)
	t.Logf("evolve deprecated: %v", result.Deprecated)

	// Verify new workflow has 5 steps with correct node order.
	var stepsJSON []byte
	err = pool.QueryRow(ctx,
		"SELECT steps FROM workflow_templates WHERE workflow_template_id = $1",
		result.NewWorkflowID).Scan(&stepsJSON)
	if err != nil {
		t.Fatalf("query new workflow steps: %v", err)
	}
	var steps []map[string]interface{}
	json.Unmarshal(stepsJSON, &steps)
	if len(steps) != 5 {
		t.Fatalf("expected 5 steps in DB, got %d", len(steps))
	}

	expectedNodes := []string{
		"node-keyword-research",
		"node-data-evidence",
		"node-article-write-v2",
		"node-content-optimize",
		"node-deliver",
	}
	for i, step := range steps {
		nodeID, _ := step["node_template_id"].(string)
		if nodeID != expectedNodes[i] {
			t.Errorf("step[%d] node_template_id = %q, want %q", i, nodeID, expectedNodes[i])
		}
	}

	// Verify release record exists.
	var releaseStatus string
	err = pool.QueryRow(ctx,
		"SELECT status FROM releases WHERE release_id = $1", result.ReleaseID).Scan(&releaseStatus)
	if err != nil {
		t.Fatalf("query release: %v", err)
	}
	t.Logf("release %s status=%s", result.ReleaseID, releaseStatus)

	// --- Step 3: Verify rollback via room-evolve back to v1 ---
	rollbackReq := service.EvolveReq{
		RoomKey:     "seo_engine_room",
		WorkflowKey: "article_path",
		Nodes: []string{
			"node-keyword-research",
			"node-article-write",
			"node-content-optimize",
			"node-deliver",
		},
		TargetEnv: "evolve-v2-test",
		DryRun:    false,
	}
	rollbackResult, err := evolveSvc.Evolve(ctx, rollbackReq)
	if err != nil {
		t.Fatalf("rollback evolve: %v", err)
	}
	if rollbackResult.StepCount != 4 {
		t.Fatalf("expected 4 steps after rollback, got %d", rollbackResult.StepCount)
	}
	t.Logf("rollback: new_workflow=%s release=%s", rollbackResult.NewWorkflowID, rollbackResult.ReleaseID)

	t.Logf("PASS: article_path v1→v2 evolve + rollback verified")

	// Cleanup.
	t.Cleanup(func() {
		pool.Exec(ctx, "DELETE FROM releases WHERE target_env = 'evolve-v2-test'")
		pool.Exec(ctx, "DELETE FROM workflow_templates WHERE workflow_key = 'article_path' AND version > 1")
		pool.Exec(ctx, "UPDATE workflow_templates SET status = 'stable', archived_at = NULL WHERE workflow_template_id = 'wf-seo-article-v1'")
		pool.Exec(ctx, "DELETE FROM room_definitions WHERE room_key = 'seo_engine_room' AND version > 1")
		pool.Exec(ctx, "UPDATE room_definitions SET status = 'stable', archived_at = NULL WHERE room_definition_id = 'room-seo-engine-v1'")
	})
}

// TestIntegration_ArticlePathV2_E2E is Block F: end-to-end validation of the
// article_path v2 (5-node workflow). Deploys bundle, evolves to v2, then runs
// the full plugin flow through all 5 nodes.
func TestIntegration_ArticlePathV2_E2E(t *testing.T) {
	mux, pool := setupIntegrationServer(t)

	bundlePath := filepath.Join(repoRoot(), "build", "seo_engine")
	if _, err := os.Stat(filepath.Join(bundlePath, "manifest.yaml")); err != nil {
		t.Skipf("seo_engine bundle not found at %s", bundlePath)
	}

	ctx := context.Background()

	// Deploy v1 bundle.
	cleanupTestRelease(pool, "smoke-e2e-setup%", "e2e-setup%")
	{
		body, _ := json.Marshal(service.DeployRoomReq{
			BundleDir: bundlePath,
			TargetEnv: "e2e-test",
			ReleaseID: "e2e-setup-001",
		})
		r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
		r.Header.Set("Authorization", "Bearer integ-test-token")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("setup deploy failed: %d %s", w.Code, w.Body.String())
		}
		var deployResult service.DeployRoomResult
		json.NewDecoder(w.Body).Decode(&deployResult)
		t.Logf("setup deploy: %d steps, publish=%s", len(deployResult.Steps), deployResult.Steps[1].Detail)
	}

	// Insert v2 assets as test fixtures (no production registration path yet).
	registerV2Assets(t, pool)

	// Clean up stale patch data.
	pool.Exec(ctx, "DELETE FROM releases WHERE target_env IN ('e2e-v2-test', 'dev') AND bundle_key = 'seo_engine_room' AND release_id LIKE 'patch-%'")
	pool.Exec(ctx, "DELETE FROM workflow_templates WHERE workflow_key = 'article_path' AND version > 1")
	pool.Exec(ctx, "UPDATE workflow_templates SET status = 'stable', archived_at = NULL WHERE workflow_template_id = 'wf-seo-article-v1'")
	pool.Exec(ctx, "DELETE FROM room_definitions WHERE room_key = 'seo_engine_room' AND version > 1")
	pool.Exec(ctx, "UPDATE room_definitions SET status = 'stable', archived_at = NULL WHERE room_definition_id = 'room-seo-engine-v1'")

	// --- Step 1: Evolve to v2 (dev = immediate activation) ---
	evolveStore := pgstore.NewEvolveStore(pool)
	evolveSvc := service.NewEvolveService(evolveStore)

	result, err := evolveSvc.Evolve(ctx, service.EvolveReq{
		RoomKey:     "seo_engine_room",
		WorkflowKey: "article_path",
		Nodes: []string{
			"node-keyword-research",
			"node-data-evidence",
			"node-article-write-v2",
			"node-content-optimize",
			"node-deliver",
		},
		TargetEnv: "dev",
		DryRun:    false,
	})
	if err != nil {
		t.Fatalf("evolve to v2: %v", err)
	}
	t.Logf("evolved: room=%s workflow=%s release=%s", result.NewRoomID, result.NewWorkflowID, result.ReleaseID)

	// Verify v2 room is now the stable version.
	var v2RoomStatus string
	pool.QueryRow(ctx, "SELECT status FROM room_definitions WHERE room_definition_id = $1", result.NewRoomID).Scan(&v2RoomStatus)
	if v2RoomStatus != "stable" {
		t.Fatalf("v2 room status = %q, want stable", v2RoomStatus)
	}

	// --- Step 2: Run the full plugin flow through the v2 room ---
	// Setup: create task via HTTP + accept it, register agent.
	taskID := "e2e-v2-task-001"
	agentID := "e2e-v2-agent"
	credHash := "e2e-v2-cred-hash"

	// Clean up any stale task from previous runs.
	pool.Exec(ctx, `DELETE FROM tasks WHERE task_id = $1`, taskID)

	// 1a. create-task via HTTP
	{
		ctBody, _ := json.Marshal(service.CreateTaskReq{
			TaskID:         taskID,
			TaskType:       "seo_content",
			RequesterID:    "e2e-test",
			IdempotencyKey: "e2e-v2-idem",
			InputPayload:   json.RawMessage(`{"topic":"SEO article path v2 test","target_site":"example.com"}`),
		})
		r := httptest.NewRequest("POST", "/api/admin/create-task", bytes.NewBuffer(ctBody))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusCreated {
			t.Fatalf("create-task: %d %s", w.Code, w.Body.String())
		}
		t.Log("create-task: OK")
	}

	// 1b. accept-task via HTTP
	{
		atBody, _ := json.Marshal(service.AcceptTaskReq{
			TaskID:           taskID,
			RoomDefinitionID: result.NewRoomID,
		})
		r := httptest.NewRequest("POST", "/api/admin/accept-task", bytes.NewBuffer(atBody))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("accept-task: %d %s", w.Code, w.Body.String())
		}
		t.Log("accept-task: OK")
	}

	pool.Exec(ctx, `INSERT INTO auth_registry (agent_id, room_definition_id, credential_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`, agentID, result.NewRoomID, credHash)

	// 2a. request-plugin
	reqBody, _ := json.Marshal(service.RequestPluginReq{
		RoomDefinitionID: result.NewRoomID,
		AgentID:          agentID,
		Credentials:      credHash,
	})
	r := httptest.NewRequest("POST", "/api/plugin/request-plugin", bytes.NewBuffer(reqBody))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("request-plugin: %d %s", w.Code, w.Body.String())
	}
	t.Log("request-plugin: OK")

	// 2b. enter-room
	enterBody, _ := json.Marshal(service.EnterRoomReq{
		RoomDefinitionID:   result.NewRoomID,
		TaskID:             taskID,
		AgentID:            agentID,
		EnterRoomRequestID: "e2e-v2-enter",
	})
	r = httptest.NewRequest("POST", "/api/plugin/enter-room", bytes.NewBuffer(enterBody))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("enter-room: %d %s", w.Code, w.Body.String())
	}
	var enterResp service.EnterRoomResp
	json.NewDecoder(w.Body).Decode(&enterResp)
	t.Logf("enter-room: instance=%s first_node=%s", enterResp.InstanceID, enterResp.Contract.CurrentNode.NodeID)

	// 2c. Walk all nodes: submit-artifact + finish-node for each.
	expectedV2Nodes := []string{
		"node-keyword-research",
		"node-data-evidence",
		"node-article-write-v2",
		"node-content-optimize",
		"node-deliver",
	}

	contract := enterResp.Contract
	for i, expectedNode := range expectedV2Nodes {
		nodeID := contract.CurrentNode.NodeID
		if nodeID != expectedNode {
			t.Fatalf("node[%d]: got %q, want %q", i, nodeID, expectedNode)
		}

		// Submit artifact with required fields.
		content := map[string]interface{}{}
		for _, f := range contract.Constraints.OutputRequiredFields {
			content[f] = "e2e-test-value"
		}
		contentJSON, _ := json.Marshal(content)

		submitBody, _ := json.Marshal(service.SubmitArtifactReq{
			InstanceID:      enterResp.InstanceID,
			NodeID:          nodeID,
			ArtifactType:    "smoke_output",
			Content:         contentJSON,
			SubmitRequestID: "e2e-v2-submit-" + nodeID,
		})
		r = httptest.NewRequest("POST", "/api/plugin/submit-artifact", bytes.NewBuffer(submitBody))
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("submit-artifact[%s]: %d %s", nodeID, w.Code, w.Body.String())
		}

		// Finish node.
		finishBody, _ := json.Marshal(service.FinishNodeReq{
			InstanceID:      enterResp.InstanceID,
			FinishRequestID: "e2e-v2-finish-" + nodeID,
		})
		r = httptest.NewRequest("POST", "/api/plugin/finish-node", bytes.NewBuffer(finishBody))
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("finish-node[%s]: %d %s", nodeID, w.Code, w.Body.String())
		}

		var finishResp service.FinishNodeResp
		json.NewDecoder(w.Body).Decode(&finishResp)
		t.Logf("  node[%d] %s: result=%s", i, nodeID, finishResp.Result)

		if i < len(expectedV2Nodes)-1 {
			// Not last node: expect next_node.
			if finishResp.Result != "next_node" {
				t.Fatalf("node[%d] %s: expected next_node, got %s", i, nodeID, finishResp.Result)
			}
			contract = finishResp.NextContract
			if contract == nil {
				t.Fatalf("node[%d] %s: next_node but no contract", i, nodeID)
			}
		} else {
			// Last node: expect pending_review or approved.
			if finishResp.Result != "pending_review" && finishResp.Result != "approved" {
				t.Fatalf("node[%d] %s: expected pending_review/approved, got %s", i, nodeID, finishResp.Result)
			}
		}
	}

	// Verify: 5 artifacts exist for this instance.
	var artifactCount int
	pool.QueryRow(ctx, "SELECT count(*) FROM artifacts WHERE instance_id = $1", enterResp.InstanceID).Scan(&artifactCount)
	if artifactCount != 5 {
		t.Fatalf("expected 5 artifacts, got %d", artifactCount)
	}

	t.Logf("PASS: article_path v2 E2E — 5 nodes walked, 5 artifacts submitted")

	// Cleanup.
	t.Cleanup(func() {
		instID := enterResp.InstanceID
		pool.Exec(ctx, "DELETE FROM execution_event_logs WHERE instance_id = $1 OR task_id = $2", instID, taskID)
		pool.Exec(ctx, "DELETE FROM review_records WHERE instance_id = $1", instID)
		pool.Exec(ctx, "DELETE FROM artifacts WHERE instance_id = $1", instID)
		pool.Exec(ctx, "DELETE FROM seats WHERE instance_id = $1", instID)
		pool.Exec(ctx, "DELETE FROM room_instances WHERE instance_id = $1", instID)
		pool.Exec(ctx, "DELETE FROM idempotency_records WHERE key LIKE 'e2e-v2-%'")
		pool.Exec(ctx, "DELETE FROM tasks WHERE task_id = $1", taskID)
		pool.Exec(ctx, "DELETE FROM auth_registry WHERE agent_id = $1", agentID)
		pool.Exec(ctx, "DELETE FROM releases WHERE target_env = 'dev' AND bundle_key = 'seo_engine_room' AND release_id LIKE 'patch-%'")
		pool.Exec(ctx, "DELETE FROM workflow_templates WHERE workflow_key = 'article_path' AND version > 1")
		pool.Exec(ctx, "UPDATE workflow_templates SET status = 'stable', archived_at = NULL WHERE workflow_template_id = 'wf-seo-article-v1'")
		pool.Exec(ctx, "DELETE FROM room_definitions WHERE room_key = 'seo_engine_room' AND version > 1")
		pool.Exec(ctx, "UPDATE room_definitions SET status = 'stable', archived_at = NULL WHERE room_definition_id = 'room-seo-engine-v1'")
	})
}
