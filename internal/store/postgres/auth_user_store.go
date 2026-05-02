package pgstore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/windborneos/matrix/internal/service"
)

// AuthUserStore implements service.AuthStore using PostgreSQL.
type AuthUserStore struct {
	pool Pool
}

// NewAuthUserStore creates an AuthUserStore.
func NewAuthUserStore(pool Pool) *AuthUserStore {
	return &AuthUserStore{pool: pool}
}

func (s *AuthUserStore) CreateUser(ctx context.Context, p service.CreateUserParams) (*service.UserInfo, error) {
	id := genID("usr-")
	provider := p.AuthProvider
	if provider == "" {
		provider = "password"
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO users (user_id, email, password_hash, display_name, auth_provider) VALUES ($1, $2, $3, $4, $5)`,
		id, p.Email, p.PasswordHash, p.DisplayName, provider,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, service.ErrAlreadyExists
		}
		return nil, err
	}
	return &service.UserInfo{
		UserID:      id,
		Email:       p.Email,
		DisplayName: p.DisplayName,
	}, nil
}

func (s *AuthUserStore) GetUserByEmail(ctx context.Context, email string) (*service.UserInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT user_id, email, password_hash, display_name, created_at FROM users WHERE email = $1`, email)
	var u service.UserInfo
	if err := row.Scan(&u.UserID, &u.Email, &u.PasswordHash, &u.DisplayName, &u.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

func (s *AuthUserStore) GetUserByID(ctx context.Context, userID string) (*service.UserInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT user_id, email, password_hash, display_name, created_at FROM users WHERE user_id = $1`, userID)
	var u service.UserInfo
	if err := row.Scan(&u.UserID, &u.Email, &u.PasswordHash, &u.DisplayName, &u.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

func (s *AuthUserStore) GetUserAreaRoles(ctx context.Context, userID string) ([]service.UserAreaRole, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT user_id, area_id, role, accessible_rooms, granted_by, granted_at
		 FROM user_area_roles WHERE user_id = $1 ORDER BY granted_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var roles []service.UserAreaRole
	for rows.Next() {
		var r service.UserAreaRole
		var grantedBy *string
		if err := rows.Scan(&r.UserID, &r.AreaID, &r.Role, &r.AccessibleRooms, &grantedBy, &r.GrantedAt); err != nil {
			return nil, err
		}
		if grantedBy != nil {
			r.GrantedBy = *grantedBy
		}
		roles = append(roles, r)
	}
	return roles, rows.Err()
}

func (s *AuthUserStore) CreateAreaRole(ctx context.Context, p service.CreateAreaRoleParams) error {
	rooms := p.AccessibleRooms
	if rooms == nil {
		rooms = []string{}
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO user_area_roles (user_id, area_id, role, accessible_rooms, granted_by)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (user_id, area_id, role) DO NOTHING`,
		p.UserID, p.AreaID, p.Role, rooms, p.GrantedBy,
	)
	return err
}
