package pgstore

import (
	"context"
	"encoding/json"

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
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, service.ErrAreaConflict
		}
		return nil, err
	}
	return boxItemToInfo(row), nil
}

func (s *BoxStore) ListItems(ctx context.Context, boxID string) ([]service.BoxItemSummary, error) {
	q := s.repo.Queries()
	rows, err := q.ListBoxItems(ctx, boxID)
	if err != nil {
		return nil, err
	}
	out := make([]service.BoxItemSummary, len(rows))
	for i, r := range rows {
		out[i] = service.BoxItemSummary{
			ItemID:     r.ItemID,
			Format:     r.Format,
			SourceType: r.SourceType,
			Metadata:   r.Metadata,
			StoredAt:   r.StoredAt,
			Status:     r.Status,
		}
	}
	return out, nil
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
	}
}
