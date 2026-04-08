package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// --- Mock BoxStore ---

type mockBoxStore struct {
	boxes    map[string]*BoxInfo
	items    map[string]*BoxItemInfo
	consumes []ConsumeParams
	counts   map[string]int // boxID → item count
}

func newMockBoxStore() *mockBoxStore {
	return &mockBoxStore{
		boxes:  make(map[string]*BoxInfo),
		items:  make(map[string]*BoxItemInfo),
		counts: make(map[string]int),
	}
}

func (m *mockBoxStore) CreateBox(_ context.Context, p CreateBoxParams) (*BoxInfo, error) {
	// Simulate unique key constraint on box_key.
	for _, b := range m.boxes {
		if b.BoxKey == p.BoxKey && b.OwnerType == p.OwnerType && b.OwnerID == p.OwnerID {
			return nil, ErrAlreadyExists
		}
	}
	id := "box-" + p.BoxKey
	policy := p.StoragePolicy
	if policy == nil {
		policy = json.RawMessage(`{"allowed_formats":["json","markdown"],"max_items":1000}`)
	}
	info := &BoxInfo{
		BoxID:         id,
		BoxKey:        p.BoxKey,
		Version:       1,
		OwnerType:     p.OwnerType,
		OwnerID:       p.OwnerID,
		StoragePolicy: policy,
		Status:        "active",
		CreatedAt:     time.Now(),
	}
	m.boxes[id] = info
	return info, nil
}

func (m *mockBoxStore) GetBox(_ context.Context, boxID string) (*BoxInfo, error) {
	b, ok := m.boxes[boxID]
	if !ok {
		return nil, ErrAreaNotFound
	}
	return b, nil
}

func (m *mockBoxStore) GetBoxByOwner(_ context.Context, ownerType, ownerID string) (*BoxInfo, error) {
	for _, b := range m.boxes {
		if b.OwnerType == ownerType && b.OwnerID == ownerID {
			return b, nil
		}
	}
	return nil, ErrAreaNotFound
}

func (m *mockBoxStore) SealBox(_ context.Context, boxID string) error {
	b, ok := m.boxes[boxID]
	if !ok {
		return ErrAreaNotFound
	}
	b.Status = "sealed"
	return nil
}

func (m *mockBoxStore) CreateItem(_ context.Context, p CreateItemParams) (*BoxItemInfo, error) {
	id := "item-" + p.ContentHash[:8]
	item := &BoxItemInfo{
		ItemID:      id,
		BoxID:       p.BoxID,
		SourceType:  p.SourceType,
		SourceRef:   p.SourceRef,
		Format:      p.Format,
		Content:     p.Content,
		ContentHash: p.ContentHash,
		BlobRef:     p.BlobRef,
		Metadata:    p.Metadata,
		StoredAt:    time.Now(),
		Status:      "active",
	}
	m.items[id] = item
	m.counts[p.BoxID]++
	return item, nil
}

func (m *mockBoxStore) ListItems(_ context.Context, boxID string) ([]BoxItemSummary, error) {
	var result []BoxItemSummary
	for _, item := range m.items {
		if item.BoxID == boxID {
			result = append(result, BoxItemSummary{
				ItemID:     item.ItemID,
				Format:     item.Format,
				SourceType: item.SourceType,
				Metadata:   item.Metadata,
				StoredAt:   item.StoredAt,
				Status:     item.Status,
			})
		}
	}
	return result, nil
}

func (m *mockBoxStore) GetItem(_ context.Context, itemID string) (*BoxItemInfo, error) {
	item, ok := m.items[itemID]
	if !ok {
		return nil, ErrAreaNotFound
	}
	return item, nil
}

func (m *mockBoxStore) CountItems(_ context.Context, boxID string) (int, error) {
	return m.counts[boxID], nil
}

func (m *mockBoxStore) RecordConsume(_ context.Context, p ConsumeParams) error {
	m.consumes = append(m.consumes, p)
	return nil
}

func (m *mockBoxStore) MarkItemConsumed(_ context.Context, itemID string) error {
	if item, ok := m.items[itemID]; ok {
		item.Status = "consumed"
	}
	return nil
}

// --- Mock BoxMatrixClient ---

type mockBoxMatrixClient struct {
	artifacts map[string]*AreaArtifactInfo // artifactID → info
	roomKeys  map[string]string           // artifactID → roomKey
}

func newMockBoxMatrixClient() *mockBoxMatrixClient {
	return &mockBoxMatrixClient{
		artifacts: make(map[string]*AreaArtifactInfo),
		roomKeys:  make(map[string]string),
	}
}

func (m *mockBoxMatrixClient) GetArtifact(_ context.Context, artifactID string) (*AreaArtifactInfo, error) {
	a, ok := m.artifacts[artifactID]
	if !ok {
		return nil, ErrAreaNotFound
	}
	return a, nil
}

