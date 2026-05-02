// Package document_reader implements Stoa's 4-tier document storage
// router and per-agent token budget enforcement (architecture v2.3
// §13 Document Read Protocol; F13.1).
//
// Tiers (per stoa/contracts/astrolabe-collections.v1.yaml routing_threshold):
//
//	T1 — inline (≤ 2 KB)              : body returned in JSON response
//	T2 — Astrolabe Collection (2 KB..10 MB) : POSTed to stoa.<env>.evidence.v1
//	T3 — Fly volume blob (> 10 MB)    : caller-managed; we store signed URL
//	T4 — external URL passthrough     : we store the URL only, no body
//
// Token budget (architecture §13):
//
//	warn_at            = 90 000 tokens   → response includes X-Stoa-Token-Warn
//	force_summarize_at = 95 000 tokens   → next read returns ErrTokenBudget
//
// The budget is per (meeting_id, agent_identity); persisted in a
// lightweight in-memory ledger for α (PG-backed in γ when dashboards
// need historical visibility).
package document_reader

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Tier is one of the four storage tiers.
type Tier string

const (
	TierT1 Tier = "T1"
	TierT2 Tier = "T2"
	TierT3 Tier = "T3"
	TierT4 Tier = "T4"
)

// Routing thresholds in bytes.
const (
	T1MaxBytes int = 2 * 1024
	T2MaxBytes int = 10 * 1024 * 1024
)

// Token budget thresholds per agent per meeting.
const (
	BudgetWarnAt   int = 90_000
	BudgetExceedAt int = 95_000
)

// ErrTokenBudgetExceeded is returned when an agent's reads in a meeting
// exceed BudgetExceedAt tokens; chair must summarize before further reads.
var ErrTokenBudgetExceeded = errors.New("document_reader: token budget exceeded; force_summarize required")

// Document is the canonical record returned to callers. T1 contains the
// inline content; T2/T3/T4 carry references the caller fetches via a
// follow-up call.
type Document struct {
	DocumentID string
	Tier       Tier
	// Inline holds T1 content; empty for T2/T3/T4.
	Inline string
	// AstrolabeRef is set for T2; format "stoa.<env>.evidence.v1/<doc_id>".
	AstrolabeRef string
	// BlobRef is set for T3; format "fly-volume://<path>".
	BlobRef string
	// URL is set for T4.
	URL string
	// SizeBytes of the source content.
	SizeBytes int
}

// RouteIn is the input for routing decisions.
type RouteIn struct {
	Body      []byte // raw body when known (T1/T2 inputs)
	BlobRef   string // T3 only — caller pre-uploaded the blob
	URL       string // T4 only — external URL
}

// Route picks a tier from RouteIn. Caller passes either Body, BlobRef,
// or URL — exactly one. Tier is determined by size (Body) or origin.
func Route(in RouteIn) (Tier, error) {
	switch {
	case in.URL != "":
		return TierT4, nil
	case in.BlobRef != "":
		return TierT3, nil
	case in.Body != nil:
		size := len(in.Body)
		switch {
		case size <= T1MaxBytes:
			return TierT1, nil
		case size <= T2MaxBytes:
			return TierT2, nil
		default:
			return TierT3, nil // body too large for inline + Astrolabe; caller must blob-upload first
		}
	default:
		return "", fmt.Errorf("document_reader: at least one of Body/BlobRef/URL required")
	}
}

// Budget tracks token consumption per (meeting_id, agent_identity).
type Budget struct {
	mu      sync.RWMutex
	ledger  map[budgetKey]int
}

type budgetKey struct {
	MeetingID    string
	AgentID      string
}

// NewBudget creates a fresh in-memory budget.
func NewBudget() *Budget {
	return &Budget{ledger: make(map[budgetKey]int)}
}

// Used returns the current token total for (meeting, agent).
func (b *Budget) Used(meetingID, agentID string) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.ledger[budgetKey{meetingID, agentID}]
}

// Charge attempts to debit `tokens` against the agent's budget. Returns
// the new total; ErrTokenBudgetExceeded if the post-debit total crosses
// BudgetExceedAt. Atomic.
func (b *Budget) Charge(meetingID, agentID string, tokens int) (int, error) {
	if tokens < 0 {
		return 0, fmt.Errorf("document_reader: tokens must be non-negative")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	k := budgetKey{meetingID, agentID}
	current := b.ledger[k]
	next := current + tokens
	if current >= BudgetExceedAt {
		// Already over; reject without debiting.
		return current, ErrTokenBudgetExceeded
	}
	b.ledger[k] = next
	if next >= BudgetExceedAt {
		return next, ErrTokenBudgetExceeded
	}
	return next, nil
}

// ShouldWarn returns true when the agent crossed BudgetWarnAt but hasn't
// hit BudgetExceedAt yet. Used to set a warning header on responses.
func (b *Budget) ShouldWarn(meetingID, agentID string) bool {
	used := b.Used(meetingID, agentID)
	return used >= BudgetWarnAt && used < BudgetExceedAt
}

// Reset clears budget for (meeting, agent). Used by chair force_summarize
// flow that gives the agent a fresh slate.
func (b *Budget) Reset(meetingID, agentID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.ledger, budgetKey{meetingID, agentID})
}

// EstimateTokens crudely converts byte size to a token count (~4 chars/token).
// Production should use tiktoken/gpt-tokenizer; α's heuristic is fine for
// budget enforcement at coarse granularity.
func EstimateTokens(body []byte) int {
	if len(body) == 0 {
		return 0
	}
	return (len(body) + 3) / 4
}

// ReadAll is a convenience: charge the agent for reading a document and
// return the document. T1 is returned inline; T2-T4 require a follow-up
// fetch by the caller (this α version doesn't make outgoing HTTP calls
// to Astrolabe inside ReadAll — Phase E composes that).
func (b *Budget) ReadAll(_ context.Context, meetingID, agentID string, doc Document) (Document, error) {
	tokens := EstimateTokens([]byte(doc.Inline)) + (doc.SizeBytes+3)/4
	if _, err := b.Charge(meetingID, agentID, tokens); err != nil {
		return doc, err
	}
	return doc, nil
}
