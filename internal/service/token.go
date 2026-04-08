package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"
)

// TokenStore abstracts persistence for agent tokens and auth_registry sync.
type TokenStore interface {
	CreateToken(ctx context.Context, p CreateTokenParams) (*TokenInfo, error)
	ListTokensByCreator(ctx context.Context, creatorID, areaID string) ([]TokenInfo, error)
	GetToken(ctx context.Context, tokenID string) (*TokenInfo, error)
	UpdateTokenStatus(ctx context.Context, tokenID, status string, revokedAt *time.Time) error
	GetTokenByHash(ctx context.Context, tokenHash string) (*TokenInfo, error)
	GetTokenHash(ctx context.Context, tokenID string) (string, error)

	// auth_registry sync
	UpsertAuthRegistry(ctx context.Context, agentID, roomDefID, credHash string) error
	DeleteAuthRegistryByAgent(ctx context.Context, agentID string) error

	// RBAC lookups (for scope validation)
	GetUserAreaRole(ctx context.Context, userID, areaID string) (*UserAreaRole, error)
}

// --- DTOs ---

type CreateTokenParams struct {
	TokenID         string
	AreaID          string
	CreatedBy       string
	DisplayName     string
	TokenHash       string
	ScopeRooms      []string
	ScopeTaskTypes  []string
	PermissionLevel string
	MaxConcurrency  int
	ExpiresAt       *time.Time
}

