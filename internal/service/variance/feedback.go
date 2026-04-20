package variance

import (
	"context"
	"errors"
	"time"
)

// FeedbackInput is what the feedback HTTP endpoint submits.
// The caller identity is supplied by middleware (D27 triple: caller_id /
// framework / model) and never trusted from the request body.
type FeedbackInput struct {
	RoomDefinitionID string
	PathID           string
	CallerID         string
	Framework        string // optional
	Model            string // optional
	QualityScore     float64
	UsefulnessScore  float64
	Issue            string // optional free-text
	Suggestion       string // optional free-text
}

// FeedbackStore is the persistence seam for A3 feedback ingress.
// Split from AggregatorStore so the A2 path can deploy independently.
type FeedbackStore interface {
	// PatchFeedbackMetrics folds a single caller's feedback into
	// room_definitions.workflow_paths[i].feedback_metrics.
	//
	// Semantics required of the implementation:
	//   - Hold pg_advisory_xact_lock(hashtext(room)) to serialize writers.
	//   - Treat (caller_id, path_id) as unique: second submission from the
	//     same caller overwrites, not appends. sample_count counts distinct
	//     callers, not submissions.
	//   - Aggregates (quality_avg, usefulness_avg) recompute from the
	//     post-update sample set; same with endorsed_by (list of callers).
	PatchFeedbackMetrics(ctx context.Context, roomDefID, pathID string, input FeedbackInput, at time.Time) error
}

// FeedbackService wraps a FeedbackStore with validation + time source.
type FeedbackService struct {
	store FeedbackStore
	clock func() time.Time
}

func NewFeedbackService(store FeedbackStore, clock func() time.Time) *FeedbackService {
	if store == nil {
		panic("variance: feedback service requires non-nil store")
	}
	if clock == nil {
		clock = time.Now
	}
	return &FeedbackService{store: store, clock: clock}
}

// MaxFeedbackTextLen caps each free-text field (issue/suggestion). Anything
// longer is a DoS risk since the value lands verbatim in the feedback_metrics
// JSONB on room_definitions — a handful of oversized submissions could
// balloon the row. 4 KiB per field is generous for human-written context.
const MaxFeedbackTextLen = 4096

// Record validates and persists a feedback submission.
func (s *FeedbackService) Record(ctx context.Context, in FeedbackInput) error {
	if in.RoomDefinitionID == "" {
		return errors.New("variance: feedback RoomDefinitionID required")
	}
	if in.PathID == "" {
		return errors.New("variance: feedback PathID required")
	}
	if in.CallerID == "" {
		return errors.New("variance: feedback CallerID required")
	}
	if err := validateScore("quality_score", in.QualityScore); err != nil {
		return err
	}
	if err := validateScore("usefulness_score", in.UsefulnessScore); err != nil {
		return err
	}
	if err := validateTextLen("issue", in.Issue); err != nil {
		return err
	}
	if err := validateTextLen("suggestion", in.Suggestion); err != nil {
		return err
	}
	return s.store.PatchFeedbackMetrics(ctx, in.RoomDefinitionID, in.PathID, in, s.clock().UTC())
}

func validateScore(field string, v float64) error {
	if v < 0 || v > 1 {
		return errors.New("variance: " + field + " must be between 0 and 1")
	}
	return nil
}

func validateTextLen(field, v string) error {
	if len(v) > MaxFeedbackTextLen {
		return errors.New("variance: " + field + " exceeds max length 4096")
	}
	return nil
}
