package variance

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"
)

// --- fake store ------------------------------------------------------------

type fakeStore struct {
	mu             sync.Mutex
	events         []MetricsEvent
	patches        []patchCall
	markedMaterial [][]string
	failAppend     bool
	failPatch      bool
}

type patchCall struct {
	RoomID string
	PathID string
	Patch  AutoMetricsPatch
	At     time.Time
}

func (f *fakeStore) Append(_ context.Context, ev MetricsEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failAppend {
		return errors.New("append forced failure")
	}
	f.events = append(f.events, ev)
	return nil
}

func (f *fakeStore) PatchAutoMetrics(_ context.Context, roomID, pathID string, patch AutoMetricsPatch, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failPatch {
		return errors.New("patch forced failure")
	}
	f.patches = append(f.patches, patchCall{roomID, pathID, patch, at})
	return nil
}

// MaterializeBatch locks + applies + marks atomically (simulated via mu).
// Mirrors the pg store contract: if apply returns error, nothing is patched
// and nothing is marked.
func (f *fakeStore) MaterializeBatch(
	_ context.Context,
	limit int,
	at time.Time,
	apply func([]MetricsEvent) (map[PathKey]AutoMetricsPatch, error),
) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failPatch {
		// Simulate store-level failure (used by existing test case).
		return 0, errors.New("materialize forced failure")
	}
	pending := make([]MetricsEvent, 0, len(f.events))
	ids := make([]string, 0, len(f.events))
	for _, ev := range f.events {
		if ev.MaterializedAt == nil {
			pending = append(pending, ev)
			ids = append(ids, ev.EventID)
			if len(pending) >= limit {
				break
			}
		}
	}
	if len(pending) == 0 {
		return 0, nil
	}
	patches, err := apply(pending)
	if err != nil {
		return 0, err
	}
	for k, p := range patches {
		f.patches = append(f.patches, patchCall{k.RoomID, k.PathID, p, at})
	}
	for i := range f.events {
		for _, id := range ids {
			if f.events[i].EventID == id {
				t := at
				f.events[i].MaterializedAt = &t
			}
		}
	}
	f.markedMaterial = append(f.markedMaterial, ids)
	return len(pending), nil
}

// --- helpers ---------------------------------------------------------------

func newFixedAggregator(t *testing.T, eventsBacked bool) (*Aggregator, *fakeStore) {
	t.Helper()
	store := &fakeStore{}
	counter := 0
	gen := func() string {
		counter++
		return "evt-fixed-" + strconv.Itoa(counter)
	}
	clock := func() time.Time { return time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC) }
	return NewAggregator(store, Options{
		EventsBacked: eventsBacked,
		IDGen:        gen,
		Clock:        clock,
	}), store
}

// --- Direct-patch path (flag off) -----------------------------------------

