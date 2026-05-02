// Integration tests for chair.Service.
//
//go:build integration_pg

package chair

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultAdminURL = "postgres://stoa_test:stoa_test@127.0.0.1:5439/postgres?sslmode=disable"

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, cleanup, err := bootstrap(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "chair tests skipped: %v\n", err)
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
	dbName := fmt.Sprintf("stoa_chair_test_%d", time.Now().UnixNano())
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

// --- fixture: minimal D35 meeting in 'running' state ------------------------

func seedRunningMeeting(t *testing.T, ctx context.Context) string {
	t.Helper()
	rdID := fmt.Sprintf("rd_%d", time.Now().UnixNano())
	taskID := fmt.Sprintf("task_%d", time.Now().UnixNano())
	topicID := fmt.Sprintf("topic_%d", time.Now().UnixNano())
	instID := fmt.Sprintf("inst_%d", time.Now().UnixNano())

	_, err := testPool.Exec(ctx, `
		INSERT INTO room_definitions (
			room_definition_id, room_key, version, accepted_task_types,
			input_schema, workflow_paths, capability_bindings, memory_slots,
			quality_gates, output_schema, seat_policy, instance_policy,
			dispatch_rules, xingji_specs
		) VALUES (
			$1, $1||'k', 1, ARRAY['d35_meeting'],
			'{}'::jsonb, '{}'::jsonb, '{}'::jsonb, '{}'::jsonb,
			'{}'::jsonb, '{}'::jsonb, '{}'::jsonb, '{}'::jsonb,
			'{}'::jsonb, '{}'::jsonb
		)`, rdID)
	if err != nil {
		t.Fatalf("seed rd: %v", err)
	}
	_, err = testPool.Exec(ctx, `
		INSERT INTO topics (topic_id, title, question, expected_output_type, owner_id, confirmed)
		VALUES ($1, 'x', 'x', 'discussion', 'tester', true)
	`, topicID)
	if err != nil {
		t.Fatalf("seed topic: %v", err)
	}
	_, err = testPool.Exec(ctx, `
		INSERT INTO tasks (task_id, task_type, requester_id, idempotency_key, input_payload, matched_room_definition_id)
		VALUES ($1, 'd35_meeting', 'tester', 'idem_'||$1, '{}'::jsonb, $2)
	`, taskID, rdID)
	if err != nil {
		t.Fatalf("seed task: %v", err)
	}
	_, err = testPool.Exec(ctx, `
		INSERT INTO room_instances (
			instance_id, room_definition_id, task_id, topic_id, requester_id,
			revision, workflow_path, path_resolution,
			meeting_form, d35_state
		) VALUES (
			$1, $2, $3, $4, 'tester',
			1, 'd35_default', '{}'::jsonb,
			'deliberation', 'running'
		)
	`, instID, rdID, taskID, topicID)
	if err != nil {
		t.Fatalf("seed instance: %v", err)
	}
	return instID
}

// --- tests ------------------------------------------------------------------

func TestHumanQuery_should_return_state_aware_answer(t *testing.T) {
	ctx := context.Background()
	instID := seedRunningMeeting(t, ctx)
	svc := New(testPool, nil)
	resp, err := svc.HumanQuery(ctx, HumanQueryReq{
		MeetingID: instID,
		Question:  "what's happening?",
		IssuedBy:  "trine",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.IsPrivate {
		t.Error("answer must be private (not on common table)")
	}
	if resp.Answer == "" {
		t.Error("expected non-empty answer")
	}
	// Answer should mention 'running' since the meeting is in that state.
	if !contains(resp.Answer, "running") {
		t.Errorf("expected answer to mention 'running'; got %q", resp.Answer)
	}
}

func TestHumanQuery_should_reject_empty_question(t *testing.T) {
	svc := New(testPool, nil)
	_, err := svc.HumanQuery(context.Background(), HumanQueryReq{
		MeetingID: "x", Question: "  ",
	})
	if err == nil {
		t.Error("expected error for empty question")
	}
}

func TestIntentDispatch_should_publish_speech_when_publish_to_table_true(t *testing.T) {
	ctx := context.Background()
	instID := seedRunningMeeting(t, ctx)
	svc := New(testPool, nil)
	resp, err := svc.IntentDispatch(ctx, IntentDispatchReq{
		MeetingID:      instID,
		Intent:         "Focus on cost over latency.",
		TargetSeats:    []string{"backend_1", "product"},
		PublishToTable: true,
		IssuedBy:       "trine",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Dispatched || resp.TargetCount != 2 {
		t.Errorf("dispatch: %+v", resp)
	}
	if resp.PublishedRef == "" {
		t.Error("expected publish ref when publish_to_table=true")
	}
	// α audit goes to topics.abandonment_reason rather than discussion_speeches
	// (lease_id NOT NULL constraint; γ deviation noted in chair.go).
	var reason *string
	_ = testPool.QueryRow(ctx, `
		SELECT abandonment_reason FROM topics
		 WHERE topic_id = (SELECT topic_id FROM room_instances WHERE instance_id = $1)
	`, instID).Scan(&reason)
	if reason == nil || !contains(*reason, "Focus on cost over latency") {
		t.Errorf("expected audit trail in topic; got %v", reason)
	}
}

func TestIntentDispatch_should_skip_publish_when_flag_false(t *testing.T) {
	ctx := context.Background()
	instID := seedRunningMeeting(t, ctx)
	svc := New(testPool, nil)
	resp, err := svc.IntentDispatch(ctx, IntentDispatchReq{
		MeetingID: instID, Intent: "x", PublishToTable: false,
		IssuedBy: "trine",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.PublishedRef != "" {
		t.Error("should not publish when flag false")
	}
}

func TestIntentDispatch_should_reject_terminal_meeting(t *testing.T) {
	ctx := context.Background()
	instID := seedRunningMeeting(t, ctx)
	// Flip to terminated.
	_, _ = testPool.Exec(ctx, `UPDATE room_instances SET d35_state='terminated', status='failed' WHERE instance_id=$1`, instID)
	svc := New(testPool, nil)
	_, err := svc.IntentDispatch(ctx, IntentDispatchReq{
		MeetingID: instID, Intent: "x", IssuedBy: "trine", PublishToTable: false,
	})
	if !errors.Is(err, ErrChairNotApplicable) {
		t.Errorf("expected ErrChairNotApplicable; got %v", err)
	}
}

func TestBriefing_should_include_state_and_counts(t *testing.T) {
	ctx := context.Background()
	instID := seedRunningMeeting(t, ctx)
	svc := New(testPool, nil)
	b, err := svc.Briefing(ctx, instID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if b.D35State != "running" {
		t.Errorf("d35_state: got %s", b.D35State)
	}
	if b.SuggestedNextAction == "" {
		t.Error("suggested action empty")
	}
	if b.Summary == "" {
		t.Error("summary empty")
	}
}

// --- helpers ----------------------------------------------------------------

func contains(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
