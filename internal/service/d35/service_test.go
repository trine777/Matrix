// Integration tests for d35.Service. Bootstraps a fresh DB via the
// same pattern as internal/service/agent_lock/lock_test.go; skip if
// the test PG container at :5439 is unreachable.
//
//go:build integration_pg

package d35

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

	"github.com/windborneos/matrix/internal/service/fsm"
)

const (
	defaultAdminURL = "postgres://stoa_test:stoa_test@127.0.0.1:5439/postgres?sslmode=disable"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, cleanup, err := bootstrapTestDB(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "d35 integration tests skipped: %v\n", err)
		os.Exit(0)
	}
	testPool = pool
	code := m.Run()
	cleanup()
	os.Exit(code)
}

func bootstrapTestDB(ctx context.Context) (*pgxpool.Pool, func(), error) {
	adminURL := os.Getenv("TEST_PG_URL")
	if adminURL == "" {
		adminURL = defaultAdminURL
	}
	dbName := fmt.Sprintf("stoa_d35_test_%d", time.Now().UnixNano())

	adminPool, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		return nil, nil, fmt.Errorf("connect admin: %w", err)
	}
	if _, err := adminPool.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %q`, dbName)); err != nil {
		adminPool.Close()
		return nil, nil, fmt.Errorf("create db: %w", err)
	}
	adminPool.Close()

	testURL := strReplaceLast(adminURL, "/postgres", "/"+dbName)
	pool, err := pgxpool.New(ctx, testURL)
	if err != nil {
		return nil, nil, fmt.Errorf("connect test: %w", err)
	}

	migDir := findMigrationsDir()
	files, err := listUpMigrations(migDir)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	for _, f := range files {
		sql, err := os.ReadFile(f)
		if err != nil {
			pool.Close()
			return nil, nil, fmt.Errorf("read %s: %w", f, err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			pool.Close()
			return nil, nil, fmt.Errorf("apply %s: %w", filepath.Base(f), err)
		}
	}
	cleanup := func() {
		pool.Close()
		ap, err := pgxpool.New(context.Background(), adminURL)
		if err != nil {
			return
		}
		defer ap.Close()
		_, _ = ap.Exec(context.Background(), fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, dbName))
	}
	return pool, cleanup, nil
}

func findMigrationsDir() string {
	wd, _ := os.Getwd()
	for i := 0; i < 5; i++ {
		try := filepath.Join(wd, "db", "migrations")
		if st, err := os.Stat(try); err == nil && st.IsDir() {
			return try
		}
		wd = filepath.Dir(wd)
	}
	return ""
}

func listUpMigrations(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations dir %s: %w", dir, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if len(name) < 7 || name[len(name)-7:] != ".up.sql" {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	sort.Strings(out)
	return out, nil
}

func strReplaceLast(s, old, new string) string {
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

// seedRoomDefinition is needed because CreateMeeting requires an existing
// room_definition_id (FK target).
func seedRoomDefinition(ctx context.Context) (string, error) {
	id := genID("rd")
	_, err := testPool.Exec(ctx, `
		INSERT INTO room_definitions (
			room_definition_id, room_key, version, accepted_task_types,
			input_schema, workflow_paths, capability_bindings, memory_slots,
			quality_gates, output_schema, seat_policy, instance_policy,
			dispatch_rules, xingji_specs
		) VALUES (
			$1, $1||'_k', 1, ARRAY['d35_meeting'],
			'{}'::jsonb, '{}'::jsonb, '{}'::jsonb, '{}'::jsonb,
			'{}'::jsonb, '{}'::jsonb, '{}'::jsonb, '{}'::jsonb,
			'{}'::jsonb, '{}'::jsonb
		)
	`, id)
	return id, err
}

// --- happy path -------------------------------------------------------------

func TestCreateMeeting_should_create_room_instance_in_draft_state(t *testing.T) {
	ctx := context.Background()
	rdID, err := seedRoomDefinition(ctx)
	if err != nil {
		t.Fatalf("seed room_def: %v", err)
	}
	svc := New(testPool)
	h, err := svc.CreateMeeting(ctx, CreateMeetingReq{
		Topic:              "Should we adopt Stoa?",
		MeetingForm:        FormDeliberation,
		ExpectedOutputType: "decision",
		OwnerID:            "trine",
		BindingScope:       []string{"area-d35"},
	}, rdID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if h.D35State != fsm.MeetingDraft {
		t.Errorf("expected draft; got %s", h.D35State)
	}
	if h.Form != FormDeliberation {
		t.Errorf("form mismatch: got %s", h.Form)
	}
	if h.MeetingID == "" || h.TopicID == "" {
		t.Errorf("ids missing: %+v", h)
	}
}

func TestCreateMeeting_should_reject_unknown_meeting_form(t *testing.T) {
	ctx := context.Background()
	rdID, _ := seedRoomDefinition(ctx)
	svc := New(testPool)
	_, err := svc.CreateMeeting(ctx, CreateMeetingReq{
		Topic:       "x",
		MeetingForm: "philosophical_seminar", // not in canonical 7
		OwnerID:     "trine",
	}, rdID)
	if !errors.Is(err, ErrInvalidMeetingForm) {
		t.Errorf("expected ErrInvalidMeetingForm; got %v", err)
	}
}

func TestHappyPath_create_seating_running_close_candidates_pick_resolved(t *testing.T) {
	ctx := context.Background()
	rdID, _ := seedRoomDefinition(ctx)
	svc := New(testPool)

	h, err := svc.CreateMeeting(ctx, CreateMeetingReq{
		Topic:              "Adopt Stoa?",
		MeetingForm:        FormDeliberation,
		ExpectedOutputType: "decision",
		OwnerID:            "trine",
	}, rdID)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// draft → seating
	st, err := svc.EnterSeating(ctx, h.MeetingID)
	if err != nil || st != fsm.MeetingSeating {
		t.Fatalf("enter seating: %v / %v", st, err)
	}
	// seating → running
	st, err = svc.StartRunning(ctx, h.MeetingID)
	if err != nil || st != fsm.MeetingRunning {
		t.Fatalf("start running: %v / %v", st, err)
	}
	// running → integrating
	st, err = svc.CloseTopic(ctx, h.MeetingID)
	if err != nil || st != fsm.MeetingIntegrating {
		t.Fatalf("close topic: %v / %v", st, err)
	}
	// integrating → pending_decision (Phase F's proposal_gen would call this)
	st, err = svc.MarkCandidatesReturned(ctx, h.MeetingID)
	if err != nil || st != fsm.MeetingPendingDecision {
		t.Fatalf("mark candidates: %v / %v", st, err)
	}
	// pending_decision → resolved (human pick)
	picked, err := svc.PickResolution(ctx, PickResolutionReq{
		MeetingID:   h.MeetingID,
		CandidateID: "cand_1",
		Rationale:   "Adopting Stoa unifies decision archival across all rooms.",
		DecidedBy:   "trine",
	})
	if err != nil {
		t.Fatalf("pick: %v", err)
	}
	if picked.D35State != fsm.MeetingResolved {
		t.Errorf("expected resolved; got %s", picked.D35State)
	}
	if picked.Status != "completed" {
		t.Errorf("expected status=completed; got %s", picked.Status)
	}

	// Verify resolutions row landed.
	var rationale string
	if err := testPool.QueryRow(ctx, `
		SELECT decision_rationale FROM resolutions WHERE session_id = $1
	`, h.MeetingID).Scan(&rationale); err != nil {
		t.Fatalf("resolutions row missing: %v", err)
	}
	if len(rationale) < 20 {
		t.Errorf("rationale too short in DB: %q", rationale)
	}
}

func TestPickResolution_should_reject_short_rationale(t *testing.T) {
	ctx := context.Background()
	rdID, _ := seedRoomDefinition(ctx)
	svc := New(testPool)
	h, _ := svc.CreateMeeting(ctx, CreateMeetingReq{
		Topic: "x", MeetingForm: FormDeliberation, OwnerID: "u",
		ExpectedOutputType: "decision",
	}, rdID)
	_, _ = svc.EnterSeating(ctx, h.MeetingID)
	_, _ = svc.StartRunning(ctx, h.MeetingID)
	_, _ = svc.CloseTopic(ctx, h.MeetingID)
	_, _ = svc.MarkCandidatesReturned(ctx, h.MeetingID)

	_, err := svc.PickResolution(ctx, PickResolutionReq{
		MeetingID:   h.MeetingID,
		CandidateID: "c1",
		Rationale:   "too short",
		DecidedBy:   "trine",
	})
	if !errors.Is(err, ErrRationaleTooShort) {
		t.Errorf("expected ErrRationaleTooShort; got %v", err)
	}
}

func TestRejectAll_restart_should_spawn_new_meeting_with_parent_link(t *testing.T) {
	ctx := context.Background()
	rdID, _ := seedRoomDefinition(ctx)
	svc := New(testPool)
	parent, _ := svc.CreateMeeting(ctx, CreateMeetingReq{
		Topic: "v1", MeetingForm: FormDeliberation, OwnerID: "u",
		ExpectedOutputType: "decision",
	}, rdID)
	_, _ = svc.EnterSeating(ctx, parent.MeetingID)
	_, _ = svc.StartRunning(ctx, parent.MeetingID)
	_, _ = svc.CloseTopic(ctx, parent.MeetingID)
	_, _ = svc.MarkCandidatesReturned(ctx, parent.MeetingID)

	st, err := svc.RejectAll(ctx, RejectAllReq{
		MeetingID:  parent.MeetingID,
		NextAction: "restart",
		Reason:     "agents missed the constraint",
	})
	if err != nil || st != fsm.MeetingRestarted {
		t.Fatalf("reject_all+restart: %v / %v", st, err)
	}

	child, err := svc.Restart(ctx, parent.MeetingID, "v2 with constraint X")
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if child.D35State != fsm.MeetingDraft {
		t.Errorf("child not in draft: %s", child.D35State)
	}

	// parent should be terminated now (closed via spawn_new_meeting).
	parentNow, _ := svc.GetState(ctx, parent.MeetingID)
	if parentNow.D35State != fsm.MeetingTerminated {
		t.Errorf("parent should be terminated; got %s", parentNow.D35State)
	}

	// Verify parent_meeting_id link.
	var parentLink *string
	if err := testPool.QueryRow(ctx, `
		SELECT parent_meeting_id FROM room_instances WHERE instance_id = $1
	`, child.MeetingID).Scan(&parentLink); err != nil {
		t.Fatalf("read child link: %v", err)
	}
	if parentLink == nil || *parentLink != parent.MeetingID {
		t.Errorf("parent_meeting_id not set; got %v", parentLink)
	}
}

func TestRejectAll_solo_should_be_unsupported_in_alpha(t *testing.T) {
	ctx := context.Background()
	rdID, _ := seedRoomDefinition(ctx)
	svc := New(testPool)
	h, _ := svc.CreateMeeting(ctx, CreateMeetingReq{
		Topic: "x", MeetingForm: FormDeliberation, OwnerID: "u",
		ExpectedOutputType: "decision",
	}, rdID)
	_, _ = svc.EnterSeating(ctx, h.MeetingID)
	_, _ = svc.StartRunning(ctx, h.MeetingID)
	_, _ = svc.CloseTopic(ctx, h.MeetingID)
	_, _ = svc.MarkCandidatesReturned(ctx, h.MeetingID)

	_, err := svc.RejectAll(ctx, RejectAllReq{
		MeetingID: h.MeetingID, NextAction: "solo", Reason: "trying solo",
	})
	if !errors.Is(err, ErrUnsupportedInAlpha) {
		t.Errorf("expected ErrUnsupportedInAlpha; got %v", err)
	}
}

func TestEmergencyStop_should_terminate_from_running(t *testing.T) {
	ctx := context.Background()
	rdID, _ := seedRoomDefinition(ctx)
	svc := New(testPool)
	h, _ := svc.CreateMeeting(ctx, CreateMeetingReq{
		Topic: "x", MeetingForm: FormDeliberation, OwnerID: "u",
		ExpectedOutputType: "decision",
	}, rdID)
	_, _ = svc.EnterSeating(ctx, h.MeetingID)
	_, _ = svc.StartRunning(ctx, h.MeetingID)
	st, err := svc.EmergencyStop(ctx, EmergencyStopReq{
		MeetingID: h.MeetingID, Reason: "off topic", IssuedBy: "trine",
	})
	if err != nil || st != fsm.MeetingTerminated {
		t.Errorf("emergency_stop: %v / %v", st, err)
	}

	// Verify abandonment_reason logged on topic.
	var reason *string
	if err := testPool.QueryRow(ctx, `
		SELECT abandonment_reason FROM topics WHERE topic_id = $1
	`, h.TopicID).Scan(&reason); err != nil {
		t.Fatalf("read reason: %v", err)
	}
	if reason == nil || !contains(*reason, "off topic") {
		t.Errorf("expected reason logged; got %v", reason)
	}
}

func TestEmergencyStop_should_reject_from_draft(t *testing.T) {
	ctx := context.Background()
	rdID, _ := seedRoomDefinition(ctx)
	svc := New(testPool)
	h, _ := svc.CreateMeeting(ctx, CreateMeetingReq{
		Topic: "x", MeetingForm: FormDeliberation, OwnerID: "u",
		ExpectedOutputType: "decision",
	}, rdID)
	// draft has no agents engaged → emergency_stop is illegal.
	_, err := svc.EmergencyStop(ctx, EmergencyStopReq{
		MeetingID: h.MeetingID, Reason: "x", IssuedBy: "trine",
	})
	if err == nil {
		t.Error("expected error from draft")
	}
}

func TestPickResolution_should_reject_from_running_state(t *testing.T) {
	ctx := context.Background()
	rdID, _ := seedRoomDefinition(ctx)
	svc := New(testPool)
	h, _ := svc.CreateMeeting(ctx, CreateMeetingReq{
		Topic: "x", MeetingForm: FormDeliberation, OwnerID: "u",
		ExpectedOutputType: "decision",
	}, rdID)
	_, _ = svc.EnterSeating(ctx, h.MeetingID)
	_, _ = svc.StartRunning(ctx, h.MeetingID)
	// pick from running is illegal — must go through close + candidates.
	_, err := svc.PickResolution(ctx, PickResolutionReq{
		MeetingID: h.MeetingID, CandidateID: "c", Rationale: "this is a long enough rationale to pass",
		DecidedBy: "trine",
	})
	if !errors.Is(err, ErrInvalidStateTransition) {
		t.Errorf("expected ErrInvalidStateTransition; got %v", err)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || (len(s) > 0 && (firstIndex(s, sub) >= 0)))
}

func firstIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
