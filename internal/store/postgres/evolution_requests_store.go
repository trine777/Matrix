package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/windborneos/matrix/internal/service/variance"
)

// EvolutionRequestStore implements variance.EvolutionRequestStore.
// Rollback: drop migration 020 (down.sql) to remove the table — service
// callers gracefully 501 when the store isn't wired in cmd/.
type EvolutionRequestStore struct {
	pool *pgxpool.Pool
}

func NewEvolutionRequestStore(pool *pgxpool.Pool) *EvolutionRequestStore {
	return &EvolutionRequestStore{pool: pool}
}

// UpsertOpen is the chooser's idempotent write. Partial unique index
// (room_definition_id, gap_hash) WHERE status='open' guarantees at most
// one open row per gap; repeated calls update seen_count + last_seen_at +
// append to source_task_ids (rolling cap).
//
// Race-safety: SELECT FOR UPDATE alone can't lock a row that doesn't yet
// exist. Without an extra guard, two concurrent ingests for the same
// (room, gap_hash) both miss the select and both try to INSERT; the
// partial unique index then rejects the loser with a unique_violation.
// We take pg_advisory_xact_lock on hash(room_id || '|' || gap_hash)
// before the select so only one writer is in the critical section per
// (room, gap). Two-arg form keeps the lock space cheap (two int32s).
func (s *EvolutionRequestStore) UpsertOpen(
	ctx context.Context,
	in variance.UpsertEvolutionRequestInput,
	now time.Time,
) (*variance.EvolutionRequest, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin upsert tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize concurrent ingests of the same (room, gap_hash).
	// pg_advisory_xact_lock(int4, int4) uses 2 x 32-bit keys; the pair
	// (room_hash, gap_hash) gives good separation across distinct gaps
	// without globally serializing all ER writes.
	roomKey := int32(stableHash32(in.RoomDefinitionID))
	gapKey := int32(stableHash32(in.GapHash))
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1, $2)`, roomKey, gapKey); err != nil {
		return nil, fmt.Errorf("advisory lock: %w", err)
	}

	// Try to find an existing open row.
	row := tx.QueryRow(ctx, `
		SELECT request_id, source_task_ids::text::bytea, seen_count
		FROM evolution_requests
		WHERE room_definition_id = $1 AND gap_hash = $2 AND status = 'open'
		FOR UPDATE
	`, in.RoomDefinitionID, in.GapHash)

	var existingID string
	var rawIDs []byte
	var seen int
	err = row.Scan(&existingID, &rawIDs, &seen)

	if errors.Is(err, pgx.ErrNoRows) {
		newID := in.IDGenerator()
		sources := variance.AppendSourceTaskID(nil, in.SourceTaskID)
		sourcesJSON, _ := json.Marshal(sources)
		_, err = tx.Exec(ctx, `
			INSERT INTO evolution_requests (
				request_id, room_definition_id, gap_hash, gap_description,
				closest_path_id, recommended_kind, meta_worker_reasoning,
				status, source_task_ids, seen_count,
				first_seen_at, last_seen_at, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, 'open', $8::jsonb, 1, $9, $9, $9)
		`, newID, in.RoomDefinitionID, in.GapHash, in.GapDescription,
			in.ClosestPathID, in.RecommendedKind, in.MetaWorkerReasoning,
			sourcesJSON, now)
		if err != nil {
			return nil, fmt.Errorf("insert evolution_request: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return s.Get(ctx, newID)
	}
	if err != nil {
		return nil, fmt.Errorf("lookup open evolution_request: %w", err)
	}

	// Merge into existing open row.
	var ids []string
	if len(rawIDs) > 0 {
		_ = json.Unmarshal(rawIDs, &ids)
	}
	ids = variance.AppendSourceTaskID(ids, in.SourceTaskID)
	idsJSON, _ := json.Marshal(ids)

	_, err = tx.Exec(ctx, `
		UPDATE evolution_requests
		SET seen_count      = seen_count + 1,
		    last_seen_at    = $2,
		    source_task_ids = $3::jsonb
		WHERE request_id = $1
	`, existingID, now, idsJSON)
	if err != nil {
		return nil, fmt.Errorf("merge evolution_request: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.Get(ctx, existingID)
}

const evolutionRequestCols = `
	request_id, room_definition_id, gap_hash,
	COALESCE(gap_description, ''), COALESCE(closest_path_id, ''),
	COALESCE(recommended_kind, ''), COALESCE(meta_worker_reasoning, ''),
	status, source_task_ids::text::bytea, seen_count,
	first_seen_at, last_seen_at,
	COALESCE(resolved_by, ''), resolved_at,
	COALESCE(resolution_note, ''), COALESCE(rejection_reason, ''),
	created_at
