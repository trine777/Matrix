package service

import (
	"context"
	"testing"
)

// --- Mock ---

type mockAuthStore struct {
	users map[string]*UserInfo // email → user
	roles []UserAreaRole
}

func newMockAuthStore() *mockAuthStore {
	return &mockAuthStore{users: make(map[string]*UserInfo)}
}

func (m *mockAuthStore) CreateUser(_ context.Context, p CreateUserParams) (*UserInfo, error) {
	if _, exists := m.users[p.Email]; exists {
		return nil, ErrAlreadyExists
	}
	u := &UserInfo{UserID: "usr-test-" + p.Email, Email: p.Email, DisplayName: p.DisplayName, PasswordHash: p.PasswordHash}
	m.users[p.Email] = u
	return u, nil
}

func (m *mockAuthStore) GetUserByEmail(_ context.Context, email string) (*UserInfo, error) {
	u, ok := m.users[email]
	if !ok {
		return nil, ErrNotFound
	}
	return u, nil
}

func (m *mockAuthStore) GetUserByID(_ context.Context, userID string) (*UserInfo, error) {
	for _, u := range m.users {
		if u.UserID == userID {
			return u, nil
		}
	}
	return nil, ErrNotFound
}

func (m *mockAuthStore) GetUserAreaRoles(_ context.Context, _ string) ([]UserAreaRole, error) {
	return m.roles, nil
}

func (m *mockAuthStore) CreateAreaRole(_ context.Context, _ CreateAreaRoleParams) error {
	return nil
}

// --- Tests ---

func TestAuthService_RegisterAndLogin(t *testing.T) {
	store := newMockAuthStore()
	svc := NewAuthService(store, []byte("test-secret-key"))

	// Register
	resp, err := svc.Register(context.Background(), RegisterReq{
		Email: "test@example.com", Password: "password123", DisplayName: "Test",
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if resp.UserID == "" || resp.Token == "" {
		t.Fatal("register should return user_id and token")
	}

	// Login with correct password
	loginResp, err := svc.Login(context.Background(), LoginReq{
		Email: "test@example.com", Password: "password123",
	})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if loginResp.Token == "" {
		t.Fatal("login should return token")
	}

	// Login with wrong password
	_, err = svc.Login(context.Background(), LoginReq{
		Email: "test@example.com", Password: "wrong",
	})
	if err == nil {
		t.Fatal("login with wrong password should fail")
	}

	// Duplicate register
	_, err = svc.Register(context.Background(), RegisterReq{
		Email: "test@example.com", Password: "pass", DisplayName: "Dup",
	})
	if err == nil {
		t.Fatal("duplicate register should fail")
	}
}

func TestAuthService_ParseJWT(t *testing.T) {
	store := newMockAuthStore()
	svc := NewAuthService(store, []byte("test-secret-key"))

	resp, _ := svc.Register(context.Background(), RegisterReq{
		Email: "jwt@test.com", Password: "pass123", DisplayName: "JWT Test",
	})

	// Valid token
	claims, err := svc.ParseJWT(resp.Token)
	if err != nil {
		t.Fatalf("parse valid JWT: %v", err)
	}
	if claims.UserID != resp.UserID {
		t.Fatalf("JWT user_id mismatch: got %s want %s", claims.UserID, resp.UserID)
	}

	// Invalid token
	_, err = svc.ParseJWT("invalid.token.here")
	if err == nil {
		t.Fatal("parse invalid JWT should fail")
	}

	// Wrong secret
	svc2 := NewAuthService(store, []byte("different-secret"))
	_, err = svc2.ParseJWT(resp.Token)
	if err == nil {
		t.Fatal("parse JWT with wrong secret should fail")
	}
}

func TestAuthService_RegisterValidation(t *testing.T) {
	store := newMockAuthStore()
	svc := NewAuthService(store, []byte("test-secret"))

	// Missing email
	_, err := svc.Register(context.Background(), RegisterReq{Password: "pass", DisplayName: "X"})
	if err == nil {
		t.Fatal("missing email should fail")
	}

	// Missing password
	_, err = svc.Register(context.Background(), RegisterReq{Email: "x@x.com", DisplayName: "X"})
	if err == nil {
		t.Fatal("missing password should fail")
	}
}
