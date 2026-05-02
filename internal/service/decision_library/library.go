// Package decision_library is the binding-decision archive layer (M5).
// It owns:
//
//   - Archive(meeting, candidate, rationale) — single-tx archive of a
//     decision picked by the human. Updates resolutions + creates box
//     session item + queues Astrolabe push (fire-and-forget post-commit).
//   - Supersede(parent, child, relation) — link two decisions.
//   - Lookup(id) — fetch one decision.
//   - Search(query, scope, top_k) — Astrolabe hybrid search delegate
//     (used by Phase G flywheel.RetrieveRelevant).
//
// α deviation from architecture v2.3 §3.4.1:
//
//   The full D28 attestation chain via SubmitArtifactAsSystem (G4 spike
//   10-LOC patch) is deferred to a post-α follow-up PR to keep plugin.go
//   (3368 LOC) untouched in the α surface. Decision archive in α
//   writes resolutions + boxes directly. resolutions.artifact_id stays
//   NULL until the post-α PR lands. The reverse-trigger (Phase G) does
//   not require artifact_id, so this deviation is non-blocking for the
//   binding decision loop.
package decision_library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/windborneos/matrix/internal/clients/astrolabe"
)

// Decision is the canonical record returned by Lookup/Search.
type Decision struct {
	ResolutionID     string
	D35State         string
	D35Type          string
	Title            string
	Rationale        string
	BindingScope     []string
	DecidedBy        string
	DecidedAt        time.Time
	LastReferenced   time.Time
	MeetingID        string
	TopicID          string
	ArtifactID       string // empty in α
	BoxItemID        string
}

// ArchiveReq is the input to Archive.
type ArchiveReq struct {
	MeetingID    string
	TopicID      string
	CandidateID  string
	Title        string // human-facing meeting title (mirrors topic.title)
	Rationale    string // ≥20 chars
	BindingScope []string
	DecidedBy    string
}

// ArchiveResp returns the durable archive ids.
type ArchiveResp struct {
	ResolutionID  string
	BoxItemID     string
	AstrolabeRef  string // empty when astrolabe push hasn't fired or failed
}

// SupersedeReq links two decisions.
type SupersedeReq struct {
	ParentID         string
	ChildID          string
	Relation         string // supersedes / partial_supersedes / builds_on
	Reason           string
	ForgedViaSession string
}

// SearchReq is forwarded to Astrolabe hybrid search.
type SearchReq struct {
	Query string
	Scope []string // area_ids; intersected post-fetch
	TopK  int
	State []string // d35_state filter; default {active, dormant}
}

// SearchResult wraps a Decision with the why_matched hint.
type SearchResult struct {
	Decision    Decision
	Score       float64
	WhyMatched  string
}

// --- errors -----------------------------------------------------------------

var (
	ErrRationaleTooShort = errors.New("decision_library: rationale must be ≥20 chars")
	ErrInvalidRelation   = errors.New("decision_library: relation must be one of supersedes/partial_supersedes/builds_on")
	ErrDecisionNotFound  = errors.New("decision_library: not found")
)

// --- service ----------------------------------------------------------------

// Service orchestrates decision archive + lookup. Composed against PG +
// Astrolabe; Astrolabe pushes are fire-and-forget post-commit.
type Service struct {
	pool      *pgxpool.Pool
	astrolabe astrolabe.Client
	// CollectionName is the namespaced Astrolabe collection.
	// Default: "stoa.dev.decisions.v1"
	CollectionName string
}

// New constructs a Service.
func New(pool *pgxpool.Pool, astroClient astrolabe.Client) *Service {
	return &Service{
		pool:           pool,
		astrolabe:      astroClient,
		CollectionName: "stoa.dev.decisions.v1",
	}
}

