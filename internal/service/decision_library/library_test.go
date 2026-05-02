// Integration tests for decision_library.Service.
//
//go:build integration_pg

package decision_library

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
)

const defaultAdminURL = "postgres://stoa_test:stoa_test@127.0.0.1:5439/postgres?sslmode=disable"

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, cleanup, err := bootstrap(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "decision_library tests skipped: %v\n", err)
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
	dbName := fmt.Sprintf("stoa_decisionlib_test_%d", time.Now().UnixNano())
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

// --- fixtures ---------------------------------------------------------------

func seedMeeting(t *testing.T, ctx context.Context) (meetingID, topicID string) {
	t.Helper()
	rdID := fmt.Sprintf("rd_%d", time.Now().UnixNano())
	taskID := fmt.Sprintf("task_%d", time.Now().UnixNano())
	topicID = fmt.Sprintf("topic_%d", time.Now().UnixNano())
	meetingID = fmt.Sprintf("inst_%d", time.Now().UnixNano())

	_, _ = testPool.Exec(ctx, `
		INSERT INTO room_definitions (
			room_definition_id, room_key, version, accepted_task_types,
			input_schema, workflow_paths, capability_bindings, memory_slots,
			quality_gates, output_schema, seat_policy, instance_policy,
			dispatch_rules, xingji_specs
		) VALUES ($1, $1||'k', 1, ARRAY['x'],
			'{}','{}','{}','{}','{}','{}','{}','{}','{}','{}')
	`, rdID)
	_, _ = testPool.Exec(ctx, `
		INSERT INTO topics (topic_id, title, question, expected_output_type, owner_id, confirmed)
		VALUES ($1, $1, $1, 'discussion', 'tester', true)
	`, topicID)
	_, _ = testPool.Exec(ctx, `
		INSERT INTO tasks (task_id, task_type, requester_id, idempotency_key, input_payload, matched_room_definition_id)
		VALUES ($1, 'x', 'tester', 'idem_'||$1, '{}', $2)
	`, taskID, rdID)
	_, err := testPool.Exec(ctx, `
		INSERT INTO room_instances (
			instance_id, room_definition_id, task_id, topic_id, requester_id,
			revision, workflow_path, path_resolution,
			meeting_form, d35_state
		) VALUES ($1, $2, $3, $4, 'tester', 1, 'd', '{}', 'deliberation', 'pending_decision')
	`, meetingID, rdID, taskID, topicID)
	if err != nil {
		t.Fatalf("seed instance: %v", err)
	}
	return meetingID, topicID
}

// fakeAstrolabe captures what was sent without making real calls.
type fakeAstrolabe struct {
	postedTexts []string
	postedIDs   []string
	searchHits  []astrolabe.SearchResult
	searchErr   error
}

func (f *fakeAstrolabe) Health(_ context.Context) (*astrolabe.HealthResp, error) {
	return &astrolabe.HealthResp{Status: "ok"}, nil
}
func (f *fakeAstrolabe) CreateCollection(_ context.Context, _ astrolabe.CreateCollectionReq) (*astrolabe.Collection, error) {
	return nil, nil
}
func (f *fakeAstrolabe) PostDocuments(_ context.Context, req astrolabe.PostDocumentsReq) (*astrolabe.PostDocumentsResp, error) {
	f.postedTexts = append(f.postedTexts, req.Texts...)
	f.postedIDs = append(f.postedIDs, req.DocumentIDs...)
	return &astrolabe.PostDocumentsResp{DocumentIDs: req.DocumentIDs}, nil
}
func (f *fakeAstrolabe) SearchHybrid(_ context.Context, _ astrolabe.SearchReq) (*astrolabe.SearchResp, error) {
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return &astrolabe.SearchResp{Results: f.searchHits}, nil
}
func (f *fakeAstrolabe) SearchVector(ctx context.Context, req astrolabe.SearchReq) (*astrolabe.SearchResp, error) {
	return f.SearchHybrid(ctx, req)
}

// --- tests ------------------------------------------------------------------

