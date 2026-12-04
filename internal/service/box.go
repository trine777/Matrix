package service

// Deprecated: Matrix Box is frozen (2026-12-04).
//
// It duplicates box-model and the long-term plan is to move artifact storage
// behind an internal port backed by box-model. Do NOT add new capabilities or
// endpoints here. Existing behaviour must stay stable because three in-repo
// consumers depend on it:
//   - area flows        (area.go StoreItem)
//   - discussion attachments (box_items.content, migrations 025/027)
//   - attestation       (box summary)
//
// Migration plan: docs/_process/ops/2026-12-04-box-deprecation.md

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

// ListItemsFilter controls filtering and pagination for ListItems.
type ListItemsFilter struct {
	RoomKey        string
	TaskType       string
	NodeID         string
	Since          *time.Time
	Until          *time.Time
	Latest         bool // if true, return only the latest revision per dedup key
	Offset         int
	Limit          int               // default 50
	RefFilters     map[string]string // ref.* generic source_ref filtering
	IncludeContent bool              // if true, include content in list response
}

// BoxSummary is the aggregated view returned by GET /api/box/{box_id}/summary.
type BoxSummary struct {
	BoxID          string         `json:"box_id"`
	TotalItems     int            `json:"total_items"`
	ByRoom         map[string]int `json:"by_room"`
	ByNode         map[string]int `json:"by_node"`
	LatestStoredAt *time.Time     `json:"latest_stored_at,omitempty"`
}

// BoxStore abstracts persistence for Box's own 3 tables.
type BoxStore interface {
	CreateBox(ctx context.Context, p CreateBoxParams) (*BoxInfo, error)
	GetBox(ctx context.Context, boxID string) (*BoxInfo, error)
	GetBoxByOwner(ctx context.Context, ownerType, ownerID string) (*BoxInfo, error)
	SealBox(ctx context.Context, boxID string) error

	CreateItem(ctx context.Context, p CreateItemParams) (*BoxItemInfo, error)
	ListItems(ctx context.Context, boxID string, filter ListItemsFilter) ([]BoxItemSummary, error)
	GetItem(ctx context.Context, itemID string) (*BoxItemInfo, error)
	CountItems(ctx context.Context, boxID string) (int, error)

	Summary(ctx context.Context, boxID string) (*BoxSummary, error)

	RecordConsume(ctx context.Context, p ConsumeParams) error
	MarkItemConsumed(ctx context.Context, itemID string) error
}

// BoxMatrixClient — Box only needs artifact reading from Matrix.
type BoxMatrixClient interface {
	GetArtifact(ctx context.Context, artifactID string) (*AreaArtifactInfo, error)
	ResolveArtifactRoomKey(ctx context.Context, artifactID string) (string, error)
}

// --- DTOs ---

type CreateBoxParams struct {
	BoxKey        string
	OwnerType     string // room | area | standalone
	OwnerID       string
	StoragePolicy json.RawMessage // optional, uses DB default if nil
}

type BoxInfo struct {
	BoxID         string          `json:"box_id"`
	BoxKey        string          `json:"box_key"`
	Version       int             `json:"version"`
	OwnerType     string          `json:"owner_type"`
	OwnerID       string          `json:"owner_id"`
	StoragePolicy json.RawMessage `json:"storage_policy"`
	Status        string          `json:"status"`
	CreatedAt     time.Time       `json:"created_at"`
}

type CreateItemParams struct {
	BoxID       string
	SourceType  string
	SourceRef   json.RawMessage
	Format      string
	Content     json.RawMessage
	ContentHash string
	BlobRef     string
	Metadata    json.RawMessage
	StoredBy    string
}

type BoxItemInfo struct {
	ItemID      string          `json:"item_id"`
	BoxID       string          `json:"box_id"`
	SourceType  string          `json:"source_type"`
	SourceRef   json.RawMessage `json:"source_ref"`
	Format      string          `json:"format"`
	Content     json.RawMessage `json:"content"`
	ContentHash string          `json:"content_hash"`
	BlobRef     string          `json:"blob_ref,omitempty"`
	Metadata    json.RawMessage `json:"metadata"`
	StoredAt    time.Time       `json:"stored_at"`
	Status      string          `json:"status"`
	StoredBy    string          `json:"stored_by,omitempty"`
}

