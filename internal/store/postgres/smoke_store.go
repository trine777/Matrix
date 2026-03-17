package pgstore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/service"
)

// SmokeStore implements service.SmokeStore backed by PostgreSQL.
type SmokeStore struct {
	pool Pool
}

// NewSmokeStore creates a SmokeStore backed by the given pool.
func NewSmokeStore(pool Pool) *SmokeStore {
	return &SmokeStore{pool: pool}
}

func (s *SmokeStore) GetReleaseInfo(ctx context.Context, releaseID string) (*service.SmokeRelease, error) {
	r, err := New(s.pool).GetRelease(ctx, releaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sr := &service.SmokeRelease{
		ReleaseID: r.ReleaseID,
		BundleKey: r.BundleKey,
		Status:    string(r.Status),
	}
	if r.PublishProfile.Valid {
		sr.PublishProfile = r.PublishProfile.String
	}
	return sr, nil
}

func (s *SmokeStore) UpdateReleaseStatus(ctx context.Context, releaseID, status, failureReason string) error {
	_, err := New(s.pool).UpdateReleaseStatus(ctx, UpdateReleaseStatusParams{
		ReleaseID:     releaseID,
		Status:        ReleaseStatus(status),
		FailureReason: optText(failureReason),
	})
	return err
}

func (s *SmokeStore) CreateSmokeTask(ctx context.Context, p service.CreateSmokeTaskParams) error {
	// Smoke tasks bypass normal lifecycle: status is set directly (e.g. "accepted")
	// and matched_room_definition_id is pre-filled.
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tasks (
			task_id, task_type, requester_id, idempotency_key,
			matched_room_definition_id, input_payload,
			status, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, now(), now())`,
		p.TaskID, p.TaskType, p.RequesterID, p.IdempotencyKey,
		pgtype.Text{String: p.MatchedRoomDefinitionID, Valid: p.MatchedRoomDefinitionID != ""},
		p.InputPayload, p.Status,
	)
	return err
}

func (s *SmokeStore) RegisterSmokeAgent(ctx context.Context, agentID, roomDefID, credentialHash string) error {
	_, err := New(s.pool).CreateAuthEntry(ctx, CreateAuthEntryParams{
		AgentID:          agentID,
		RoomDefinitionID: roomDefID,
		CredentialHash:   credentialHash,
	})
	return err
}

func (s *SmokeStore) DeleteSmokeResources(ctx context.Context, prefix string) error {
	// Escape SQL LIKE wildcards in the prefix to prevent broader-than-intended matches.
	escaped := strings.NewReplacer("%", "\\%", "_", "\\_").Replace(prefix)
	taskPattern := escaped + "%"

	// Delete in FK-dependency order: leaf tables first, then parents.
	// instances created by smoke have task_id matching the pattern.
	instanceQ := `SELECT instance_id FROM room_instances WHERE task_id LIKE $1`
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM execution_event_logs WHERE instance_id IN (`+instanceQ+`) OR task_id LIKE $1`, taskPattern); err != nil {
		return fmt.Errorf("delete smoke event_logs: %w", err)
	}
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM review_records WHERE instance_id IN (`+instanceQ+`)`, taskPattern); err != nil {
		return fmt.Errorf("delete smoke review_records: %w", err)
	}
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM artifacts WHERE instance_id IN (`+instanceQ+`)`, taskPattern); err != nil {
		return fmt.Errorf("delete smoke artifacts: %w", err)
	}
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM seats WHERE instance_id IN (`+instanceQ+`)`, taskPattern); err != nil {
		return fmt.Errorf("delete smoke seats: %w", err)
	}
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM room_instances WHERE task_id LIKE $1`, taskPattern); err != nil {
		return fmt.Errorf("delete smoke instances: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM tasks WHERE task_id LIKE $1`, taskPattern); err != nil {
		return fmt.Errorf("delete smoke tasks: %w", err)
	}
	// Smoke agent uses a fixed ID ("smoke-agent"), delete by exact match.
	if _, err := s.pool.Exec(ctx, `DELETE FROM auth_registry WHERE agent_id = $1`, "smoke-agent"); err != nil {
		return fmt.Errorf("delete smoke agents: %w", err)
	}
	return nil
}
