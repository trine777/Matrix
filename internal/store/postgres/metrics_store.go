// Package pgstore: MetricsEventsStore implements variance.AggregatorStore.
// Backs the F1 A2 auto_metrics pipeline.
package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/windborneos/matrix/internal/service/variance"
)

// MetricsEventsStore fulfils variance.AggregatorStore against Postgres.
type MetricsEventsStore struct {
	pool *pgxpool.Pool
}

func NewMetricsEventsStore(pool *pgxpool.Pool) *MetricsEventsStore {
	return &MetricsEventsStore{pool: pool}
}

// Append inserts a row into metrics_events.
func (s *MetricsEventsStore) Append(ctx context.Context, ev variance.MetricsEvent) error {
	payload := ev.Payload
	if payload == nil {
		payload = []byte("{}")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO metrics_events
			(event_id, room_definition_id, path_id, event_type, payload, emitted_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6)
	`, ev.EventID, ev.RoomDefinitionID, ev.PathID, ev.EventType, payload, ev.EmittedAt)
	if err != nil {
		return fmt.Errorf("append metrics_event: %w", err)
	}
	return nil
}

// MaterializeBatch is the atomic materialization cycle.
//
// A single transaction spans:
//   1. SELECT FOR UPDATE SKIP LOCKED of up to `limit` pending events
//   2. Invocation of `apply` to group them into per-(room,path) patches
//   3. In-tx JSONB patch of each (room, path)'s auto_metrics (advisory lock
//      on room_id serializes against concurrent direct-patch writers)
//   4. UPDATE metrics_events SET materialized_at for all selected event_ids
//
// Holding the SELECT lock for the whole tx prevents another materializer
// from re-reading the same pending rows — the original bug Codex surfaced
// where the lock was released at statement end in autocommit mode.
func (s *MetricsEventsStore) MaterializeBatch(
	ctx context.Context,
	limit int,
	at time.Time,
	apply func(events []variance.MetricsEvent) (map[variance.PathKey]variance.AutoMetricsPatch, error),
) (int, error) {
	if limit <= 0 {
		limit = 500
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin materialize tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT event_id, room_definition_id, path_id, event_type, payload, emitted_at, materialized_at
		FROM metrics_events
		WHERE materialized_at IS NULL
		ORDER BY emitted_at ASC
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`, limit)
	if err != nil {
		return 0, fmt.Errorf("list pending metrics_events: %w", err)
	}

	var pending []variance.MetricsEvent
	ids := make([]string, 0, limit)
	for rows.Next() {
		var ev variance.MetricsEvent
		var payload []byte
		var materializedAt *time.Time
		if err := rows.Scan(
			&ev.EventID, &ev.RoomDefinitionID, &ev.PathID,
			&ev.EventType, &payload, &ev.EmittedAt, &materializedAt,
		); err != nil {
			rows.Close()
			return 0, err
		}
		ev.Payload = payload
		ev.MaterializedAt = materializedAt
		pending = append(pending, ev)
		ids = append(ids, ev.EventID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(pending) == 0 {
		return 0, tx.Commit(ctx)
	}

	patches, err := apply(pending)
	if err != nil {
		return 0, err
	}

	for key, patch := range patches {
		if err := patchAutoMetricsInTx(ctx, tx, key.RoomID, key.PathID, patch, at); err != nil {
			return 0, fmt.Errorf("patch auto_metrics for %s/%s: %w", key.RoomID, key.PathID, err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE metrics_events
		SET materialized_at = $2
		WHERE event_id = ANY($1::text[])
	`, ids, at); err != nil {
		return 0, fmt.Errorf("mark materialized: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit materialize tx: %w", err)
	}
	return len(pending), nil
}

// PatchAutoMetrics applies deltas to the matching workflow_paths entry
// in its own transaction — used by the direct-patch (non-events-backed)
// code path where each finish_node triggers one write.
func (s *MetricsEventsStore) PatchAutoMetrics(
	ctx context.Context,
	roomDefID, pathID string,
	patch variance.AutoMetricsPatch,
	at time.Time,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin patch tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := patchAutoMetricsInTx(ctx, tx, roomDefID, pathID, patch, at); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// patchAutoMetricsInTx is the shared in-transaction patcher. Callable from
// both PatchAutoMetrics (direct-patch tx) and MaterializeBatch (shared tx).
// Holds pg_advisory_xact_lock(fnv32(room_id)) to serialize writers on the
// same room. Single-lock-per-tx == no deadlock risk.
func patchAutoMetricsInTx(
	ctx context.Context,
	tx pgx.Tx,
	roomDefID, pathID string,
	patch variance.AutoMetricsPatch,
	at time.Time,
) error {
	lockKey := int64(stableHash32(roomDefID))
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey); err != nil {
		return fmt.Errorf("advisory lock: %w", err)
	}

	var raw []byte
	err := tx.QueryRow(ctx, `
		SELECT workflow_paths::text::bytea
		FROM room_definitions
		WHERE room_definition_id = $1
	`, roomDefID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("room %q not found", roomDefID)
	}
	if err != nil {
		return fmt.Errorf("load workflow_paths: %w", err)
	}

	var paths []map[string]interface{}
	if len(raw) == 0 {
		paths = []map[string]interface{}{}
	} else if err := json.Unmarshal(raw, &paths); err != nil {
		return fmt.Errorf("parse workflow_paths: %w", err)
	}

	idx := -1
	for i, entry := range paths {
		if pid, _ := entry["path_id"].(string); pid == pathID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("path_id %q not found in room %q", pathID, roomDefID)
	}

	entry := paths[idx]
	auto, _ := entry["auto_metrics"].(map[string]interface{})
	if auto == nil {
		auto = map[string]interface{}{}
	}
	mergeNumeric(auto, "runs_total", patch.RunsDelta)
	mergeNumeric(auto, "success_count", patch.SuccessDelta)
	mergeNumeric(auto, "design_failure_count", patch.DesignFailDelta)
	mergeNumeric(auto, "external_failure_count", patch.ExternalFailDelta)
	mergeNumeric(auto, "unknown_failure_count", patch.UnknownFailDelta)

	if len(patch.DurationSamples) > 0 {
		const maxSamples = 500
		samples, _ := auto["duration_ms_samples"].([]interface{})
		for _, v := range patch.DurationSamples {
			samples = append(samples, v)
		}
		if len(samples) > maxSamples {
			samples = samples[len(samples)-maxSamples:]
		}
		auto["duration_ms_samples"] = samples
	}
	auto["materialized_at"] = at.UTC().Format(time.RFC3339)

	entry["auto_metrics"] = auto
	paths[idx] = entry

	updated, err := json.Marshal(paths)
	if err != nil {
		return fmt.Errorf("marshal workflow_paths: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE room_definitions
		SET workflow_paths = $2::jsonb
		WHERE room_definition_id = $1
	`, roomDefID, updated); err != nil {
		return fmt.Errorf("write workflow_paths: %w", err)
	}
	return nil
}

func mergeNumeric(m map[string]interface{}, key string, delta int) {
	if delta == 0 {
		return
	}
	current := int64(0)
	switch v := m[key].(type) {
	case float64:
		current = int64(v)
	case int:
		current = int64(v)
	case int64:
		current = v
	case json.Number:
		if n, err := v.Int64(); err == nil {
			current = n
		}
	}
	m[key] = current + int64(delta)
}

// stableHash32 is the advisory-lock key. FNV-32 keeps the key small and
// deterministic across sessions without pulling in a crypto dep.
func stableHash32(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}