type BoxItemSummary struct {
	ItemID     string          `json:"item_id"`
	Format     string          `json:"format"`
	SourceType string          `json:"source_type"`
	SourceRef  json.RawMessage `json:"source_ref"`
	Metadata   json.RawMessage `json:"metadata"`
	StoredAt   time.Time       `json:"stored_at"`
	Status     string          `json:"status"`
	Content    json.RawMessage `json:"content,omitempty"`
}

type ConsumeParams struct {
	ItemID       string
	ConsumerType string
	ConsumerID   string
	Purpose      string
}

type StoreItemReq struct {
	ArtifactID       string          `json:"artifact_id"`
	Format           string          `json:"format"`
	MetadataOverride json.RawMessage `json:"metadata,omitempty"`
}

// StoreExternalReq stores content directly (not from an artifact).
type StoreExternalReq struct {
	SourceRef json.RawMessage `json:"source_ref"` // free-form provenance
	Format    string          `json:"format"`
	Content   json.RawMessage `json:"content"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
}

type ListBoxItemsResp struct {
	BoxID  string           `json:"box_id"`
	BoxKey string           `json:"box_key"`
	Status string           `json:"status"`
	Items  []BoxItemSummary `json:"items"`
	Total  int              `json:"total"`
	Offset int              `json:"offset"`
	Limit  int              `json:"limit"`
}

// StoragePolicy parsed from JSONB.
type StoragePolicy struct {
	AllowedFormats []string `json:"allowed_formats"`
	MaxItems       int      `json:"max_items"`
}

// BoxService implements Box business logic.
type BoxService struct {
	store  BoxStore
	matrix BoxMatrixClient
}

// NewBoxService creates a BoxService.
func NewBoxService(store BoxStore, matrix BoxMatrixClient) *BoxService {
	return &BoxService{store: store, matrix: matrix}
}

// --- Admin ---

func (s *BoxService) CreateBox(ctx context.Context, callerID string, req CreateBoxParams) (*BoxInfo, error) {
	if callerID == "" {
		return nil, areaValidationErr("caller_id", "required")
	}
	if req.BoxKey == "" {
		return nil, areaValidationErr("box_key", "required")
	}
	if req.OwnerType == "" {
		req.OwnerType = "standalone"
	}
	if req.OwnerID == "" && req.OwnerType == "standalone" {
		req.OwnerID = callerID
	}
	return s.store.CreateBox(ctx, req)
}

func (s *BoxService) SealBox(ctx context.Context, callerID, boxID string) error {
	box, err := s.store.GetBox(ctx, boxID)
	if err != nil {
		return err
	}
	if box.OwnerID != callerID {
		return ErrAreaForbidden
	}
	if box.Status != "active" {
		return ErrAreaConflict
	}
	return s.store.SealBox(ctx, boxID)
}

// --- Box operations ---

// refFieldNameRe validates ref filter field names (whitelist: alphanumeric + underscore only).
var refFieldNameRe = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

func (s *BoxService) StoreItem(ctx context.Context, callerID, boxID string, req StoreItemReq) (*BoxItemInfo, error) {
	// 1. Box exists + active
	box, err := s.store.GetBox(ctx, boxID)
	if err != nil {
		return nil, err
	}
	if box.Status != "active" {
		return nil, fmt.Errorf("box is %s: %w", box.Status, ErrAreaConflict)
	}

	// 2. Caller is box owner
	if box.OwnerID != callerID {
		return nil, ErrAreaForbidden
	}

	// 3. Artifact exists
	artifact, err := s.matrix.GetArtifact(ctx, req.ArtifactID)
	if err != nil {
		return nil, err
	}

	// 4. Format check
	format := req.Format
	if format == "" {
		format = "json"
	}
	policy := parseStoragePolicy(box.StoragePolicy)
	if !isFormatAllowed(policy, format) {
		return nil, areaValidationErr("format", fmt.Sprintf("%q not in allowed_formats", format))
	}

	// 5. Capacity check
	count, err := s.store.CountItems(ctx, boxID)
	if err != nil {
		return nil, err
	}
	if count >= policy.MaxItems {
		return nil, fmt.Errorf("box is full (%d/%d): %w", count, policy.MaxItems, ErrAreaConflict)
	}

	// 6. Package content + hash
	content := packageContent(artifact.Content, format)
	hash := computeHash(content)

	// 7. Extract metadata
	roomKey, _ := s.matrix.ResolveArtifactRoomKey(ctx, req.ArtifactID) // best-effort
	metadata := buildMetadata(artifact.Content, roomKey, req.MetadataOverride)

	// 8. Build source_ref (full coordinate for rotary attention)
	sourceRef, _ := json.Marshal(map[string]interface{}{
		"artifact_id": req.ArtifactID,
		"room_key":    roomKey,
		"task_id":     artifact.TaskID,
		"task_type":   artifact.TaskType,
		"node_id":     artifact.NodeID,
		"revision":    artifact.Revision,
	})

	// 8.5 Validate source_ref completeness for artifact source_type.
	if err := validateArtifactSourceRef(req.ArtifactID, roomKey, artifact); err != nil {
		return nil, err
	}

	// 9. Create item (DB unique index handles dedup)
	item, err := s.store.CreateItem(ctx, CreateItemParams{
		BoxID:       boxID,
		SourceType:  "artifact",
		SourceRef:   sourceRef,
		Format:      format,
		Content:     content,
		ContentHash: hash,
		Metadata:    metadata,
		StoredBy:    callerID,
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

// StoreExternal stores content directly without going through the artifact system.
// source_type = "external", source_ref is free-form provenance (e.g. file path, URL).
func (s *BoxService) StoreExternal(ctx context.Context, callerID, boxID string, req StoreExternalReq) (*BoxItemInfo, error) {
	box, err := s.store.GetBox(ctx, boxID)
	if err != nil {
		return nil, err
	}
	if box.Status != "active" {
		return nil, fmt.Errorf("box is %s: %w", box.Status, ErrAreaConflict)
	}
	if box.OwnerID != callerID {
		return nil, ErrAreaForbidden
	}
	if len(req.Content) == 0 {
		return nil, areaValidationErr("content", "required")
	}

	format := req.Format
	if format == "" {
		format = "json"
	}
	policy := parseStoragePolicy(box.StoragePolicy)
	if !isFormatAllowed(policy, format) {
		return nil, areaValidationErr("format", fmt.Sprintf("%q not in allowed_formats", format))
	}

	count, err := s.store.CountItems(ctx, boxID)
	if err != nil {
		return nil, err
	}
	if count >= policy.MaxItems {
		return nil, fmt.Errorf("box is full (%d/%d): %w", count, policy.MaxItems, ErrAreaConflict)
	}

	content := req.Content
	hash := computeHash(content)

	sourceRef := req.SourceRef
	if len(sourceRef) == 0 {
		sourceRef = json.RawMessage(`{}`)
	}

	metadata := req.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}

	return s.store.CreateItem(ctx, CreateItemParams{
		BoxID:       boxID,
		SourceType:  "external",
		SourceRef:   sourceRef,
		Format:      format,
		Content:     content,
		ContentHash: hash,
		Metadata:    metadata,
		StoredBy:    callerID,
	})
}

func (s *BoxService) ListItems(ctx context.Context, callerID, boxID string, filter ListItemsFilter) (*ListBoxItemsResp, error) {
	box, err := s.store.GetBox(ctx, boxID)
	if err != nil {
		return nil, err
	}
	// Open read: no owner check for listing items.
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	// Validate ref filter field names (whitelist: alphanumeric + underscore only).
	for k := range filter.RefFilters {
		if !refFieldNameRe.MatchString(k) {
			return nil, areaValidationErr("ref."+k, "invalid field name, must match [a-zA-Z0-9_]+")
		}
	}
	items, err := s.store.ListItems(ctx, boxID, filter)
	if err != nil {
		return nil, err
	}
	return &ListBoxItemsResp{
		BoxID:  box.BoxID,
		BoxKey: box.BoxKey,
		Status: box.Status,
		Items:  items,
		Total:  len(items),
		Offset: filter.Offset,
		Limit:  filter.Limit,
	}, nil
}

func (s *BoxService) Summary(ctx context.Context, callerID, boxID string) (*BoxSummary, error) {
	// Open read: no owner check for summary.
	_, err := s.store.GetBox(ctx, boxID)
	if err != nil {
		return nil, err
	}
	return s.store.Summary(ctx, boxID)
}

func (s *BoxService) GetItem(ctx context.Context, callerID, itemID string) (*BoxItemInfo, error) {
	item, err := s.store.GetItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if item.Status == "deleted" || item.Status == "expired" {
		return nil, ErrAreaNotFound
	}

	// Record consumption (best-effort, don't fail the request).
	_ = s.store.RecordConsume(ctx, ConsumeParams{
		ItemID:       itemID,
		ConsumerType: "user",
		ConsumerID:   callerID,
	})
	// Mark item as consumed if first consume.
	_ = s.store.MarkItemConsumed(ctx, itemID)

	return item, nil
}

func (s *BoxService) GetBoxByOwner(ctx context.Context, ownerType, ownerID string) (*BoxInfo, error) {
	return s.store.GetBoxByOwner(ctx, ownerType, ownerID)
}

// --- helpers ---

func parseStoragePolicy(raw json.RawMessage) StoragePolicy {
	var p StoragePolicy
	if json.Unmarshal(raw, &p) != nil {
		return StoragePolicy{AllowedFormats: []string{"json", "markdown"}, MaxItems: 1000}
	}
	if p.MaxItems == 0 {
		p.MaxItems = 1000
	}
	return p
}

func isFormatAllowed(p StoragePolicy, format string) bool {
	for _, f := range p.AllowedFormats {
		if f == format {
			return true
		}
	}
	return false
}

func packageContent(artifactContent json.RawMessage, format string) json.RawMessage {
	switch format {
	case "markdown":
		// Extract text field if content is JSON object with "text" or "final_output" or "article_draft"
		var obj map[string]interface{}
		if json.Unmarshal(artifactContent, &obj) == nil {
			for _, key := range []string{"final_output", "article_draft", "text"} {
				if v, ok := obj[key]; ok {
					if s, ok := v.(string); ok {
						b, _ := json.Marshal(map[string]string{"text": s})
						return b
					}
				}
			}
		}
		// Fallback: wrap raw content as text
		b, _ := json.Marshal(map[string]interface{}{"text": string(artifactContent)})
		return b
	default: // "json" and others
		return artifactContent
	}
}

func computeHash(content json.RawMessage) string {
	h := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(h[:])
}

func validateArtifactSourceRef(artifactID, roomKey string, artifact *AreaArtifactInfo) error {
	if artifactID == "" {
		return areaValidationErr("source_ref", "artifact_id is required")
	}
	if roomKey == "" {
		return areaValidationErr("source_ref", "room_key could not be resolved")
	}
	if artifact.TaskID == "" {
		return areaValidationErr("source_ref", "task_id could not be resolved")
	}
	if artifact.NodeID == "" {
		return areaValidationErr("source_ref", "node_id is missing from artifact")
	}
	if artifact.Revision <= 0 {
		return areaValidationErr("source_ref", "revision must be positive")
	}
	return nil
}

func buildMetadata(artifactContent json.RawMessage, sourceRoom string, override json.RawMessage) json.RawMessage {
	meta := map[string]interface{}{}

	// Extract title from artifact content.
	var obj map[string]interface{}
	if json.Unmarshal(artifactContent, &obj) == nil {
		for _, key := range []string{"title", "topic", "name"} {
			if v, ok := obj[key]; ok {
				if s, ok := v.(string); ok {
					meta["title"] = s
					break
				}
			}
		}
	}
	if _, ok := meta["title"]; !ok {
		meta["title"] = "Untitled"
	}

	if sourceRoom != "" {
		meta["source_room"] = sourceRoom
	}

	// Merge override.
	if len(override) > 0 {
		var ov map[string]interface{}
		if json.Unmarshal(override, &ov) == nil {
			for k, v := range ov {
				meta[k] = v
			}
		}
	}

	b, _ := json.Marshal(meta)
	return b
}
