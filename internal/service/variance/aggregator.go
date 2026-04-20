// Package variance implements the F1 变律 routing governance layer.
//
// This file is the A2 auto_metrics pipeline:
//   - RecordWorkflowRun ingests a finished workflow_run and attributes
//     success/failure.
//   - MaterializePending rolls up pending metrics_events into the
//     derived JSONB cache on room_definitions.workflow_paths[i].auto_metrics.
//
// The write path is gated by a feature flag (see DecisionA3 in
// bianlu-routing-technical.md v0.3 §13):
//
//   flag OFF → MVP: direct JSONB UPDATE under pg_advisory_xact_lock.
//   flag ON  → events_backed: INSERT into metrics_events, hourly materializer.
//
// Both paths keep auto_metrics readable by the pre-route hook. With the flag
// ON, auto_metrics carries a materialized_at timestamp so the hook can detect
// stale cache.
package variance

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// FailureKind classifies why a workflow run failed, driving whether the
// failure should debit the path's success rate.
//
//   DesignFailure   — the workflow itself produced wrong output or failed
//                     contract shape. Counts against the path.
//   ExternalFailure — upstream dependency broke (MCP grant missing, LLM 5xx,
//                     seat heartbeat timeout). Does not count against the path.
//   UnknownFailure  — origin could not be classified. Conservatively does
//                     not count against the path (so noisy environments
//                     don't poison the LCB).
type FailureKind string

const (
	FailureDesign   FailureKind = "design"
	FailureExternal FailureKind = "external"
	FailureUnknown  FailureKind = "unknown"
)

// RunOutcome carries everything the aggregator needs from a finished
// workflow run. Produced by plugin finish_node / workflow_run_ended paths.
type RunOutcome struct {
	RoomDefinitionID string
	PathID           string
	Success          bool
	DurationMS       int64
	FailureKind      FailureKind // populated when Success == false
	FailureReason    string      // human-readable, stored verbatim in payload
	TaskID           string
	InstanceID       string
}

// AggregatorStore is the persistence seam for the A2 pipeline.
// Kept narrow so unit tests can substitute a fake.
type AggregatorStore interface {
	// Append writes a single metrics_event row (events_backed mode).
	Append(ctx context.Context, ev MetricsEvent) error

	// PatchAutoMetrics applies a merge-patch to
	// room_definitions.workflow_paths[i].auto_metrics for the matching path_id.
	// Implementation must hold pg_advisory_xact_lock(hashtext(room_definition_id))
	// to serialize concurrent writers on the same room. Patch deltas are added
	// to existing numeric counters; materialized_at is set to `at`.
	PatchAutoMetrics(ctx context.Context, roomDefID, pathID string, patch AutoMetricsPatch, at time.Time) error

	// MaterializeBatch runs one materialization cycle atomically.
	//
	// Contract: implementation MUST execute the select + apply + mark-
	// materialized sequence inside a single transaction so the
	// FOR UPDATE SKIP LOCKED row lock covers the whole batch. Otherwise
	// two materializers can both read the same pending events and apply
	// duplicate attribution.
	//
	// The store selects up to limit pending rows, invokes `apply` with
	// those events, and if apply returns a patches map, the store commits
	// the patches (via PatchAutoMetrics equivalent, same tx) plus marks
	// the events materialized with `at`. An apply error rolls back the tx
	// and nothing is patched or marked.
	MaterializeBatch(
		ctx context.Context,
		limit int,
		at time.Time,
		apply func(events []MetricsEvent) (map[PathKey]AutoMetricsPatch, error),
	) (processed int, err error)
}

// PathKey identifies a (room, path) pair during materialization grouping.
type PathKey struct {
	RoomID string
	PathID string
}

// MetricsEvent is a row in metrics_events.
type MetricsEvent struct {
	EventID          string
	RoomDefinitionID string
	PathID           string
	EventType        string
	Payload          []byte // raw JSON
	EmittedAt        time.Time
	MaterializedAt   *time.Time
}

// AutoMetricsPatch carries the delta to apply when materializing a batch
// of events for one (room, path).
type AutoMetricsPatch struct {
	RunsDelta         int
	SuccessDelta      int
	DesignFailDelta   int
	ExternalFailDelta int
	UnknownFailDelta  int
	// DurationSamples allows a downstream rolling-latency reducer to append
	// to the p50/p95 window without the aggregator needing the full history.
	DurationSamples []int64
}

// Aggregator is the A2 service.
type Aggregator struct {
	store         AggregatorStore
	eventsBacked  bool
	idGen         func() string
	clock         func() time.Time
	maxBatch      int
}

// Options configures the aggregator. Exposed so cmd/matrix-api can wire the
// feature flag from config.
type Options struct {
	EventsBacked bool          // false: direct patch; true: events_backed
	MaxBatch     int           // materializer batch size; 0 → default 500
	IDGen        func() string // test override; nil → random hex
	Clock        func() time.Time
}

