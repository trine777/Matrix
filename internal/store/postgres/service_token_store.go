package pgstore

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/windborneos/matrix/internal/service"
)

// ServiceTokenStore implements service.ServiceTokenStore on top of the
// service_tokens table (migration 031).
type ServiceTokenStore struct {
	pool Pool
}

func NewServiceTokenStore(pool Pool) *ServiceTokenStore {
	return &ServiceTokenStore{pool: pool}
}

const serviceTokenCols = `
	name, caller_pattern, COALESCE(description, ''), created_at,
	COALESCE(created_by, ''), revoked_at`

func (s *ServiceTokenStore) CreateServiceToken(ctx context.Context, p service.CreateServiceTokenParams) (*service.ServiceTokenInfo, error) {
	row := s.pool.QueryRow(ctx,
		`INSERT INTO service_tokens (name, token_hash, caller_pattern, description, created_by)
		 VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''))
		 RETURNING `+serviceTokenCols,
		p.Name, p.TokenHash, p.CallerPattern, p.Description, p.CreatedBy,
	)
	info, err := scanServiceToken(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, service.ErrAlreadyExists
		}
		return nil, err
	}
	return info, nil
}

func (s *ServiceTokenStore) GetServiceTokenByHash(ctx context.Context, hash string) (*service.ServiceTokenInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+serviceTokenCols+` FROM service_tokens WHERE token_hash = $1`, hash)
	info, err := scanServiceToken(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	return info, err
}

func (s *ServiceTokenStore) GetServiceTokenByName(ctx context.Context, name string) (*service.ServiceTokenInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+serviceTokenCols+` FROM service_tokens WHERE name = $1`, name)
	info, err := scanServiceToken(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	return info, err
}

func (s *ServiceTokenStore) ListServiceTokens(ctx context.Context) ([]service.ServiceTokenInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+serviceTokenCols+` FROM service_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []service.ServiceTokenInfo{}
	for rows.Next() {
		info, err := scanServiceTokenRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *info)
	}
	return out, rows.Err()
}

func (s *ServiceTokenStore) RevokeServiceToken(ctx context.Context, name string) error {
	cmd, err := s.pool.Exec(ctx,
		`UPDATE service_tokens SET revoked_at = now()
		 WHERE name = $1 AND revoked_at IS NULL`, name)
	if err != nil {
		return err
	}
	if cmd.RowsAffected() == 0 {
		return service.ErrNotFound
	}
	return nil
}

func scanServiceToken(row pgx.Row) (*service.ServiceTokenInfo, error) {
	var info service.ServiceTokenInfo
	var revokedAt *time.Time
	if err := row.Scan(
		&info.Name, &info.CallerPattern, &info.Description,
		&info.CreatedAt, &info.CreatedBy, &revokedAt,
	); err != nil {
		return nil, err
	}
	info.RevokedAt = revokedAt
	return &info, nil
}

func scanServiceTokenRow(rows pgx.Rows) (*service.ServiceTokenInfo, error) {
	var info service.ServiceTokenInfo
	var revokedAt *time.Time
	if err := rows.Scan(
		&info.Name, &info.CallerPattern, &info.Description,
		&info.CreatedAt, &info.CreatedBy, &revokedAt,
	); err != nil {
		return nil, err
	}
	info.RevokedAt = revokedAt
	return &info, nil
}