func (m *mockBoxMatrixClient) ResolveArtifactRoomKey(_ context.Context, artifactID string) (string, error) {
	rk, ok := m.roomKeys[artifactID]
	if !ok {
		return "", ErrAreaNotFound
	}
	return rk, nil
}

// --- Helpers ---

func setupBoxTest() (*mockBoxStore, *mockBoxMatrixClient, *BoxService) {
	store := newMockBoxStore()
	matrix := newMockBoxMatrixClient()
	svc := NewBoxService(store, matrix)

	// Pre-create a box.
	store.boxes["box-1"] = &BoxInfo{
		BoxID:         "box-1",
		BoxKey:        "test-box",
		Version:       1,
		OwnerType:     "standalone",
		OwnerID:       "user-1",
		StoragePolicy: json.RawMessage(`{"allowed_formats":["json","markdown"],"max_items":1000}`),
		Status:        "active",
		CreatedAt:     time.Now(),
	}

	// Pre-create an artifact.
	matrix.artifacts["art-1"] = &AreaArtifactInfo{
		ArtifactID: "art-1",
		OutputType: "artifact",
		Content:    json.RawMessage(`{"title":"Test Article","text":"Hello world"}`),
	}
	matrix.roomKeys["art-1"] = "seo-room"

	return store, matrix, svc
}

// ============================================================
// CreateBox Tests
// ============================================================

func TestCreateBox_Success(t *testing.T) {
	store := newMockBoxStore()
	matrix := newMockBoxMatrixClient()
	svc := NewBoxService(store, matrix)

	box, err := svc.CreateBox(context.Background(), "user-1", CreateBoxParams{
		BoxKey: "my-box",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if box.BoxID == "" {
		t.Fatal("expected non-empty box_id")
	}
	if box.Status != "active" {
		t.Fatalf("expected active, got %s", box.Status)
	}
	if box.OwnerType != "standalone" {
		t.Fatalf("expected standalone, got %s", box.OwnerType)
	}
	if box.OwnerID != "user-1" {
		t.Fatalf("expected user-1 owner, got %s", box.OwnerID)
	}
}

func TestCreateBox_MissingCallerID(t *testing.T) {
	svc := NewBoxService(newMockBoxStore(), newMockBoxMatrixClient())
	_, err := svc.CreateBox(context.Background(), "", CreateBoxParams{BoxKey: "my-box"})
	if err == nil {
		t.Fatal("expected error for missing caller_id")
	}
}

func TestCreateBox_MissingBoxKey(t *testing.T) {
	svc := NewBoxService(newMockBoxStore(), newMockBoxMatrixClient())
	_, err := svc.CreateBox(context.Background(), "user-1", CreateBoxParams{})
	if err == nil {
		t.Fatal("expected error for missing box_key")
	}
}

func TestCreateBox_DuplicateKey(t *testing.T) {
	store := newMockBoxStore()
	matrix := newMockBoxMatrixClient()
	svc := NewBoxService(store, matrix)

	_, err := svc.CreateBox(context.Background(), "user-1", CreateBoxParams{BoxKey: "dup-box"})
	if err != nil {
		t.Fatalf("first create: %v", err)
	}

	_, err = svc.CreateBox(context.Background(), "user-1", CreateBoxParams{BoxKey: "dup-box"})
	if !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got: %v", err)
	}
}

func TestCreateBox_ExplicitOwnerType(t *testing.T) {
	store := newMockBoxStore()
	svc := NewBoxService(store, newMockBoxMatrixClient())

	box, err := svc.CreateBox(context.Background(), "user-1", CreateBoxParams{
		BoxKey:    "area-box",
		OwnerType: "area",
		OwnerID:   "area-123",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if box.OwnerType != "area" {
		t.Fatalf("expected area, got %s", box.OwnerType)
	}
	if box.OwnerID != "area-123" {
		t.Fatalf("expected area-123, got %s", box.OwnerID)
	}
}

// ============================================================
// StoreItem Tests
// ============================================================

func TestStoreItem_Success(t *testing.T) {
	_, _, svc := setupBoxTest()

	item, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{
		ArtifactID: "art-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if item.ItemID == "" {
		t.Fatal("expected non-empty item_id")
	}
	if item.BoxID != "box-1" {
		t.Fatalf("expected box-1, got %s", item.BoxID)
	}
	if item.Format != "json" {
		t.Fatalf("expected json format (default), got %s", item.Format)
	}
	if item.SourceType != "artifact" {
		t.Fatalf("expected artifact source, got %s", item.SourceType)
	}
}

func TestStoreItem_NonOwner_Forbidden(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.StoreItem(context.Background(), "user-2", "box-1", StoreItemReq{
		ArtifactID: "art-1",
	})
	if !errors.Is(err, ErrAreaForbidden) {
		t.Fatalf("expected ErrAreaForbidden, got: %v", err)
	}
}

func TestStoreItem_SealedBox_Rejected(t *testing.T) {
	store, _, svc := setupBoxTest()
	store.boxes["box-1"].Status = "sealed"

	_, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{
		ArtifactID: "art-1",
	})
	if !errors.Is(err, ErrAreaConflict) {
		t.Fatalf("expected ErrAreaConflict for sealed box, got: %v", err)
	}
}

func TestStoreItem_BoxNotFound(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.StoreItem(context.Background(), "user-1", "nonexistent-box", StoreItemReq{
		ArtifactID: "art-1",
	})
	if !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("expected ErrAreaNotFound, got: %v", err)
	}
}

func TestStoreItem_ArtifactNotFound(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{
		ArtifactID: "nonexistent-art",
	})
	if !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("expected ErrAreaNotFound for missing artifact, got: %v", err)
	}
}