`

func (s *EvolutionRequestStore) List(
	ctx context.Context,
	filter variance.EvolutionRequestFilter,
) ([]variance.EvolutionRequest, error) {
	q := `SELECT ` + evolutionRequestCols + `
		FROM evolution_requests WHERE 1=1`
	args := []interface{}{}
	if filter.RoomDefinitionID != "" {
		args = append(args, filter.RoomDefinitionID)
		q += fmt.Sprintf(" AND room_definition_id = $%d", len(args))
	}
	if filter.Status != "" {
		args = append(args, filter.Status)
		q += fmt.Sprintf(" AND status = $%d", len(args))
	}
	q += " ORDER BY last_seen_at DESC"
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	args = append(args, limit)
	q += fmt.Sprintf(" LIMIT $%d", len(args))

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list evolution_requests: %w", err)
	}
	defer rows.Close()

	var out []variance.EvolutionRequest
	for rows.Next() {
		r, err := scanEvolutionRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *EvolutionRequestStore) Get(ctx context.Context, requestID string) (*variance.EvolutionRequest, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+evolutionRequestCols+`
		FROM evolution_requests WHERE request_id = $1
	`, requestID)
	r, err := scanEvolutionRequest(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *EvolutionRequestStore) Resolve(ctx context.Context, requestID, by, note string, at time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE evolution_requests
		SET status = 'resolved', resolved_by = $2, resolved_at = $3, resolution_note = $4
		WHERE request_id = $1 AND status = 'open'
	`, requestID, by, at, note)
	if err != nil {
		return fmt.Errorf("resolve: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("request %q not found or not open", requestID)
	}
	return nil
}

func (s *EvolutionRequestStore) Reject(ctx context.Context, requestID, by, reason string, at time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE evolution_requests
		SET status = 'rejected', resolved_by = $2, resolved_at = $3, rejection_reason = $4
		WHERE request_id = $1 AND status = 'open'
	`, requestID, by, at, reason)
	if err != nil {
		return fmt.Errorf("reject: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("request %q not found or not open", requestID)
	}
	return nil
}

// rowScanner abstracts pgx.Row / pgx.Rows so scanEvolutionRequest can be
// called from both single-row and iteration contexts.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanEvolutionRequest(r rowScanner) (*variance.EvolutionRequest, error) {
	var rec variance.EvolutionRequest
	var sourceRaw []byte
	var resolvedAt *time.Time
	if err := r.Scan(
		&rec.RequestID, &rec.RoomDefinitionID, &rec.GapHash,
		&rec.GapDescription, &rec.ClosestPathID,
		&rec.RecommendedKind, &rec.MetaWorkerReasoning,
		&rec.Status, &sourceRaw, &rec.SeenCount,
		&rec.FirstSeenAt, &rec.LastSeenAt,
		&rec.ResolvedBy, &resolvedAt,
		&rec.ResolutionNote, &rec.RejectionReason,
		&rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	if len(sourceRaw) > 0 {
		_ = json.Unmarshal(sourceRaw, &rec.SourceTaskIDs)
	}
	if rec.SourceTaskIDs == nil {
		rec.SourceTaskIDs = []string{}
	}
	rec.ResolvedAt = resolvedAt
	return &rec, nil
}
