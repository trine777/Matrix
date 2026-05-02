package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// stubGoogleValidator returns a fixed result regardless of input — except
// it can be configured to "match" only certain audience values, mirroring
// the production behavior where idtoken.Validate fails on aud mismatch.
type stubGoogleValidator struct {
	wantAud      string
	claims       *GoogleIDTokenClaims
	failWith     error
}

func (s *stubGoogleValidator) Validate(_ context.Context, _, audience string) (*GoogleIDTokenClaims, error) {
	if s.failWith != nil {
		return nil, s.failWith
	}
	if s.wantAud != "" && audience != s.wantAud {
		return nil, errors.New("aud mismatch")
	}
	c := *s.claims
	c.Audience = audience
	return &c, nil
}

// stubAuthStore implements AuthStore with in-memory state.
type stubAuthStore struct {
	mu    sync.Mutex
	users map[string]*UserInfo // email -> user
}

func newStubAuthStore() *stubAuthStore {
	return &stubAuthStore{users: make(map[string]*UserInfo)}
}

func (s *stubAuthStore) CreateUser(_ context.Context, p CreateUserParams) (*UserInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[p.Email]; ok {
		return nil, ErrAlreadyExists
	}
	u := &UserInfo{
		UserID:       "usr-" + p.Email,
		Email:        p.Email,
		PasswordHash: p.PasswordHash,
		DisplayName:  p.DisplayName,
		CreatedAt:    time.Now(),
	}
	s.users[p.Email] = u
	return u, nil
}

func (s *stubAuthStore) GetUserByEmail(_ context.Context, email string) (*UserInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, ok := s.users[email]; ok {
		cp := *u
		return &cp, nil
	}
	return nil, ErrNotFound
}

func (s *stubAuthStore) GetUserByID(_ context.Context, userID string) (*UserInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.users {
		if u.UserID == userID {
			cp := *u
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (s *stubAuthStore) GetUserAreaRoles(_ context.Context, _ string) ([]UserAreaRole, error) {
	return nil, nil
}

func (s *stubAuthStore) CreateAreaRole(_ context.Context, _ CreateAreaRoleParams) error {
	return nil
}

// --- Tests ---

func TestExchangeGoogleToken_DisabledByDefault(t *testing.T) {
	svc := NewAuthService(newStubAuthStore(), []byte("test-secret"))
	_, err := svc.ExchangeGoogleToken(context.Background(), ExchangeGoogleTokenReq{
		IDToken: "anything",
	})
	if !errors.Is(err, ErrGoogleAuthDisabled) {
		t.Fatalf("expected ErrGoogleAuthDisabled, got %v", err)
	}
}

func TestExchangeGoogleToken_HappyPath_AutoProvision(t *testing.T) {
	store := newStubAuthStore()
	svc := NewAuthService(store, []byte("test-secret"))
	svc.SetGoogleValidator(&stubGoogleValidator{
		wantAud: "shell-app.example.com",
		claims: &GoogleIDTokenClaims{
			Subject: "google-uid-1", Email: "trine@x.com", EmailVerified: true,
			Name: "Trine",
		},
	}, []string{"shell-app.example.com"})

	resp, err := svc.ExchangeGoogleToken(context.Background(), ExchangeGoogleTokenReq{
		IDToken: "fake-google-id-token",
	})
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	if resp.Email != "trine@x.com" {
		t.Fatalf("email round-trip: %q", resp.Email)
	}
	if resp.Token == "" {
		t.Fatalf("expected JWT in response")
	}

	// JWT must be parseable + claims match.
	claims, err := svc.ParseJWT(resp.Token)
	if err != nil {
		t.Fatalf("ParseJWT: %v", err)
	}
	if claims.Email != "trine@x.com" {
		t.Fatalf("JWT claims email mismatch")
	}

	// User auto-provisioned.
	u, _ := store.GetUserByEmail(context.Background(), "trine@x.com")
	if u == nil || u.DisplayName != "Trine" {
		t.Fatalf("expected user auto-created with display name")
	}
}

func TestExchangeGoogleToken_ExistingUser(t *testing.T) {
	store := newStubAuthStore()
	store.users["trine@x.com"] = &UserInfo{
		UserID: "usr-existing", Email: "trine@x.com",
		PasswordHash: "$2a$10$existinghash", DisplayName: "Existing",
	}
	svc := NewAuthService(store, []byte("test-secret"))
	svc.SetGoogleValidator(&stubGoogleValidator{
		wantAud: "shell-app.example.com",
		claims: &GoogleIDTokenClaims{
			Subject: "google-uid-1", Email: "trine@x.com", EmailVerified: true,
		},
	}, []string{"shell-app.example.com"})

	resp, err := svc.ExchangeGoogleToken(context.Background(), ExchangeGoogleTokenReq{
		IDToken: "fake",
	})
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	if resp.UserID != "usr-existing" {
		t.Fatalf("expected to reuse existing user, got %q", resp.UserID)
	}
}

func TestExchangeGoogleToken_AudienceWhitelist(t *testing.T) {
	svc := NewAuthService(newStubAuthStore(), []byte("test-secret"))
	// Validator only accepts "good.example.com"; whitelist contains different ones.
	svc.SetGoogleValidator(&stubGoogleValidator{
		wantAud: "good.example.com",
		claims: &GoogleIDTokenClaims{Email: "x@y.com", EmailVerified: true},
	}, []string{"bad-1.example.com", "bad-2.example.com"})

	_, err := svc.ExchangeGoogleToken(context.Background(), ExchangeGoogleTokenReq{
		IDToken: "fake",
	})
	if err == nil || !strings.Contains(err.Error(), "validation failed") {
		t.Fatalf("expected audience-mismatch error, got %v", err)
	}
}

func TestExchangeGoogleToken_EmailNotVerifiedRejected(t *testing.T) {
	svc := NewAuthService(newStubAuthStore(), []byte("test-secret"))
	svc.SetGoogleValidator(&stubGoogleValidator{
		wantAud: "shell.example.com",
		claims: &GoogleIDTokenClaims{
			Subject: "g-1", Email: "x@y.com", EmailVerified: false,
		},
	}, []string{"shell.example.com"})

	_, err := svc.ExchangeGoogleToken(context.Background(), ExchangeGoogleTokenReq{
		IDToken: "fake",
	})
	if !errors.Is(err, ErrGoogleEmailNotVerified) {
		t.Fatalf("expected ErrGoogleEmailNotVerified, got %v", err)
	}
}

func TestExchangeGoogleToken_EmptyTokenRejected(t *testing.T) {
	svc := NewAuthService(newStubAuthStore(), []byte("test-secret"))
	svc.SetGoogleValidator(&stubGoogleValidator{
		wantAud: "shell.example.com",
		claims: &GoogleIDTokenClaims{},
	}, []string{"shell.example.com"})

	_, err := svc.ExchangeGoogleToken(context.Background(), ExchangeGoogleTokenReq{
		IDToken: "",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
}
