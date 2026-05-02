package astrolabe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// Client is the public interface Stoa services consume. The HTTP
// implementation (NewHTTPClient) is the production path; tests inject
// a fake via dependency injection.
type Client interface {
	Health(ctx context.Context) (*HealthResp, error)
	CreateCollection(ctx context.Context, req CreateCollectionReq) (*Collection, error)
	PostDocuments(ctx context.Context, req PostDocumentsReq) (*PostDocumentsResp, error)
	SearchHybrid(ctx context.Context, req SearchReq) (*SearchResp, error)
	SearchVector(ctx context.Context, req SearchReq) (*SearchResp, error)
}

// Config controls retry / circuit-breaker / timeout policy.
type Config struct {
	BaseURL string
	// HTTPClient — caller may inject (defaults to a 10s timeout client).
	HTTPClient *http.Client
	// MaxRetries on retryable errors (5xx + transport). Defaults to 4.
	MaxRetries int
	// InitialBackoff for the first retry. Doubles up to MaxBackoff. Default 100ms.
	InitialBackoff time.Duration
	// MaxBackoff caps per-attempt backoff. Default 1.6s.
	MaxBackoff time.Duration
	// CircuitBreakerThreshold opens after N consecutive failures. Default 5.
	CircuitBreakerThreshold int
	// CircuitBreakerCooldown is how long the breaker stays open before half-open trial. Default 30s.
	CircuitBreakerCooldown time.Duration
}

// DefaultBaseURL is Astrolabe's production endpoint per the contract.
const DefaultBaseURL = "https://astrolabe.fly.dev/api/v1"

// NewHTTPClient returns the production client. Empty Config fields fall
// back to defaults documented above.
func NewHTTPClient(cfg Config) *HTTPClient {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = 4
	}
	if cfg.InitialBackoff == 0 {
		cfg.InitialBackoff = 100 * time.Millisecond
	}
	if cfg.MaxBackoff == 0 {
		cfg.MaxBackoff = 1600 * time.Millisecond
	}
	if cfg.CircuitBreakerThreshold == 0 {
		cfg.CircuitBreakerThreshold = 5
	}
	if cfg.CircuitBreakerCooldown == 0 {
		cfg.CircuitBreakerCooldown = 30 * time.Second
	}
	return &HTTPClient{cfg: cfg}
}

// HTTPClient implements Client against a real Astrolabe deployment.
// Retry on 5xx + transport errors. 4xx returns immediately. Circuit
// breaker opens after N consecutive failures and rejects fast for a
// cooldown window.
type HTTPClient struct {
	cfg Config

	mu              sync.Mutex
	consecutiveFail int
	openedAt        time.Time
}

// ErrCircuitOpen signals the breaker is open and the caller should
// fall through to a degraded path.
var ErrCircuitOpen = errors.New("astrolabe: circuit breaker open")

// ErrUnexpectedStatus wraps non-2xx HTTP status codes that aren't
// covered by a typed error.
type ErrUnexpectedStatus struct {
	StatusCode int
	Body       string
}

func (e *ErrUnexpectedStatus) Error() string {
	return fmt.Sprintf("astrolabe: unexpected status %d: %s", e.StatusCode, e.Body)
}

