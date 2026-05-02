// Package flywheel is the binding decision spine (M10).
//
// Two flows:
//
//	RetrieveRelevant(query, scope, top_k) → ranked decisions for a new task
//	RecordInjection(resolution_id, into_task_id) → bump usage stats
//
// Architecture v2.3 §M10 + acceptance F8.1 (hit), F8.3 (cold start).
//
// α scope: plugin.go pre-dispatch hook patch is deferred to a post-α PR
// (like G4's System Caller patch). The CLI (Phase H) calls Retrieve
// directly so the binding loop is end-to-end demonstrable without
// modifying plugin.go's 3368 LOC.
//
// Cache: in-process LRU, 500 entries, 5-min TTL. Invalidated on
// RecordInjection to keep last_referenced_at fresh in subsequent reads.
package flywheel

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/windborneos/matrix/internal/service/decision_library"
)

// Cfg controls cache behavior.
type Cfg struct {
	CacheSize      int           // default 500
	CacheTTL       time.Duration // default 5min
	MinPrecedents  int           // ColdStart threshold; default 1
}

// Service composes decision_library with caching + bookkeeping.
type Service struct {
	cfg     Cfg
	pool    *pgxpool.Pool
	library *decision_library.Service

	mu    sync.Mutex
	cache *retrieveCache
}

// New constructs a flywheel Service.
func New(cfg Cfg, pool *pgxpool.Pool, lib *decision_library.Service) *Service {
	if cfg.CacheSize == 0 {
		cfg.CacheSize = 500
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = 5 * time.Minute
	}
	if cfg.MinPrecedents == 0 {
		cfg.MinPrecedents = 1
	}
	return &Service{
		cfg:     cfg,
		pool:    pool,
		library: lib,
		cache:   newRetrieveCache(cfg.CacheSize),
	}
}

// RetrieveReq is the input to RetrieveRelevant.
type RetrieveReq struct {
	Query string
	Scope []string
	TopK  int
	State []string // d35_state filter; default {active, dormant}
}

// RetrieveResp wraps the matches + cold-start warning.
type RetrieveResp struct {
	Matches            []Match
	ColdStartWarning   bool   // true when matches < MinPrecedents
	CacheHit           bool
	GeneratedAt        time.Time
}

// Match is one injected decision plus mode + reason.
type Match struct {
	ResolutionID string
	Title        string
	Rationale    string
	D35State     string
	BindingScope []string
	InjectMode   InjectMode
	WhyMatched   string
	Score        float64
}

// InjectMode mirrors fsm.InjectMode but lives in flywheel because the
// flywheel is the canonical caller for this enum at task pre-dispatch.
type InjectMode string

const (
	InjectHard      InjectMode = "hard_inject"
	InjectWarm      InjectMode = "warm_reference"
	InjectHotPrompt InjectMode = "hot_prompt"
	InjectNone      InjectMode = "no_inject"
)

// --- errors -----------------------------------------------------------------

var (
	ErrEmptyQuery      = errors.New("flywheel: query required")
	ErrLibraryRequired = errors.New("flywheel: decision_library not configured")
	ErrInjectionRecord = errors.New("flywheel: failed to record injection")
)

