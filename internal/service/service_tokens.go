package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ServiceTokenInfo · what we surface to admin and downstream auth code.
// raw token is NEVER stored or returned post-creation; the caller keeps it.
type ServiceTokenInfo struct {
	Name           string     `json:"name"`
	CallerPattern  string     `json:"caller_pattern"`
	Description    string     `json:"description,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	CreatedBy      string     `json:"created_by,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
}

// MatchesCaller compiles the pattern (cached) and tests it against
// the on-behalf-of value. Used by resolveCaller after token verification.
func (s *ServiceTokenInfo) MatchesCaller(callerID string) bool {
	if callerID == "" {
		return false
	}
	re, err := compilePattern(s.CallerPattern)
	if err != nil {
		return false
	}
	return re.MatchString(callerID)
}

// patternCache memoizes regex compilation for service-token caller_patterns.
// The set is small (one entry per registered service) and patterns rarely
// change, so a sync.Map keyed on the literal regex string is plenty.
var patternCache sync.Map // pattern → *regexp.Regexp

func compilePattern(pat string) (*regexp.Regexp, error) {
	if v, ok := patternCache.Load(pat); ok {
		return v.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, err
	}
	patternCache.Store(pat, re)
	return re, nil
}

// CreateServiceTokenReq describes a service-token creation request.
type CreateServiceTokenReq struct {
	Name          string `json:"name"`
	CallerPattern string `json:"caller_pattern"`
	Description   string `json:"description,omitempty"`
	CreatedBy     string `json:"-"` // populated by handler from admin context
}

// CreateServiceTokenResp embeds the metadata + the one-time raw token.
type CreateServiceTokenResp struct {
	ServiceTokenInfo
	Token string `json:"token"` // svc_<name>_<32 hex bytes>; ONLY shown once
}

// ServiceTokenStore is the persistence interface.
type ServiceTokenStore interface {
	CreateServiceToken(ctx context.Context, p CreateServiceTokenParams) (*ServiceTokenInfo, error)
	GetServiceTokenByHash(ctx context.Context, hash string) (*ServiceTokenInfo, error)
	GetServiceTokenByName(ctx context.Context, name string) (*ServiceTokenInfo, error)
	ListServiceTokens(ctx context.Context) ([]ServiceTokenInfo, error)
	RevokeServiceToken(ctx context.Context, name string) error
}

type CreateServiceTokenParams struct {
	Name          string
	TokenHash     string
	CallerPattern string
	Description   string
	CreatedBy     string
}

// ServiceTokenService manages service-level tokens used by trusted
// proxies (FYD, other shell backends) to call Matrix on behalf of their
// own end users.
type ServiceTokenService struct {
	store ServiceTokenStore
}

func NewServiceTokenService(store ServiceTokenStore) *ServiceTokenService {
	return &ServiceTokenService{store: store}
}

var (
	// ErrServiceTokenRevoked is returned by Verify when the token row has
	// a non-NULL revoked_at. Mapped to 401 (same surface as "not found")
	// to avoid leaking which names exist via timing.
	ErrServiceTokenRevoked = errors.New("service token revoked")
)

// nameRegex restricts service token names to a safe charset (alnum + dash
// + underscore). The name appears in the raw token string and the URL,
// so we want it to be path-safe and human-recognizable.
var nameRegex = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// CreateServiceToken generates a new token, validates its caller_pattern
// compiles, hashes the raw value, and stores the row. The raw token is
// returned exactly once — admin must save it externally (typically into
// the consuming service's env / secret store).
func (s *ServiceTokenService) CreateServiceToken(ctx context.Context, req CreateServiceTokenReq) (*CreateServiceTokenResp, error) {
	if !nameRegex.MatchString(req.Name) {
		return nil, validationErr("name",
			"must be 2-32 chars [a-z0-9_-], starting with a letter")
	}
	if strings.TrimSpace(req.CallerPattern) == "" {
		return nil, validationErr("caller_pattern", "required")
	}
	if _, err := regexp.Compile(req.CallerPattern); err != nil {
		return nil, validationErr("caller_pattern", "invalid regex: "+err.Error())
	}

	// Generate a high-entropy raw token. The name segment in the middle
	// makes troubleshooting easier (an admin pasting a token into a
	// support ticket can immediately see which service it belongs to)
	// without exposing the actual secret material.
	rawSecret := generateServiceTokenRaw(req.Name)
	hash := HashToken(rawSecret)

	info, err := s.store.CreateServiceToken(ctx, CreateServiceTokenParams{
		Name:          req.Name,
		TokenHash:     hash,
		CallerPattern: req.CallerPattern,
		Description:   req.Description,
		CreatedBy:     req.CreatedBy,
	})
	if err != nil {
		return nil, err
	}
	return &CreateServiceTokenResp{ServiceTokenInfo: *info, Token: rawSecret}, nil
}

// VerifyRaw resolves a raw "Authorization: Bearer svc_xxx" value to the
// owning service-token row. Returns ErrUnauthorized for any miss or
// revoked token — never reveals "name exists but revoked" vs "no such
// name" to avoid existence oracles.
func (s *ServiceTokenService) VerifyRaw(ctx context.Context, raw string) (*ServiceTokenInfo, error) {
	if !strings.HasPrefix(raw, "svc_") {
		return nil, ErrUnauthorized
	}
	info, err := s.store.GetServiceTokenByHash(ctx, HashToken(raw))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrUnauthorized
		}
		return nil, err
	}
	if info.RevokedAt != nil {
		return nil, ErrUnauthorized
	}
	return info, nil
}

// IsServiceToken returns true when the raw bearer value looks like a
// service token (prefix check only, no DB hit). Used by resolveCaller
// to decide whether to attempt service-token verification before
// falling back to JWT parsing.
func IsServiceToken(rawBearer string) bool {
	return strings.HasPrefix(rawBearer, "svc_")
}

func (s *ServiceTokenService) ListServiceTokens(ctx context.Context) ([]ServiceTokenInfo, error) {
	out, err := s.store.ListServiceTokens(ctx)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []ServiceTokenInfo{}
	}
	return out, nil
}

func (s *ServiceTokenService) RevokeServiceToken(ctx context.Context, name string) error {
	return s.store.RevokeServiceToken(ctx, name)
}

// generateServiceTokenRaw builds `svc_<name>_<32 hex bytes>`. The
// embedded name is metadata, not security — verification still depends
// on the random tail being correct.
func generateServiceTokenRaw(name string) string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "svc_" + name + "_" + hex.EncodeToString(b)
}
