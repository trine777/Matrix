package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	id := fmt.Sprintf("item-%d-%s", len(m.items), p.ContentHash[7:15])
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
		StoredBy:    p.StoredBy,
	}
	m.items[id] = item
	m.counts[p.BoxID]++
	return item, nil
}

func (m *mockBoxStore) ListItems(_ context.Context, boxID string, filter ListItemsFilter) ([]BoxItemSummary, error) {
	var all []BoxItemSummary
	for _, item := range m.items {
		if item.BoxID != boxID || item.Status == "deleted" {
			continue
		}
		// Parse source_ref for filtering.
		var ref map[string]interface{}
		_ = json.Unmarshal(item.SourceRef, &ref)

		if filter.RoomKey != "" {
			if rk, _ := ref["room_key"].(string); rk != filter.RoomKey {
				continue
			}
		}
		if filter.TaskType != "" {
			if tt, _ := ref["task_type"].(string); tt != filter.TaskType {
				continue
			}
		}
		if filter.NodeID != "" {
			if nid, _ := ref["node_id"].(string); nid != filter.NodeID {
				continue
			}
		}
		// Generic ref.* filters.
		if len(filter.RefFilters) > 0 {
			skip := false
			for k, v := range filter.RefFilters {
				if rv, _ := ref[k].(string); rv != v {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
		}
		if filter.Since != nil && item.StoredAt.Before(*filter.Since) {
			continue
		}
		if filter.Until != nil && item.StoredAt.After(*filter.Until) {
			continue
		}
		summary := BoxItemSummary{
			ItemID:     item.ItemID,
			Format:     item.Format,
			SourceType: item.SourceType,
			SourceRef:  item.SourceRef,
			Metadata:   item.Metadata,
			StoredAt:   item.StoredAt,
			Status:     item.Status,
		}
		if filter.IncludeContent {
			summary.Content = item.Content
		}
		all = append(all, summary)
	}

	// Latest dedup: two strategies based on doc_key presence.
	if filter.Latest && len(all) > 0 {
		// Items with doc_key: dedup by doc_key.
		type docCoord struct{ docKey string }
		bestDoc := map[docCoord]BoxItemSummary{}
		bestDocRev := map[docCoord]float64{}
		bestDocTime := map[docCoord]time.Time{}

		// Items without doc_key: dedup by (room_key, task_id, node_id).
		type taskCoord struct{ roomKey, taskID, nodeID string }
		bestTask := map[taskCoord]BoxItemSummary{}
		bestTaskRev := map[taskCoord]float64{}
		bestTaskTime := map[taskCoord]time.Time{}

		for _, s := range all {
			var ref map[string]interface{}
			_ = json.Unmarshal(s.SourceRef, &ref)
			dk, _ := ref["doc_key"].(string)
			rev, _ := ref["revision"].(float64)

			if dk != "" {
				c := docCoord{dk}
				if rev > bestDocRev[c] || (rev == bestDocRev[c] && s.StoredAt.After(bestDocTime[c])) {
					bestDoc[c] = s
					bestDocRev[c] = rev
					bestDocTime[c] = s.StoredAt
				}
			} else {
				rk, _ := ref["room_key"].(string)
				tid, _ := ref["task_id"].(string)
				nid, _ := ref["node_id"].(string)
				c := taskCoord{rk, tid, nid}
				if rev > bestTaskRev[c] || (rev == bestTaskRev[c] && s.StoredAt.After(bestTaskTime[c])) {
					bestTask[c] = s
					bestTaskRev[c] = rev
					bestTaskTime[c] = s.StoredAt
				}
			}
		}
		all = all[:0]
		for _, s := range bestDoc {
			all = append(all, s)
		}
		for _, s := range bestTask {
			all = append(all, s)
		}
	}

	// Pagination.
	offset := filter.Offset
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if offset >= len(all) {
		return []BoxItemSummary{}, nil
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return all[offset:end], nil
}

func (m *mockBoxStore) Summary(_ context.Context, boxID string) (*BoxSummary, error) {
	byRoom := map[string]int{}
	byNode := map[string]int{}
	total := 0
	var latest *time.Time
	for _, item := range m.items {
		if item.BoxID != boxID || item.Status == "deleted" {
			continue
		}
		total++
		var ref map[string]interface{}
		_ = json.Unmarshal(item.SourceRef, &ref)
		if rk, _ := ref["room_key"].(string); rk != "" {
			byRoom[rk]++
		}
		if nid, _ := ref["node_id"].(string); nid != "" {
			byNode[nid]++
		}
		t := item.StoredAt
		if latest == nil || t.After(*latest) {
			latest = &t
		}
	}
	return &BoxSummary{
		BoxID:          boxID,
		TotalItems:     total,
		ByRoom:         byRoom,
		ByNode:         byNode,
		LatestStoredAt: latest,
	}, nil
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
		NodeID:     "implement",
		Revision:   1,
		TaskID:     "task-001",
		TaskType:   "seo_report",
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

	resp, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{})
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
	if resp.Limit != 50 {
		t.Fatalf("expected default limit 50, got %d", resp.Limit)
	}
}

func TestListItems_NonOwner_CanRead(t *testing.T) {
	_, _, svc := setupBoxTest()

	// Store an item as owner.
	_, _ = svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-1"})

	// Non-owner can read (open read permissions).
	resp, err := svc.ListItems(context.Background(), "user-2", "box-1", ListItemsFilter{})
	if err != nil {
		t.Fatalf("expected non-owner to read, got error: %v", err)
	}
	if resp.Total != 1 {
		t.Fatalf("expected 1 item, got %d", resp.Total)
	}
}

func TestListItems_BoxNotFound(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.ListItems(context.Background(), "user-1", "nonexistent-box", ListItemsFilter{})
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
		NodeID:     "write",
		Revision:   1,
		TaskID:     "task-002",
		TaskType:   "seo_report",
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

// ============================================================
// D24: Source-ref enrichment test
// ============================================================

func TestStoreItem_SourceRefEnrichment(t *testing.T) {
	_, _, svc := setupBoxTest()

	item, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-1"})
	if err != nil {
		t.Fatalf("store: %v", err)
	}

	var ref map[string]interface{}
	if err := json.Unmarshal(item.SourceRef, &ref); err != nil {
		t.Fatalf("unmarshal source_ref: %v", err)
	}
	if ref["artifact_id"] != "art-1" {
		t.Fatalf("expected artifact_id art-1, got %v", ref["artifact_id"])
	}
	if ref["room_key"] != "seo-room" {
		t.Fatalf("expected room_key seo-room, got %v", ref["room_key"])
	}
	if ref["task_id"] != "task-001" {
		t.Fatalf("expected task_id task-001, got %v", ref["task_id"])
	}
	if ref["task_type"] != "seo_report" {
		t.Fatalf("expected task_type seo_report, got %v", ref["task_type"])
	}
	if ref["node_id"] != "implement" {
		t.Fatalf("expected node_id implement, got %v", ref["node_id"])
	}
	rev, ok := ref["revision"].(float64)
	if !ok || rev != 1 {
		t.Fatalf("expected revision 1, got %v", ref["revision"])
	}
}

// ============================================================
// D24: ListItems with room_key filter
// ============================================================

func TestListItems_FilterByRoomKey(t *testing.T) {
	store, matrix, svc := setupBoxTest()

	// Create two artifacts in different rooms.
	matrix.artifacts["art-room-a"] = &AreaArtifactInfo{
		ArtifactID: "art-room-a",
		OutputType: "artifact",
		Content:    json.RawMessage(`{"title":"Room A Item"}`),
		NodeID:     "implement",
		Revision:   1,
		TaskID:     "task-a1",
		TaskType:   "report",
	}
	matrix.roomKeys["art-room-a"] = "room-alpha"

	matrix.artifacts["art-room-b"] = &AreaArtifactInfo{
		ArtifactID: "art-room-b",
		OutputType: "artifact",
		Content:    json.RawMessage(`{"title":"Room B Item"}`),
		NodeID:     "test",
		Revision:   1,
		TaskID:     "task-b1",
		TaskType:   "qa",
	}
	matrix.roomKeys["art-room-b"] = "room-beta"

	// Increase capacity.
	store.boxes["box-1"].StoragePolicy = json.RawMessage(`{"allowed_formats":["json","markdown"],"max_items":100}`)

	_, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-room-a"})
	if err != nil {
		t.Fatalf("store art-room-a: %v", err)
	}
	_, err = svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-room-b"})
	if err != nil {
		t.Fatalf("store art-room-b: %v", err)
	}

	// Filter by room_key "room-alpha".
	resp, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{RoomKey: "room-alpha"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if resp.Total != 1 {
		t.Fatalf("expected 1 item for room-alpha, got %d", resp.Total)
	}
}

// ============================================================
// D24: ListItems with latest=true
// ============================================================

func TestListItems_Latest(t *testing.T) {
	store, matrix, svc := setupBoxTest()
	store.boxes["box-1"].StoragePolicy = json.RawMessage(`{"allowed_formats":["json","markdown"],"max_items":100}`)

	// Two revisions of the same (room_key, task_id, node_id).
	matrix.artifacts["art-rev1"] = &AreaArtifactInfo{
		ArtifactID: "art-rev1",
		OutputType: "artifact",
		Content:    json.RawMessage(`{"title":"Rev 1"}`),
		NodeID:     "implement",
		Revision:   1,
		TaskID:     "task-r1",
		TaskType:   "report",
	}
	matrix.roomKeys["art-rev1"] = "room-alpha"

	matrix.artifacts["art-rev2"] = &AreaArtifactInfo{
		ArtifactID: "art-rev2",
		OutputType: "artifact",
		Content:    json.RawMessage(`{"title":"Rev 2"}`),
		NodeID:     "implement",
		Revision:   2,
		TaskID:     "task-r1", // same task_id as rev1
		TaskType:   "report",
	}
	matrix.roomKeys["art-rev2"] = "room-alpha"

	_, _ = svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-rev1"})
	_, _ = svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-rev2"})

	// Without latest flag.
	all, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if all.Total != 2 {
		t.Fatalf("expected 2 items total, got %d", all.Total)
	}

	// With latest=true, should return only the rev 2 (dedup by room_key+task_id+node_id).
	latest, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{Latest: true})
	if err != nil {
		t.Fatalf("list latest: %v", err)
	}
	if latest.Total != 1 {
		t.Fatalf("expected 1 latest item, got %d", latest.Total)
	}
}

// ============================================================
// D24: ListItems pagination
// ============================================================

func TestListItems_Pagination(t *testing.T) {
	store, matrix, svc := setupBoxTest()
	store.boxes["box-1"].StoragePolicy = json.RawMessage(`{"allowed_formats":["json","markdown"],"max_items":100}`)

	// Create 5 artifacts.
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("art-page-%d", i)
		matrix.artifacts[id] = &AreaArtifactInfo{
			ArtifactID: id,
			OutputType: "artifact",
			Content:    json.RawMessage(fmt.Sprintf(`{"title":"Item %d"}`, i)),
			NodeID:     fmt.Sprintf("node-%d", i),
			Revision:   1,
			TaskID:     fmt.Sprintf("task-p%d", i),
			TaskType:   "report",
		}
		matrix.roomKeys[id] = "room-alpha"
		_, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: id})
		if err != nil {
			t.Fatalf("store %s: %v", id, err)
		}
	}

	// Page 1: offset=0, limit=2
	p1, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{Offset: 0, Limit: 2})
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if p1.Total != 2 {
		t.Fatalf("expected 2 items in page 1, got %d", p1.Total)
	}
	if p1.Offset != 0 || p1.Limit != 2 {
		t.Fatalf("expected offset=0 limit=2, got offset=%d limit=%d", p1.Offset, p1.Limit)
	}

	// Page 2: offset=2, limit=2
	p2, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{Offset: 2, Limit: 2})
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if p2.Total != 2 {
		t.Fatalf("expected 2 items in page 2, got %d", p2.Total)
	}

	// Page 3: offset=4, limit=2 (only 1 left)
	p3, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{Offset: 4, Limit: 2})
	if err != nil {
		t.Fatalf("page3: %v", err)
	}
	if p3.Total != 1 {
		t.Fatalf("expected 1 item in page 3, got %d", p3.Total)
	}

	// Page beyond: offset=10
	p4, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{Offset: 10, Limit: 2})
	if err != nil {
		t.Fatalf("page4: %v", err)
	}
	if p4.Total != 0 {
		t.Fatalf("expected 0 items beyond range, got %d", p4.Total)
	}
}

