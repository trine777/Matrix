package variance

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"
)

// --- fake store ----------------------------------------------------------

type fakeERStore struct {
	mu     sync.Mutex
	rows   map[string]*EvolutionRequest
	// openIdx maps (room, gap_hash) to the open request_id; resolved/rejected
	// rows leave the key available for the next open to fill.
	openIdx map[string]string
	failNext error
}

func newFakeERStore() *fakeERStore {
	return &fakeERStore{
		rows:    map[string]*EvolutionRequest{},
		openIdx: map[string]string{},
	}
}

func erKey(room, gap string) string { return room + "|" + gap }

func (f *fakeERStore) UpsertOpen(_ context.Context, in UpsertEvolutionRequestInput, now time.Time) (*EvolutionRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext != nil {
		err := f.failNext
		f.failNext = nil
		return nil, err
	}
	k := erKey(in.RoomDefinitionID, in.GapHash)
	if id, ok := f.openIdx[k]; ok {
		existing := f.rows[id]
		existing.SeenCount++
		existing.LastSeenAt = now
		existing.SourceTaskIDs = AppendSourceTaskID(existing.SourceTaskIDs, in.SourceTaskID)
		return existing, nil
	}
	id := in.IDGenerator()
	r := &EvolutionRequest{
		RequestID: id, RoomDefinitionID: in.RoomDefinitionID, GapHash: in.GapHash,
		GapDescription: in.GapDescription, ClosestPathID: in.ClosestPathID,
		RecommendedKind: in.RecommendedKind, MetaWorkerReasoning: in.MetaWorkerReasoning,
		Status: "open", SourceTaskIDs: AppendSourceTaskID(nil, in.SourceTaskID),
		SeenCount: 1, FirstSeenAt: now, LastSeenAt: now, CreatedAt: now,
	}
	f.rows[id] = r
	f.openIdx[k] = id
	return r, nil
}

func (f *fakeERStore) List(_ context.Context, filter EvolutionRequestFilter) ([]EvolutionRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []EvolutionRequest{}
	for _, r := range f.rows {
		if filter.RoomDefinitionID != "" && r.RoomDefinitionID != filter.RoomDefinitionID {
			continue
		}
		if filter.Status != "" && r.Status != filter.Status {
			continue
		}
		out = append(out, *r)
	}
	return out, nil
}

func (f *fakeERStore) Get(_ context.Context, id string) (*EvolutionRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[id]
	if !ok {
		return nil, nil
	}
	copy := *r
	return &copy, nil
}

func (f *fakeERStore) Resolve(_ context.Context, id, by, note string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[id]
	if !ok || r.Status != "open" {
		return errors.New("request not found or not open")
	}
	r.Status = "resolved"
	r.ResolvedBy = by
	r.ResolutionNote = note
	r.ResolvedAt = &at
	delete(f.openIdx, erKey(r.RoomDefinitionID, r.GapHash))
	return nil
}

func (f *fakeERStore) Reject(_ context.Context, id, by, reason string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[id]
	if !ok || r.Status != "open" {
		return errors.New("request not found or not open")
	}
	r.Status = "rejected"
	r.ResolvedBy = by
	r.RejectionReason = reason
	r.ResolvedAt = &at
	delete(f.openIdx, erKey(r.RoomDefinitionID, r.GapHash))
	return nil
}

// --- helpers ---

func newERService(t *testing.T) (*EvolutionRequestService, *fakeERStore) {
	t.Helper()
	store := newFakeERStore()
	svc := NewEvolutionRequestService(store, func() time.Time {
		return time.Date(2026, 4, 20, 16, 0, 0, 0, time.UTC)
	})
	return svc, store
}

func sequentialIDGen() func() string {
	n := 0
	return func() string {
		n++
		return "req-fixed-" + strconv.Itoa(n)
	}
}

// --- GapHash ---

func TestGapHash_StableAcrossWhitespaceAndCase(t *testing.T) {
	h1 := GapHash("p1", "Add  binding for ETL", "add_binding")
	h2 := GapHash("P1", "add binding for etl", "ADD_BINDING")
	h3 := GapHash("p1", "  add binding for  ETL  ", "add_binding")
	if h1 != h2 || h2 != h3 {
		t.Errorf("normalized inputs should hash the same: %s %s %s", h1, h2, h3)
	}
	if len(h1) != 16 {
		t.Errorf("expected 16-char hash, got %d", len(h1))
	}
}

func TestGapHash_DifferentInputsCollideRarely(t *testing.T) {
	// Not a thorough collision test, but ensures the concat logic differentiates.
	if GapHash("a", "b", "c") == GapHash("b", "a", "c") {
		t.Error("closest_path + description are confused in the hash")
	}
}

// --- Ingest UPSERT semantics ---

