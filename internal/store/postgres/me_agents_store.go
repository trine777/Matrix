package pgstore

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/windborneos/matrix/internal/service"
)

// MyAgentStore implements service.MyAgentStore on top of the existing
// agent_lineages table (extended by migration 028 with display_name,
// default_seat_role, agent_secret_hash, owner_user_id from D36).
type MyAgentStore struct {
	pool Pool
}

func NewMyAgentStore(pool Pool) *MyAgentStore {
	return &MyAgentStore{pool: pool}
}

func (s *MyAgentStore) CreateAgent(ctx context.Context, p service.CreateAgentParams) (*service.AgentInfo, error) {
	row := s.pool.QueryRow(ctx,
		`INSERT INTO agent_lineages (agent_id, owner_user_id, display_name, default_seat_role, agent_secret_hash)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING agent_id, owner_user_id, display_name, default_seat_role, created_at, updated_at`,
		p.AgentID, p.OwnerUserID, p.DisplayName, p.DefaultSeatRole, p.SecretHash,
	)
	return scanAgent(row)
}

func (s *MyAgentStore) ListAgentsByOwner(ctx context.Context, ownerUserID string) ([]service.AgentInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT agent_id, owner_user_id, display_name, default_seat_role, created_at, updated_at
		 FROM agent_lineages
		 WHERE owner_user_id = $1
		 ORDER BY created_at DESC`, ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []service.AgentInfo{}
	for rows.Next() {
		a, err := scanAgentRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *MyAgentStore) GetAgentByID(ctx context.Context, agentID string) (*service.AgentInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT agent_id, owner_user_id, display_name, default_seat_role, created_at, updated_at
		 FROM agent_lineages WHERE agent_id = $1`, agentID)
	a, err := scanAgent(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	return a, err
}

func (s *MyAgentStore) GetAgentBySecretHash(ctx context.Context, secretHash string) (*service.AgentInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT agent_id, owner_user_id, display_name, default_seat_role, created_at, updated_at
		 FROM agent_lineages WHERE agent_secret_hash = $1`, secretHash)
	a, err := scanAgent(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	return a, err
}

func (s *MyAgentStore) UpdateAgent(ctx context.Context, agentID string, p service.UpdateAgentParams) (*service.AgentInfo, error) {
	// Build a dynamic SET clause. Only the fields actually provided change;
	// the rest stay untouched. updated_at always bumps.
	sets := []string{"updated_at = now()"}
	args := []any{agentID}
	if p.DisplayName != nil {
		args = append(args, *p.DisplayName)
		sets = append(sets, "display_name = $"+itoa(len(args)))
	}
	if p.DefaultSeatRole != nil {
		args = append(args, *p.DefaultSeatRole)
		sets = append(sets, "default_seat_role = $"+itoa(len(args)))
	}
	q := `UPDATE agent_lineages SET ` + strings.Join(sets, ", ") +
		` WHERE agent_id = $1
		  RETURNING agent_id, owner_user_id, display_name, default_seat_role, created_at, updated_at`
	row := s.pool.QueryRow(ctx, q, args...)
	a, err := scanAgent(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	return a, err
}

func (s *MyAgentStore) DeleteAgent(ctx context.Context, agentID string) error {
	cmd, err := s.pool.Exec(ctx, `DELETE FROM agent_lineages WHERE agent_id = $1`, agentID)
	if err != nil {
		return err
	}
	if cmd.RowsAffected() == 0 {
		return service.ErrNotFound
	}
	return nil
}

// scanAgent / scanAgentRow normalize NULL display_name / default_seat_role
// (legacy rows pre-D36) into empty strings so the service layer doesn't
// have to juggle pointers.

func scanAgent(row pgx.Row) (*service.AgentInfo, error) {
	var (
		a               service.AgentInfo
		displayName     *string
		defaultSeatRole *string
		ownerUserID     *string
	)
	if err := row.Scan(&a.AgentID, &ownerUserID, &displayName, &defaultSeatRole, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	if ownerUserID != nil {
		a.OwnerUserID = *ownerUserID
	}
	if displayName != nil {
		a.DisplayName = *displayName
	}
	if defaultSeatRole != nil {
		a.DefaultSeatRole = *defaultSeatRole
	}
	return &a, nil
}

func scanAgentRow(rows pgx.Rows) (*service.AgentInfo, error) {
	var (
		a               service.AgentInfo
		displayName     *string
		defaultSeatRole *string
		ownerUserID     *string
	)
	if err := rows.Scan(&a.AgentID, &ownerUserID, &displayName, &defaultSeatRole, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	if ownerUserID != nil {
		a.OwnerUserID = *ownerUserID
	}
	if displayName != nil {
		a.DisplayName = *displayName
	}
	if defaultSeatRole != nil {
		a.DefaultSeatRole = *defaultSeatRole
	}
	return &a, nil
}