// ============================================================
// D24: Summary endpoint
// ============================================================

func TestSummary_Success(t *testing.T) {
	store, matrix, svc := setupBoxTest()
	store.boxes["box-1"].StoragePolicy = json.RawMessage(`{"allowed_formats":["json","markdown"],"max_items":100}`)

	matrix.artifacts["art-s1"] = &AreaArtifactInfo{
		ArtifactID: "art-s1",
		OutputType: "artifact",
		Content:    json.RawMessage(`{"title":"S1"}`),
		NodeID:     "implement",
		Revision:   1,
		TaskID:     "task-s1",
		TaskType:   "report",
	}
	matrix.roomKeys["art-s1"] = "room-alpha"

	matrix.artifacts["art-s2"] = &AreaArtifactInfo{
		ArtifactID: "art-s2",
		OutputType: "artifact",
		Content:    json.RawMessage(`{"title":"S2"}`),
		NodeID:     "test",
		Revision:   1,
		TaskID:     "task-s2",
		TaskType:   "qa",
	}
	matrix.roomKeys["art-s2"] = "room-beta"

	_, _ = svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-s1"})
	_, _ = svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-s2"})

	summary, err := svc.Summary(context.Background(), "user-1", "box-1")
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.BoxID != "box-1" {
		t.Fatalf("expected box-1, got %s", summary.BoxID)
	}
	if summary.TotalItems != 2 {
		t.Fatalf("expected 2 total items, got %d", summary.TotalItems)
	}
	if summary.ByRoom["room-alpha"] != 1 || summary.ByRoom["room-beta"] != 1 {
		t.Fatalf("unexpected by_room: %v", summary.ByRoom)
	}
	if summary.ByNode["implement"] != 1 || summary.ByNode["test"] != 1 {
		t.Fatalf("unexpected by_node: %v", summary.ByNode)
	}
	if summary.LatestStoredAt == nil {
		t.Fatal("expected non-nil latest_stored_at")
	}
}

