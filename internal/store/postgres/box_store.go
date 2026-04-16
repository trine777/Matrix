package pgstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/windborneos/matrix/internal/service"
)

// BoxStore implements service.BoxStore backed by PostgreSQL.
type BoxStore struct {
	pool Pool
	repo *Repository
}

// NewBoxStore creates a BoxStore.
func NewBoxStore(pool Pool, repo *Repository) *BoxStore {
	return &BoxStore{pool: pool, repo: repo}
}

func (s *BoxStore) CreateBox(ctx context.Context, p service.CreateBoxParams) (*service.BoxInfo, error) {
	q := s.repo.Queries()
	policy := p.StoragePolicy
	if len(policy) == 0 {
		policy = json.RawMessage(`{"allowed_formats":["json","markdown"],"max_items":1000}`)
	}
	row, err := q.CreateBox(ctx, CreateBoxParams{
		BoxID:         genID("box-"),
		BoxKey:        p.BoxKey,
		Version:       1,
		OwnerType:     p.OwnerType,
		OwnerID:       p.OwnerID,
		StoragePolicy: policy,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, service.ErrAreaConflict
		}
		return nil, err
	}
	return boxToInfo(row), nil
}

func (s *BoxStore) GetBox(ctx context.Context, boxID string) (*service.BoxInfo, error) {
	q := s.repo.Queries()
	row, err := q.GetBox(ctx, boxID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	return boxToInfo(row), nil
}

func (s *BoxStore) GetBoxByOwner(ctx context.Context, ownerType, ownerID string) (*service.BoxInfo, error) {
	q := s.repo.Queries()
	row, err := q.GetBoxByOwner(ctx, GetBoxByOwnerParams{
		OwnerType: ownerType,
		OwnerID:   ownerID,
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	return boxToInfo(row), nil
}

func (s *BoxStore) SealBox(ctx context.Context, boxID string) error {
	q := s.repo.Queries()
	return q.SealBox(ctx, boxID)
}

func (s *BoxStore) CreateItem(ctx context.Context, p service.CreateItemParams) (*service.BoxItemInfo, error) {
	q := s.repo.Queries()
	row, err := q.CreateBoxItem(ctx, CreateBoxItemParams{
		ItemID:      genID("item-"),
		BoxID:       p.BoxID,
		SourceType:  p.SourceType,
		SourceRef:   p.SourceRef,
		Format:      p.Format,
		Content:     []byte(p.Content),
		ContentHash: p.ContentHash,
		BlobRef:     optText(p.BlobRef),
		Metadata:    p.Metadata,
		StoredBy:    p.StoredBy,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, service.ErrAreaConflict
		}
		return nil, err
	}
	return boxItemToInfo(row), nil
}

func (s *BoxStore) ListItems(ctx context.Context, boxID string, filter service.ListItemsFilter) ([]service.BoxItemSummary, error) {
	// Build dynamic query using source_ref JSONB operators.
	var sb strings.Builder
	args := []interface{}{boxID}
	argIdx := 2

	// Select columns: optionally include content.
	cols := `item_id, format, source_type, source_ref, metadata, stored_at, status`
	if filter.IncludeContent {
		cols += `, content`
	}
	sb.WriteString(fmt.Sprintf(`SELECT %s FROM box_items WHERE box_id = $1 AND status != 'deleted'`, cols))

	if filter.RoomKey != "" {
		sb.WriteString(fmt.Sprintf(` AND source_ref->>'room_key' = $%d`, argIdx))
		args = append(args, filter.RoomKey)
		argIdx++
	}
	if filter.TaskType != "" {
		sb.WriteString(fmt.Sprintf(` AND source_ref->>'task_type' = $%d`, argIdx))
		args = append(args, filter.TaskType)
		argIdx++
	}
	if filter.NodeID != "" {
		sb.WriteString(fmt.Sprintf(` AND source_ref->>'node_id' = $%d`, argIdx))
		args = append(args, filter.NodeID)
		argIdx++
	}
	// Generic ref.* filters — key names are already validated in the service layer.
	for key, val := range filter.RefFilters {
		sb.WriteString(fmt.Sprintf(` AND source_ref->>'%s' = $%d`, key, argIdx))
		args = append(args, val)
		argIdx++
	}
	if filter.Since != nil {
		sb.WriteString(fmt.Sprintf(` AND stored_at >= $%d`, argIdx))
		args = append(args, *filter.Since)
		argIdx++
	}
	if filter.Until != nil {
		sb.WriteString(fmt.Sprintf(` AND stored_at <= $%d`, argIdx))
		args = append(args, *filter.Until)
		argIdx++
	}

	if filter.Latest {
		// Two dedup strategies:
		// 1. Items with doc_key: DISTINCT ON doc_key, ORDER BY revision DESC (stored_at fallback)
		// 2. Items without doc_key: DISTINCT ON (room_key, task_id, node_id), ORDER BY revision DESC
		sb.WriteString(` AND item_id IN (
			SELECT DISTINCT ON (source_ref->>'doc_key') item_id
			FROM box_items
			WHERE box_id = $1 AND status != 'deleted' AND source_ref->>'doc_key' IS NOT NULL
			ORDER BY source_ref->>'doc_key', COALESCE((source_ref->>'revision')::int, 0) DESC, stored_at DESC
		) OR (source_ref->>'doc_key' IS NULL AND item_id IN (
			SELECT DISTINCT ON (source_ref->>'room_key', source_ref->>'task_id', source_ref->>'node_id') item_id
			FROM box_items
			WHERE box_id = $1 AND status != 'deleted' AND source_ref->>'doc_key' IS NULL
			ORDER BY source_ref->>'room_key', source_ref->>'task_id', source_ref->>'node_id', COALESCE((source_ref->>'revision')::int, 0) DESC, stored_at DESC
		))`)
	}

	sb.WriteString(` ORDER BY stored_at DESC`)

	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	sb.WriteString(fmt.Sprintf(` LIMIT $%d OFFSET $%d`, argIdx, argIdx+1))
	args = append(args, limit, filter.Offset)

	rows, err := s.pool.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []service.BoxItemSummary
	for rows.Next() {
		var item service.BoxItemSummary
		if filter.IncludeContent {
			var content []byte
			if err := rows.Scan(&item.ItemID, &item.Format, &item.SourceType, &item.SourceRef, &item.Metadata, &item.StoredAt, &item.Status, &content); err != nil {
				return nil, err
			}
			item.Content = content
		} else {
			if err := rows.Scan(&item.ItemID, &item.Format, &item.SourceType, &item.SourceRef, &item.Metadata, &item.StoredAt, &item.Status); err != nil {
				return nil, err
			}
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []service.BoxItemSummary{}
	}
	return out, nil
}

func (s *BoxStore) Summary(ctx context.Context, boxID string) (*service.BoxSummary, error) {
	summary := &service.BoxSummary{
		BoxID:  boxID,
		ByRoom: make(map[string]int),
		ByNode: make(map[string]int),
	}

	// Total items.
	var total int64
	err := s.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM box_items WHERE box_id = $1 AND status != 'deleted'`, boxID).Scan(&total)
	if err != nil {
		return nil, err
	}
	summary.TotalItems = int(total)

	// By room.
	rows, err := s.pool.Query(ctx,
		`SELECT source_ref->>'room_key', COUNT(*) FROM box_items WHERE box_id = $1 AND status != 'deleted' AND source_ref->>'room_key' IS NOT NULL GROUP BY source_ref->>'room_key'`, boxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var cnt int64
		if err := rows.Scan(&key, &cnt); err != nil {
			return nil, err
		}
		summary.ByRoom[key] = int(cnt)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// By node.
	rows2, err := s.pool.Query(ctx,
		`SELECT source_ref->>'node_id', COUNT(*) FROM box_items WHERE box_id = $1 AND status != 'deleted' AND source_ref->>'node_id' IS NOT NULL GROUP BY source_ref->>'node_id'`, boxID)
	if err != nil {
		return nil, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var key string
		var cnt int64
		if err := rows2.Scan(&key, &cnt); err != nil {
			return nil, err
		}
		summary.ByNode[key] = int(cnt)
	}
	if err := rows2.Err(); err != nil {
		return nil, err
	}

	// Latest stored_at.
	var latestAt *time.Time
	err = s.pool.QueryRow(ctx,
		`SELECT MAX(stored_at) FROM box_items WHERE box_id = $1 AND status != 'deleted'`, boxID).Scan(&latestAt)
	if err == nil && latestAt != nil {
		summary.LatestStoredAt = latestAt
	}

	return summary, nil
}

func (s *BoxStore) GetItem(ctx context.Context, itemID string) (*service.BoxItemInfo, error) {
	q := s.repo.Queries()
	row, err := q.GetBoxItem(ctx, itemID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	return boxItemToInfo(row), nil
}

func (s *BoxStore) CountItems(ctx context.Context, boxID string) (int, error) {
	q := s.repo.Queries()
	count, err := q.CountBoxItems(ctx, boxID)
	if err != nil {
		return 0, err
	}
	return int(count), nil
}

func (s *BoxStore) RecordConsume(ctx context.Context, p service.ConsumeParams) error {
	q := s.repo.Queries()
	return q.RecordBoxConsume(ctx, RecordBoxConsumeParams{
		ConsumeID:    genID("consume-"),
		ItemID:       p.ItemID,
		ConsumerType: p.ConsumerType,
		ConsumerID:   p.ConsumerID,
		Purpose:      optText(p.Purpose),
	})
}

func (s *BoxStore) MarkItemConsumed(ctx context.Context, itemID string) error {
	q := s.repo.Queries()
	return q.MarkItemConsumed(ctx, itemID)
}

// --- helpers ---

func boxToInfo(r Box) *service.BoxInfo {
	return &service.BoxInfo{
		BoxID:         r.BoxID,
		BoxKey:        r.BoxKey,
		Version:       int(r.Version),
		OwnerType:     r.OwnerType,
		OwnerID:       r.OwnerID,
		StoragePolicy: r.StoragePolicy,
		Status:        r.Status,
		CreatedAt:     r.CreatedAt,
	}
}

func boxItemToInfo(r BoxItem) *service.BoxItemInfo {
	var blobRef string
	if r.BlobRef.Valid {
		blobRef = r.BlobRef.String
	}
	return &service.BoxItemInfo{
		ItemID:      r.ItemID,
		BoxID:       r.BoxID,
		SourceType:  r.SourceType,
		SourceRef:   r.SourceRef,
		Format:      r.Format,
		Content:     json.RawMessage(r.Content),
		ContentHash: r.ContentHash,
		BlobRef:     blobRef,
		Metadata:    r.Metadata,
		StoredAt:    r.StoredAt,
		Status:      r.Status,
		StoredBy:    r.StoredBy,
	}
}
