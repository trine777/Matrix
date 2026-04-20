package variance

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeFeedbackStore struct {
	mu       sync.Mutex
	patches  []FeedbackInput
	at       []time.Time
	failNext error
}

func (f *fakeFeedbackStore) PatchFeedbackMetrics(_ context.Context, room, path string, in FeedbackInput, t time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext != nil {
		err := f.failNext
		f.failNext = nil
		return err
	}
	in.RoomDefinitionID = room
	in.PathID = path
	f.patches = append(f.patches, in)
	f.at = append(f.at, t)
	return nil
}

func fixedFeedbackService(t *testing.T) (*FeedbackService, *fakeFeedbackStore) {
	t.Helper()
	store := &fakeFeedbackStore{}
	svc := NewFeedbackService(store, func() time.Time {
		return time.Date(2026, 4, 20, 15, 0, 0, 0, time.UTC)
	})
	return svc, store
}

func TestFeedback_NilStorePanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic on nil store")
		}
	}()
	NewFeedbackService(nil, nil)
}

func TestFeedback_RequiredKeys(t *testing.T) {
	svc, _ := fixedFeedbackService(t)
	cases := []FeedbackInput{
		{PathID: "p", CallerID: "c", QualityScore: 0.8, UsefulnessScore: 0.9},             // missing room
		{RoomDefinitionID: "r", CallerID: "c", QualityScore: 0.8, UsefulnessScore: 0.9},   // missing path
		{RoomDefinitionID: "r", PathID: "p", QualityScore: 0.8, UsefulnessScore: 0.9},     // missing caller
	}
	for i, in := range cases {
		if err := svc.Record(context.Background(), in); err == nil {
			t.Errorf("case %d should have failed", i)
		}
	}
}

func TestFeedback_ScoreBounds(t *testing.T) {
	svc, store := fixedFeedbackService(t)
	invalid := []float64{-0.01, 1.01, 2, -1}
	for _, v := range invalid {
		in := FeedbackInput{
			RoomDefinitionID: "r", PathID: "p", CallerID: "c",
			QualityScore: v, UsefulnessScore: 0.5,
		}
		if err := svc.Record(context.Background(), in); err == nil {
			t.Errorf("quality=%v should fail", v)
		}
	}
	for _, v := range invalid {
		in := FeedbackInput{
			RoomDefinitionID: "r", PathID: "p", CallerID: "c",
			QualityScore: 0.5, UsefulnessScore: v,
		}
		if err := svc.Record(context.Background(), in); err == nil {
			t.Errorf("usefulness=%v should fail", v)
		}
	}
	// Boundary values 0 and 1 are allowed.
	for _, v := range []float64{0, 1} {
		if err := svc.Record(context.Background(), FeedbackInput{
			RoomDefinitionID: "r", PathID: "p", CallerID: "c",
			QualityScore: v, UsefulnessScore: v,
		}); err != nil {
			t.Errorf("boundary value %v should pass, got %v", v, err)
		}
	}
	if len(store.patches) != 2 {
		t.Errorf("expected 2 boundary-value patches persisted, got %d", len(store.patches))
	}
}

func TestFeedback_StoreFailureBubblesUp(t *testing.T) {
	svc, store := fixedFeedbackService(t)
	store.failNext = errors.New("dial tcp: refused")
	err := svc.Record(context.Background(), FeedbackInput{
		RoomDefinitionID: "r", PathID: "p", CallerID: "c",
		QualityScore: 0.5, UsefulnessScore: 0.5,
	})
	if err == nil {
		t.Fatal("expected store failure to bubble up")
	}
}

func TestFeedback_ClockStampsUTC(t *testing.T) {
	svc, store := fixedFeedbackService(t)
	_ = svc.Record(context.Background(), FeedbackInput{
		RoomDefinitionID: "r", PathID: "p", CallerID: "c",
		QualityScore: 0.5, UsefulnessScore: 0.5,
	})
	if len(store.at) != 1 {
		t.Fatalf("expected 1 patch, got %d", len(store.at))
	}
	if store.at[0].Location() != time.UTC {
		t.Errorf("clock timestamp not UTC: %v", store.at[0].Location())
	}
}

func TestFeedback_TextLengthCap(t *testing.T) {
	svc, store := fixedFeedbackService(t)
	oversized := make([]byte, MaxFeedbackTextLen+1)
	for i := range oversized {
		oversized[i] = 'x'
	}
	in := FeedbackInput{
		RoomDefinitionID: "r", PathID: "p", CallerID: "c",
		QualityScore: 0.5, UsefulnessScore: 0.5,
		Issue: string(oversized),
	}
	if err := svc.Record(context.Background(), in); err == nil {
		t.Error("oversized issue should be rejected")
	}
	in.Issue = ""
	in.Suggestion = string(oversized)
	if err := svc.Record(context.Background(), in); err == nil {
		t.Error("oversized suggestion should be rejected")
	}
	// Boundary: exactly MaxFeedbackTextLen is allowed.
	atLimit := make([]byte, MaxFeedbackTextLen)
	for i := range atLimit {
		atLimit[i] = 'y'
	}
	in.Suggestion = string(atLimit)
	if err := svc.Record(context.Background(), in); err != nil {
		t.Errorf("text exactly at cap should pass: %v", err)
	}
	if len(store.patches) == 0 {
		t.Error("at-cap submission should have persisted")
	}
}

func TestFeedback_RoundtripsOptionalFields(t *testing.T) {
	svc, store := fixedFeedbackService(t)
	in := FeedbackInput{
		RoomDefinitionID: "r", PathID: "p", CallerID: "trine",
		Framework: "claude-code", Model: "claude-opus-4-7",
		QualityScore: 0.9, UsefulnessScore: 0.7,
		Issue: "confusing label", Suggestion: "rename to X",
	}
	if err := svc.Record(context.Background(), in); err != nil {
		t.Fatalf("record: %v", err)
	}
	got := store.patches[0]
	if got.Framework != "claude-code" || got.Model != "claude-opus-4-7" ||
		got.Issue != "confusing label" || got.Suggestion != "rename to X" {
		t.Errorf("optional fields not round-tripped: %+v", got)
	}
}
