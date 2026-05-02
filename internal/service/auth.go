package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// AuthStore abstracts persistence for user accounts and roles.
type AuthStore interface {
	CreateUser(ctx context.Context, p CreateUserParams) (*UserInfo, error)
	GetUserByEmail(ctx context.Context, email string) (*UserInfo, error)
	GetUserByID(ctx context.Context, userID string) (*UserInfo, error)
	GetUserAreaRoles(ctx context.Context, userID string) ([]UserAreaRole, error)
	CreateAreaRole(ctx context.Context, p CreateAreaRoleParams) error
}

// --- DTOs ---

type CreateUserParams struct {
	Email        string
	PasswordHash string
	DisplayName  string
	// AuthProvider records how this user signed up. Defaults to 'password'
	// in the migration; auto-provisioned Google users get 'google' instead.
	AuthProvider string
}

type UserInfo struct {
	UserID       string    `json:"user_id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"` // never expose
	DisplayName  string    `json:"display_name"`
	CreatedAt    time.Time `json:"created_at"`
}

type UserAreaRole struct {
	UserID           string   `json:"user_id"`
	AreaID           string   `json:"area_id"`
	Role             string   `json:"role"`
	AccessibleRooms  []string `json:"accessible_rooms"`
	GrantedBy        string   `json:"granted_by,omitempty"`
	GrantedAt        time.Time `json:"granted_at"`
}

type CreateAreaRoleParams struct {
	UserID          string
	AreaID          string
	Role            string
	AccessibleRooms []string
	GrantedBy       string
}

// --- Request / Response types ---

type RegisterReq struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
}

type RegisterResp struct {
	UserID string `json:"user_id"`
	Token  string `json:"token"`
}

type LoginReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type LoginResp struct {
	UserID string `json:"user_id"`
	Token  string `json:"token"`
}

type BootstrapReq struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	AreaID      string `json:"area_id"`
}

type BootstrapResp struct {
	UserID string `json:"user_id"`
	Token  string `json:"token"`
}

type JWTClaims struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	jwt.RegisteredClaims
}

// --- Errors ---

var (
	ErrAuthInvalidCredentials = errors.New("invalid email or password")
	ErrAuthEmailTaken         = errors.New("email already registered")
)

// --- Service ---

// AuthService handles user registration, login, and JWT management.
type AuthService struct {
	store           AuthStore
	jwtSecret       []byte
	googleValidator GoogleIDTokenValidator
	googleAudiences []string
}

// NewAuthService creates an AuthService.
func NewAuthService(store AuthStore, jwtSecret []byte) *AuthService {
	return &AuthService{store: store, jwtSecret: jwtSecret}
}

// Register creates a new user and returns a JWT.
func (s *AuthService) Register(ctx context.Context, req RegisterReq) (*RegisterResp, error) {
	if req.Email == "" {
		return nil, validationErr("email", "required")
	}
	if req.Password == "" {
		return nil, validationErr("password", "required")
	}
	if len(req.Password) < 6 {
		return nil, validationErr("password", "minimum 6 characters")
	}
	if req.DisplayName == "" {
		req.DisplayName = req.Email
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), 10)
	if err != nil {
		return nil, err
	}

	user, err := s.store.CreateUser(ctx, CreateUserParams{
		Email:        req.Email,
		PasswordHash: string(hash),
		DisplayName:  req.DisplayName,
	})
	if err != nil {
		if errors.Is(err, ErrAlreadyExists) {
			return nil, ErrAuthEmailTaken
		}
		return nil, err
	}

	token, err := s.signJWT(user.UserID, user.Email)
	if err != nil {
		return nil, err
	}

	return &RegisterResp{UserID: user.UserID, Token: token}, nil
}

// Login verifies credentials and returns a JWT.
func (s *AuthService) Login(ctx context.Context, req LoginReq) (*LoginResp, error) {
	if req.Email == "" || req.Password == "" {
		return nil, validationErr("credentials", "email and password required")
	}

	user, err := s.store.GetUserByEmail(ctx, req.Email)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrAuthInvalidCredentials
		}
		return nil, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		return nil, ErrAuthInvalidCredentials
	}

	token, err := s.signJWT(user.UserID, user.Email)
	if err != nil {
		return nil, err
	}

	return &LoginResp{UserID: user.UserID, Token: token}, nil
}

// Bootstrap creates a user and assigns them as admin of an existing area.
// Protected by MATRIX_DEPLOY_TOKEN. Used to bridge old X-Caller-ID auth to new user system.
func (s *AuthService) Bootstrap(ctx context.Context, req BootstrapReq) (*BootstrapResp, error) {
	if req.Email == "" || req.Password == "" || req.AreaID == "" {
		return nil, validationErr("bootstrap", "email, password, and area_id required")
	}
	if len(req.Password) < 6 {
		return nil, validationErr("password", "minimum 6 characters")
	}
	if req.DisplayName == "" {
		req.DisplayName = req.Email
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), 10)
	if err != nil {
		return nil, err
	}

	// Create user (or get existing by email).
	user, err := s.store.CreateUser(ctx, CreateUserParams{
		Email:        req.Email,
		PasswordHash: string(hash),
		DisplayName:  req.DisplayName,
	})
	if err != nil {
		if errors.Is(err, ErrAlreadyExists) {
			// User exists, get them.
			user, err = s.store.GetUserByEmail(ctx, req.Email)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}

	// Assign admin role for the area (idempotent).
	if err := s.store.CreateAreaRole(ctx, CreateAreaRoleParams{
		UserID:    user.UserID,
		AreaID:    req.AreaID,
		Role:      "admin",
		GrantedBy: "bootstrap",
	}); err != nil && !errors.Is(err, ErrAlreadyExists) {
		return nil, err
	}

	token, err := s.signJWT(user.UserID, user.Email)
	if err != nil {
		return nil, err
	}

	return &BootstrapResp{UserID: user.UserID, Token: token}, nil
}

// ParseJWT validates a JWT string and returns claims.
func (s *AuthService) ParseJWT(tokenStr string) (*JWTClaims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &JWTClaims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return s.jwtSecret, nil
	})
	if err != nil {
		return nil, ErrUnauthorized
	}
	claims, ok := token.Claims.(*JWTClaims)
	if !ok || !token.Valid {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

// GetUserRoles returns all area roles for a user.
func (s *AuthService) GetUserRoles(ctx context.Context, userID string) ([]UserAreaRole, error) {
	return s.store.GetUserAreaRoles(ctx, userID)
}

// HashToken returns the SHA-256 hex hash of a raw token string.
// Used for Agent Token hashing (not bcrypt — tokens are high-entropy random values).
func HashToken(rawToken string) string {
	h := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(h[:])
}

func (s *AuthService) signJWT(userID, email string) (string, error) {
	now := time.Now()
	claims := JWTClaims{
		UserID: userID,
		Email:  email,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(now),
			Issuer:    "matrix",
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.jwtSecret)
}