func TestSummary_NonOwner_CanRead(t *testing.T) {
	store, matrix, svc := setupBoxTest()
	store.boxes["box-1"].StoragePolicy = json.RawMessage(`{"allowed_formats":["json","markdown"],"max_items":100}`)

	matrix.artifacts["art-sum"] = &AreaArtifactInfo{
		ArtifactID: "art-sum",
		OutputType: "artifact",
		Content:    json.RawMessage(`{"title":"Sum"}`),
		NodeID:     "implement",
		Revision:   1,
		TaskID:     "task-sum",
		TaskType:   "report",
	}
	matrix.roomKeys["art-sum"] = "room-alpha"
	_, _ = svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-sum"})

	// Non-owner can read summary (open read permissions).
	summary, err := svc.Summary(context.Background(), "user-2", "box-1")
	if err != nil {
		t.Fatalf("expected non-owner to read summary, got error: %v", err)
	}
	if summary.TotalItems != 1 {
		t.Fatalf("expected 1 total item, got %d", summary.TotalItems)
	}
}

func TestSummary_BoxNotFound(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.Summary(context.Background(), "user-1", "nonexistent")
	if !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("expected ErrAreaNotFound, got: %v", err)
	}
}

// ============================================================
// D25: ref.* generic source_ref filtering
// ============================================================