func TestIngest_NewRequestCreatesOpenRow(t *testing.T) {
	svc, store := newERService(t)
	gen := sequentialIDGen()
	r, err := svc.Ingest(context.Background(), UpsertEvolutionRequestInput{
		IDGenerator:      gen,
		RoomDefinitionID: "room-a", GapHash: "gap-1",
		GapDescription: "fix etl", SourceTaskID: "task-1",
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if r.Status != "open" || r.SeenCount != 1 {
		t.Errorf("new row shape wrong: %+v", r)
	}
	if len(store.rows) != 1 {
		t.Errorf("expected 1 row stored, got %d", len(store.rows))
	}
}

func TestIngest_SameGapHashMergesOpenRow(t *testing.T) {
	svc, store := newERService(t)
	gen := sequentialIDGen()
	in := UpsertEvolutionRequestInput{
		IDGenerator:      gen,
		RoomDefinitionID: "room-a", GapHash: "gap-1",
		GapDescription: "fix etl",
	}
	in.SourceTaskID = "task-1"
	_, _ = svc.Ingest(context.Background(), in)
	in.SourceTaskID = "task-2"
	_, _ = svc.Ingest(context.Background(), in)
	in.SourceTaskID = "task-1" // dup — should not double-count
	r, _ := svc.Ingest(context.Background(), in)
	if r.SeenCount != 3 {
		t.Errorf("seen_count = %d, want 3 (merges all hits regardless of dup)", r.SeenCount)
	}
	if len(r.SourceTaskIDs) != 2 {
		t.Errorf("source_task_ids should dedupe: %v", r.SourceTaskIDs)
	}
	if len(store.rows) != 1 {
		t.Errorf("expected a single stored row after 3 ingests, got %d", len(store.rows))
	}
}

func TestIngest_DifferentGapHashesAreIndependent(t *testing.T) {
	svc, store := newERService(t)
	gen := sequentialIDGen()
	_, _ = svc.Ingest(context.Background(), UpsertEvolutionRequestInput{
		IDGenerator: gen, RoomDefinitionID: "room-a", GapHash: "g1",
	})
	_, _ = svc.Ingest(context.Background(), UpsertEvolutionRequestInput{
		IDGenerator: gen, RoomDefinitionID: "room-a", GapHash: "g2",
	})
	if len(store.rows) != 2 {
		t.Errorf("expected 2 rows for distinct gap_hashes, got %d", len(store.rows))
	}
}

// --- Resolve / Reject state flow ---

func TestResolve_OpenOnly(t *testing.T) {
	svc, _ := newERService(t)
	r, _ := svc.Ingest(context.Background(), UpsertEvolutionRequestInput{
		IDGenerator: sequentialIDGen(), RoomDefinitionID: "room-a", GapHash: "g",
	})
	if err := svc.Resolve(context.Background(), r.RequestID, "trine", "manifest PR #41"); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	// Second resolve must fail.
	if err := svc.Resolve(context.Background(), r.RequestID, "trine", ""); err == nil {
		t.Error("expected second resolve to fail (not open)")
	}
}

func TestResolveThenSameGapReopens(t *testing.T) {
	svc, store := newERService(t)
	gen := sequentialIDGen()
	r, _ := svc.Ingest(context.Background(), UpsertEvolutionRequestInput{
		IDGenerator: gen, RoomDefinitionID: "room-a", GapHash: "g",
	})
	_ = svc.Resolve(context.Background(), r.RequestID, "trine", "handled")

	r2, err := svc.Ingest(context.Background(), UpsertEvolutionRequestInput{
		IDGenerator: gen, RoomDefinitionID: "room-a", GapHash: "g",
	})
	if err != nil {
		t.Fatal(err)
	}
	if r2.RequestID == r.RequestID {
		t.Error("expected new open row after previous resolved")
	}
	if len(store.rows) != 2 {
		t.Errorf("expected 2 rows (resolved + new open), got %d", len(store.rows))
	}
}

func TestReject_RequiresReason(t *testing.T) {
	svc, _ := newERService(t)
	r, _ := svc.Ingest(context.Background(), UpsertEvolutionRequestInput{
		IDGenerator: sequentialIDGen(), RoomDefinitionID: "room-a", GapHash: "g",
	})
	if err := svc.Reject(context.Background(), r.RequestID, "trine", ""); err == nil {
		t.Error("expected empty reason to fail")
	}
	if err := svc.Reject(context.Background(), r.RequestID, "", "bad idea"); err == nil {
		t.Error("expected empty caller to fail")
	}
	if err := svc.Reject(context.Background(), r.RequestID, "trine", "wrong signal"); err != nil {
		t.Fatalf("reject failed: %v", err)
	}
}

// --- AppendSourceTaskID cap ---

func TestAppendSourceTaskID_CapsToRollingWindow(t *testing.T) {
	ids := []string{}
	for i := 0; i < 60; i++ {
		ids = AppendSourceTaskID(ids, "t-"+strconv.Itoa(i))
	}
	if len(ids) != MaxSourceTasksPerRequest {
		t.Errorf("len = %d, want %d", len(ids), MaxSourceTasksPerRequest)
	}
	if ids[0] == "t-0" {
		t.Error("oldest id should have been shifted out")
	}
	if ids[len(ids)-1] != "t-59" {
		t.Errorf("newest id wrong: %v", ids[len(ids)-1])
	}
}

// --- Sanity ---

func TestEvolutionRequest_NilStorePanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic on nil store")
		}
	}()
	NewEvolutionRequestService(nil, nil)
}

func TestIngest_ErrorBubbles(t *testing.T) {
	svc, store := newERService(t)
	store.failNext = errors.New("conn refused")
	_, err := svc.Ingest(context.Background(), UpsertEvolutionRequestInput{
		IDGenerator: sequentialIDGen(), RoomDefinitionID: "room-a", GapHash: "g",
	})
	if err == nil {
		t.Error("expected store error to bubble")
	}
}
