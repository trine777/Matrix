package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

// --- Mock TokenStore ---

type mockTokenStore struct {
	tokens       map[string]*TokenInfo   // tokenID → info
	tokenHashes  map[string]*TokenInfo   // tokenHash → info
	hashByID     map[string]string       // tokenID → tokenHash
	authRegistry map[string]bool         // "agentID:roomDefID" → exists
	roles        map[string]*UserAreaRole // "userID:areaID" → role
}

func newMockTokenStore() *mockTokenStore {
	return &mockTokenStore{
		tokens:       make(map[string]*TokenInfo),
		tokenHashes:  make(map[string]*TokenInfo),
		hashByID:     make(map[string]string),
		authRegistry: make(map[string]bool),
		roles:        make(map[string]*UserAreaRole),
	}
}

func (m *mockTokenStore) CreateToken(_ context.Context, p CreateTokenParams) (*TokenInfo, error) {
	if _, ok := m.tokens[p.TokenID]; ok {
		return nil, ErrAlreadyExists
	}
	info := &TokenInfo{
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
		CreatedAt:       time.Now(),
	}
	m.tokens[p.TokenID] = info
	m.tokenHashes[p.TokenHash] = info
	m.hashByID[p.TokenID] = p.TokenHash
	return info, nil
}

func (m *mockTokenStore) ListTokensByCreator(_ context.Context, creatorID, areaID string) ([]TokenInfo, error) {
	var result []TokenInfo
	for _, t := range m.tokens {
		if t.CreatedBy == creatorID && t.AreaID == areaID {
			result = append(result, *t)
		}
	}
	return result, nil
}

func (m *mockTokenStore) GetToken(_ context.Context, tokenID string) (*TokenInfo, error) {
	t, ok := m.tokens[tokenID]
	if !ok {
		return nil, ErrNotFound
	}
	return t, nil
}

func (m *mockTokenStore) UpdateTokenStatus(_ context.Context, tokenID, status string, revokedAt *time.Time) error {
	t, ok := m.tokens[tokenID]
	if !ok {
		return ErrNotFound
	}
	t.Status = status
	_ = revokedAt
	return nil
}

func (m *mockTokenStore) GetTokenByHash(_ context.Context, tokenHash string) (*TokenInfo, error) {
	t, ok := m.tokenHashes[tokenHash]
	if !ok {
		return nil, ErrNotFound
	}
	return t, nil
}

func (m *mockTokenStore) GetTokenHash(_ context.Context, tokenID string) (string, error) {
	h, ok := m.hashByID[tokenID]
	if !ok {
		return "", ErrNotFound
	}
	return h, nil
}

func (m *mockTokenStore) UpsertAuthRegistry(_ context.Context, agentID, roomDefID, _ string) error {
	m.authRegistry[agentID+":"+roomDefID] = true
	return nil
}

func (m *mockTokenStore) DeleteAuthRegistryByAgent(_ context.Context, agentID string) error {
	for k := range m.authRegistry {
		if len(k) > len(agentID) && k[:len(agentID)+1] == agentID+":" {
			delete(m.authRegistry, k)
		}
	}
	return nil
}

func (m *mockTokenStore) GetUserAreaRole(_ context.Context, userID, areaID string) (*UserAreaRole, error) {
	r, ok := m.roles[userID+":"+areaID]
	if !ok {
		return nil, ErrNotFound
	}
	return r, nil
}

// --- Helpers ---

func validCreateTokenReq() CreateTokenReq {
	return CreateTokenReq{
		AreaID:          "area-1",
		DisplayName:     "My Agent",
		ScopeRooms:      []string{"room-a", "room-b"},
		ScopeTaskTypes:  []string{"seo"},
		PermissionLevel: "P2",
		ExpiresInDays:   30,
	}
}

// ============================================================
// CreateToken Tests
// ============================================================

