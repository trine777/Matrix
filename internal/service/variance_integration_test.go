package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/windborneos/matrix/internal/service/variance"
)

// fakeER is a minimal EvolutionRequestStore that records Ingest calls.
type fakeERStore struct {
	ingested []variance.UpsertEvolutionRequestInput
}

func (f *fakeERStore) UpsertOpen(_ context.Context, in variance.UpsertEvolutionRequestInput, now time.Time) (*variance.EvolutionRequest, error) {
	f.ingested = append(f.ingested, in)
	return &variance.EvolutionRequest{
		RequestID:        "req-fake-1",
		RoomDefinitionID: in.RoomDefinitionID,
		GapHash:          in.GapHash,
		Status:           "open",
		SeenCount:        1,
		FirstSeenAt:      now,
		LastSeenAt:       now,
		CreatedAt:        now,
	}, nil
}
func (f *fakeERStore) List(context.Context, variance.EvolutionRequestFilter) ([]variance.EvolutionRequest, error) {
	return nil, nil
}
func (f *fakeERStore) Get(context.Context, string) (*variance.EvolutionRequest, error) {
	return nil, nil
}
func (f *fakeERStore) Resolve(context.Context, string, string, string, time.Time) error { return nil }
func (f *fakeERStore) Reject(context.Context, string, string, string, time.Time) error  { return nil }

type fakeAggStore struct {
	patches int
	appends int
}

func (f *fakeAggStore) Append(context.Context, variance.MetricsEvent) error {
	f.appends++
	return nil
}
func (f *fakeAggStore) PatchAutoMetrics(context.Context, string, string, variance.AutoMetricsPatch, time.Time) error {
	f.patches++
	return nil
}
func (f *fakeAggStore) ListPending(context.Context, int) ([]variance.MetricsEvent, error) {
	return nil, nil
}
func (f *fakeAggStore) MarkMaterialized(context.Context, []string, time.Time) error { return nil }

// --- helpers ---

func roomWithEvolution(fallback string) *RoomDefinition {
	ev := map[string]interface{}{
		"pre_route_enabled":   true,
		"chooser_agent_tier":  "rule",
		"on_request_fallback": fallback,
	}
	dr, _ := json.Marshal(map[string]interface{}{
		"variance": map[string]interface{}{"evolution": ev},
	})
	return &RoomDefinition{
		RoomDefinitionID: "room-x",
		DispatchRules:    dr,
	}
}

func roomLegacy() *RoomDefinition {
	return &RoomDefinition{RoomDefinitionID: "room-legacy"}
}

func twoStrongRefs() []RoomPathRef {
	p1 := 95
	return []RoomPathRef{
		{
			PathID: "p-etl", WorkflowTemplateID: "wf-etl", Priority: &p1,
			Tags: []string{"etl"}, Maturity: "stable",
			AutoMetrics: map[string]interface{}{
				"runs_total": 50.0, "success_count": 48.0,
			},
			FeedbackMetrics: map[string]interface{}{
				"quality_avg": 0.9, "usefulness_avg": 0.9, "sample_count": 6.0,
			},
		},
		{
			PathID: "p-other", WorkflowTemplateID: "wf-other",
			Maturity: "stable",
		},
	}
}

func emptyRefs() []RoomPathRef {
	return []RoomPathRef{{
		PathID: "p-only", WorkflowTemplateID: "wf-only", Maturity: "stable",
	}}
}

// --- Bridge disabled paths ---

func TestPreRoute_NilBridgeIsNoop(t *testing.T) {
	var b *VarianceBridge
	dec := b.PreRoute(context.Background(), roomWithEvolution("marginal"), twoStrongRefs(), "", []string{"etl"}, "t-1")
	if dec.ChosenPath != "" || dec.FailReason != "" || dec.VerdictSnapshot != nil {
		t.Errorf("nil bridge should produce zero value, got %+v", dec)
	}
}

func TestPreRoute_EnabledButLegacyRoomSkips(t *testing.T) {
	b := &VarianceBridge{ChooserEnabled: true}
	dec := b.PreRoute(context.Background(), roomLegacy(), twoStrongRefs(), "", []string{"etl"}, "t-1")
	if dec.ChosenPath != "" {
		t.Errorf("legacy room should skip chooser, got %+v", dec)
	}
}

func TestPreRoute_DisabledFlagSkips(t *testing.T) {
	b := &VarianceBridge{ChooserEnabled: false}
	dec := b.PreRoute(context.Background(), roomWithEvolution("marginal"), twoStrongRefs(), "", []string{"etl"}, "t-1")
	if dec.ChosenPath != "" {
		t.Errorf("disabled flag should skip chooser, got %+v", dec)
	}
}

// --- Bridge active paths ---

