package service

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/api/idtoken"
)

// GoogleIDTokenValidatorImpl wraps google.golang.org/api/idtoken to satisfy
// the GoogleIDTokenValidator interface used by AuthService.
//
// It does the full standard validation:
//   - signature against Google's JWKS (auto-refreshed by the library)
//   - issuer ∈ {accounts.google.com, https://accounts.google.com}
//   - aud == provided audience (caller-supplied; AuthService iterates the
//     allowed-audience whitelist)
//   - exp not expired
//
// We don't cache anything ourselves — idtoken's NewValidator handles JWKS
// caching internally with the right TTLs from Google's discovery doc.
type GoogleIDTokenValidatorImpl struct{}

func NewGoogleIDTokenValidator() *GoogleIDTokenValidatorImpl {
	return &GoogleIDTokenValidatorImpl{}
}

func (v *GoogleIDTokenValidatorImpl) Validate(ctx context.Context, rawIDToken, audience string) (*GoogleIDTokenClaims, error) {
	payload, err := idtoken.Validate(ctx, rawIDToken, audience)
	if err != nil {
		return nil, fmt.Errorf("idtoken.Validate: %w", err)
	}
	if payload == nil || payload.Claims == nil {
		return nil, errors.New("idtoken returned nil payload")
	}

	claims := &GoogleIDTokenClaims{
		Subject:  payload.Subject,
		Audience: audience,
	}
	// Standard Google id_token claims — present when the OAuth scope
	// includes 'email' and 'profile' respectively.
	if v, ok := payload.Claims["email"].(string); ok {
		claims.Email = v
	}
	if v, ok := payload.Claims["email_verified"].(bool); ok {
		claims.EmailVerified = v
	}
	if v, ok := payload.Claims["name"].(string); ok {
		claims.Name = v
	}
	return claims, nil
}