func TestListItems_RefFilter_ExternalItems(t *testing.T) {
	_, _, svc := setupBoxTest()

	// Store two external items with different source_ref fields.
	_, err := svc.StoreExternal(context.Background(), "user-1", "box-1", StoreExternalReq{
		SourceRef: json.RawMessage(`{"category":"engineering","team":"backend"}`),
		Format:    "json",
		Content:   json.RawMessage(`{"data":"item1"}`),
	})
	if err != nil {
		t.Fatalf("store external 1: %v", err)
	}
	_, err = svc.StoreExternal(context.Background(), "user-1", "box-1", StoreExternalReq{
		SourceRef: json.RawMessage(`{"category":"design","team":"frontend"}`),
		Format:    "json",
		Content:   json.RawMessage(`{"data":"item2"}`),
	})
	if err != nil {
		t.Fatalf("store external 2: %v", err)
	}

	// Filter by ref.category=engineering.
	resp, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{
		RefFilters: map[string]string{"category": "engineering"},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if resp.Total != 1 {
		t.Fatalf("expected 1 item for category=engineering, got %d", resp.Total)
	}

	// Filter by ref.team=frontend.
	resp, err = svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{
		RefFilters: map[string]string{"team": "frontend"},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if resp.Total != 1 {
		t.Fatalf("expected 1 item for team=frontend, got %d", resp.Total)
	}

	// Filter by both: ref.category=design AND ref.team=frontend.
	resp, err = svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{
		RefFilters: map[string]string{"category": "design", "team": "frontend"},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if resp.Total != 1 {
		t.Fatalf("expected 1 item for category=design+team=frontend, got %d", resp.Total)
	}

	// No match.
	resp, err = svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{
		RefFilters: map[string]string{"category": "marketing"},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if resp.Total != 0 {
		t.Fatalf("expected 0 items for category=marketing, got %d", resp.Total)
	}
}

func TestListItems_RefFilter_WhitelistRejectsBadNames(t *testing.T) {
	_, _, svc := setupBoxTest()

	// Attempt SQL injection via field name.
	_, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{
		RefFilters: map[string]string{"'; DROP TABLE": "injection"},
	})
	if err == nil {
		t.Fatal("expected validation error for bad field name")
	}

	// Dots not allowed.
	_, err = svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{
		RefFilters: map[string]string{"field.nested": "value"},
	})
	if err == nil {
		t.Fatal("expected validation error for dotted field name")
	}

	// Dashes not allowed.
	_, err = svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{
		RefFilters: map[string]string{"field-name": "value"},
	})
	if err == nil {
		t.Fatal("expected validation error for dashed field name")
	}

	// Valid field names should work.
	_, err = svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{
		RefFilters: map[string]string{"valid_field_123": "value"},
	})
	if err != nil {
		t.Fatalf("expected valid field name to work, got: %v", err)
	}
}

