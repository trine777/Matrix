package pgstore

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/windborneos/matrix/internal/service"
)

// SessionStore implements service.SessionStore using PostgreSQL.
// Backs migration 023 tables: sessions + magic_link_tokens.
type SessionStore struct {
	pool Pool
}

func NewSessionStore(pool Pool) *SessionStore {
	return &SessionStore{pool: pool}
}

// --- Magic links ---

func (s *SessionStore) CreateMagicLink(ctx context.Context, p service.CreateMagicLinkParams) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO magic_link_tokens (token_hash, email, expires_at, ip_addr)
		 VALUES ($1, $2, $3, NULLIF($4, '')::INET)`,
		p.TokenHash, p.Email, p.ExpiresAt, p.IPAddr)
	return err
}

// ConsumeMagicLink atomically marks a token used and returns the email.
// Returns service.ErrNotFound for unknown / expired / already-used tokens
// (uniform error to avoid leaking which case fired).
func (s *SessionStore) ConsumeMagicLink(ctx context.Context, tokenHash string, now time.Time) (string, error) {
	row := s.pool.QueryRow(ctx,
		`UPDATE magic_link_tokens
		    SET used_at = $2
		  WHERE token_hash = $1
		    AND used_at IS NULL
		    AND expires_at > $2
		 RETURNING email`,
		tokenHash, now)
	var email string
	if err := row.Scan(&email); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", service.ErrNotFound
		}
		return "", err
	}
	return email, nil
}

// --- Sessions ---

func (s *SessionStore) CreateSession(ctx context.Context, p service.CreateSessionParams) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO sessions (session_id, user_id, expires_at, user_agent, ip_addr)
		 VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, '')::INET)`,
		p.SessionID, p.UserID, p.ExpiresAt, p.UserAgent, p.IPAddr)
	return err
}

func (s *SessionStore) GetSession(ctx context.Context, sessionID string, now time.Time) (*service.SessionInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT session_id, user_id, expires_at
		   FROM sessions
		  WHERE session_id = $1
		    AND revoked_at IS NULL
		    AND expires_at > $2`,
		sessionID, now)
	var info service.SessionInfo
	if err := row.Scan(&info.SessionID, &info.UserID, &info.ExpiresAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrUnauthorized
		}
		return nil, err
	}
	return &info, nil
}

func (s *SessionStore) RevokeSession(ctx context.Context, sessionID string, now time.Time) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE sessions SET revoked_at = $2 WHERE session_id = $1 AND revoked_at IS NULL`,
		sessionID, now)
	return err
}
