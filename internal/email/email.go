// Package email provides Emailer implementations for D36 magic-link login.
package email

import (
	"context"
	"log/slog"
	"strings"
)

// Emailer is the interface service code uses; matches service.Emailer signature.
type Emailer interface {
	Send(ctx context.Context, to, subject, htmlBody, textBody string) error
}

// LogEmailer writes email content to slog instead of sending.
// Used in test/dev environments when RESEND_API_KEY is unset — visible
// magic-link URLs in logs let trine click through during dogfood.
type LogEmailer struct{}

func (LogEmailer) Send(_ context.Context, to, subject, _, textBody string) error {
	slog.Info("email.send (log-only, RESEND_API_KEY not set)",
		"to", to,
		"subject", subject,
		"body_first_line", firstLine(textBody))
	return nil
}

func firstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return s[:idx]
	}
	return s
}
