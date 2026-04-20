package variance

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// EvolutionRequestStore is the persistence seam for the evolution_requests
// admin dashboard and the chooser's write-through path.
type EvolutionRequestStore interface {
	// UpsertOpen inserts a new open request, or merges into the existing
	// open row keyed by (room_definition_id, gap_hash).
	UpsertOpen(ctx context.Context, in UpsertEvolutionRequestInput, now time.Time) (*EvolutionRequest, error)
	// List returns rows matching the filter (all fields optional).
	List(ctx context.Context, filter EvolutionRequestFilter) ([]EvolutionRequest, error)
	// Get fetches one by id; returns nil, nil when missing.
	Get(ctx context.Context, requestID string) (*EvolutionRequest, error)
	// Resolve marks the request resolved; errors when it is not open.
	Resolve(ctx context.Context, requestID, resolvedBy, note string, at time.Time) error
	// Reject marks the request rejected; errors when it is not open.
	Reject(ctx context.Context, requestID, resolvedBy, reason string, at time.Time) error
}

// UpsertEvolutionRequestInput is what the chooser feeds when its verdict is
// VerdictRequestEvolution. The caller computes gap_hash through GapHash().
type UpsertEvolutionRequestInput struct {
	IDGenerator         func() string
	RoomDefinitionID    string
	GapHash             string
	GapDescription      string
	ClosestPathID       string
	RecommendedKind     string
	MetaWorkerReasoning string
	SourceTaskID        string
}

// EvolutionRequest is the read model.
type EvolutionRequest struct {
	RequestID           string    `json:"request_id"`
	RoomDefinitionID    string    `json:"room_definition_id"`
	GapHash             string    `json:"gap_hash"`
	GapDescription      string    `json:"gap_description,omitempty"`
	ClosestPathID       string    `json:"closest_path_id,omitempty"`
	RecommendedKind     string    `json:"recommended_kind,omitempty"`
	MetaWorkerReasoning string    `json:"meta_worker_reasoning,omitempty"`
	Status              string    `json:"status"`
	SourceTaskIDs       []string  `json:"source_task_ids"`
	SeenCount           int       `json:"seen_count"`
	FirstSeenAt         time.Time `json:"first_seen_at"`
	LastSeenAt          time.Time `json:"last_seen_at"`
	ResolvedBy          string    `json:"resolved_by,omitempty"`
	ResolvedAt          *time.Time `json:"resolved_at,omitempty"`
	ResolutionNote      string    `json:"resolution_note,omitempty"`
	RejectionReason     string    `json:"rejection_reason,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
}

// EvolutionRequestFilter scopes a List query.
type EvolutionRequestFilter struct {
	RoomDefinitionID string
	Status           string // "", "open", "resolved", "rejected"
	Limit            int    // 0 → default 100
}

// EvolutionRequestService wraps the store with validation + identity control.
type EvolutionRequestService struct {
	store EvolutionRequestStore
	clock func() time.Time
}

func NewEvolutionRequestService(store EvolutionRequestStore, clock func() time.Time) *EvolutionRequestService {
	if store == nil {
		panic("variance: EvolutionRequestService requires non-nil store")
	}
	if clock == nil {
		clock = time.Now
	}
	return &EvolutionRequestService{store: store, clock: clock}
}

// Ingest is invoked by the chooser when it emits VerdictRequestEvolution.
// The chooser computes gap_hash upstream; Ingest handles the idempotent
// UPSERT against the partial-unique index.
func (s *EvolutionRequestService) Ingest(ctx context.Context, in UpsertEvolutionRequestInput) (*EvolutionRequest, error) {
	if in.RoomDefinitionID == "" {
		return nil, errors.New("variance: RoomDefinitionID required")
	}
	if in.GapHash == "" {
		return nil, errors.New("variance: GapHash required")
	}
	if in.IDGenerator == nil {
		in.IDGenerator = defaultRequestID
	}
	return s.store.UpsertOpen(ctx, in, s.clock().UTC())
}

// List returns rows matching the filter, defaulting to "open".
func (s *EvolutionRequestService) List(ctx context.Context, filter EvolutionRequestFilter) ([]EvolutionRequest, error) {
	return s.store.List(ctx, filter)
}

// Get fetches one row; nil return = not found.
func (s *EvolutionRequestService) Get(ctx context.Context, requestID string) (*EvolutionRequest, error) {
	if requestID == "" {
		return nil, errors.New("variance: requestID required")
	}
	return s.store.Get(ctx, requestID)
}

// Resolve flips an open row to resolved + records who/why.
func (s *EvolutionRequestService) Resolve(ctx context.Context, requestID, resolvedBy, note string) error {
	if requestID == "" {
		return errors.New("variance: requestID required")
	}
	if resolvedBy == "" {
		return errors.New("variance: resolvedBy required")
	}
	return s.store.Resolve(ctx, requestID, resolvedBy, note, s.clock().UTC())
}

// Reject flips an open row to rejected + records who/why.
func (s *EvolutionRequestService) Reject(ctx context.Context, requestID, resolvedBy, reason string) error {
	if requestID == "" {
		return errors.New("variance: requestID required")
	}
	if resolvedBy == "" {
		return errors.New("variance: resolvedBy required")
	}
	if reason == "" {
		return errors.New("variance: reason required for reject")
	}
	return s.store.Reject(ctx, requestID, resolvedBy, reason, s.clock().UTC())
}

// GapHash produces a stable 16-char hex fingerprint over the (closest_path,
// description, recommended_kind) triple. Whitespace and case are normalized
// so "add binding" and "Add Binding " hash to the same value.
//
// Keeping the hash narrow (sha1[:16]) keeps the partial-unique index small;
// collision risk at a few thousand rows is negligible for the admin queue
// use-case.
func GapHash(closestPathID, description, recommendedKind string) string {
	parts := []string{
		strings.ToLower(strings.TrimSpace(closestPathID)),
		strings.Join(strings.Fields(strings.ToLower(description)), " "),
		strings.ToLower(strings.TrimSpace(recommendedKind)),
	}
	sort.Stable(sort.StringSlice{}) // no-op, kept to make this loop intent explicit
	h := sha1.Sum([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:8])
}

func defaultRequestID() string {
	return "req-evo-" + defaultEventID()[len("evt-met-"):]
}

// MaxSourceTasksPerRequest is the rolling cap on source_task_ids.
// Decision: bianlu-routing-technical.md v0.3 §2 (cap=50).
const MaxSourceTasksPerRequest = 50

// AppendSourceTaskID returns the updated tail-preserving task_id list.
// Exposed so the store layer can apply the cap without reimplementing it.
func AppendSourceTaskID(existing []string, next string) []string {
	if next == "" {
		return existing
	}
	for _, id := range existing {
		if id == next {
			return existing
		}
	}
	if len(existing) < MaxSourceTasksPerRequest {
		return append(existing, next)
	}
	return append(existing[len(existing)-MaxSourceTasksPerRequest+1:], next)
}

// String returns a short description for logging.
func (r *EvolutionRequest) String() string {
	return fmt.Sprintf("req=%s room=%s gap=%s status=%s seen=%d",
		r.RequestID, r.RoomDefinitionID, r.GapHash, r.Status, r.SeenCount)
}