// ============================================================
// D25: doc_key + revision latest dedup
// ============================================================

func TestListItems_Latest_DocKeyDedup(t *testing.T) {
	_, _, svc := setupBoxTest()

	// Store two revisions of the same doc_key.
	_, err := svc.StoreExternal(context.Background(), "user-1", "box-1", StoreExternalReq{
		SourceRef: json.RawMessage(`{"doc_key":"report-alpha","revision":1}`),
		Format:    "json",
		Content:   json.RawMessage(`{"data":"v1"}`),
	})
	if err != nil {
		t.Fatalf("store v1: %v", err)
	}
	_, err = svc.StoreExternal(context.Background(), "user-1", "box-1", StoreExternalReq{
		SourceRef: json.RawMessage(`{"doc_key":"report-alpha","revision":2}`),
		Format:    "json",
		Content:   json.RawMessage(`{"data":"v2"}`),
	})
	if err != nil {
		t.Fatalf("store v2: %v", err)
	}

	// A different doc_key.
	_, err = svc.StoreExternal(context.Background(), "user-1", "box-1", StoreExternalReq{
		SourceRef: json.RawMessage(`{"doc_key":"report-beta","revision":1}`),
		Format:    "json",
		Content:   json.RawMessage(`{"data":"beta-v1"}`),
	})
	if err != nil {
		t.Fatalf("store beta: %v", err)
	}

	// Without latest: 3 items.
	all, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if all.Total != 3 {
		t.Fatalf("expected 3 items total, got %d", all.Total)
	}

	// With latest=true: should return 2 items (latest per doc_key).
	latest, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{Latest: true})
	if err != nil {
		t.Fatalf("list latest: %v", err)
	}
	if latest.Total != 2 {
		t.Fatalf("expected 2 latest items (one per doc_key), got %d", latest.Total)
	}
}