func TestCreateToken_Success(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	resp, err := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.TokenID == "" {
		t.Fatal("expected non-empty token_id")
	}
	if resp.Token == "" {
		t.Fatal("expected raw token to be returned")
	}
	if resp.AreaID != "area-1" {
		t.Fatalf("expected area-1, got %s", resp.AreaID)
	}
	if resp.Status != "active" {
		t.Fatalf("expected active status, got %s", resp.Status)
	}
	if resp.PermissionLevel != "P2" {
		t.Fatalf("expected P2, got %s", resp.PermissionLevel)
	}

	// Verify auth_registry was created for each scope room.
	for _, room := range []string{"room-a", "room-b"} {
		if !store.authRegistry[resp.TokenID+":"+room] {
			t.Fatalf("auth_registry not created for room %s", room)
		}
	}
}

func TestCreateToken_DefaultPermissionLevel(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	req := validCreateTokenReq()
	req.PermissionLevel = "" // should default to P2
	resp, err := svc.CreateToken(context.Background(), "user-1", req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.PermissionLevel != "P2" {
		t.Fatalf("expected default P2, got %s", resp.PermissionLevel)
	}
}

func TestCreateToken_MissingAreaID(t *testing.T) {
	svc := NewTokenService(newMockTokenStore())
	req := validCreateTokenReq()
	req.AreaID = ""
	_, err := svc.CreateToken(context.Background(), "user-1", req)
	assertValidationErr(t, err, "area_id")
}

func TestCreateToken_MissingDisplayName(t *testing.T) {
	svc := NewTokenService(newMockTokenStore())
	req := validCreateTokenReq()
	req.DisplayName = ""
	_, err := svc.CreateToken(context.Background(), "user-1", req)
	assertValidationErr(t, err, "display_name")
}

func TestCreateToken_MissingScopeRooms(t *testing.T) {
	svc := NewTokenService(newMockTokenStore())
	req := validCreateTokenReq()
	req.ScopeRooms = nil
	_, err := svc.CreateToken(context.Background(), "user-1", req)
	assertValidationErr(t, err, "scope_rooms")
}

func TestCreateToken_MissingScopeTaskTypes(t *testing.T) {
	svc := NewTokenService(newMockTokenStore())
	req := validCreateTokenReq()
	req.ScopeTaskTypes = nil
	_, err := svc.CreateToken(context.Background(), "user-1", req)
	assertValidationErr(t, err, "scope_task_types")
}

func TestCreateToken_InvalidPermissionLevel(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	req := validCreateTokenReq()
	req.PermissionLevel = "P3"
	_, err := svc.CreateToken(context.Background(), "user-1", req)
	assertValidationErr(t, err, "permission_level")
}

func TestCreateToken_NoRoleInArea(t *testing.T) {
	store := newMockTokenStore()
	// No role for user-1 in area-1.
	svc := NewTokenService(store)

	_, err := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())
	assertValidationErr(t, err, "area_id")
}

func TestCreateToken_UserRole_ScopeExceedsAccessible(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID:          "user-1",
		AreaID:          "area-1",
		Role:            "user",
		AccessibleRooms: []string{"room-a"}, // only room-a accessible
	}
	svc := NewTokenService(store)

	req := validCreateTokenReq()
	req.ScopeRooms = []string{"room-a", "room-b"} // room-b not accessible
	_, err := svc.CreateToken(context.Background(), "user-1", req)
	assertValidationErr(t, err, "scope_rooms")
}

func TestCreateToken_UserRole_ScopeWithinAccessible(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID:          "user-1",
		AreaID:          "area-1",
		Role:            "user",
		AccessibleRooms: []string{"room-a", "room-b"},
	}
	svc := NewTokenService(store)

	req := validCreateTokenReq()
	req.ScopeRooms = []string{"room-a"}
	resp, err := svc.CreateToken(context.Background(), "user-1", req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.TokenID == "" {
		t.Fatal("expected token to be created")
	}
}

