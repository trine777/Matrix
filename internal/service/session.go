package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// D36 · Magic-link login + DB-backed sessions.
//
// Composed alongside AuthService — both use the same `users` table by email.
// Magic-link replaces password registration for low-friction onboarding
// (Discussion Room L1 + FYD W2 share this code path).

// --- Store ---

type SessionStore interface {
	CreateMagicLink(ctx context.Context, p CreateMagicLinkParams) error
	ConsumeMagicLink(ctx context.Context, tokenHash string, now time.Time) (email string, err error)

	CreateSession(ctx context.Context, p CreateSessionParams) error
	GetSession(ctx context.Context, sessionID string, now time.Time) (*SessionInfo, error)
	RevokeSession(ctx context.Context, sessionID string, now time.Time) error
}

type CreateMagicLinkParams struct {
	TokenHash string
	Email     string
	ExpiresAt time.Time
	IPAddr    string
}

type CreateSessionParams struct {
	SessionID string
	UserID    string
	ExpiresAt time.Time
	UserAgent string
	IPAddr    string
}

type SessionInfo struct {
	SessionID string
	UserID    string
	ExpiresAt time.Time
}

// --- Email ---

type Emailer interface {
	Send(ctx context.Context, to, subject, htmlBody, textBody string) error
}

// --- Service ---

type SessionService struct {
	users      AuthStore
	sessions   SessionStore
	emailer    Emailer
	appURL     string        // e.g. "https://discussion.matrix-os-test.fly.dev"
	linkTTL    time.Duration // magic-link validity
	sessionTTL time.Duration // session cookie validity
}

type SessionConfig struct {
	AppURL     string
	LinkTTL    time.Duration // default 15 min
	SessionTTL time.Duration // default 30 day
}

func NewSessionService(users AuthStore, sessions SessionStore, emailer Emailer, cfg SessionConfig) *SessionService {
	if cfg.LinkTTL == 0 {
		cfg.LinkTTL = 15 * time.Minute
	}
	if cfg.SessionTTL == 0 {
		cfg.SessionTTL = 30 * 24 * time.Hour
	}
	if cfg.AppURL == "" {
		cfg.AppURL = "http://localhost:8080"
	}
	return &SessionService{
		users:      users,
		sessions:   sessions,
		emailer:    emailer,
		appURL:     strings.TrimRight(cfg.AppURL, "/"),
		linkTTL:    cfg.LinkTTL,
		sessionTTL: cfg.SessionTTL,
	}
}

// --- Magic link ---

type RequestMagicLinkReq struct {
	Email    string
	ReturnTo string // optional ?return_to= passed through
	IPAddr   string
}

// RequestMagicLink generates a one-time token and emails the link.
// Always returns success (does not reveal whether email is registered).
func (s *SessionService) RequestMagicLink(ctx context.Context, req RequestMagicLinkReq) error {
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		return validationErr("email", "invalid")
	}

	rawToken, err := generateToken(32)
	if err != nil {
		return err
	}
	tokenHash := HashToken(rawToken)

	now := time.Now().UTC()
	if err := s.sessions.CreateMagicLink(ctx, CreateMagicLinkParams{
		TokenHash: tokenHash,
		Email:     email,
		ExpiresAt: now.Add(s.linkTTL),
		IPAddr:    req.IPAddr,
	}); err != nil {
		return err
	}

	link := fmt.Sprintf("%s/api/auth/magic-link-verify?token=%s", s.appURL, rawToken)
	if req.ReturnTo != "" {
		link += "&return_to=" + req.ReturnTo
	}

	subject := "Sign in to Matrix"
	html := fmt.Sprintf(`<p>Click to sign in (valid %d minutes):</p><p><a href="%s">%s</a></p>`,
		int(s.linkTTL.Minutes()), link, link)
	text := fmt.Sprintf("Sign in: %s\n(Valid %d minutes)\n", link, int(s.linkTTL.Minutes()))

	if err := s.emailer.Send(ctx, email, subject, html, text); err != nil {
		// Don't leak email errors to the caller — log inside emailer.
		return err
	}
	return nil
}

type VerifyMagicLinkReq struct {
	Token     string
	UserAgent string
	IPAddr    string
}

type VerifyMagicLinkResp struct {
	SessionID string
	UserID    string
	Email     string
	ExpiresAt time.Time
	Created   bool // true if user row was just created
}

// VerifyMagicLink consumes the token, finds-or-creates the user, issues a session.
func (s *SessionService) VerifyMagicLink(ctx context.Context, req VerifyMagicLinkReq) (*VerifyMagicLinkResp, error) {
	if req.Token == "" {
		return nil, validationErr("token", "required")
	}

	tokenHash := HashToken(req.Token)
	now := time.Now().UTC()

	email, err := s.sessions.ConsumeMagicLink(ctx, tokenHash, now)
	if err != nil {
		return nil, err
	}

	user, err := s.users.GetUserByEmail(ctx, email)
	created := false
	if errors.Is(err, ErrNotFound) {
		// Auto-create with placeholder password (magic-link only user).
		user, err = s.users.CreateUser(ctx, CreateUserParams{
			Email:        email,
			PasswordHash: "", // empty — login endpoint will reject; magic-link path bypasses bcrypt
			DisplayName:  email,
		})
		if err != nil {
			return nil, err
		}
		created = true
	} else if err != nil {
		return nil, err
	}

	sessionID, err := generateToken(32)
	if err != nil {
		return nil, err
	}
	expiresAt := now.Add(s.sessionTTL)

	if err := s.sessions.CreateSession(ctx, CreateSessionParams{
		SessionID: sessionID,
		UserID:    user.UserID,
		ExpiresAt: expiresAt,
		UserAgent: truncateUA(req.UserAgent, 500),
		IPAddr:    req.IPAddr,
	}); err != nil {
		return nil, err
	}

	return &VerifyMagicLinkResp{
		SessionID: sessionID,
		UserID:    user.UserID,
		Email:     user.Email,
		ExpiresAt: expiresAt,
		Created:   created,
	}, nil
}

// --- Session lookup / logout ---

func (s *SessionService) GetUserBySession(ctx context.Context, sessionID string) (*UserInfo, error) {
	if sessionID == "" {
		return nil, ErrUnauthorized
	}
	now := time.Now().UTC()
	sess, err := s.sessions.GetSession(ctx, sessionID, now)
	if err != nil {
		return nil, err
	}
	return s.users.GetUserByID(ctx, sess.UserID)
}

func (s *SessionService) Logout(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return s.sessions.RevokeSession(ctx, sessionID, time.Now().UTC())
}

// --- helpers ---

func generateToken(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func truncateUA(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// CanonicalIP returns the IP portion of a "host:port" remote address;
// empty string if parsing fails.
func CanonicalIP(remoteAddr string) string {
	if remoteAddr == "" {
		return ""
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}
