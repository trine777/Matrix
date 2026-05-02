// Integration tests for flywheel.Service.
//
//go:build integration_pg

package flywheel

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/windborneos/matrix/internal/clients/astrolabe"
	"github.com/windborneos/matrix/internal/service/decision_library"
)

const defaultAdminURL = "postgres://stoa_test:stoa_test@127.0.0.1:5439/postgres?sslmode=disable"

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, cleanup, err := bootstrap(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "flywheel tests skipped: %v\n", err)
		os.Exit(0)
	}
	testPool = pool
	code := m.Run()
	cleanup()
	os.Exit(code)
}

func bootstrap(ctx context.Context) (*pgxpool.Pool, func(), error) {
	adminURL := os.Getenv("TEST_PG_URL")
	if adminURL == "" {
		adminURL = defaultAdminURL
	}
	dbName := fmt.Sprintf("stoa_flywheel_test_%d", time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		return nil, nil, err
	}
	if _, err := adminPool.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %q`, dbName)); err != nil {
		adminPool.Close()
		return nil, nil, err
	}
	adminPool.Close()
	pool, err := pgxpool.New(ctx, replaceLast(adminURL, "/postgres", "/"+dbName))
	if err != nil {
		return nil, nil, err
	}
	if err := applyMigrations(ctx, pool); err != nil {
		pool.Close()
		return nil, nil, err
	}
	return pool, func() {
		pool.Close()
		if ap, e := pgxpool.New(context.Background(), adminURL); e == nil {
			defer ap.Close()
			_, _ = ap.Exec(context.Background(), fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, dbName))
		}
	}, nil
}

func applyMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	dir := findMigrationsDir()
	files, _ := os.ReadDir(dir)
	var paths []string
	for _, f := range files {
		if !f.IsDir() && len(f.Name()) >= 7 && f.Name()[len(f.Name())-7:] == ".up.sql" {
			paths = append(paths, filepath.Join(dir, f.Name()))
		}
	}
	sort.Strings(paths)
	for _, p := range paths {
		sql, _ := os.ReadFile(p)
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("apply %s: %w", p, err)
		}
	}
	return nil
}

func findMigrationsDir() string {
	wd, _ := os.Getwd()
	for i := 0; i < 5; i++ {
		try := filepath.Join(wd, "db", "migrations")
		if st, e := os.Stat(try); e == nil && st.IsDir() {
			return try
		}
		wd = filepath.Dir(wd)
	}
	return ""
}

func replaceLast(s, old, new string) string {
	idx := -1
	for i := 0; i+len(old) <= len(s); i++ {
		if s[i:i+len(old)] == old {
			idx = i
		}
	}
	if idx < 0 {
		return s
	}
	return s[:idx] + new + s[idx+len(old):]
}

// Fake astrolabe that returns a fixed set of search results.
type fakeAstrolabe struct {
	hits []astrolabe.SearchResult
}

func (f *fakeAstrolabe) Health(_ context.Context) (*astrolabe.HealthResp, error) {
	return &astrolabe.HealthResp{Status: "ok"}, nil
}
func (f *fakeAstrolabe) CreateCollection(_ context.Context, _ astrolabe.CreateCollectionReq) (*astrolabe.Collection, error) {
	return nil, nil
}
func (f *fakeAstrolabe) PostDocuments(_ context.Context, _ astrolabe.PostDocumentsReq) (*astrolabe.PostDocumentsResp, error) {
	return &astrolabe.PostDocumentsResp{}, nil
}
func (f *fakeAstrolabe) SearchHybrid(_ context.Context, _ astrolabe.SearchReq) (*astrolabe.SearchResp, error) {
	return &astrolabe.SearchResp{Results: f.hits}, nil
}
func (f *fakeAstrolabe) SearchVector(ctx context.Context, req astrolabe.SearchReq) (*astrolabe.SearchResp, error) {
	return f.SearchHybrid(ctx, req)
}

// seedDecisionInScope archives one active decision in the given scope.
// Returns resolution_id.
func seedDecisionInScope(t *testing.T, lib *decision_library.Service, scope []string, rationale string) string {
	t.Helper()
	ctx := context.Background()
	rdID := fmt.Sprintf("rd_%d", time.Now().UnixNano())
	taskID := fmt.Sprintf("task_%d", time.Now().UnixNano())
	topicID := fmt.Sprintf("topic_%d", time.Now().UnixNano())
	instID := fmt.Sprintf("inst_%d", time.Now().UnixNano())
	_, _ = testPool.Exec(ctx, `INSERT INTO room_definitions (room_definition_id, room_key, version, accepted_task_types, input_schema, workflow_paths, capability_bindings, memory_slots, quality_gates, output_schema, seat_policy, instance_policy, dispatch_rules, xingji_specs) VALUES ($1, $1||'k', 1, ARRAY['x'], '{}','{}','{}','{}','{}','{}','{}','{}','{}','{}')`, rdID)
	_, _ = testPool.Exec(ctx, `INSERT INTO topics (topic_id, title, question, expected_output_type, owner_id, confirmed) VALUES ($1, $1, $1, 'discussion', 'tester', true)`, topicID)
	_, _ = testPool.Exec(ctx, `INSERT INTO tasks (task_id, task_type, requester_id, idempotency_key, input_payload, matched_room_definition_id) VALUES ($1, 'x', 'tester', 'idem_'||$1, '{}', $2)`, taskID, rdID)
	_, _ = testPool.Exec(ctx, `INSERT INTO room_instances (instance_id, room_definition_id, task_id, topic_id, requester_id, revision, workflow_path, path_resolution, meeting_form, d35_state) VALUES ($1, $2, $3, $4, 'tester', 1, 'd', '{}', 'deliberation', 'pending_decision')`, instID, rdID, taskID, topicID)

	r, err := lib.Archive(ctx, decision_library.ArchiveReq{
		MeetingID:    instID,
		TopicID:      topicID,
		Title:        "scope-" + strings.Join(scope, "-"),
		Rationale:    rationale,
		BindingScope: scope,
		DecidedBy:    "trine",
	})
	if err != nil {
		t.Fatalf("seed archive: %v", err)
	}
	return r.ResolutionID
}

// --- happy path: hit -------------------------------------------------------

func TestRetrieveRelevant_should_return_matches_with_inject_modes(t *testing.T) {
	ctx := context.Background()
	fa := &fakeAstrolabe{}
	lib := decision_library.New(testPool, fa)

	// Seed two decisions: one in scope X, one in scope Y.
	rX := seedDecisionInScope(t, lib, []string{"area-X"}, "X rationale long enough for archive layer.")
	rY := seedDecisionInScope(t, lib, []string{"area-Y"}, "Y rationale long enough for archive layer.")

	// Astrolabe returns both.
	fa.hits = []astrolabe.SearchResult{
		{DocumentID: rX, Score: 0.9, Text: "X"},
		{DocumentID: rY, Score: 0.7, Text: "Y"},
	}

	fly := New(Cfg{}, testPool, lib)
	resp, err := fly.RetrieveRelevant(ctx, RetrieveReq{
		Query: "scope X relevant", Scope: []string{"area-X"}, TopK: 10,
	})
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if len(resp.Matches) != 1 {
		t.Errorf("expected 1 in-scope match; got %d", len(resp.Matches))
	}
	if resp.Matches[0].ResolutionID != rX {
		t.Errorf("expected rX; got %s", resp.Matches[0].ResolutionID)
	}
	if resp.Matches[0].InjectMode != InjectHard {
		t.Errorf("expected hard_inject for active state; got %s", resp.Matches[0].InjectMode)
	}
	if resp.ColdStartWarning {
		t.Error("expected ColdStartWarning=false (1 match meets threshold)")
	}
}

func TestRetrieveRelevant_should_warn_cold_start_when_no_matches(t *testing.T) {
	ctx := context.Background()
	fa := &fakeAstrolabe{} // empty hits
	lib := decision_library.New(testPool, fa)
	fly := New(Cfg{MinPrecedents: 1}, testPool, lib)

	resp, err := fly.RetrieveRelevant(ctx, RetrieveReq{
		Query: "no precedent area", TopK: 10,
	})
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if !resp.ColdStartWarning {
		t.Error("expected ColdStartWarning=true on empty matches")
	}
	if len(resp.Matches) != 0 {
		t.Errorf("expected 0 matches; got %d", len(resp.Matches))
	}
}

func TestRetrieveRelevant_should_cache_results(t *testing.T) {
	ctx := context.Background()
	fa := &fakeAstrolabe{}
	lib := decision_library.New(testPool, fa)
	rX := seedDecisionInScope(t, lib, []string{"area-X"}, "X rationale long enough for archive layer.")
	fa.hits = []astrolabe.SearchResult{{DocumentID: rX, Score: 0.9}}
	fly := New(Cfg{}, testPool, lib)

	first, _ := fly.RetrieveRelevant(ctx, RetrieveReq{
		Query: "X", Scope: []string{"area-X"}, TopK: 10,
	})
	if first.CacheHit {
		t.Error("first call should be cache miss")
	}
	second, _ := fly.RetrieveRelevant(ctx, RetrieveReq{
		Query: "X", Scope: []string{"area-X"}, TopK: 10,
	})
	if !second.CacheHit {
		t.Error("second call (same params) should be cache hit")
	}
}

func TestRetrieveRelevant_should_reject_empty_query(t *testing.T) {
	fly := New(Cfg{}, nil, decision_library.New(testPool, &fakeAstrolabe{}))
	_, err := fly.RetrieveRelevant(context.Background(), RetrieveReq{Query: "  "})
	if !errors.Is(err, ErrEmptyQuery) {
		t.Errorf("expected ErrEmptyQuery; got %v", err)
	}
}

// --- record injection -------------------------------------------------------

func TestRecordInjection_should_bump_enforced_count_and_invalidate_cache(t *testing.T) {
	ctx := context.Background()
	fa := &fakeAstrolabe{}
	lib := decision_library.New(testPool, fa)
	rID := seedDecisionInScope(t, lib, []string{"area-Z"}, "Z rationale long enough for archive layer.")

	fa.hits = []astrolabe.SearchResult{{DocumentID: rID, Score: 0.9}}
	fly := New(Cfg{}, testPool, lib)

	// Prime cache.
	_, _ = fly.RetrieveRelevant(ctx, RetrieveReq{Query: "Z", Scope: []string{"area-Z"}, TopK: 5})

	// Record injection.
	if err := fly.RecordInjection(ctx, rID, "task_new"); err != nil {
		t.Fatalf("record injection: %v", err)
	}

	// enforced_count incremented.
	var ec int
	if err := testPool.QueryRow(ctx, `SELECT enforced_count FROM resolution_usage_stats WHERE resolution_id = $1`,
		rID).Scan(&ec); err != nil {
		t.Fatalf("read counter: %v", err)
	}
	if ec != 1 {
		t.Errorf("enforced_count: got %d, want 1", ec)
	}

	// Cache flushed → next call is a miss.
	resp, _ := fly.RetrieveRelevant(ctx, RetrieveReq{Query: "Z", Scope: []string{"area-Z"}, TopK: 5})
	if resp.CacheHit {
		t.Error("cache should be flushed after RecordInjection")
	}
}

// --- α headline: binding decision spine end-to-end --------------------------

func TestAlphaHeadline_decision_archived_then_injected_into_new_task(t *testing.T) {
	ctx := context.Background()
	fa := &fakeAstrolabe{}
	lib := decision_library.New(testPool, fa)
	fly := New(Cfg{}, testPool, lib)

	// 1. Archive a decision in scope "area-deploy".
	rID := seedDecisionInScope(t, lib, []string{"area-deploy"},
		"Use blue-green deployment for all services with state, including the new payment processor service.")

	// 2. Astrolabe (faked) finds it for a new query in same scope.
	fa.hits = []astrolabe.SearchResult{{DocumentID: rID, Score: 0.95, Text: "deploy"}}

	// 3. New task asks: "how should we deploy the payment processor?"
	resp, err := fly.RetrieveRelevant(ctx, RetrieveReq{
		Query: "how should we deploy the payment processor",
		Scope: []string{"area-deploy"},
		TopK:  5,
	})
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}

	if len(resp.Matches) != 1 {
		t.Fatalf("expected 1 match; got %d", len(resp.Matches))
	}
	m := resp.Matches[0]
	if m.ResolutionID != rID {
		t.Errorf("matched wrong decision: %s", m.ResolutionID)
	}
	if m.InjectMode != InjectHard {
		t.Errorf("expected hard_inject; got %s", m.InjectMode)
	}
	if m.WhyMatched == "" {
		t.Error("why_matched should be human-readable")
	}

	// 4. Record the injection.
	if err := fly.RecordInjection(ctx, rID, "task_deploy_payment"); err != nil {
		t.Fatalf("record injection: %v", err)
	}

	// 5. Verify enforced_count + last_referenced_at moved.
	var (
		enforcedCount int
		lastRef       *time.Time
	)
	_ = testPool.QueryRow(ctx, `
		SELECT s.enforced_count, r.last_referenced_at
		  FROM resolution_usage_stats s
		  JOIN resolutions r ON r.resolution_id = s.resolution_id
		 WHERE s.resolution_id = $1
	`, rID).Scan(&enforcedCount, &lastRef)
	if enforcedCount != 1 {
		t.Errorf("enforced_count: got %d, want 1", enforcedCount)
	}
	if lastRef == nil {
		t.Error("last_referenced_at not set")
	}
}
