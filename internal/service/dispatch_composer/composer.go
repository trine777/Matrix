// Package dispatch_composer implements the 3-tier dispatch question
// generation strategy from architecture v2.3 §M13:
//
//	tier1 — gemma_async       : 2s timeout against live Gemma at :11435
//	tier2 — cached_template   : L1 LRU keyed by (role, context_hash)
//	tier3 — static_default    : deterministic StaticClient (always available)
//
// Falls through tier1 → tier2 → tier3 on each failure or timeout. The
// returned Quality field tells the caller which tier served the request,
// which is persisted on tasks.dispatch_quality (migration 023e + 027).
package dispatch_composer

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/windborneos/matrix/internal/clients/gemma"
)

// Quality enumerates the canonical dispatch_quality values. Mirrors the
// tasks.dispatch_quality CHECK constraint added by migration 023e (027).
type Quality string

const (
	QualityGemmaHigh       Quality = "gemma_high"
	QualityGemmaLow        Quality = "gemma_low"
	QualityHumanOverridden Quality = "human_overridden"
	QualityFallback        Quality = "fallback"
)

// Config controls timeouts and cache size.
type Config struct {
	GemmaTimeout time.Duration // tier1 timeout; default 2s
	CacheSize    int           // tier2 LRU capacity; default 256
	CacheTTL     time.Duration // tier2 entry max age; default 10min
}

// Composer composes a dispatch question via the 3-tier chain.
type Composer struct {
	cfg     Config
	gemma   gemma.Client
	static  gemma.Client
	cache   *lruCache
}

// New constructs a Composer. `gemmaClient` is the live HTTP client (may
// be nil — composer falls through to static immediately). `staticClient`
// is the deterministic fallback (always required).
func New(cfg Config, gemmaClient, staticClient gemma.Client) *Composer {
	if cfg.GemmaTimeout == 0 {
		cfg.GemmaTimeout = 2 * time.Second
	}
	if cfg.CacheSize == 0 {
		cfg.CacheSize = 256
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = 10 * time.Minute
	}
	return &Composer{
		cfg:    cfg,
		gemma:  gemmaClient,
		static: staticClient,
		cache:  newLRU(cfg.CacheSize),
	}
}

// ComposeResp is the unified return: question text + which tier served it.
type ComposeResp struct {
	Question string
	Quality  Quality
	// Confidence is Gemma-reported (0..1). Static fills 0.5.
	Confidence float64
}

// Compose runs the 3-tier strategy. Always returns a non-empty result
// (tier3 is always available); only returns an error if context is
// cancelled mid-flight.
func (c *Composer) Compose(ctx context.Context, req gemma.DispatchQuestionReq) (*ComposeResp, error) {
	cacheKey := makeCacheKey(req)

	// --- tier1: live Gemma with bounded timeout -----------------------------
	if c.gemma != nil {
		tierCtx, cancel := context.WithTimeout(ctx, c.cfg.GemmaTimeout)
		resp, err := c.gemma.GenerateDispatchQuestion(tierCtx, req)
		cancel()
		if err == nil && resp != nil && resp.Question != "" {
			quality := QualityGemmaHigh
			if resp.Confidence > 0 && resp.Confidence < 0.5 {
				quality = QualityGemmaLow
			}
			c.cache.put(cacheKey, resp.Question, c.cfg.CacheTTL)
			return &ComposeResp{
				Question:   resp.Question,
				Quality:    quality,
				Confidence: resp.Confidence,
			}, nil
		}
		// Tier1 failed — fall through to tier2.
	}

	// --- tier2: L1 cache ----------------------------------------------------
	if cached, ok := c.cache.get(cacheKey); ok {
		return &ComposeResp{
			Question:   cached,
			Quality:    QualityFallback,
			Confidence: 0.4,
		}, nil
	}

	// --- tier3: static ------------------------------------------------------
	resp, err := c.static.GenerateDispatchQuestion(ctx, req)
	if err != nil {
		return nil, err
	}
	c.cache.put(cacheKey, resp.Question, c.cfg.CacheTTL)
	return &ComposeResp{
		Question:   resp.Question,
		Quality:    QualityFallback,
		Confidence: resp.Confidence,
	}, nil
}

// InvalidateRole drops every cached entry for a role. Called when a
// decision in a role's scope flips state (architecture: cache invalidate
// on decision state change).
func (c *Composer) InvalidateRole(role string) {
	c.cache.invalidatePrefix(role + "|")
}

// --- cache key derivation --------------------------------------------------

func makeCacheKey(req gemma.DispatchQuestionReq) string {
	// Stable hash over (role, topic_question, meeting_form, sorted speeches/evidences).
	h := sha1.New()
	h.Write([]byte(req.Role))
	h.Write([]byte{'|'})
	h.Write([]byte(req.TopicQuestion))
	h.Write([]byte{'|'})
	h.Write([]byte(req.MeetingForm))
	h.Write([]byte{'|'})

	speeches := append([]string(nil), req.RecentSpeeches...)
	sort.Strings(speeches)
	for _, s := range speeches {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	evidences := append([]string(nil), req.EvidenceSummaries...)
	sort.Strings(evidences)
	for _, e := range evidences {
		h.Write([]byte(e))
		h.Write([]byte{0})
	}
	return req.Role + "|" + hex.EncodeToString(h.Sum(nil))
}

// --- minimal LRU with TTL ---------------------------------------------------

type lruCache struct {
	mu    sync.Mutex
	cap   int
	items map[string]*lruEntry
	order []string // simple slice; OK at α scale (256 entries)
}

type lruEntry struct {
	value   string
	expires time.Time
}

func newLRU(cap int) *lruCache {
	return &lruCache{
		cap:   cap,
		items: make(map[string]*lruEntry, cap),
	}
}

func (c *lruCache) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok {
		return "", false
	}
	if time.Now().After(e.expires) {
		delete(c.items, key)
		c.removeOrder(key)
		return "", false
	}
	c.touch(key)
	return e.value, true
}

func (c *lruCache) put(key, value string, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.items[key]; exists {
		c.touch(key)
	} else {
		c.order = append(c.order, key)
		if len(c.items) >= c.cap && c.cap > 0 {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.items, oldest)
		}
	}
	c.items[key] = &lruEntry{value: value, expires: time.Now().Add(ttl)}
}

func (c *lruCache) invalidatePrefix(prefix string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.items {
		if strings.HasPrefix(k, prefix) {
			delete(c.items, k)
			c.removeOrder(k)
		}
	}
}

func (c *lruCache) touch(key string) {
	for i, k := range c.order {
		if k == key {
			c.order = append(c.order[:i], c.order[i+1:]...)
			c.order = append(c.order, key)
			return
		}
	}
}

func (c *lruCache) removeOrder(key string) {
	for i, k := range c.order {
		if k == key {
			c.order = append(c.order[:i], c.order[i+1:]...)
			return
		}
	}
}