func TestStoreItem_DisallowedFormat(t *testing.T) {
	store, _, svc := setupBoxTest()
	// Policy only allows json and markdown.
	store.boxes["box-1"].StoragePolicy = json.RawMessage(`{"allowed_formats":["json"],"max_items":1000}`)

	_, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{
		ArtifactID: "art-1",
		Format:     "markdown",
	})
	if err == nil {
		t.Fatal("expected error for disallowed format")
	}
}

func TestStoreItem_BoxFull(t *testing.T) {
	store, _, svc := setupBoxTest()
	// Set max_items to 1 and pre-fill count to 1 so next store fails.
	store.boxes["box-1"].StoragePolicy = json.RawMessage(`{"allowed_formats":["json"],"max_items":1}`)
	store.counts["box-1"] = 1

	_, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{
		ArtifactID: "art-1",
	})
	if !errors.Is(err, ErrAreaConflict) {
		t.Fatalf("expected ErrAreaConflict for full box, got: %v", err)
	}
}

func TestStoreItem_MetadataExtraction(t *testing.T) {
	_, _, svc := setupBoxTest()

	item, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{
		ArtifactID: "art-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify metadata contains title extracted from artifact content.
	var meta map[string]interface{}
	if err := json.Unmarshal(item.Metadata, &meta); err != nil {
		t.Fatalf("unmarshal metadata: %v", err)
	}
	if meta["title"] != "Test Article" {
		t.Fatalf("expected title 'Test Article', got %v", meta["title"])
	}
	if meta["source_room"] != "seo-room" {
		t.Fatalf("expected source_room 'seo-room', got %v", meta["source_room"])
	}
}

func TestStoreItem_MetadataOverride(t *testing.T) {
	_, _, svc := setupBoxTest()

	item, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{
		ArtifactID:       "art-1",
		MetadataOverride: json.RawMessage(`{"custom_field":"value","title":"Overridden"}`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var meta map[string]interface{}
	if err := json.Unmarshal(item.Metadata, &meta); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if meta["custom_field"] != "value" {
		t.Fatalf("expected custom_field, got %v", meta["custom_field"])
	}
	// Override should take precedence.
	if meta["title"] != "Overridden" {
		t.Fatalf("expected overridden title, got %v", meta["title"])
	}
}

func TestStoreItem_ContentHash(t *testing.T) {
	_, _, svc := setupBoxTest()

	item, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{
		ArtifactID: "art-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if item.ContentHash == "" {
		t.Fatal("expected non-empty content_hash")
	}
	if len(item.ContentHash) < 10 {
		t.Fatal("content_hash seems too short")
	}
}

// ============================================================
// ListItems Tests
// ============================================================

func TestListItems_OwnerCanList(t *testing.T) {
	_, _, svc := setupBoxTest()

	// Store an item.
	_, _ = svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-1"})

	resp, err := svc.ListItems(context.Background(), "user-1", "box-1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if resp.Total != 1 {
		t.Fatalf("expected 1 item, got %d", resp.Total)
	}
	if resp.BoxID != "box-1" {
		t.Fatalf("expected box-1, got %s", resp.BoxID)
	}
	if resp.BoxKey != "test-box" {
		t.Fatalf("expected test-box, got %s", resp.BoxKey)
	}
	if resp.Status != "active" {
		t.Fatalf("expected active status, got %s", resp.Status)
	}
}

func TestListItems_NonOwner_Forbidden(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.ListItems(context.Background(), "user-2", "box-1")
	if !errors.Is(err, ErrAreaForbidden) {
		t.Fatalf("expected ErrAreaForbidden, got: %v", err)
	}
}

func TestListItems_BoxNotFound(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.ListItems(context.Background(), "user-1", "nonexistent-box")
	if !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("expected ErrAreaNotFound, got: %v", err)
	}
}

// ============================================================
// SealBox Tests
// ============================================================

func TestSealBox_Success(t *testing.T) {
	store, _, svc := setupBoxTest()

	err := svc.SealBox(context.Background(), "user-1", "box-1")
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if store.boxes["box-1"].Status != "sealed" {
		t.Fatalf("expected sealed, got %s", store.boxes["box-1"].Status)
	}
}

func TestSealBox_NonOwner_Forbidden(t *testing.T) {
	_, _, svc := setupBoxTest()

	err := svc.SealBox(context.Background(), "user-2", "box-1")
	if !errors.Is(err, ErrAreaForbidden) {
		t.Fatalf("expected ErrAreaForbidden, got: %v", err)
	}
}

func TestSealBox_AlreadySealed(t *testing.T) {
	store, _, svc := setupBoxTest()
	store.boxes["box-1"].Status = "sealed"

	err := svc.SealBox(context.Background(), "user-1", "box-1")
	if !errors.Is(err, ErrAreaConflict) {
		t.Fatalf("expected ErrAreaConflict, got: %v", err)
	}
}

func TestSealBox_BoxNotFound(t *testing.T) {
	_, _, svc := setupBoxTest()

	err := svc.SealBox(context.Background(), "user-1", "nonexistent")
	if !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("expected ErrAreaNotFound, got: %v", err)
	}
}

// ============================================================
// GetItem Tests
// ============================================================

func TestGetItem_Success(t *testing.T) {
	store, _, svc := setupBoxTest()

	// Store an item.
	stored, _ := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-1"})

	item, err := svc.GetItem(context.Background(), "user-1", stored.ItemID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if item.ItemID != stored.ItemID {
		t.Fatalf("item_id mismatch")
	}
	if item.BoxID != "box-1" {
		t.Fatalf("expected box-1, got %s", item.BoxID)
	}

	// Verify consumption was recorded.
	if len(store.consumes) != 1 {
		t.Fatalf("expected 1 consume record, got %d", len(store.consumes))
	}
	if store.consumes[0].ConsumerID != "user-1" {
		t.Fatalf("expected user-1 consumer, got %s", store.consumes[0].ConsumerID)
	}
}

func TestGetItem_NotFound(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.GetItem(context.Background(), "user-1", "nonexistent-item")
	if !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("expected ErrAreaNotFound, got: %v", err)
	}
}

func TestGetItem_DeletedItem(t *testing.T) {
	store, _, svc := setupBoxTest()

	stored, _ := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-1"})
	store.items[stored.ItemID].Status = "deleted"

	_, err := svc.GetItem(context.Background(), "user-1", stored.ItemID)
	if !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("expected ErrAreaNotFound for deleted item, got: %v", err)
	}
}

