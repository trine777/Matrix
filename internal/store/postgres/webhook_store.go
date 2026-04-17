package pgstore

import (
	"context"
	"time"

	"github.com/windborneos/matrix/internal/service"
)

// WebhookStore implements service.WebhookStore.
type WebhookStore struct {
	pool Pool
	repo *Repository
}

func NewWebhookStore(pool Pool, repo *Repository) *WebhookStore {
	return &WebhookStore{pool: pool, repo: repo}
}

func (s *WebhookStore) InsertWebhookEvent(ctx context.Context, p service.InsertWebhookEventParams) error {
	q := s.repo.Queries()
	_, err := q.InsertWebhookEvent(ctx, InsertWebhookEventParams{
		EventID:    p.EventID,
		Source:     p.Source,
		EventType:  p.EventType,
		DeliveryID: optText(p.DeliveryID),
		CommitSha:  optText(p.CommitSHA),
		Action:     optText(p.Action),
		Conclusion: optText(p.Conclusion),
		TargetUrl:  optText(p.TargetURL),
		Payload:    p.Payload,
	})
	return err
}

func (s *WebhookStore) ListWebhookEventsByTaskID(ctx context.Context, taskID string) ([]service.WebhookEventItem, error) {
	q := s.repo.Queries()
	rows, err := q.ListWebhookEventsByTaskID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	out := make([]service.WebhookEventItem, len(rows))
	for i, r := range rows {
		out[i] = rowToWebhookEventItem(r)
	}
	return out, nil
}

func (s *WebhookStore) ListWebhookEventsByCommitSHA(ctx context.Context, sha string) ([]service.WebhookEventItem, error) {
	q := s.repo.Queries()
	rows, err := q.ListWebhookEventsByCommitSHA(ctx, optText(sha))
	if err != nil {
		return nil, err
	}
	out := make([]service.WebhookEventItem, len(rows))
	for i, r := range rows {
		out[i] = rowToWebhookEventItem(r)
	}
	return out, nil
}

func rowToWebhookEventItem(r WebhookEvent) service.WebhookEventItem {
	return service.WebhookEventItem{
		EventID:    r.EventID,
		Source:     r.Source,
		EventType:  r.EventType,
		DeliveryID: r.DeliveryID.String,
		CommitSHA:  r.CommitSha.String,
		Action:     r.Action.String,
		Conclusion: r.Conclusion.String,
		TargetURL:  r.TargetUrl.String,
		Payload:    r.Payload,
		ReceivedAt: r.ReceivedAt.UTC().Format(time.RFC3339),
	}
}