func TestPreRoute_StrongFitReturnsChosenPath(t *testing.T) {
	b := &VarianceBridge{ChooserEnabled: true}
	dec := b.PreRoute(context.Background(), roomWithEvolution("marginal"), twoStrongRefs(), "", []string{"etl"}, "t-1")
	if dec.ChosenPath != "wf-etl" {
		t.Errorf("expected wf-etl, got %q", dec.ChosenPath)
	}
	if dec.FallbackApplied != "" {
		t.Errorf("strong fit should not apply fallback, got %q", dec.FallbackApplied)
	}
	if len(dec.VerdictSnapshot) == 0 {
		t.Error("verdict snapshot should be populated")
	}
}

func TestPreRoute_RequestEvolutionMarginalFallback_IngestsAndPicksTop(t *testing.T) {
	er := variance.NewEvolutionRequestService(&fakeERStore{}, func() time.Time { return time.Unix(0, 0).UTC() })
	b := &VarianceBridge{ChooserEnabled: true, ER: er}
	// Empty-ish binding: priority=10 default, no tags → scores below
	// evolution threshold → rule tier → request_evolution.
	dec := b.PreRoute(context.Background(), roomWithEvolution("marginal"), emptyRefs(), "", []string{"unmatched"}, "t-99")
	if dec.FallbackApplied != "marginal" {
		t.Errorf("expected marginal fallback, got %q", dec.FallbackApplied)
	}
	if dec.ChosenPath != "wf-only" {
		t.Errorf("expected fallback path wf-only, got %q", dec.ChosenPath)
	}
	if dec.EvolutionRequestID == "" {
		t.Error("evolution_request_id should be populated (Ingest called)")
	}
}

func TestPreRoute_RequestEvolutionFailFallback(t *testing.T) {
	er := variance.NewEvolutionRequestService(&fakeERStore{}, nil)
	b := &VarianceBridge{ChooserEnabled: true, ER: er}
	dec := b.PreRoute(context.Background(), roomWithEvolution("fail"), emptyRefs(), "", []string{"unmatched"}, "t-99")
	if dec.FailReason == "" {
		t.Error("fail fallback must populate FailReason")
	}
	if dec.ChosenPath != "" {
		t.Errorf("fail fallback should NOT return a path, got %q", dec.ChosenPath)
	}
}

func TestPreRoute_RequestEvolutionDefaultFallbackIsMarginal(t *testing.T) {
	// on_request_fallback omitted → emitter default is "marginal",
	// but some tests create without emitter; verify bridge default.
	ev := map[string]interface{}{
		"pre_route_enabled": true,
		// on_request_fallback omitted
	}
	dr, _ := json.Marshal(map[string]interface{}{
		"variance": map[string]interface{}{"evolution": ev},
	})
	room := &RoomDefinition{RoomDefinitionID: "room-x", DispatchRules: dr}

	er := variance.NewEvolutionRequestService(&fakeERStore{}, nil)
	b := &VarianceBridge{ChooserEnabled: true, ER: er}
	dec := b.PreRoute(context.Background(), room, emptyRefs(), "", []string{"z"}, "t-1")
	if dec.FailReason != "" {
		t.Errorf("default fallback should not fail, got %q", dec.FailReason)
	}
	if dec.FallbackApplied != "marginal" {
		t.Errorf("expected marginal default, got %q", dec.FallbackApplied)
	}
}

// --- Metrics bridge ---

func TestRecordWorkflowOutcome_NilBridgeNoop(t *testing.T) {
	var b *VarianceBridge
	b.RecordWorkflowOutcome(context.Background(), "r", "p", true, "", "", 0, "t", "i")
}

func TestRecordWorkflowOutcome_DisabledFlagNoop(t *testing.T) {
	store := &fakeAggStore{}
	b := &VarianceBridge{
		MetricsEnabled: false,
		Agg:            variance.NewAggregator(store, variance.Options{}),
	}
	b.RecordWorkflowOutcome(context.Background(), "r", "p", true, "", "", 0, "t", "i")
	if store.patches != 0 || store.appends != 0 {
		t.Error("metrics disabled should not touch the aggregator")
	}
}

func TestRecordWorkflowOutcome_MetricsEnabledPatchesDirect(t *testing.T) {
	store := &fakeAggStore{}
	b := &VarianceBridge{
		MetricsEnabled: true,
		Agg:            variance.NewAggregator(store, variance.Options{EventsBacked: false}),
	}
	b.RecordWorkflowOutcome(context.Background(), "r", "p", true, "", "", 0, "t", "i")
	if store.patches != 1 {
		t.Errorf("expected 1 patch, got %d", store.patches)
	}
}

func TestRecordWorkflowOutcome_EventsBackedAppends(t *testing.T) {
	store := &fakeAggStore{}
	b := &VarianceBridge{
		MetricsEnabled: true,
		Agg:            variance.NewAggregator(store, variance.Options{EventsBacked: true}),
	}
	b.RecordWorkflowOutcome(context.Background(), "r", "p", false,
		variance.FailureDesign, "contract shape wrong", 1200, "t", "i")
	if store.appends != 1 {
		t.Errorf("expected 1 append, got %d", store.appends)
	}
	if store.patches != 0 {
		t.Errorf("events-backed should not direct-patch, got %d", store.patches)
	}
}
