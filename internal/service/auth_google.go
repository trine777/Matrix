package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// GoogleIDTokenValidator is the abstraction the Auth service uses to verify
// a Google id_token. Production wires google.golang.org/api/idtoken; tests
// inject a deterministic stub. Returning the validated claims means we
// don't have to re-decode the JWT in this package.
type GoogleIDTokenValidator interface {
	Validate(ctx context.Context, rawIDToken, audience string) (*GoogleIDTokenClaims, error)
}

// GoogleIDTokenClaims is the subset of the validated id_token payload that
// we actually consult. The validator is responsible for signature, issuer,
// audience and expiry checks before returning.
type GoogleIDTokenClaims struct {
	Subject       string // sub — Google's user ID
	Email         string
	EmailVerified bool
	Name          string
	Audience      string
}

// ExchangeGoogleTokenReq is the body of POST /api/auth/google-exchange.
type ExchangeGoogleTokenReq struct {
	IDToken string `json:"id_token"`
}

// ExchangeGoogleTokenResp mirrors LoginResp / RegisterResp so the shell
// app's call site is the same regardless of which login path was used.
type ExchangeGoogleTokenResp struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Token  string `json:"token"` // Matrix JWT
}

// SetGoogleValidator wires the Google id_token validator. main.go reads
// GOOGLE_OAUTH_ALLOWED_AUDIENCES (comma-separated) and passes both the
// validator and the audience set in. If validator is nil or audiences is
// empty, ExchangeGoogleToken returns ErrGoogleAuthDisabled.
func (s *AuthService) SetGoogleValidator(v GoogleIDTokenValidator, allowedAudiences []string) {
	s.googleValidator = v
	s.googleAudiences = allowedAudiences
}

// Errors specific to Google exchange.
var (
	ErrGoogleAuthDisabled        = errors.New("google authentication not configured")
	ErrGoogleEmailNotVerified    = errors.New("google account email not verified")
	ErrGoogleAudienceNotAllowed  = errors.New("google id_token audience not in allowlist")
)

// ExchangeGoogleToken verifies a Google id_token, looks up or creates the
// matching local user (by email), and issues a Matrix JWT — same shape as
// /api/auth/login. The shell app then uses that JWT for all subsequent
// Matrix calls (Bearer header).
//
// Audience whitelist policy: the id_token's `aud` claim must match exactly
// one of the configured GOOGLE_OAUTH_ALLOWED_AUDIENCES entries. We try
// each entry as the validator's audience; the first one whose validation
// succeeds wins. If all fail, the request is rejected.
//
// Auto-provisioning: when no users row exists for the email, we create
// one with auth_provider='google' and a random password hash (the user
// can never log in via password unless they later set one). This is
// intentional — it keeps the JWT issuance idempotent without forcing the
// shell to do "sign up vs sign in" reasoning.
func (s *AuthService) ExchangeGoogleToken(ctx context.Context, req ExchangeGoogleTokenReq) (*ExchangeGoogleTokenResp, error) {
	if s.googleValidator == nil || len(s.googleAudiences) == 0 {
		return nil, ErrGoogleAuthDisabled
	}
	if strings.TrimSpace(req.IDToken) == "" {
		return nil, validationErr("id_token", "required")
	}

	var (
		claims  *GoogleIDTokenClaims
		lastErr error
	)
	for _, aud := range s.googleAudiences {
		c, err := s.googleValidator.Validate(ctx, req.IDToken, aud)
		if err == nil {
			claims = c
			break
		}
		lastErr = err
	}
	if claims == nil {
		if lastErr != nil {
			return nil, fmt.Errorf("google id_token validation failed: %w", lastErr)
		}
		return nil, ErrGoogleAudienceNotAllowed
	}
	if !claims.EmailVerified {
		return nil, ErrGoogleEmailNotVerified
	}
	if claims.Email == "" {
		return nil, validationErr("email", "missing from id_token claims")
	}

	// Upsert by email. Existing users (any auth_provider) are reused —
	// matching email is treated as proof of identity since Google verified
	// it. Users who registered with email+password can sign in via Google
	// later without losing their account.
	user, err := s.store.GetUserByEmail(ctx, claims.Email)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		// Auto-provision. Password hash is left empty — the password login
		// path rejects empty-hash users via bcrypt comparison.
		display := claims.Name
		if display == "" {
			display = claims.Email
		}
		user, err = s.store.CreateUser(ctx, CreateUserParams{
			Email:        claims.Email,
			PasswordHash: "", // intentional: no password login
			DisplayName:  display,
			AuthProvider: "google",
		})
		if err != nil {
			return nil, err
		}
	}

	jwt, err := s.signJWT(user.UserID, user.Email)
	if err != nil {
		return nil, err
	}
	return &ExchangeGoogleTokenResp{
		UserID: user.UserID,
		Email:  user.Email,
		Token:  jwt,
	}, nil
}