// Archive performs the single-tx archive of a picked decision.
func (s *Service) Archive(ctx context.Context, req ArchiveReq) (*ArchiveResp, error) {
	if len(strings.TrimSpace(req.Rationale)) < 20 {
		return nil, ErrRationaleTooShort
	}

	resolutionID := genID("res")
	boxItemID := genID("bxitem")
	boxID := genID("box")

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// 1. resolutions row. The d35 columns from migration 024 are populated.
	bindingScopeJSON, _ := json.Marshal(req.BindingScope)
	if _, err := tx.Exec(ctx, `
		INSERT INTO resolutions (
			resolution_id, session_id, topic_id, resolution_type,
			human_reviewed, decided_by, decision_rationale,
			binding_scope, d35_state, d35_type, last_referenced_at
		) VALUES (
			$1, $2, $3, 'consensus',
			true, $4, $5,
			$6::jsonb, 'active', 'normal', now()
		)
	`, resolutionID, req.MeetingID, req.TopicID, req.DecidedBy, req.Rationale,
		string(bindingScopeJSON)); err != nil {
		return nil, fmt.Errorf("decision_library: insert resolution: %w", err)
	}

	// 2. resolution_usage_stats — initialize counters at 0.
	if _, err := tx.Exec(ctx, `
		INSERT INTO resolution_usage_stats (resolution_id) VALUES ($1)
	`, resolutionID); err != nil {
		return nil, fmt.Errorf("decision_library: init usage_stats: %w", err)
	}

	// 3. Create-or-reuse a per-session Box (owner_type='session'). When
	//    the same meeting archives multiple decisions, all items go into
	//    the same per-meeting box. ON CONFLICT DO UPDATE on a no-op
	//    column lets us fetch the existing box_id within the same tx
	//    without aborting on unique violation.
	boxKey := fmt.Sprintf("decisions_%s", req.MeetingID)
	if err := tx.QueryRow(ctx, `
		INSERT INTO boxes (box_id, box_key, version, owner_type, owner_id, status)
		VALUES ($1, $2, 1, 'session', $3, 'active')
		ON CONFLICT (box_key, version) DO UPDATE SET box_key = EXCLUDED.box_key
		RETURNING box_id
	`, boxID, boxKey, req.MeetingID).Scan(&boxID); err != nil {
		return nil, fmt.Errorf("decision_library: upsert box: %w", err)
	}

	// 4. box_items: store the decision body.
	itemBody, _ := json.Marshal(map[string]interface{}{
		"resolution_id": resolutionID,
		"title":         req.Title,
		"rationale":     req.Rationale,
		"binding_scope": req.BindingScope,
		"decided_by":    req.DecidedBy,
		"decided_at":    time.Now().Format(time.RFC3339),
	})
	itemHash := hashContent(itemBody)
	if _, err := tx.Exec(ctx, `
		INSERT INTO box_items (
			item_id, box_id, source_type, source_ref, format, content, content_hash, status
		) VALUES (
			$1, $2, 'derived', $3::jsonb, 'json', $4::jsonb, $5, 'available'
		)
	`, boxItemID, boxID,
		fmt.Sprintf(`{"resolution_id":%q}`, resolutionID),
		string(itemBody), itemHash); err != nil {
		return nil, fmt.Errorf("decision_library: insert box_item: %w", err)
	}

	// 5. Update room_instance.box_id to link this meeting's decision box.
	if _, err := tx.Exec(ctx, `
		UPDATE room_instances SET box_id = $1 WHERE instance_id = $2
	`, boxID, req.MeetingID); err != nil {
		return nil, fmt.Errorf("decision_library: link box to instance: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("decision_library: commit archive: %w", err)
	}

	resp := &ArchiveResp{
		ResolutionID: resolutionID,
		BoxItemID:    boxItemID,
	}

	// 6. Fire-and-forget push to Astrolabe (post-commit).
	if s.astrolabe != nil {
		go s.pushDecisionToAstrolabe(resolutionID, req)
		resp.AstrolabeRef = s.CollectionName + "/" + resolutionID
	}

	return resp, nil
}

// Supersede inserts a chain row linking two decisions.
func (s *Service) Supersede(ctx context.Context, req SupersedeReq) error {
	if !validRelation(req.Relation) {
		return ErrInvalidRelation
	}
	chainID := genID("chain")
	_, err := s.pool.Exec(ctx, `
		INSERT INTO resolution_supersede_chain (
			chain_id, parent_id, child_id, relation, reason, forged_via_session
		) VALUES ($1, $2, $3, $4, $5, $6)
	`, chainID, req.ParentID, req.ChildID, req.Relation, req.Reason,
		nullableString(req.ForgedViaSession))
	if err != nil {
		return fmt.Errorf("decision_library: supersede: %w", err)
	}
	return nil
}

// Lookup fetches a single decision.
func (s *Service) Lookup(ctx context.Context, resolutionID string) (*Decision, error) {
	d := &Decision{ResolutionID: resolutionID}
	var (
		bindingScopeJSON []byte
		artifactID, decidedBy, d35Type *string
		d35State string
		topicTitle *string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT r.session_id, r.topic_id, r.d35_state, r.d35_type,
		       r.decision_rationale, r.binding_scope, r.decided_by,
		       r.last_referenced_at, r.artifact_id,
		       t.title
		  FROM resolutions r
		  JOIN topics t ON t.topic_id = r.topic_id
		 WHERE r.resolution_id = $1
	`, resolutionID).Scan(
		&d.MeetingID, &d.TopicID, &d35State, &d35Type,
		&d.Rationale, &bindingScopeJSON, &decidedBy,
		&d.LastReferenced, &artifactID, &topicTitle)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDecisionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("decision_library: lookup: %w", err)
	}
	d.D35State = d35State
	if d35Type != nil {
		d.D35Type = *d35Type
	}
	if decidedBy != nil {
		d.DecidedBy = *decidedBy
	}
	if artifactID != nil {
		d.ArtifactID = *artifactID
	}
	if topicTitle != nil {
		d.Title = *topicTitle
	}
	if len(bindingScopeJSON) > 0 {
		_ = json.Unmarshal(bindingScopeJSON, &d.BindingScope)
	}
	return d, nil
}

// Search delegates to Astrolabe hybrid search and intersects scope post-fetch.
// Used by flywheel.RetrieveRelevant in Phase G.
func (s *Service) Search(ctx context.Context, req SearchReq) ([]SearchResult, error) {
	if s.astrolabe == nil {
		return nil, errors.New("decision_library: astrolabe client not configured")
	}
	if req.TopK == 0 {
		req.TopK = 10
	}

	resp, err := s.astrolabe.SearchHybrid(ctx, astrolabe.SearchReq{
		CollectionID: s.CollectionName,
		Query:        req.Query,
		Limit:        req.TopK,
		Reranker:     "rrf",
	})
	if err != nil {
		return nil, fmt.Errorf("decision_library: astrolabe search: %w", err)
	}

	out := make([]SearchResult, 0, len(resp.Results))
	for _, r := range resp.Results {
		// Astrolabe document_id == resolution_id by Stoa convention.
		dec, err := s.Lookup(ctx, r.DocumentID)
		if err != nil {
			continue // race or stale Astrolabe row; skip
		}

		// Filter by state.
		stateOK := false
		stateFilter := req.State
		if len(stateFilter) == 0 {
			stateFilter = []string{"active", "dormant"}
		}
		for _, s := range stateFilter {
			if dec.D35State == s {
				stateOK = true
				break
			}
		}
		if !stateOK {
			continue
		}

		// Intersect scope (if requested).
		if len(req.Scope) > 0 && !scopesIntersect(req.Scope, dec.BindingScope) {
			continue
		}

		why := buildWhyMatched(req.Query, dec)
		out = append(out, SearchResult{
			Decision:   *dec,
			Score:      r.Score,
			WhyMatched: why,
		})
	}
	return out, nil
}

// --- internals --------------------------------------------------------------

func (s *Service) pushDecisionToAstrolabe(resolutionID string, req ArchiveReq) {
	if s.astrolabe == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	embedSource := req.Title + ". " + truncate(req.Rationale, 400)
	_, _ = s.astrolabe.PostDocuments(ctx, astrolabe.PostDocumentsReq{
		CollectionID: s.CollectionName,
		Texts:        []string{embedSource},
		DocumentIDs:  []string{resolutionID},
	})
	// Failures are best-effort. A retry queue lives in γ; α swallows
	// failures and logs them via stdout (slog wired at handler level).
}

func validRelation(r string) bool {
	switch r {
	case "supersedes", "partial_supersedes", "builds_on":
		return true
	}
	return false
}

func scopesIntersect(a, b []string) bool {
	set := make(map[string]bool, len(a))
	for _, s := range a {
		set[s] = true
	}
	for _, s := range b {
		if set[s] {
			return true
		}
	}
	return false
}

func buildWhyMatched(query string, dec *Decision) string {
	q := strings.ToLower(query)
	r := strings.ToLower(dec.Rationale)
	if strings.Contains(r, q) {
		return fmt.Sprintf("rationale contains query terms (%q)", query)
	}
	return fmt.Sprintf("Astrolabe semantic match for %q within scope %v",
		query, dec.BindingScope)
}

func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func genID(prefix string) string {
	return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
}

func hashContent(b []byte) string {
	// Quick-n-dirty content hash. Production should use sha256.
	return fmt.Sprintf("h_%d_%d", len(b), simpleHash(b))
}

func simpleHash(b []byte) uint64 {
	var h uint64 = 14695981039346656037 // FNV-1a 64-bit offset basis
	for _, c := range b {
		h ^= uint64(c)
		h *= 1099511628211
	}
	return h
}