func TestCreateToken_AdminRole_NoScopeRestriction(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	req := validCreateTokenReq()
	req.ScopeRooms = []string{"room-a", "room-b", "room-c"} // admin has no scope restriction
	resp, err := svc.CreateToken(context.Background(), "user-1", req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.TokenID == "" {
		t.Fatal("expected token to be created for admin")
	}
}

// ============================================================
// Introspect Tests
// ============================================================

func TestIntrospect_ValidToken(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, err := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	resp, err := svc.Introspect(context.Background(), created.Token)
	if err != nil {
		t.Fatalf("introspect: %v", err)
	}
	if resp.TokenID != created.TokenID {
		t.Fatalf("expected %s, got %s", created.TokenID, resp.TokenID)
	}
	if resp.AreaID != "area-1" {
		t.Fatalf("expected area-1, got %s", resp.AreaID)
	}
	if resp.PermissionLevel != "P2" {
		t.Fatalf("expected P2, got %s", resp.PermissionLevel)
	}
	if len(resp.ScopeRooms) != 2 {
		t.Fatalf("expected 2 scope rooms, got %d", len(resp.ScopeRooms))
	}
}

func TestIntrospect_NonexistentToken(t *testing.T) {
	svc := NewTokenService(newMockTokenStore())
	_, err := svc.Introspect(context.Background(), "mat_fake_nonexistent")
	if !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("expected ErrTokenNotFound, got: %v", err)
	}
}

func TestIntrospect_RevokedToken(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())
	// Revoke the token.
	_ = svc.RevokeToken(context.Background(), "user-1", created.TokenID)

	_, err := svc.Introspect(context.Background(), created.Token)
	if !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("expected ErrTokenRevoked, got: %v", err)
	}
}

func TestIntrospect_SuspendedToken(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())
	// Suspend the token.
	_ = svc.UpdateToken(context.Background(), "user-1", created.TokenID, "suspend")

	_, err := svc.Introspect(context.Background(), created.Token)
	if !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("expected ErrTokenRevoked for suspended, got: %v", err)
	}
}

func TestIntrospect_ExpiredToken(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	// Manually set expiry to the past.
	past := time.Now().Add(-1 * time.Hour)
	store.tokens[created.TokenID].ExpiresAt = &past

	_, err := svc.Introspect(context.Background(), created.Token)
	if !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected ErrTokenExpired, got: %v", err)
	}
}

// ============================================================
// UpdateToken Tests
// ============================================================

func TestUpdateToken_Suspend(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	// Verify auth_registry exists before suspend.
	if !store.authRegistry[created.TokenID+":room-a"] {
		t.Fatal("auth_registry should exist before suspend")
	}

	err := svc.UpdateToken(context.Background(), "user-1", created.TokenID, "suspend")
	if err != nil {
		t.Fatalf("suspend: %v", err)
	}

	// Token should be suspended.
	if store.tokens[created.TokenID].Status != "suspended" {
		t.Fatalf("expected suspended, got %s", store.tokens[created.TokenID].Status)
	}
	// Auth registry should be deleted.
	if store.authRegistry[created.TokenID+":room-a"] {
		t.Fatal("auth_registry should be deleted after suspend")
	}
	if store.authRegistry[created.TokenID+":room-b"] {
		t.Fatal("auth_registry should be deleted after suspend")
	}
}

func TestUpdateToken_Resume(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	// Suspend first.
	_ = svc.UpdateToken(context.Background(), "user-1", created.TokenID, "suspend")

	// Resume.
	err := svc.UpdateToken(context.Background(), "user-1", created.TokenID, "resume")
	if err != nil {
		t.Fatalf("resume: %v", err)
	}

	// Token should be active.
	if store.tokens[created.TokenID].Status != "active" {
		t.Fatalf("expected active, got %s", store.tokens[created.TokenID].Status)
	}
	// Auth registry should be restored.
	if !store.authRegistry[created.TokenID+":room-a"] {
		t.Fatal("auth_registry should be restored after resume")
	}
	if !store.authRegistry[created.TokenID+":room-b"] {
		t.Fatal("auth_registry should be restored after resume")
	}
}

func TestUpdateToken_SuspendAlreadySuspended(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())
	_ = svc.UpdateToken(context.Background(), "user-1", created.TokenID, "suspend")

	// Suspend again should conflict.
	err := svc.UpdateToken(context.Background(), "user-1", created.TokenID, "suspend")
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

