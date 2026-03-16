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

	mux := http.NewServeMux()
	handler.RegisterAdminRoutes(mux, adminSvc)
	handler.RegisterPluginRoutes(mux, pluginSvc)
	handler.RegisterReviewRoutes(mux, reviewSvc)
	handler.RegisterDeployRoutes(mux, deploySvc)

	return mux, pool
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

	// Deploy the seo_engine room.
	body, _ := json.Marshal(service.DeployRoomReq{
		BundleDir: bundlePath,
		TargetEnv: "integration-test",
		ReleaseID: "integ-test-001",
	})
	r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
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

	// Verify release exists in database.
	var status string
	err := pool.QueryRow(context.Background(),
		"SELECT status FROM releases WHERE release_id = $1", "integ-test-001").Scan(&status)
	if err != nil {
		t.Fatalf("query release: %v", err)
	}
	// Status depends on smoke test outcome, but it should be at least "staged".
	t.Logf("release status: %s, steps: %d, active: %v", status, len(result.Steps), result.Active)
	for i, s := range result.Steps {
		t.Logf("  step[%d]: %s passed=%v skipped=%v detail=%s", i, s.Step, s.Passed, s.Skipped, s.Detail)
	}

	// Diagnostic: count registered assets.
	var nodeCount, cellCount, wfCount, roomCount int
	pool.QueryRow(context.Background(), "SELECT count(*) FROM node_templates").Scan(&nodeCount)
	pool.QueryRow(context.Background(), "SELECT count(*) FROM cell_specs").Scan(&cellCount)
	pool.QueryRow(context.Background(), "SELECT count(*) FROM workflow_templates").Scan(&wfCount)
	pool.QueryRow(context.Background(), "SELECT count(*) FROM room_definitions").Scan(&roomCount)
	t.Logf("DB assets: nodes=%d cells=%d workflows=%d rooms=%d", nodeCount, cellCount, wfCount, roomCount)

	// Cleanup: remove test data.
	t.Cleanup(func() {
		ctx := context.Background()
		pool.Exec(ctx, "DELETE FROM publish_results WHERE release_id = $1", "integ-test-001")
		pool.Exec(ctx, "DELETE FROM releases WHERE release_id = $1", "integ-test-001")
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

	deploy := func(releaseID string) service.DeployRoomResult {
		body, _ := json.Marshal(service.DeployRoomReq{
			BundleDir: bundlePath,
			TargetEnv: "replay-test",
			ReleaseID: releaseID,
		})
		r := httptest.NewRequest("POST", "/api/deploy/room", bytes.NewBuffer(body))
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

	// Cleanup.
	t.Cleanup(func() {
		ctx := context.Background()
		pool.Exec(ctx, "DELETE FROM publish_results WHERE release_id LIKE 'replay-test-%'")
		pool.Exec(ctx, "DELETE FROM releases WHERE release_id LIKE 'replay-test-%'")
	})
}