// Health probes /health. Always retried on 5xx; 4xx returns immediately.
func (c *HTTPClient) Health(ctx context.Context) (*HealthResp, error) {
	var resp HealthResp
	// Note: /health is at base host, not under /api/v1. We strip the path.
	url := stripAPIv1(c.cfg.BaseURL) + "/health"
	if err := c.do(ctx, http.MethodGet, url, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// CreateCollection POSTs /api/v1/collections with name + description +
// collection_type as query params and tags in JSON body.
func (c *HTTPClient) CreateCollection(ctx context.Context, req CreateCollectionReq) (*Collection, error) {
	q := url.Values{}
	q.Set("name", req.Name)
	if req.Description != "" {
		q.Set("description", req.Description)
	}
	if req.CollectionType != "" {
		q.Set("collection_type", req.CollectionType)
	}
	endpoint := c.cfg.BaseURL + "/collections?" + q.Encode()

	body := struct {
		Tags []string `json:"tags,omitempty"`
	}{Tags: req.Tags}

	var resp Collection
	if err := c.do(ctx, http.MethodPost, endpoint, body, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// PostDocuments adds documents to a collection. Body is the JSON-form of
// PostDocumentsReq (collection_id + texts + optional document_ids).
func (c *HTTPClient) PostDocuments(ctx context.Context, req PostDocumentsReq) (*PostDocumentsResp, error) {
	if req.CollectionID == "" {
		return nil, errors.New("astrolabe: PostDocuments requires CollectionID")
	}
	if len(req.Texts) == 0 {
		return nil, errors.New("astrolabe: PostDocuments requires at least one text")
	}
	endpoint := c.cfg.BaseURL + "/documents"
	var resp PostDocumentsResp
	if err := c.do(ctx, http.MethodPost, endpoint, req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// SearchHybrid runs hybrid (vector + text) search via /search/hybrid.
func (c *HTTPClient) SearchHybrid(ctx context.Context, req SearchReq) (*SearchResp, error) {
	return c.search(ctx, "/search/hybrid", req, true)
}

// SearchVector runs pure vector search via /search/vector.
func (c *HTTPClient) SearchVector(ctx context.Context, req SearchReq) (*SearchResp, error) {
	return c.search(ctx, "/search/vector", req, false)
}

func (c *HTTPClient) search(ctx context.Context, path string, req SearchReq, hybrid bool) (*SearchResp, error) {
	if req.Query == "" {
		return nil, errors.New("astrolabe: search requires Query")
	}
	q := url.Values{}
	q.Set("query", req.Query)
	if req.CollectionID != "" {
		q.Set("collection_id", req.CollectionID)
	}
	if req.Limit > 0 {
		q.Set("limit", strconv.Itoa(req.Limit))
	}
	if hybrid && req.Reranker != "" {
		q.Set("reranker", req.Reranker)
	}
	endpoint := c.cfg.BaseURL + path + "?" + q.Encode()
	var resp SearchResp
	if err := c.do(ctx, http.MethodPost, endpoint, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// do is the shared retry/CB-aware HTTP call. Body is JSON-encoded if
// non-nil. Out is JSON-decoded if non-nil and the response is 2xx.
func (c *HTTPClient) do(ctx context.Context, method, urlStr string, body, out interface{}) error {
	if !c.breakerAllow() {
		return ErrCircuitOpen
	}

	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("astrolabe: marshal body: %w", err)
		}
	}

	backoff := c.cfg.InitialBackoff
	var lastErr error
	for attempt := 0; attempt <= c.cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
			if backoff *= 2; backoff > c.cfg.MaxBackoff {
				backoff = c.cfg.MaxBackoff
			}
		}

		req, err := http.NewRequestWithContext(ctx, method, urlStr, bytes.NewReader(bodyBytes))
		if err != nil {
			return fmt.Errorf("astrolabe: build request: %w", err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Accept", "application/json")

		resp, err := c.cfg.HTTPClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("astrolabe: transport: %w", err)
			c.breakerRecordFailure()
			continue
		}

		// 4xx → don't retry; 5xx → retry.
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			c.breakerRecordSuccess() // 4xx is a healthy response from Astrolabe's perspective
			return &ErrUnexpectedStatus{StatusCode: resp.StatusCode, Body: string(b)}
		}
		if resp.StatusCode >= 500 {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			lastErr = &ErrUnexpectedStatus{StatusCode: resp.StatusCode, Body: string(b)}
			c.breakerRecordFailure()
			continue
		}

		// 2xx — success.
		defer resp.Body.Close()
		c.breakerRecordSuccess()
		if out == nil {
			return nil
		}
		dec := json.NewDecoder(resp.Body)
		if err := dec.Decode(out); err != nil && err != io.EOF {
			return fmt.Errorf("astrolabe: decode response: %w", err)
		}
		return nil
	}
	return fmt.Errorf("astrolabe: exhausted retries: %w", lastErr)
}

// --- circuit breaker ---

func (c *HTTPClient) breakerAllow() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.consecutiveFail < c.cfg.CircuitBreakerThreshold {
		return true
	}
	// Open: only allow trial after cooldown.
	if time.Since(c.openedAt) > c.cfg.CircuitBreakerCooldown {
		// Half-open: allow this attempt; success will close the breaker.
		return true
	}
	return false
}

func (c *HTTPClient) breakerRecordFailure() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.consecutiveFail++
	if c.consecutiveFail == c.cfg.CircuitBreakerThreshold {
		c.openedAt = time.Now()
	}
}

func (c *HTTPClient) breakerRecordSuccess() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.consecutiveFail = 0
}

// stripAPIv1 removes a trailing /api/v1 (with or without slash) from a base
// URL so /health (which is mounted at root) can be reached.
func stripAPIv1(base string) string {
	for _, suffix := range []string{"/api/v1/", "/api/v1"} {
		if len(base) >= len(suffix) && base[len(base)-len(suffix):] == suffix {
			return base[:len(base)-len(suffix)]
		}
	}
	return base
}
