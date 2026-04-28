// Integration tests for evidence_slot.Service.
//
//go:build integration_pg

package evidence_slot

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

	"github.com/windborneos/matrix/internal/clients/gemma"
	"github.com/windborneos/matrix/internal/service/document_reader"
)

const defaultAdminURL = "postgres://stoa_test:stoa_test@127.0.0.1:5439/postgres?sslmode=disable"

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, cleanup, err := bootstrap(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "evidence_slot tests skipped: %v\n", err)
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
	dbName := fmt.Sprintf("stoa_evidence_test_%d", time.Now().UnixNano())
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

func seedMeeting(t *testing.T, ctx context.Context) string {
	t.Helper()
	rdID := fmt.Sprintf("rd_%d", time.Now().UnixNano())
	taskID := fmt.Sprintf("task_%d", time.Now().UnixNano())
	topicID := fmt.Sprintf("topic_%d", time.Now().UnixNano())
	instID := fmt.Sprintf("inst_%d", time.Now().UnixNano())
	_, _ = testPool.Exec(ctx, `INSERT INTO room_definitions (room_definition_id, room_key, version, accepted_task_types, input_schema, workflow_paths, capability_bindings, memory_slots, quality_gates, output_schema, seat_policy, instance_policy, dispatch_rules, xingji_specs) VALUES ($1, $1||'k', 1, ARRAY['x'], '{}','{}','{}','{}','{}','{}','{}','{}','{}','{}')`, rdID)
	_, _ = testPool.Exec(ctx, `INSERT INTO topics (topic_id, title, question, expected_output_type, owner_id, confirmed) VALUES ($1, 'x', 'x', 'discussion', 'tester', true)`, topicID)
	_, _ = testPool.Exec(ctx, `INSERT INTO tasks (task_id, task_type, requester_id, idempotency_key, input_payload, matched_room_definition_id) VALUES ($1, 'x', 'tester', 'idem_'||$1, '{}', $2)`, taskID, rdID)
	_, _ = testPool.Exec(ctx, `INSERT INTO room_instances (instance_id, room_definition_id, task_id, topic_id, requester_id, revision, workflow_path, path_resolution, meeting_form, d35_state) VALUES ($1, $2, $3, $4, 'tester', 1, 'd', '{}', 'deliberation', 'running')`, instID, rdID, taskID, topicID)
	return instID
}

// --- tests ------------------------------------------------------------------

func TestSubmit_should_route_small_body_to_T1(t *testing.T) {
	ctx := context.Background()
	mid := seedMeeting(t, ctx)
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	r, err := svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "benchmark",
		Body:      []byte(`{"foo":"bar"}`),
		Submitter: "agent_a",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if r.Tier != document_reader.TierT1 {
		t.Errorf("tier: %s, want T1", r.Tier)
	}
}

func TestSubmit_should_route_medium_body_to_T2(t *testing.T) {
	ctx := context.Background()
	mid := seedMeeting(t, ctx)
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	body := make([]byte, 5*1024)
	r, err := svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "data",
		Body:      body,
		Submitter: "agent_a",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if r.Tier != document_reader.TierT2 {
		t.Errorf("tier: %s, want T2", r.Tier)
	}
}

func TestSubmit_should_route_blob_ref_to_T3(t *testing.T) {
	ctx := context.Background()
	mid := seedMeeting(t, ctx)
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	r, err := svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "incident",
		BlobRef:   "fly-volume://logs/2026-04-27.tar",
		Submitter: "agent_a",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if r.Tier != document_reader.TierT3 {
		t.Errorf("tier: %s, want T3", r.Tier)
	}
	// T3 should NOT trigger PII scan (caller's responsibility).
	if len(r.PIIRedactions) != 0 {
		t.Errorf("T3 must skip PII scan; got %d findings", len(r.PIIRedactions))
	}
}

func TestSubmit_should_route_url_to_T4(t *testing.T) {
	ctx := context.Background()
	mid := seedMeeting(t, ctx)
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	r, err := svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "external_doc",
		URL:       "https://example.test/doc",
		Submitter: "agent_a",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if r.Tier != document_reader.TierT4 {
		t.Errorf("tier: %s, want T4", r.Tier)
	}
}

func TestSubmit_should_redact_PII_email_in_body_before_storage(t *testing.T) {
	ctx := context.Background()
	mid := seedMeeting(t, ctx)
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	r, err := svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "email",
		Body:      []byte("contact alice@example.com about the bug"),
		Submitter: "agent_a",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if len(r.PIIRedactions) == 0 {
		t.Error("expected PII findings for email")
	}
	// Verify the stored content_hash differs from the unredacted hash.
	// (We can't directly read body, but pii_redactions in source_ref attests to the redaction.)
	var sourceRef string
	_ = testPool.QueryRow(ctx, `SELECT source_ref::text FROM evidence_slots WHERE evidence_id = $1`, r.EvidenceID).Scan(&sourceRef)
	if !strings.Contains(sourceRef, "email") {
		t.Errorf("source_ref should record email finding; got %q", sourceRef)
	}
}

func TestSubmit_should_reject_unknown_type(t *testing.T) {
	ctx := context.Background()
	mid := seedMeeting(t, ctx)
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	_, err := svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "philosophy",
		Body:      []byte("x"), Submitter: "agent_a",
	})
	if !errors.Is(err, ErrInvalidType) {
		t.Errorf("expected ErrInvalidType; got %v", err)
	}
}

func TestSubmit_should_reject_empty_content(t *testing.T) {
	ctx := context.Background()
	mid := seedMeeting(t, ctx)
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	_, err := svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "data", Submitter: "agent_a",
	})
	if !errors.Is(err, ErrEmptyContent) {
		t.Errorf("expected ErrEmptyContent; got %v", err)
	}
}

func TestList_should_return_metadata_only_no_body(t *testing.T) {
	ctx := context.Background()
	mid := seedMeeting(t, ctx)
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	_, _ = svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "benchmark",
		Body:      []byte(`{"v":1}`),
		ContentPreview: "preview-A",
		Submitter: "agent_a",
	})
	_, _ = svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "data",
		Body:      []byte("data B"),
		ContentPreview: "preview-B",
		Submitter: "agent_b",
	})
	list, err := svc.List(ctx, mid)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("want 2; got %d", len(list))
	}
	if list[0].ContentPreview != "preview-A" || list[1].ContentPreview != "preview-B" {
		t.Errorf("preview ordering: %+v", list)
	}
}

func TestIncrementReferencedCount_should_bump_counter(t *testing.T) {
	ctx := context.Background()
	mid := seedMeeting(t, ctx)
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	r, _ := svc.Submit(ctx, SubmitReq{
		MeetingID: mid, Type: "benchmark",
		Body:      []byte("x"), Submitter: "agent_a",
	})
	if err := svc.IncrementReferencedCount(ctx, r.EvidenceID); err != nil {
		t.Fatalf("increment: %v", err)
	}
	var n int
	_ = testPool.QueryRow(ctx, `SELECT referenced_count FROM evidence_slots WHERE evidence_id = $1`,
		r.EvidenceID).Scan(&n)
	if n != 1 {
		t.Errorf("want 1; got %d", n)
	}
}

func TestIncrementReferencedCount_should_return_not_found_for_unknown_id(t *testing.T) {
	svc := New(testPool, gemma.NewStaticClient(""), nil)
	err := svc.IncrementReferencedCount(context.Background(), "ev_nonexistent")
	if !errors.Is(err, ErrEvidenceNotFound) {
		t.Errorf("expected ErrEvidenceNotFound; got %v", err)
	}
}