// RetrieveRelevant returns the top-K decisions matching (query, scope)
// with their inject modes. Hits are cached; cache is keyed by
// (query, scope, state, top_k).
func (s *Service) RetrieveRelevant(ctx context.Context, req RetrieveReq) (*RetrieveResp, error) {
	if strings.TrimSpace(req.Query) == "" {
		return nil, ErrEmptyQuery
	}
	if s.library == nil {
		return nil, ErrLibraryRequired
	}
	if req.TopK == 0 {
		req.TopK = 10
	}

	key := makeKey(req)
	if cached := s.cache.get(key); cached != nil {
		out := *cached
		out.CacheHit = true
		return &out, nil
	}

	libResults, err := s.library.Search(ctx, decision_library.SearchReq{
		Query: req.Query,
		Scope: req.Scope,
		TopK:  req.TopK,
		State: req.State,
	})
	if err != nil {
		return nil, fmt.Errorf("flywheel: library search: %w", err)
	}

	matches := make([]Match, 0, len(libResults))
	for _, r := range libResults {
		matches = append(matches, Match{
			ResolutionID: r.Decision.ResolutionID,
			Title:        r.Decision.Title,
			Rationale:    r.Decision.Rationale,
			D35State:     r.Decision.D35State,
			BindingScope: r.Decision.BindingScope,
			InjectMode:   modeFor(r.Decision.D35State),
			WhyMatched:   r.WhyMatched,
			Score:        r.Score,
		})
	}

	resp := &RetrieveResp{
		Matches:          matches,
		ColdStartWarning: len(matches) < s.cfg.MinPrecedents,
		GeneratedAt:      time.Now(),
	}
	s.cache.put(key, resp, s.cfg.CacheTTL)
	return resp, nil
}

// RecordInjection bumps resolution_usage_stats.enforced_count and updates
// resolutions.last_referenced_at. Caller invokes this AFTER successfully
// injecting a decision into a new task's contract.
func (s *Service) RecordInjection(ctx context.Context, resolutionID, intoTaskID string) error {
	if s.pool == nil {
		return nil // no-op when no DB (tests with mocked library)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `
		UPDATE resolution_usage_stats
		   SET enforced_count = enforced_count + 1,
		       last_updated   = now()
		 WHERE resolution_id = $1
	`, resolutionID); err != nil {
		return fmt.Errorf("%w: %v", ErrInjectionRecord, err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE resolutions
		   SET last_referenced_at = now()
		 WHERE resolution_id = $1
	`, resolutionID); err != nil {
		return fmt.Errorf("%w: %v", ErrInjectionRecord, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	// Cache invalidation: drop everything (simple) since the matched
	// resolution's last_referenced_at + state may have shifted.
	s.cache.flush()
	return nil
}

// modeFor maps d35_state to inject behavior. Mirrors fsm.DecisionInject.
func modeFor(state string) InjectMode {
	switch state {
	case "active":
		return InjectHard
	case "dormant":
		return InjectWarm
	case "challenged":
		return InjectHotPrompt
	default:
		return InjectNone
	}
}

// --- cache -----------------------------------------------------------------

type retrieveCache struct {
	mu    sync.Mutex
	cap   int
	items map[string]*retrieveCacheEntry
	order []string
}

type retrieveCacheEntry struct {
	value   *RetrieveResp
	expires time.Time
}

func newRetrieveCache(cap int) *retrieveCache {
	return &retrieveCache{cap: cap, items: make(map[string]*retrieveCacheEntry, cap)}
}

func (c *retrieveCache) get(key string) *RetrieveResp {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok || time.Now().After(e.expires) {
		if ok {
			delete(c.items, key)
			c.removeOrder(key)
		}
		return nil
	}
	return e.value
}

func (c *retrieveCache) put(key string, v *RetrieveResp, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.items[key]; !exists {
		c.order = append(c.order, key)
		if len(c.items) >= c.cap && c.cap > 0 {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.items, oldest)
		}
	}
	c.items[key] = &retrieveCacheEntry{value: v, expires: time.Now().Add(ttl)}
}

func (c *retrieveCache) flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = make(map[string]*retrieveCacheEntry, c.cap)
	c.order = c.order[:0]
}

func (c *retrieveCache) removeOrder(key string) {
	for i, k := range c.order {
		if k == key {
			c.order = append(c.order[:i], c.order[i+1:]...)
			return
		}
	}
}

func makeKey(req RetrieveReq) string {
	scope := strings.Join(req.Scope, ",")
	state := strings.Join(req.State, ",")
	return fmt.Sprintf("%s|%s|%s|%d", req.Query, scope, state, req.TopK)
}
