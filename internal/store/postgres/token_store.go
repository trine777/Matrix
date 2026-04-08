package pgstore

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/windborneos/matrix/internal/service"
)

// TokenStore implements service.TokenStore using PostgreSQL.
type TokenStore struct {
	pool Pool
}

// NewTokenStore creates a TokenStore.
func NewTokenStore(pool Pool) *TokenStore {
	return &TokenStore{pool: pool}
}

func (s *TokenStore) CreateToken(ctx context.Context, p service.CreateTokenParams) (*service.TokenInfo, error) {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO agent_tokens (token_id, area_id, created_by, display_name, token_hash,
		  scope_rooms, scope_task_types, permission_level, max_concurrency, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		p.TokenID, p.AreaID, p.CreatedBy, p.DisplayName, p.TokenHash,
		p.ScopeRooms, p.ScopeTaskTypes, p.PermissionLevel, p.MaxConcurrency, p.ExpiresAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, service.ErrAlreadyExists
		}
		return nil, err
	}
	return &service.TokenInfo{
		TokenID:         p.TokenID,
		AreaID:          p.AreaID,
		CreatedBy:       p.CreatedBy,
		DisplayName:     p.DisplayName,
		ScopeRooms:      p.ScopeRooms,
		ScopeTaskTypes:  p.ScopeTaskTypes,
		PermissionLevel: p.PermissionLevel,
		MaxConcurrency:  p.MaxConcurrency,
		Status:          "active",
		ExpiresAt:       p.ExpiresAt,
	}, nil
}

func (s *TokenStore) ListTokensByCreator(ctx context.Context, creatorID, areaID string) ([]service.TokenInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT token_id, area_id, created_by, display_name, scope_rooms, scope_task_types,
		  permission_level, max_concurrency, status, expires_at, created_at
		 FROM agent_tokens WHERE created_by = $1 AND area_id = $2
		 ORDER BY created_at DESC`, creatorID, areaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTokenRows(rows)
}

func (s *TokenStore) GetToken(ctx context.Context, tokenID string) (*service.TokenInfo, error) {
	return s.scanOneToken(ctx,
		`SELECT token_id, area_id, created_by, display_name, scope_rooms, scope_task_types,
		  permission_level, max_concurrency, status, expires_at, created_at
		 FROM agent_tokens WHERE token_id = $1`, tokenID)
}

func (s *TokenStore) GetTokenByHash(ctx context.Context, tokenHash string) (*service.TokenInfo, error) {
	return s.scanOneToken(ctx,
		`SELECT token_id, area_id, created_by, display_name, scope_rooms, scope_task_types,
		  permission_level, max_concurrency, status, expires_at, created_at
		 FROM agent_tokens WHERE token_hash = $1 AND status = 'active'`, tokenHash)
}

func (s *TokenStore) GetTokenHash(ctx context.Context, tokenID string) (string, error) {
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT token_hash FROM agent_tokens WHERE token_id = $1`, tokenID).Scan(&hash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", service.ErrNotFound
		}
		return "", err
	}
	return hash, nil
}

func (s *TokenStore) UpdateTokenStatus(ctx context.Context, tokenID, status string, revokedAt *time.Time) error {
	if revokedAt != nil {
		_, err := s.pool.Exec(ctx,
			`UPDATE agent_tokens SET status = $2, revoked_at = $3 WHERE token_id = $1`,
			tokenID, status, revokedAt)
		return err
	}
	_, err := s.pool.Exec(ctx,
		`UPDATE agent_tokens SET status = $2 WHERE token_id = $1`, tokenID, status)
	return err
}

func (s *TokenStore) UpsertAuthRegistry(ctx context.Context, agentID, roomDefID, credHash string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO auth_registry (agent_id, room_definition_id, credential_hash, status)
		 VALUES ($1, $2, $3, 'active')
		 ON CONFLICT (agent_id, room_definition_id) DO UPDATE SET credential_hash = $3, status = 'active'`,
		agentID, roomDefID, credHash)
	return err
}

func (s *TokenStore) DeleteAuthRegistryByAgent(ctx context.Context, agentID string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM auth_registry WHERE agent_id = $1`, agentID)
	return err
}

func (s *TokenStore) GetUserAreaRole(ctx context.Context, userID, areaID string) (*service.UserAreaRole, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT user_id, area_id, role, accessible_rooms, granted_by, granted_at
		 FROM user_area_roles WHERE user_id = $1 AND area_id = $2
		 ORDER BY CASE role WHEN 'admin' THEN 0 ELSE 1 END LIMIT 1`,
		userID, areaID)
	var r service.UserAreaRole
	var grantedBy *string
	if err := row.Scan(&r.UserID, &r.AreaID, &r.Role, &r.AccessibleRooms, &grantedBy, &r.GrantedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}
	if grantedBy != nil {
		r.GrantedBy = *grantedBy
	}
	return &r, nil
}

// --- helpers ---

func (s *TokenStore) scanOneToken(ctx context.Context, query string, args ...any) (*service.TokenInfo, error) {
	row := s.pool.QueryRow(ctx, query, args...)
	var t service.TokenInfo
	if err := row.Scan(&t.TokenID, &t.AreaID, &t.CreatedBy, &t.DisplayName,
		&t.ScopeRooms, &t.ScopeTaskTypes, &t.PermissionLevel, &t.MaxConcurrency,
		&t.Status, &t.ExpiresAt, &t.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}
	return &t, nil
}

func scanTokenRows(rows pgx.Rows) ([]service.TokenInfo, error) {
	var tokens []service.TokenInfo
	for rows.Next() {
		var t service.TokenInfo
		if err := rows.Scan(&t.TokenID, &t.AreaID, &t.CreatedBy, &t.DisplayName,
			&t.ScopeRooms, &t.ScopeTaskTypes, &t.PermissionLevel, &t.MaxConcurrency,
			&t.Status, &t.ExpiresAt, &t.CreatedAt); err != nil {
			return nil, err
		}
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}
