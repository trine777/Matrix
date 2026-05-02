package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// stubServiceTokenStore — tiny in-memory store for unit tests.
type stubServiceTokenStore struct {
	mu     sync.Mutex
	rows   map[string]*ServiceTokenInfo // name -> info
	hashes map[string]string            // hash -> name
}

func newStubServiceTokenStore() *stubServiceTokenStore {
	return &stubServiceTokenStore{
		rows:   make(map[string]*ServiceTokenInfo),
		hashes: make(map[string]string),
	}
}

func (s *stubServiceTokenStore) CreateServiceToken(_ context.Context, p CreateServiceTokenParams) (*ServiceTokenInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rows[p.Name]; ok {
		return nil, ErrAlreadyExists
	}
	info := &ServiceTokenInfo{
		Name:          p.Name,
		CallerPattern: p.CallerPattern,
		Description:   p.Description,
		CreatedAt:     time.Now(),
		CreatedBy:     p.CreatedBy,
	}
	s.rows[p.Name] = info
	s.hashes[p.TokenHash] = p.Name
	cp := *info
	return &cp, nil
}

func (s *stubServiceTokenStore) GetServiceTokenByHash(_ context.Context, hash string) (*ServiceTokenInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name, ok := s.hashes[hash]; ok {
		cp := *s.rows[name]
		return &cp, nil
	}
	return nil, ErrNotFound
}

func (s *stubServiceTokenStore) GetServiceTokenByName(_ context.Context, name string) (*ServiceTokenInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.rows[name]; ok {
		cp := *r
		return &cp, nil
	}
	return nil, ErrNotFound
}

func (s *stubServiceTokenStore) ListServiceTokens(_ context.Context) ([]ServiceTokenInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []ServiceTokenInfo{}
	for _, r := range s.rows {
		out = append(out, *r)
	}
	return out, nil
}

func (s *stubServiceTokenStore) RevokeServiceToken(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rows[name]
	if !ok {
		return ErrNotFound
	}
	now := time.Now()
	r.RevokedAt = &now
	return nil
}

// --- Tests ---

func TestServiceToken_CreateAndVerifyRoundTrip(t *testing.T) {
	svc := NewServiceTokenService(newStubServiceTokenStore())
	ctx := context.Background()

	resp, err := svc.CreateServiceToken(ctx, CreateServiceTokenReq{
		Name:          "fyd",
		CallerPattern: `^u01[0-9A-Z]{25}$`,
		Description:   "FYD trusted proxy",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.HasPrefix(resp.Token, "svc_fyd_") {
		t.Fatalf("expected svc_fyd_ prefix, got %q", resp.Token)
	}

	verified, err := svc.VerifyRaw(ctx, resp.Token)
	if err != nil {
		t.Fatalf("VerifyRaw: %v", err)
	}
	if verified.Name != "fyd" {
		t.Fatalf("name round-trip: %q", verified.Name)
	}
	// Regex requires 25 alnum chars after "u01"; test string has exactly 25.
	if !verified.MatchesCaller("u01ABCDEFGHIJKLMNOPQRSTUVWXY") {
		t.Fatalf("caller pattern should match a 25-char alnum suffix")
	}
	if verified.MatchesCaller("usr-something") {
		t.Fatalf("caller pattern should NOT match a foreign ID")
	}
	if verified.MatchesCaller("u01TOOSHORT") {
		t.Fatalf("caller pattern should NOT match short suffix")
	}
}

func TestServiceToken_BadNameRejected(t *testing.T) {
	svc := NewServiceTokenService(newStubServiceTokenStore())
	ctx := context.Background()
	bad := []string{"", "1starts-with-digit", "UPPERCASE", "a", strings.Repeat("a", 64)}
	for _, n := range bad {
		_, err := svc.CreateServiceToken(ctx, CreateServiceTokenReq{
			Name: n, CallerPattern: ".*",
		})
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("name=%q: expected ValidationError, got %v", n, err)
		}
	}
}

func TestServiceToken_BadRegexRejected(t *testing.T) {
	svc := NewServiceTokenService(newStubServiceTokenStore())
	_, err := svc.CreateServiceToken(context.Background(), CreateServiceTokenReq{
		Name:          "bad",
		CallerPattern: "[unclosed",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
}

func TestServiceToken_InvalidTokenRejected(t *testing.T) {
	svc := NewServiceTokenService(newStubServiceTokenStore())
	if _, err := svc.VerifyRaw(context.Background(), "not_an_svc_token"); err != ErrUnauthorized {
		t.Fatalf("non-svc prefix: expected ErrUnauthorized, got %v", err)
	}
	if _, err := svc.VerifyRaw(context.Background(), "svc_fake_doesnotexist"); err != ErrUnauthorized {
		t.Fatalf("unknown svc token: expected ErrUnauthorized, got %v", err)
	}
}

func TestServiceToken_RevokedRejected(t *testing.T) {
	store := newStubServiceTokenStore()
	svc := NewServiceTokenService(store)
	ctx := context.Background()
	resp, _ := svc.CreateServiceToken(ctx, CreateServiceTokenReq{
		Name: "shell", CallerPattern: ".*",
	})
	if err := svc.RevokeServiceToken(ctx, "shell"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, err := svc.VerifyRaw(ctx, resp.Token); err != ErrUnauthorized {
		t.Fatalf("revoked token: expected ErrUnauthorized, got %v", err)
	}
}

func TestServiceToken_IsServiceTokenPrefix(t *testing.T) {
	cases := map[string]bool{
		"":                    false,
		"svc_":                true,
		"svc_fyd_xxx":         true,
		"mat_xxx":             false,
		"mas_xxx":             false,
		"Bearer svc_xxx":      false, // function expects raw, not header
	}
	for in, want := range cases {
		if got := IsServiceToken(in); got != want {
			t.Fatalf("IsServiceToken(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestServiceToken_DuplicateNameRejected(t *testing.T) {
	svc := NewServiceTokenService(newStubServiceTokenStore())
	ctx := context.Background()
	if _, err := svc.CreateServiceToken(ctx, CreateServiceTokenReq{
		Name: "fyd", CallerPattern: ".*",
	}); err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err := svc.CreateServiceToken(ctx, CreateServiceTokenReq{
		Name: "fyd", CallerPattern: ".*",
	})
	if !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got %v", err)
	}
}