func TestRecordWorkflowRun_DirectPatchSuccess(t *testing.T) {
	agg, store := newFixedAggregator(t, false)

	err := agg.RecordWorkflowRun(context.Background(), RunOutcome{
		RoomDefinitionID: "room-x",
		PathID:           "pid-1",
		Success:          true,
		DurationMS:       420,
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if len(store.events) != 0 {
		t.Errorf("direct-patch mode should not append events, got %d", len(store.events))
	}
	if len(store.patches) != 1 {
		t.Fatalf("expected 1 patch, got %d", len(store.patches))
	}
	p := store.patches[0].Patch
	if p.RunsDelta != 1 || p.SuccessDelta != 1 {
		t.Errorf("patch = %+v, want runs=1 success=1", p)
	}
	if len(p.DurationSamples) != 1 || p.DurationSamples[0] != 420 {
		t.Errorf("duration samples = %v, want [420]", p.DurationSamples)
	}
}

func TestRecordWorkflowRun_DirectPatchFailureAttribution(t *testing.T) {
	cases := []struct {
		name string
		kind FailureKind
		want AutoMetricsPatch
	}{
		{"design", FailureDesign, AutoMetricsPatch{RunsDelta: 1, DesignFailDelta: 1}},
		{"external", FailureExternal, AutoMetricsPatch{RunsDelta: 1, ExternalFailDelta: 1}},
		{"unknown", FailureUnknown, AutoMetricsPatch{RunsDelta: 1, UnknownFailDelta: 1}},
		{"empty-defaults-unknown", "", AutoMetricsPatch{RunsDelta: 1, UnknownFailDelta: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			agg, store := newFixedAggregator(t, false)
			err := agg.RecordWorkflowRun(context.Background(), RunOutcome{
				RoomDefinitionID: "room-x",
				PathID:           "pid-1",
				Success:          false,
				FailureKind:      tc.kind,
			})
			if err != nil {
				t.Fatalf("record: %v", err)
			}
			got := store.patches[0].Patch
			if got.RunsDelta != tc.want.RunsDelta ||
				got.DesignFailDelta != tc.want.DesignFailDelta ||
				got.ExternalFailDelta != tc.want.ExternalFailDelta ||
				got.UnknownFailDelta != tc.want.UnknownFailDelta {
				t.Errorf("attribution mismatch: got %+v want %+v", got, tc.want)
			}
		})
	}
}

func TestRecordWorkflowRun_MissingKeys(t *testing.T) {
	agg, _ := newFixedAggregator(t, false)
	if err := agg.RecordWorkflowRun(context.Background(), RunOutcome{PathID: "p"}); err == nil {
		t.Error("empty room_definition_id should fail")
	}
	if err := agg.RecordWorkflowRun(context.Background(), RunOutcome{RoomDefinitionID: "r"}); err == nil {
		t.Error("empty path_id should fail")
	}
}

// --- Events-backed path (flag on) -----------------------------------------

func TestRecordWorkflowRun_EventsBackedAppends(t *testing.T) {
	agg, store := newFixedAggregator(t, true)
	err := agg.RecordWorkflowRun(context.Background(), RunOutcome{
		RoomDefinitionID: "room-x",
		PathID:           "pid-1",
		Success:          true,
		DurationMS:       300,
		TaskID:           "task-abc",
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if len(store.patches) != 0 {
		t.Errorf("events-backed mode should not patch immediately, got %d", len(store.patches))
	}
	if len(store.events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(store.events))
	}
	ev := store.events[0]
	if ev.EventType != "workflow_run_ended" {
		t.Errorf("event_type = %q", ev.EventType)
	}
	var p outcomePayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		t.Fatalf("payload unmarshal: %v", err)
	}
	if !p.Success || p.DurationMS != 300 || p.TaskID != "task-abc" {
		t.Errorf("payload = %+v", p)
	}
}

func TestRecordWorkflowRun_EventsBackedAppendFailure(t *testing.T) {
	agg, store := newFixedAggregator(t, true)
	store.failAppend = true
	err := agg.RecordWorkflowRun(context.Background(), RunOutcome{
		RoomDefinitionID: "room-x",
		PathID:           "pid-1",
		Success:          true,
	})
	if err == nil {
		t.Error("expected append error to bubble up")
	}
}

// --- MaterializePending ---------------------------------------------------

func TestMaterializePending_NoopWhenFlagOff(t *testing.T) {
	agg, store := newFixedAggregator(t, false)
	// Inject events that shouldn't be touched.
	store.events = []MetricsEvent{{EventID: "e1"}}
	n, g, err := agg.MaterializePending(context.Background())
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if n != 0 || g != 0 {
		t.Errorf("expected no-op, got n=%d g=%d", n, g)
	}
}

func TestMaterializePending_GroupsByRoomPath(t *testing.T) {
	agg, store := newFixedAggregator(t, true)
	ctx := context.Background()

	// 3 runs on room-a/path-1 (2 success, 1 design fail),
	// 2 runs on room-a/path-2 (1 success, 1 external fail),
	// 1 run  on room-b/path-1 (success).
	cases := []RunOutcome{
		{RoomDefinitionID: "room-a", PathID: "path-1", Success: true, DurationMS: 100},
		{RoomDefinitionID: "room-a", PathID: "path-1", Success: true, DurationMS: 200},
		{RoomDefinitionID: "room-a", PathID: "path-1", Success: false, FailureKind: FailureDesign},
		{RoomDefinitionID: "room-a", PathID: "path-2", Success: true, DurationMS: 400},
		{RoomDefinitionID: "room-a", PathID: "path-2", Success: false, FailureKind: FailureExternal},
		{RoomDefinitionID: "room-b", PathID: "path-1", Success: true, DurationMS: 50},
	}
	for _, c := range cases {
		if err := agg.RecordWorkflowRun(ctx, c); err != nil {
			t.Fatalf("record %+v: %v", c, err)
		}
	}
	if len(store.events) != 6 {
		t.Fatalf("expected 6 appended events, got %d", len(store.events))
	}

	processed, groups, err := agg.MaterializePending(ctx)
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if processed != 6 {
		t.Errorf("processed = %d, want 6", processed)
	}
	if groups != 3 {
		t.Errorf("groups = %d, want 3", groups)
	}
	if len(store.patches) != 3 {
		t.Fatalf("expected 3 patch calls, got %d", len(store.patches))
	}

	patchByKey := map[string]AutoMetricsPatch{}
	for _, pc := range store.patches {
		patchByKey[pc.RoomID+"/"+pc.PathID] = pc.Patch
	}
	a1 := patchByKey["room-a/path-1"]
	if a1.RunsDelta != 3 || a1.SuccessDelta != 2 || a1.DesignFailDelta != 1 {
		t.Errorf("room-a/path-1 patch = %+v", a1)
	}
	if len(a1.DurationSamples) != 2 {
		t.Errorf("room-a/path-1 expected 2 duration samples (success only), got %v", a1.DurationSamples)
	}
	a2 := patchByKey["room-a/path-2"]
	if a2.RunsDelta != 2 || a2.SuccessDelta != 1 || a2.ExternalFailDelta != 1 {
		t.Errorf("room-a/path-2 patch = %+v", a2)
	}
	b1 := patchByKey["room-b/path-1"]
	if b1.RunsDelta != 1 || b1.SuccessDelta != 1 {
		t.Errorf("room-b/path-1 patch = %+v", b1)
	}

	// All events must now be marked materialized.
	for _, ev := range store.events {
		if ev.MaterializedAt == nil {
			t.Errorf("event %q still pending", ev.EventID)
		}
	}

	// Second materialize is a no-op.
	p2, g2, _ := agg.MaterializePending(ctx)
	if p2 != 0 || g2 != 0 {
		t.Errorf("second run should be no-op, got p=%d g=%d", p2, g2)
	}
}

func TestMaterializePending_PoisonedPayloadSkipsAttributionButAdvances(t *testing.T) {
	agg, store := newFixedAggregator(t, true)
	ctx := context.Background()
	if err := agg.RecordWorkflowRun(ctx, RunOutcome{
		RoomDefinitionID: "room-a", PathID: "p", Success: true,
	}); err != nil {
		t.Fatal(err)
	}
	// Inject a poisoned event directly.
	store.mu.Lock()
	store.events = append(store.events, MetricsEvent{
		EventID:          "evt-bad",
		RoomDefinitionID: "room-a",
		PathID:           "p",
		EventType:        "workflow_run_ended",
		Payload:          []byte("{not-json"),
	})
	store.mu.Unlock()

	processed, _, err := agg.MaterializePending(ctx)
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if processed != 2 {
		t.Errorf("processed = %d, want 2 (both events consumed)", processed)
	}
	// The patch reflects only the good event (runs=1) — poisoned skipped.
	if store.patches[0].Patch.RunsDelta != 1 {
		t.Errorf("poisoned event should not contribute; got runs=%d", store.patches[0].Patch.RunsDelta)
	}
	// Both events are marked materialized so they don't re-enter the queue.
	for _, ev := range store.events {
		if ev.MaterializedAt == nil {
			t.Errorf("event %q still pending after poisoned run", ev.EventID)
		}
	}
}

func TestMaterializePending_PatchErrorStopsBatch(t *testing.T) {
	agg, store := newFixedAggregator(t, true)
	ctx := context.Background()
	_ = agg.RecordWorkflowRun(ctx, RunOutcome{
		RoomDefinitionID: "room-a", PathID: "p", Success: true,
	})
	store.failPatch = true
	_, _, err := agg.MaterializePending(ctx)
	if err == nil {
		t.Fatal("expected patch failure to surface")
	}
	if len(store.markedMaterial) != 0 {
		t.Error("must not mark materialized when patch failed")
	}
}

// Ensures the store-level atomic contract holds: two sequential batches
// against the same backlog never double-attribute. (Genuine concurrency
// verification requires the pg integration tests; this unit test guards
// against the fake store regressing back to a non-atomic model.)
func TestMaterializePending_BatchIsAtomicMarkAndPatch(t *testing.T) {
	agg, store := newFixedAggregator(t, true)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		_ = agg.RecordWorkflowRun(ctx, RunOutcome{
			RoomDefinitionID: "room-a", PathID: "p", Success: true,
		})
	}
	p1, _, err := agg.MaterializePending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p1 != 3 {
		t.Errorf("first batch processed = %d, want 3", p1)
	}
	if len(store.patches) != 1 || store.patches[0].Patch.RunsDelta != 3 {
		t.Errorf("single patch with runs=3 expected, got %+v", store.patches)
	}
	// Second batch: queue is now empty, no extra patch should happen.
	p2, _, err := agg.MaterializePending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p2 != 0 || len(store.patches) != 1 {
		t.Errorf("second batch should be no-op; got processed=%d patches=%d",
			p2, len(store.patches))
	}
}

// --- Sanity --------------------------------------------------------------

func TestNewAggregator_NilStorePanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic on nil store")
		}
	}()
	NewAggregator(nil, Options{})
}

func TestNewAggregator_DefaultsApplied(t *testing.T) {
	store := &fakeStore{}
	agg := NewAggregator(store, Options{})
	if agg.maxBatch != 500 {
		t.Errorf("default maxBatch = %d, want 500", agg.maxBatch)
	}
	if agg.idGen == nil || agg.clock == nil {
		t.Error("default idGen/clock not wired")
	}
	id := agg.idGen()
	if len(id) < 12 {
		t.Errorf("default id looks too short: %q", id)
	}
}
