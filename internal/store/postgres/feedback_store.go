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

// FeedbackStore implements variance.FeedbackStore against Postgres.
//
// Rollback: deleting the corresponding HTTP route + this file removes the
// feature. feedback_metrics JSONB is shared with the emitter defaults
// ({} per-path), so old rooms keep their existing shape.
type FeedbackStore struct {
	pool *pgxpool.Pool
}

func NewFeedbackStore(pool *pgxpool.Pool) *FeedbackStore {
	return &FeedbackStore{pool: pool}
}

// feedbackSample is the per-caller entry persisted under
// feedback_metrics.samples[caller_id].
type feedbackSample struct {
	QualityScore    float64   `json:"quality_score"`
	UsefulnessScore float64   `json:"usefulness_score"`
	Issue           string    `json:"issue,omitempty"`
	Suggestion      string    `json:"suggestion,omitempty"`
	Framework       string    `json:"framework,omitempty"`
	Model           string    `json:"model,omitempty"`
	At              time.Time `json:"at"`
}

// PatchFeedbackMetrics folds a FeedbackInput into feedback_metrics.
// Runs inside a transaction with pg_advisory_xact_lock(hashtext(room)).
func (s *FeedbackStore) PatchFeedbackMetrics(
	ctx context.Context,
	roomDefID, pathID string,
	in variance.FeedbackInput,
	at time.Time,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin feedback tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(stableHash32(roomDefID))); err != nil {
		return fmt.Errorf("advisory lock: %w", err)
	}

	var raw []byte
	err = tx.QueryRow(ctx, `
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
	fb, _ := entry["feedback_metrics"].(map[string]interface{})
	if fb == nil {
		fb = map[string]interface{}{}
	}
	samples, _ := fb["samples"].(map[string]interface{})
	if samples == nil {
		samples = map[string]interface{}{}
	}

	// Overwrite per caller: same caller's later submission replaces the prior one.
	sample := feedbackSample{
		QualityScore:    in.QualityScore,
		UsefulnessScore: in.UsefulnessScore,
		Issue:           in.Issue,
		Suggestion:      in.Suggestion,
		Framework:       in.Framework,
		Model:           in.Model,
		At:              at,
	}
	payload, err := json.Marshal(sample)
	if err != nil {
		return fmt.Errorf("marshal sample: %w", err)
	}
	var sampleMap map[string]interface{}
	_ = json.Unmarshal(payload, &sampleMap)
	samples[in.CallerID] = sampleMap

	// Recompute derived aggregates from the full sample set.
	var qualitySum, usefulnessSum float64
	count := 0
	endorsers := make([]string, 0, len(samples))
	for caller, v := range samples {
		sm, ok := v.(map[string]interface{})
		if !ok {
			continue
		}
		qualitySum += floatOrZero(sm["quality_score"])
		usefulnessSum += floatOrZero(sm["usefulness_score"])
		count++
		endorsers = append(endorsers, caller)
	}

	fb["samples"] = samples
	fb["sample_count"] = count
	if count > 0 {
		fb["quality_avg"] = qualitySum / float64(count)
		fb["usefulness_avg"] = usefulnessSum / float64(count)
	}
	fb["endorsed_by"] = toInterfaceSlice(endorsers)
	fb["last_update_at"] = at.UTC().Format(time.RFC3339)

	entry["feedback_metrics"] = fb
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
	return tx.Commit(ctx)
}

func floatOrZero(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return 0
}

func toInterfaceSlice(ss []string) []interface{} {
	out := make([]interface{}, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}
