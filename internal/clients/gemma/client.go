package gemma

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client is the public interface Stoa services consume. dispatch_composer,
// recording_service, and evidence_slot all depend on this interface and
// inject HTTPClient (production), StaticClient (when :11435 unreachable),
// or DeterministicMockClient (tests).
type Client interface {
	GenerateDispatchQuestion(ctx context.Context, req DispatchQuestionReq) (*DispatchQuestionResp, error)
	PIIScan(ctx context.Context, text string) (*PIIReport, error)
	Summarize(ctx context.Context, req SummarizeReq) (*SummarizeResp, error)
}

// DefaultBaseURL is Gemma's local endpoint per architecture v2.3.
const DefaultBaseURL = "http://127.0.0.1:11435"

// Config controls timeouts. No retry inside the raw client — that's the
// dispatch_composer's job. Single-attempt is the contract.
type Config struct {
	BaseURL    string
	HTTPClient *http.Client
	// Timeout per call. dispatch_composer uses 2s for tier1 to allow
	// fallthrough to tier2 cache.
	Timeout time.Duration
}

// HTTPClient is the production path. Its raw HTTP shape against Gemma
// is TBD; Phase A spike day 1 validates and refines.
type HTTPClient struct {
	cfg Config
}

// NewHTTPClient returns the live client. Empty Config fields default.
func NewHTTPClient(cfg Config) *HTTPClient {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 2 * time.Second
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: cfg.Timeout}
	}
	return &HTTPClient{cfg: cfg}
}

// ErrUnexpectedStatus wraps non-2xx responses.
type ErrUnexpectedStatus struct {
	StatusCode int
	Body       string
}

func (e *ErrUnexpectedStatus) Error() string {
	return fmt.Sprintf("gemma: unexpected status %d: %s", e.StatusCode, e.Body)
}

// GenerateDispatchQuestion calls Gemma's dispatch facet.
func (c *HTTPClient) GenerateDispatchQuestion(ctx context.Context, req DispatchQuestionReq) (*DispatchQuestionResp, error) {
	var resp DispatchQuestionResp
	if err := c.do(ctx, "/v1/dispatch/question", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// PIIScan calls Gemma's wind-facet PII scanner.
func (c *HTTPClient) PIIScan(ctx context.Context, text string) (*PIIReport, error) {
	var resp PIIReport
	if err := c.do(ctx, "/v1/pii/scan", map[string]string{"text": text}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Summarize calls Gemma's earth-facet transcript summarizer.
func (c *HTTPClient) Summarize(ctx context.Context, req SummarizeReq) (*SummarizeResp, error) {
	var resp SummarizeResp
	if err := c.do(ctx, "/v1/summarize", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *HTTPClient) do(ctx context.Context, path string, body, out interface{}) error {
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("gemma: marshal: %w", err)
	}
	url := c.cfg.BaseURL + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("gemma: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("gemma: transport: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return &ErrUnexpectedStatus{StatusCode: resp.StatusCode, Body: string(b)}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil && err != io.EOF {
		return fmt.Errorf("gemma: decode: %w", err)
	}
	return nil
}

// errSentinel surfaces a typed error for "Gemma unavailable in this env".
// dispatch_composer treats this as the trigger to fall through to tier2.
var ErrGemmaUnavailable = errors.New("gemma: service unavailable; use static fallback")