// NewAggregator constructs an Aggregator. store must not be nil.
func NewAggregator(store AggregatorStore, opts Options) *Aggregator {
	if store == nil {
		panic("variance: aggregator requires non-nil store")
	}
	a := &Aggregator{
		store:        store,
		eventsBacked: opts.EventsBacked,
		maxBatch:     opts.MaxBatch,
	}
	if a.maxBatch <= 0 {
		a.maxBatch = 500
	}
	if opts.IDGen != nil {
		a.idGen = opts.IDGen
	} else {
		a.idGen = defaultEventID
	}
	if opts.Clock != nil {
		a.clock = opts.Clock
	} else {
		a.clock = time.Now
	}
	return a
}

// RecordWorkflowRun is the single ingress point for workflow_run_ended data.
// In events_backed mode it INSERTs a metrics_events row; otherwise it patches
// auto_metrics immediately under advisory lock.
func (a *Aggregator) RecordWorkflowRun(ctx context.Context, out RunOutcome) error {
	if out.RoomDefinitionID == "" || out.PathID == "" {
		return errors.New("variance: RecordWorkflowRun requires RoomDefinitionID and PathID")
	}
	if !out.Success && out.FailureKind == "" {
		// Conservative default: unknown failures don't penalize.
		out.FailureKind = FailureUnknown
	}

	now := a.clock().UTC()
	patch := patchForOutcome(out)

	if !a.eventsBacked {
		return a.store.PatchAutoMetrics(ctx, out.RoomDefinitionID, out.PathID, patch, now)
	}

	payload, err := marshalOutcome(out)
	if err != nil {
		return fmt.Errorf("variance: marshaling outcome payload: %w", err)
	}
	ev := MetricsEvent{
		EventID:          a.idGen(),
		RoomDefinitionID: out.RoomDefinitionID,
		PathID:           out.PathID,
		EventType:        "workflow_run_ended",
		Payload:          payload,
		EmittedAt:        now,
	}
	return a.store.Append(ctx, ev)
}

// MaterializePending drains pending metrics_events in one atomic batch.
// The store's MaterializeBatch holds a single transaction across
// select + patch + mark so FOR UPDATE SKIP LOCKED actually prevents two
// materializers from attributing the same events twice.
//
// Returns (processedEvents, groupsPatched, error). groupsPatched is
// reported via an out-pointer captured from the apply callback because the
// store only knows event counts, not grouping.
func (a *Aggregator) MaterializePending(ctx context.Context) (int, int, error) {
	if !a.eventsBacked {
		return 0, 0, nil
	}
	var groupsSeen int
	processed, err := a.store.MaterializeBatch(ctx, a.maxBatch, a.clock().UTC(),
		func(events []MetricsEvent) (map[PathKey]AutoMetricsPatch, error) {
			patches := a.groupPatches(events)
			groupsSeen = len(patches)
			return patches, nil
		},
	)
	if err != nil {
		return 0, 0, fmt.Errorf("variance: materialize batch: %w", err)
	}
	return processed, groupsSeen, nil
}

// groupPatches collapses a batch of events into per-(room,path) deltas.
// Poisoned payloads are skipped — we still want their event_ids marked
// materialized so the queue drains.
func (a *Aggregator) groupPatches(events []MetricsEvent) map[PathKey]AutoMetricsPatch {
	if len(events) == 0 {
		return nil
	}
	groups := make(map[PathKey]*AutoMetricsPatch, len(events))
	for _, ev := range events {
		k := PathKey{ev.RoomDefinitionID, ev.PathID}
		p, ok := groups[k]
		if !ok {
			p = &AutoMetricsPatch{}
			groups[k] = p
		}
		out, err := unmarshalOutcome(ev.Payload)
		if err != nil {
			continue
		}
		addOutcome(p, out)
	}
	out := make(map[PathKey]AutoMetricsPatch, len(groups))
	for k, p := range groups {
		out[k] = *p
	}
	return out
}

// patchForOutcome converts a single RunOutcome to the equivalent delta.
func patchForOutcome(out RunOutcome) AutoMetricsPatch {
	p := AutoMetricsPatch{RunsDelta: 1}
	if out.DurationMS > 0 {
		p.DurationSamples = []int64{out.DurationMS}
	}
	if out.Success {
		p.SuccessDelta = 1
		return p
	}
	switch out.FailureKind {
	case FailureDesign:
		p.DesignFailDelta = 1
	case FailureExternal:
		p.ExternalFailDelta = 1
	default:
		p.UnknownFailDelta = 1
	}
	return p
}

// addOutcome folds a run into an existing per-group patch during batch
// materialization.
func addOutcome(p *AutoMetricsPatch, out RunOutcome) {
	p.RunsDelta++
	if out.DurationMS > 0 {
		p.DurationSamples = append(p.DurationSamples, out.DurationMS)
	}
	if out.Success {
		p.SuccessDelta++
		return
	}
	switch out.FailureKind {
	case FailureDesign:
		p.DesignFailDelta++
	case FailureExternal:
		p.ExternalFailDelta++
	default:
		p.UnknownFailDelta++
	}
}