// ============================================================
// D25: stored_by audit trail
// ============================================================

func TestStoreItem_StoredBy_Populated(t *testing.T) {
	_, _, svc := setupBoxTest()

	item, err := svc.StoreItem(context.Background(), "user-1", "box-1", StoreItemReq{ArtifactID: "art-1"})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	if item.StoredBy != "user-1" {
		t.Fatalf("expected stored_by=user-1, got %q", item.StoredBy)
	}
}

func TestStoreExternal_StoredBy_Populated(t *testing.T) {
	_, _, svc := setupBoxTest()

	item, err := svc.StoreExternal(context.Background(), "user-1", "box-1", StoreExternalReq{
		SourceRef: json.RawMessage(`{"origin":"test"}`),
		Format:    "json",
		Content:   json.RawMessage(`{"data":"hello"}`),
	})
	if err != nil {
		t.Fatalf("store external: %v", err)
	}
	if item.StoredBy != "user-1" {
		t.Fatalf("expected stored_by=user-1, got %q", item.StoredBy)
	}
}

// ============================================================
// D25: include_content=true export mode
// ============================================================

func TestListItems_IncludeContent(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.StoreExternal(context.Background(), "user-1", "box-1", StoreExternalReq{
		SourceRef: json.RawMessage(`{"origin":"test"}`),
		Format:    "json",
		Content:   json.RawMessage(`{"data":"hello world"}`),
	})
	if err != nil {
		t.Fatalf("store: %v", err)
	}

	// Without include_content: Content should be nil/empty.
	resp, err := svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if resp.Total != 1 {
		t.Fatalf("expected 1 item, got %d", resp.Total)
	}
	if resp.Items[0].Content != nil {
		t.Fatalf("expected nil content without include_content, got %s", string(resp.Items[0].Content))
	}

	// With include_content=true: Content should be populated.
	resp, err = svc.ListItems(context.Background(), "user-1", "box-1", ListItemsFilter{IncludeContent: true})
	if err != nil {
		t.Fatalf("list with content: %v", err)
	}
	if resp.Total != 1 {
		t.Fatalf("expected 1 item, got %d", resp.Total)
	}
	if resp.Items[0].Content == nil {
		t.Fatal("expected content with include_content=true, got nil")
	}
	var content map[string]interface{}
	if err := json.Unmarshal(resp.Items[0].Content, &content); err != nil {
		t.Fatalf("unmarshal content: %v", err)
	}
	if content["data"] != "hello world" {
		t.Fatalf("expected data=hello world, got %v", content["data"])
	}
}

// ============================================================
// D25: StoreItem/StoreExternal owner check still enforced
// ============================================================

func TestStoreExternal_NonOwner_Forbidden(t *testing.T) {
	_, _, svc := setupBoxTest()

	_, err := svc.StoreExternal(context.Background(), "user-2", "box-1", StoreExternalReq{
		SourceRef: json.RawMessage(`{"origin":"test"}`),
		Format:    "json",
		Content:   json.RawMessage(`{"data":"hello"}`),
	})
	if !errors.Is(err, ErrAreaForbidden) {
		t.Fatalf("expected ErrAreaForbidden for non-owner store, got: %v", err)
	}
}