func TestUpdateToken_ResumeActive(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	// Resume an active token should conflict.
	err := svc.UpdateToken(context.Background(), "user-1", created.TokenID, "resume")
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

func TestUpdateToken_InvalidAction(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	err := svc.UpdateToken(context.Background(), "user-1", created.TokenID, "invalid")
	assertValidationErr(t, err, "action")
}

func TestUpdateToken_NotOwner_NotAdmin(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	store.roles["user-2:area-1"] = &UserAreaRole{
		UserID: "user-2", AreaID: "area-1", Role: "user",
		AccessibleRooms: []string{"room-a", "room-b"},
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	// user-2 is not owner and not admin.
	err := svc.UpdateToken(context.Background(), "user-2", created.TokenID, "suspend")
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got: %v", err)
	}
}

func TestUpdateToken_NotOwner_ButAdmin(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	store.roles["user-2:area-1"] = &UserAreaRole{
		UserID: "user-2", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	// user-2 is not owner but is admin of the area.
	err := svc.UpdateToken(context.Background(), "user-2", created.TokenID, "suspend")
	if err != nil {
		t.Fatalf("admin should be able to suspend others' tokens: %v", err)
	}
}

// ============================================================
// RevokeToken Tests
// ============================================================

func TestRevokeToken_Success(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	err := svc.RevokeToken(context.Background(), "user-1", created.TokenID)
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if store.tokens[created.TokenID].Status != "revoked" {
		t.Fatalf("expected revoked, got %s", store.tokens[created.TokenID].Status)
	}
	// Auth registry should be cleaned.
	if store.authRegistry[created.TokenID+":room-a"] {
		t.Fatal("auth_registry should be deleted after revoke")
	}
}

func TestRevokeToken_AlreadyRevoked(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())
	_ = svc.RevokeToken(context.Background(), "user-1", created.TokenID)

	err := svc.RevokeToken(context.Background(), "user-1", created.TokenID)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got: %v", err)
	}
}

func TestRevokeToken_NotOwner_NotAdmin(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	store.roles["user-2:area-1"] = &UserAreaRole{
		UserID: "user-2", AreaID: "area-1", Role: "user",
		AccessibleRooms: []string{"room-a", "room-b"},
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	err := svc.RevokeToken(context.Background(), "user-2", created.TokenID)
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got: %v", err)
	}
}

// ============================================================
// GetUserAreaRole Tests
// ============================================================

func TestGetUserAreaRole_Found(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	role, err := svc.GetUserAreaRole(context.Background(), "user-1", "area-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if role.Role != "admin" {
		t.Fatalf("expected admin, got %s", role.Role)
	}
}

func TestGetUserAreaRole_NotFound(t *testing.T) {
	svc := NewTokenService(newMockTokenStore())
	_, err := svc.GetUserAreaRole(context.Background(), "user-1", "area-1")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got: %v", err)
	}
}

// ============================================================
// ListTokens Tests
// ============================================================

func TestListTokens_Success(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	_, _ = svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	tokens, err := svc.ListTokens(context.Background(), "user-1", "area-1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(tokens) != 1 {
		t.Fatalf("expected 1 token, got %d", len(tokens))
	}
	if tokens[0].AreaID != "area-1" {
		t.Fatalf("expected area-1, got %s", tokens[0].AreaID)
	}
}

func TestListTokens_Empty(t *testing.T) {
	svc := NewTokenService(newMockTokenStore())
	tokens, err := svc.ListTokens(context.Background(), "user-1", "area-1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(tokens) != 0 {
		t.Fatalf("expected 0 tokens, got %d", len(tokens))
	}
}

// ============================================================
// Token hash SHA-256 verification
// ============================================================

func TestIntrospect_SHA256HashMatch(t *testing.T) {
	store := newMockTokenStore()
	store.roles["user-1:area-1"] = &UserAreaRole{
		UserID: "user-1", AreaID: "area-1", Role: "admin",
	}
	svc := NewTokenService(store)

	created, _ := svc.CreateToken(context.Background(), "user-1", validCreateTokenReq())

	// Verify the stored hash matches HashToken(rawToken).
	expectedHash := HashToken(created.Token)
	storedHash := store.hashByID[created.TokenID]
	if storedHash != expectedHash {
		t.Fatalf("hash mismatch: stored=%s expected=%s", storedHash, expectedHash)
	}

	// Introspect uses HashToken internally, so a valid lookup confirms SHA-256.
	resp, err := svc.Introspect(context.Background(), created.Token)
	if err != nil {
		t.Fatalf("introspect: %v", err)
	}
	if resp.TokenID != created.TokenID {
		t.Fatalf("token_id mismatch")
	}
}