func TestArchive_should_create_resolution_box_and_box_item_atomically(t *testing.T) {
	ctx := context.Background()
	meeting, topic := seedMeeting(t, ctx)
	fa := &fakeAstrolabe{}
	svc := New(testPool, fa)

	resp, err := svc.Archive(ctx, ArchiveReq{
		MeetingID:    meeting,
		TopicID:      topic,
		CandidateID:  "cand_1",
		Title:        "Adopt Stoa for design discussions",
		Rationale:    "Stoa unifies decision archival across all rooms; the binding loop is what we need.",
		BindingScope: []string{"area-d35"},
		DecidedBy:    "trine",
	})
	if err != nil {
		t.Fatalf("archive: %v", err)
	}

	// resolutions row landed.
	var rationale string
	if err := testPool.QueryRow(ctx, `SELECT decision_rationale FROM resolutions WHERE resolution_id = $1`,
		resp.ResolutionID).Scan(&rationale); err != nil {
		t.Fatalf("read resolution: %v", err)
	}
	if !strings.Contains(rationale, "Stoa unifies") {
		t.Errorf("rationale roundtrip: %q", rationale)
	}

	// usage_stats row.
	var enforced int
	if err := testPool.QueryRow(ctx, `SELECT enforced_count FROM resolution_usage_stats WHERE resolution_id = $1`,
		resp.ResolutionID).Scan(&enforced); err != nil {
		t.Fatalf("read usage_stats: %v", err)
	}
	if enforced != 0 {
		t.Errorf("enforced_count: got %d, want 0", enforced)
	}

	// box exists and is owner_type='session'.
	var ownerType string
	if err := testPool.QueryRow(ctx, `
		SELECT b.owner_type FROM boxes b
		  JOIN room_instances r ON r.box_id = b.box_id
		 WHERE r.instance_id = $1
	`, meeting).Scan(&ownerType); err != nil {
		t.Fatalf("read box: %v", err)
	}
	if ownerType != "session" {
		t.Errorf("box owner_type: got %s, want session", ownerType)
	}

	// box_item exists.
	var itemCount int
	_ = testPool.QueryRow(ctx, `
		SELECT count(*) FROM box_items WHERE item_id = $1
	`, resp.BoxItemID).Scan(&itemCount)
	if itemCount != 1 {
		t.Errorf("box_item count: got %d", itemCount)
	}

	// Astrolabe push fired.
	time.Sleep(100 * time.Millisecond) // allow goroutine
	if len(fa.postedIDs) != 1 || fa.postedIDs[0] != resp.ResolutionID {
		t.Errorf("astrolabe push didn't fire correctly; ids=%v", fa.postedIDs)
	}
}

func TestArchive_should_reject_short_rationale(t *testing.T) {
	ctx := context.Background()
	meeting, topic := seedMeeting(t, ctx)
	svc := New(testPool, nil)
	_, err := svc.Archive(ctx, ArchiveReq{
		MeetingID: meeting, TopicID: topic, Title: "x",
		Rationale: "too short", DecidedBy: "trine",
	})
	if !errors.Is(err, ErrRationaleTooShort) {
		t.Errorf("expected ErrRationaleTooShort; got %v", err)
	}
}

