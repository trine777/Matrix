// Package astrolabe is the HTTP client for Stoa's external Astrolabe
// service (semantic search + Collection store + metric engine).
//
// Production base URL: https://astrolabe.fly.dev/api/v1/
//
// Server-side embedding model: Astrolabe owns the embedding pipeline.
// Clients submit text strings, never vectors. The collection's
// `model_pin` metadata captures the observed model identity per
// stoa/contracts/astrolabe-collections.v1.yaml.
//
// Stoa α scope:
//   - Health probe
//   - Create / Get collection
//   - Post documents
//   - Hybrid search (decision retrieval entry point for flywheel.RetrieveRelevant)
//   - Vector search (fallback path)
//
// Out of scope for α: metrics engine, trust eval, projections,
// matrix-map registration. Stubbed in types.go for forward compatibility.
package astrolabe

import "time"

// HealthResp is the body of GET /health.
type HealthResp struct {
	Status string             `json:"status"`
	Stats  HealthStatsSummary `json:"stats"`
}

// HealthStatsSummary mirrors the Astrolabe /health "stats" subobject.
// Field set reflects production response observed 2026-04-27.
type HealthStatsSummary struct {
	Collections    int `json:"collections"`
	Documents      int `json:"documents"`
	Relations      int `json:"relations"`
	Events         int `json:"events"`
	AgentMemories  int `json:"agent_memories"`
	UniverseGoals  int `json:"universe_goals"`
	UniverseDeltas int `json:"universe_deltas"`
	Metrics        int `json:"metrics"`
	MetricResults  int `json:"metric_results"`
}

// CreateCollectionReq encapsulates the params for POST /api/v1/collections.
// Astrolabe takes Name + Description + CollectionType in URL query and
// Tags in JSON body. The client serializes appropriately.
type CreateCollectionReq struct {
	Name           string   `json:"-"`
	Description    string   `json:"-"`
	CollectionType string   `json:"-"`
	Tags           []string `json:"tags,omitempty"`
}

// Collection is the canonical record for a Stoa-owned Astrolabe collection.
// Stoa stores the (collection_id, model_pin) mapping locally so it can
// detect server-side embedding model upgrades (R2 mitigation).
type Collection struct {
	CollectionID   string    `json:"collection_id"`
	Name           string    `json:"name"`
	Description    string    `json:"description,omitempty"`
	CollectionType string    `json:"collection_type"`
	Tags           []string  `json:"tags,omitempty"`
	CreatedAt      time.Time `json:"created_at,omitempty"`
}

// PostDocumentsReq submits one or more text documents to a collection.
// Astrolabe computes embeddings server-side; clients pass texts only.
//
// DocumentIDs is optional; when omitted, Astrolabe assigns IDs.
type PostDocumentsReq struct {
	CollectionID string   `json:"collection_id"`
	Texts        []string `json:"texts"`
	DocumentIDs  []string `json:"document_ids,omitempty"`
}

// PostDocumentsResp returns the document IDs (in the same order as Texts).
type PostDocumentsResp struct {
	DocumentIDs []string `json:"document_ids"`
}

// SearchReq is the unified shape for vector / text / hybrid search.
// Astrolabe takes all fields as query params; the client URL-encodes.
//
// Reranker is hybrid-only; Astrolabe defaults to "rrf" if empty.
type SearchReq struct {
	Query        string `json:"-"`
	CollectionID string `json:"-"`
	Limit        int    `json:"-"`
	Reranker     string `json:"-"`
}

// SearchResp wraps the document hits.
type SearchResp struct {
	Results []SearchResult `json:"results"`
}

// SearchResult is one hit from a search.
type SearchResult struct {
	DocumentID string                 `json:"document_id"`
	Text       string                 `json:"text"`
	Score      float64                `json:"score"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
}

// ErrorResp captures Astrolabe error envelopes. FastAPI default shape.
type ErrorResp struct {
	Detail string `json:"detail"`
}