func TestGetItem_ExpiredItem(t *testing.T) {
	store, _, svc := setupBoxTest()

	stored, _ := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-1"})
	store.items[stored.ItemID].Status = "expired"

	_, err := svc.GetItem(context.Background(), "user-1", stored.ItemID)
	if !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("expected ErrAreaNotFound for expired item, got: %v", err)
	}
}

// ============================================================
// GetBoxByOwner Tests
// ============================================================

func TestGetBoxByOwner_Found(t *testing.T) {
	_, _, svc := setupBoxTest()

	box, err := svc.GetBoxByOwner(context.Background(), "standalone", "user-1")
	if err != nil {
		t.Fatalf("get by owner: %v", err)
	}
	if box.BoxID != "box-1" {
		t.Fatalf("expected box-1, got %s", box.BoxID)
	}
}

func TestGetBoxByOwner_NotFound(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.GetBoxByOwner(context.Background(), "standalone", "nobody")
	if !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("expected ErrAreaNotFound, got: %v", err)
	}
}

// ============================================================
// StoreItem with markdown format
// ============================================================

func TestStoreItem_MarkdownFormat(t *testing.T) {
	store, matrix, svc := setupBoxTest()
	store.boxes["box-1"].StoragePolicy = json.RawMessage(`{"allowed_formats":["json","markdown"],"max_items":1000}`)
	matrix.artifacts["art-md"] = &AreaArtifactInfo{
		ArtifactID: "art-md",
		OutputType: "artifact",
		Content:    json.RawMessage(`{"final_output":"# Hello\n\nWorld","title":"MD Test"}`),
	}
	matrix.roomKeys["art-md"] = "seo-room"

	item, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{
		ArtifactID: "art-md",
		Format:     "markdown",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if item.Format != "markdown" {
		t.Fatalf("expected markdown, got %s", item.Format)
	}

	// Markdown format should extract "final_output" as text.
	var content map[string]interface{}
	if err := json.Unmarshal(item.Content, &content); err != nil {
		t.Fatalf("unmarshal content: %v", err)
	}
	if _, ok := content["text"]; !ok {
		t.Fatal("expected 'text' key in markdown content")
	}
}