func TestArchive_should_reuse_box_when_meeting_archives_multiple_decisions(t *testing.T) {
	ctx := context.Background()
	meeting, topic := seedMeeting(t, ctx)
	svc := New(testPool, nil)

	r1, err := svc.Archive(ctx, ArchiveReq{
		MeetingID: meeting, TopicID: topic, Title: "v1",
		Rationale: "Rationale long enough for v1 to land in the archive layer.",
		DecidedBy: "trine",
	})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := svc.Archive(ctx, ArchiveReq{
		MeetingID: meeting, TopicID: topic, Title: "v2",
		Rationale: "Rationale long enough for v2 to land in the same per-session box.",
		DecidedBy: "trine",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Both items live in the same per-session box.
	var c int
	_ = testPool.QueryRow(ctx, `
		SELECT count(DISTINCT box_id) FROM box_items WHERE item_id IN ($1,$2)
	`, r1.BoxItemID, r2.BoxItemID).Scan(&c)
	if c != 1 {
		t.Errorf("expected 1 distinct box for the meeting; got %d", c)
	}
}

func TestSupersede_should_link_two_decisions(t *testing.T) {
	ctx := context.Background()
	meeting, topic := seedMeeting(t, ctx)
	svc := New(testPool, nil)
	parent, err := svc.Archive(ctx, ArchiveReq{
		MeetingID: meeting, TopicID: topic, Title: "v1",
		Rationale: "Original decision rationale, twenty plus chars.",
		DecidedBy: "trine",
	})
	if err != nil {
		t.Fatalf("archive parent: %v", err)
	}
	child, err := svc.Archive(ctx, ArchiveReq{
		MeetingID: meeting, TopicID: topic, Title: "v2",
		Rationale: "Revised decision rationale, twenty plus chars.",
		DecidedBy: "trine",
	})
	if err != nil {
		t.Fatalf("archive child: %v", err)
	}

	if err := svc.Supersede(ctx, SupersedeReq{
		ParentID: parent.ResolutionID, ChildID: child.ResolutionID,
		Relation: "supersedes", Reason: "v1 had a wrong assumption",
	}); err != nil {
		t.Fatalf("supersede: %v", err)
	}
	var n int
	_ = testPool.QueryRow(ctx, `
		SELECT count(*) FROM resolution_supersede_chain
		 WHERE parent_id = $1 AND child_id = $2 AND relation='supersedes'
	`, parent.ResolutionID, child.ResolutionID).Scan(&n)
	if n != 1 {
		t.Errorf("expected 1 supersede row; got %d", n)
	}
}

func TestSupersede_should_reject_unknown_relation(t *testing.T) {
	svc := New(testPool, nil)
	err := svc.Supersede(context.Background(), SupersedeReq{
		ParentID: "x", ChildID: "y", Relation: "annihilates",
	})
	if !errors.Is(err, ErrInvalidRelation) {
		t.Errorf("expected ErrInvalidRelation; got %v", err)
	}
}

func TestLookup_should_return_decision_with_topic_title(t *testing.T) {
	ctx := context.Background()
	meeting, topic := seedMeeting(t, ctx)
	svc := New(testPool, nil)
	r, _ := svc.Archive(ctx, ArchiveReq{
		MeetingID: meeting, TopicID: topic, Title: "How to deploy?",
		Rationale: "Deploy via blue-green; canary takes 24h, this is faster.",
		BindingScope: []string{"area-deploy"},
		DecidedBy: "trine",
	})
	got, err := svc.Lookup(ctx, r.ResolutionID)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if got.D35State != "active" {
		t.Errorf("d35_state: %q", got.D35State)
	}
	if got.Title == "" {
		t.Error("title empty")
	}
	if len(got.BindingScope) != 1 || got.BindingScope[0] != "area-deploy" {
		t.Errorf("binding_scope: %v", got.BindingScope)
	}
}

func TestLookup_should_return_not_found_for_unknown_id(t *testing.T) {
	svc := New(testPool, nil)
	_, err := svc.Lookup(context.Background(), "res_nonexistent")
	if !errors.Is(err, ErrDecisionNotFound) {
		t.Errorf("expected ErrDecisionNotFound; got %v", err)
	}
}

func TestSearch_should_filter_by_state_and_scope(t *testing.T) {
	ctx := context.Background()
	meeting, topic := seedMeeting(t, ctx)

	fa := &fakeAstrolabe{}
	svc := New(testPool, fa)

	// Archive 2 decisions: one in scope X, one in scope Y.
	rX, _ := svc.Archive(ctx, ArchiveReq{
		MeetingID: meeting, TopicID: topic, Title: "X",
		Rationale: "Rationale X with enough characters here twenty.",
		BindingScope: []string{"area-X"},
		DecidedBy: "trine",
	})
	rY, _ := svc.Archive(ctx, ArchiveReq{
		MeetingID: meeting, TopicID: topic, Title: "Y",
		Rationale: "Rationale Y with enough characters here twenty.",
		BindingScope: []string{"area-Y"},
		DecidedBy: "trine",
	})

	// Astrolabe returns both as hits; service must filter by scope.
	fa.searchHits = []astrolabe.SearchResult{
		{DocumentID: rX.ResolutionID, Score: 0.9, Text: "X"},
		{DocumentID: rY.ResolutionID, Score: 0.8, Text: "Y"},
	}

	results, err := svc.Search(ctx, SearchReq{
		Query: "anything", Scope: []string{"area-X"}, TopK: 10,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 in-scope result; got %d", len(results))
	}
	if results[0].Decision.ResolutionID != rX.ResolutionID {
		t.Errorf("expected rX; got %s", results[0].Decision.ResolutionID)
	}
	if results[0].WhyMatched == "" {
		t.Error("why_matched empty")
	}
}
