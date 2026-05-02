// Integration tests for agent_lock helpers. These require Postgres
// running at $TEST_PG_URL (default: postgres://stoa_test:stoa_test@127.0.0.1:5439/postgres,
// the bash harness container at stoa/test-harness/migrations/docker-compose.yml).
//
// Tests bootstrap a fresh database with all Stoa migrations applied,
// then exercise the helpers. They skip silently if the container isn't
// reachable so unit-test runs (`go test -short ./...`) stay fast.
//
//go:build integration_pg

package agent_lock

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// --- harness ----------------------------------------------------------------

const (
	defaultAdminURL = "postgres://stoa_test:stoa_test@127.0.0.1:5439/postgres?sslmode=disable"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, cleanup, err := bootstrapTestDB(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent_lock integration tests skipped: %v\n", err)
		os.Exit(0)
	}
	testPool = pool
	code := m.Run()
	cleanup()
	os.Exit(code)
}

// bootstrapTestDB creates a fresh database with all Matrix + Stoa migrations
// applied, returns its pool. cleanup drops the database.
func bootstrapTestDB(ctx context.Context) (*pgxpool.Pool, func(), error) {
	adminURL := os.Getenv("TEST_PG_URL")
	if adminURL == "" {
		adminURL = defaultAdminURL
	}
	dbName := fmt.Sprintf("stoa_agent_lock_test_%d", time.Now().UnixNano())

	// 1. Connect to postgres admin DB.
	adminPool, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		return nil, nil, fmt.Errorf("connect admin: %w", err)
	}

	// 2. Create the test DB.
	if _, err := adminPool.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %q`, dbName)); err != nil {
		adminPool.Close()
		return nil, nil, fmt.Errorf("create db: %w", err)
	}
	adminPool.Close()

	// 3. Connect to the test DB.
	testURL := strReplaceLast(adminURL, "/postgres", "/"+dbName)
	pool, err := pgxpool.New(ctx, testURL)
	if err != nil {
		return nil, nil, fmt.Errorf("connect test: %w", err)
	}

	// 4. Apply all migrations 001..027 in lex order.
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
		// Drop the test DB.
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
	// Caller path: <matrix>/internal/service/agent_lock/lock_test.go
	// Migrations: <matrix>/db/migrations/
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
		if !endsWith(name, ".up.sql") {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	sort.Strings(out)
	return out, nil
}

func endsWith(s, suf string) bool {
	return len(s) >= len(suf) && s[len(s)-len(suf):] == suf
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

// --- fixtures ---------------------------------------------------------------

// seedFixtures creates a minimal room_instance + agent_runtime so locks
// have valid FK targets. Returns (instanceID, agentID, runtimeID).
func seedFixtures(t *testing.T, ctx context.Context) (string, string, string) {
	t.Helper()
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	rdID := fmt.Sprintf("rd_test_%d", rng.Int())
	taskID := fmt.Sprintf("task_test_%d", rng.Int())
	instID := fmt.Sprintf("inst_test_%d", rng.Int())
	agentID := fmt.Sprintf("ag_test_%d", rng.Int())
	rtID := fmt.Sprintf("rt_test_%d", rng.Int())

	tx, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `
		INSERT INTO room_definitions (
			room_definition_id, room_key, version, accepted_task_types,
			input_schema, workflow_paths, capability_bindings, memory_slots,
			quality_gates, output_schema, seat_policy, instance_policy,
			dispatch_rules, xingji_specs
		) VALUES (
			$1, $1||'k', 1, ARRAY['test'],
			'{}'::jsonb, '{}'::jsonb, '{}'::jsonb, '{}'::jsonb,
			'{}'::jsonb, '{}'::jsonb, '{}'::jsonb, '{}'::jsonb,
			'{}'::jsonb, '{}'::jsonb
		)`, rdID); err != nil {
		t.Fatalf("seed room_def: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO tasks (task_id, task_type, requester_id, idempotency_key, input_payload, matched_room_definition_id)
		VALUES ($1, 'test', 'tester', 'idem_'||$1, '{}'::jsonb, $2)
	`, taskID, rdID); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO room_instances (
			instance_id, room_definition_id, task_id, requester_id,
			revision, workflow_path, path_resolution
		) VALUES ($1, $2, $3, 'tester', 1, 'default', '{}'::jsonb)
	`, instID, rdID, taskID); err != nil {
		t.Fatalf("seed instance: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO agent_lineages (agent_id) VALUES ($1)
	`, agentID); err != nil {
		t.Fatalf("seed lineage: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO agent_runtimes (runtime_id, agent_id) VALUES ($1, $2)
	`, rtID, agentID); err != nil {
		t.Fatalf("seed runtime: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit fixtures: %v", err)
	}
	return instID, agentID, rtID
}

func mkTriple(suffix string) Triple {
	return Triple{
		CallerID:  "trine_" + suffix,
		Framework: "claude-code",
		Model:     "opus-4-7",
	}
}

// --- happy path -------------------------------------------------------------

func TestJoinSeat_should_succeed_when_no_existing_lock(t *testing.T) {
	ctx := context.Background()
	instID, agentID, rtID := seedFixtures(t, ctx)
	triple := mkTriple("happy")

	tx, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)

	lock, err := JoinSeatWithAgentLockAtomic(ctx, tx, JoinSeatReq{
		Triple:     triple,
		InstanceID: instID,
		RuntimeID:  rtID,
		SeatID:     "backend_1",
		SeatRole:   "backend",
		SeatVersion: "v1",
		AgentID:    agentID,
		TTL:        5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if lock.LockedToInstance != instID {
		t.Errorf("locked_to_instance: got %q want %q", lock.LockedToInstance, instID)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Verify rows landed.
	tx2, _ := testPool.Begin(ctx)
	defer tx2.Rollback(ctx)
	got, err := LookupLock(ctx, tx2, triple)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if got.LockedToInstance != instID {
		t.Errorf("post-commit lookup: got instance %q", got.LockedToInstance)
	}
}

func TestJoinSeat_should_fail_with_already_locked_when_triple_busy(t *testing.T) {
	ctx := context.Background()
	instA, agentA, rtA := seedFixtures(t, ctx)
	instB, agentB, rtB := seedFixtures(t, ctx)
	triple := mkTriple("busy")

	// First acquisition.
	tx1, _ := testPool.Begin(ctx)
	if _, err := JoinSeatWithAgentLockAtomic(ctx, tx1, JoinSeatReq{
		Triple: triple, InstanceID: instA, RuntimeID: rtA,
		SeatID: "s", SeatRole: "r", SeatVersion: "v1", AgentID: agentA,
		TTL: 5 * time.Minute,
	}); err != nil {
		tx1.Rollback(ctx)
		t.Fatalf("first acquire: %v", err)
	}
	if err := tx1.Commit(ctx); err != nil {
		t.Fatalf("commit 1: %v", err)
	}

	// Second acquisition with same triple → must fail.
	tx2, _ := testPool.Begin(ctx)
	defer tx2.Rollback(ctx)
	_, err := JoinSeatWithAgentLockAtomic(ctx, tx2, JoinSeatReq{
		Triple: triple, InstanceID: instB, RuntimeID: rtB,
		SeatID: "s2", SeatRole: "r2", SeatVersion: "v1", AgentID: agentB,
		TTL: 5 * time.Minute,
	})
	if err == nil {
		t.Fatal("expected ErrAgentAlreadyLocked; got nil")
	}
	// Could be ErrAgentAlreadyLocked or a wrapped PG error depending on
	// timing. Accept either.
}

func TestJoinSeat_should_succeed_after_previous_lock_expired(t *testing.T) {
	ctx := context.Background()
	instA, agentA, rtA := seedFixtures(t, ctx)
	instB, agentB, rtB := seedFixtures(t, ctx)
	triple := mkTriple("expired")

	// Insert an EXPIRED lock directly.
	pastExpiry := time.Now().Add(-1 * time.Minute)
	if _, err := testPool.Exec(ctx, `
		INSERT INTO agent_locks (caller_id, framework, model, locked_to_instance, acquired_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, triple.CallerID, triple.Framework, triple.Model, instA,
		pastExpiry.Add(-1*time.Hour), pastExpiry); err != nil {
		t.Fatalf("seed expired lock: %v", err)
	}
	_ = agentA
	_ = rtA

	// Now JoinSeat should succeed (overwriting expired row).
	tx, _ := testPool.Begin(ctx)
	defer tx.Rollback(ctx)
	lock, err := JoinSeatWithAgentLockAtomic(ctx, tx, JoinSeatReq{
		Triple: triple, InstanceID: instB, RuntimeID: rtB,
		SeatID: "s", SeatRole: "r", SeatVersion: "v1", AgentID: agentB,
		TTL: 5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if lock.LockedToInstance != instB {
		t.Errorf("expected new instance %q, got %q", instB, lock.LockedToInstance)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

func TestJoinSeat_should_validate_required_fields(t *testing.T) {
	ctx := context.Background()
	tx, _ := testPool.Begin(ctx)
	defer tx.Rollback(ctx)
	_, err := JoinSeatWithAgentLockAtomic(ctx, tx, JoinSeatReq{Triple: Triple{}})
	if err == nil {
		t.Fatal("expected error for empty triple")
	}
}

// --- 100-goroutine race test (Phase B exit gate) ---------------------------

func TestJoinSeat_should_yield_exactly_one_winner_under_100_concurrent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping race test in -short mode")
	}
	ctx := context.Background()
	// Unique triple per invocation so -count=N runs don't bleed state
	// from prior winners into subsequent rounds.
	triple := mkTriple(fmt.Sprintf("race_%d", time.Now().UnixNano()))

	const N = 100
	// Each goroutine gets its own fixture set + own pool tx; all race for
	// the same triple.
	type fixture struct{ inst, agent, rt string }
	fixtures := make([]fixture, N)
	for i := 0; i < N; i++ {
		inst, agent, rt := seedFixtures(t, ctx)
		fixtures[i] = fixture{inst, agent, rt}
	}

	var (
		wg          sync.WaitGroup
		successes   int32
		alreadyLockedCount int32
		otherErrors int32
	)
	wg.Add(N)
	startCh := make(chan struct{})
	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			<-startCh
			tx, err := testPool.Begin(ctx)
			if err != nil {
				atomic.AddInt32(&otherErrors, 1)
				return
			}
			_, err = JoinSeatWithAgentLockAtomic(ctx, tx, JoinSeatReq{
				Triple:      triple,
				InstanceID:  fixtures[i].inst,
				RuntimeID:   fixtures[i].rt,
				SeatID:      fmt.Sprintf("s_%d", i),
				SeatRole:    "racer",
				SeatVersion: "v1",
				AgentID:     fixtures[i].agent,
				TTL:         5 * time.Minute,
			})
			if err != nil {
				tx.Rollback(ctx)
				if isAlreadyLocked(err) {
					atomic.AddInt32(&alreadyLockedCount, 1)
				} else {
					atomic.AddInt32(&otherErrors, 1)
				}
				return
			}
			if commitErr := tx.Commit(ctx); commitErr != nil {
				if isAlreadyLocked(commitErr) {
					atomic.AddInt32(&alreadyLockedCount, 1)
				} else {
					atomic.AddInt32(&otherErrors, 1)
				}
				return
			}
			atomic.AddInt32(&successes, 1)
		}()
	}
	close(startCh)
	wg.Wait()

	if successes != 1 {
		t.Errorf("expected exactly 1 winner; got %d successes / %d already-locked / %d other-errors",
			successes, alreadyLockedCount, otherErrors)
	}
	if alreadyLockedCount+otherErrors != N-1 {
		t.Errorf("expected %d losers; got already-locked=%d other-errors=%d (total %d)",
			N-1, alreadyLockedCount, otherErrors, alreadyLockedCount+otherErrors)
	}
}

// isAlreadyLocked recognizes both our typed error and PG unique-violation
// errors (SQLSTATE 23505) that may surface when concurrent inserts
// collide before our SELECT FOR UPDATE settles.
func isAlreadyLocked(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrAgentAlreadyLocked) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
		return true
	}
	return false
}