type TokenInfo struct {
	TokenID         string     `json:"token_id"`
	AreaID          string     `json:"area_id"`
	CreatedBy       string     `json:"created_by"`
	DisplayName     string     `json:"display_name"`
	ScopeRooms      []string   `json:"scope_rooms"`
	ScopeTaskTypes  []string   `json:"scope_task_types"`
	PermissionLevel string     `json:"permission_level"`
	MaxConcurrency  int        `json:"max_concurrency"`
	Status          string     `json:"status"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

type CreateTokenReq struct {
	AreaID          string   `json:"area_id"`
	DisplayName     string   `json:"display_name"`
	ScopeRooms      []string `json:"scope_rooms"`
	ScopeTaskTypes  []string `json:"scope_task_types"`
	PermissionLevel string   `json:"permission_level"`
	ExpiresInDays   int      `json:"expires_in_days"`
}

type CreateTokenResp struct {
	TokenID string `json:"token_id"`
	Token   string `json:"token"` // raw token, only returned once
	TokenInfo
}

type IntrospectResp struct {
	TokenID         string   `json:"token_id"`
	AreaID          string   `json:"area_id"`
	ScopeRooms      []string `json:"scope_rooms"`
	ScopeTaskTypes  []string `json:"scope_task_types"`
	PermissionLevel string   `json:"permission_level"`
}

type UpdateTokenReq struct {
	Action string `json:"action"` // "suspend" or "resume"
}

// --- Errors ---

var (
	ErrTokenNotFound = errors.New("token not found")
	ErrTokenExpired  = errors.New("token expired")
	ErrTokenRevoked  = errors.New("token revoked or suspended")
	ErrTokenScope    = errors.New("scope exceeds accessible rooms")
)

// --- Service ---

// TokenService handles agent token CRUD and introspection.
type TokenService struct {
	store    TokenStore
	auditSvc *AuditService // optional
}

// NewTokenService creates a TokenService.
func NewTokenService(store TokenStore) *TokenService {
	return &TokenService{store: store}
}

// SetAuditService injects the audit service for token operation logging.
func (s *TokenService) SetAuditService(a *AuditService) {
	s.auditSvc = a
}

// CreateToken creates a new agent token with scope validation (D17-D server-side enforcement).
func (s *TokenService) CreateToken(ctx context.Context, userID string, req CreateTokenReq) (*CreateTokenResp, error) {
	if req.AreaID == "" {
		return nil, validationErr("area_id", "required")
	}
	if req.DisplayName == "" {
		return nil, validationErr("display_name", "required")
	}
	if len(req.ScopeRooms) == 0 {
		return nil, validationErr("scope_rooms", "at least one room required")
	}
	if len(req.ScopeTaskTypes) == 0 {
		return nil, validationErr("scope_task_types", "at least one task type required")
	}
	if req.PermissionLevel == "" {
		req.PermissionLevel = "P2"
	}
	if req.PermissionLevel != "P1" && req.PermissionLevel != "P2" {
		return nil, validationErr("permission_level", "must be P1 or P2")
	}

	// D17-D: Server-side scope enforcement.
	role, err := s.store.GetUserAreaRole(ctx, userID, req.AreaID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, validationErr("area_id", "you have no role in this area")
		}
		return nil, err
	}
	// User role: scope_rooms must be subset of accessible_rooms.
	if role.Role == "user" && len(role.AccessibleRooms) > 0 {
		allowed := make(map[string]bool, len(role.AccessibleRooms))
		for _, r := range role.AccessibleRooms {
			allowed[r] = true
		}
		for _, r := range req.ScopeRooms {
			if !allowed[r] {
				return nil, &ValidationError{Field: "scope_rooms", Message: "room " + r + " not in your accessible_rooms"}
			}
		}
	}
	// Admin: no scope restriction.

	// Generate raw token and hash.
	rawToken := generateRawToken(req.AreaID)
	tokenHash := HashToken(rawToken)

	// Compute expiry.
	var expiresAt *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}

	tokenID := "tok-" + tokenHash[:12] // deterministic from hash, short prefix for readability

	info, err := s.store.CreateToken(ctx, CreateTokenParams{
		TokenID:         tokenID,
		AreaID:          req.AreaID,
		CreatedBy:       userID,
		DisplayName:     req.DisplayName,
		TokenHash:       tokenHash,
		ScopeRooms:      req.ScopeRooms,
		ScopeTaskTypes:  req.ScopeTaskTypes,
		PermissionLevel: req.PermissionLevel,
		MaxConcurrency:  1,
		ExpiresAt:       expiresAt,
	})
	if err != nil {
		return nil, err
	}

	// Sync to auth_registry: token_id as agent_id, sha256(token) as credential_hash.
	for _, room := range req.ScopeRooms {
		if err := s.store.UpsertAuthRegistry(ctx, tokenID, room, tokenHash); err != nil {
			return nil, err
		}
	}

	// H-5: audit trail
	if s.auditSvc != nil {
		s.auditSvc.RecordEvent(ctx, WriteAuditEventParams{
			UserID:    userID,
			AgentID:   tokenID,
			AreaID:    req.AreaID,
			EventType: "token_create",
		})
	}

	return &CreateTokenResp{
		TokenID:   tokenID,
		Token:     rawToken,
		TokenInfo: *info,
	}, nil
}

// ListTokens returns tokens created by the user for an area.
func (s *TokenService) ListTokens(ctx context.Context, userID, areaID string) ([]TokenInfo, error) {
	return s.store.ListTokensByCreator(ctx, userID, areaID)
}

// UpdateToken suspends or resumes a token.
func (s *TokenService) UpdateToken(ctx context.Context, userID, tokenID, action string) error {
	tok, err := s.store.GetToken(ctx, tokenID)
	if err != nil {
		return err
	}
	if tok.CreatedBy != userID {
		// Check if user is admin of the area.
		role, rerr := s.store.GetUserAreaRole(ctx, userID, tok.AreaID)
		if rerr != nil || role.Role != "admin" {
			return ErrForbidden
		}
	}

	switch action {
	case "suspend":
		if tok.Status != "active" {
			return ErrConflict
		}
		if err := s.store.UpdateTokenStatus(ctx, tokenID, "suspended", nil); err != nil {
			return err
		}
		// H-4 fix: remove auth_registry entries so agent can't bypass via request-plugin.
		return s.store.DeleteAuthRegistryByAgent(ctx, tokenID)
	case "resume":
		if tok.Status != "suspended" {
			return ErrConflict
		}
		if err := s.store.UpdateTokenStatus(ctx, tokenID, "active", nil); err != nil {
			return err
		}
		// H-4 fix: restore auth_registry entries using stored token_hash.
		tokenHash, err := s.store.GetTokenHash(ctx, tokenID)
		if err != nil {
			return err
		}
		for _, room := range tok.ScopeRooms {
			if err := s.store.UpsertAuthRegistry(ctx, tokenID, room, tokenHash); err != nil {
				return err
			}
		}
		return nil
	default:
		return validationErr("action", "must be suspend or resume")
	}
}

// RevokeToken permanently revokes a token and removes auth_registry entries.
func (s *TokenService) RevokeToken(ctx context.Context, userID, tokenID string) error {
	tok, err := s.store.GetToken(ctx, tokenID)
	if err != nil {
		return err
	}
	if tok.CreatedBy != userID {
		role, rerr := s.store.GetUserAreaRole(ctx, userID, tok.AreaID)
		if rerr != nil || role.Role != "admin" {
			return ErrForbidden
		}
	}
	if tok.Status == "revoked" {
		return ErrConflict
	}

	now := time.Now()
	if err := s.store.UpdateTokenStatus(ctx, tokenID, "revoked", &now); err != nil {
		return err
	}
	// Clean up auth_registry.
	if err := s.store.DeleteAuthRegistryByAgent(ctx, tokenID); err != nil {
		return err
	}

	// H-5: audit trail
	if s.auditSvc != nil {
		s.auditSvc.RecordEvent(ctx, WriteAuditEventParams{
			UserID:    userID,
			AgentID:   tokenID,
			AreaID:    tok.AreaID,
			EventType: "token_revoke",
		})
	}
	return nil
}

// Introspect validates a raw token and returns its scope.
func (s *TokenService) Introspect(ctx context.Context, rawToken string) (*IntrospectResp, error) {
	tokenHash := HashToken(rawToken)
	tok, err := s.store.GetTokenByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrTokenNotFound
		}
		return nil, err
	}
	if tok.Status != "active" {
		return nil, ErrTokenRevoked
	}
	if tok.ExpiresAt != nil && tok.ExpiresAt.Before(time.Now()) {
		return nil, ErrTokenExpired
	}

	return &IntrospectResp{
		TokenID:         tok.TokenID,
		AreaID:          tok.AreaID,
		ScopeRooms:      tok.ScopeRooms,
		ScopeTaskTypes:  tok.ScopeTaskTypes,
		PermissionLevel: tok.PermissionLevel,
	}, nil
}

// GetUserAreaRole returns the user's role for an area (for authorization checks).
func (s *TokenService) GetUserAreaRole(ctx context.Context, userID, areaID string) (*UserAreaRole, error) {
	return s.store.GetUserAreaRole(ctx, userID, areaID)
}

// generateRawToken creates a raw token: mat_{area_short}_{random_hex}
func generateRawToken(areaID string) string {
	short := areaID
	if len(short) > 12 {
		short = short[len(short)-12:]
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "mat_" + short + "_" + hex.EncodeToString(b)
}
