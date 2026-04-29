package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// ResendEmailer sends email via the Resend HTTPS API.
// API docs: https://resend.com/docs/api-reference/emails/send-email
//
// Required env: RESEND_API_KEY
// Required config: From (verified sender, e.g. "auth@matrix-os.fly.dev")
type ResendEmailer struct {
	apiKey string
	from   string
	client *http.Client
}

func NewResendEmailer(apiKey, from string) *ResendEmailer {
	return &ResendEmailer{
		apiKey: apiKey,
		from:   from,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

type resendSendReq struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	HTML    string   `json:"html,omitempty"`
	Text    string   `json:"text,omitempty"`
}

func (e *ResendEmailer) Send(ctx context.Context, to, subject, htmlBody, textBody string) error {
	body, _ := json.Marshal(resendSendReq{
		From:    e.from,
		To:      []string{to},
		Subject: subject,
		HTML:    htmlBody,
		Text:    textBody,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.resend.com/emails", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+e.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.client.Do(req)
	if err != nil {
		return fmt.Errorf("resend: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(resp.Body)
		slog.Error("resend.send failed",
			"status", resp.StatusCode,
			"body", string(raw),
			"to", to)
		return fmt.Errorf("resend: HTTP %d", resp.StatusCode)
	}
	return nil
}
