// Package evidence_slot implements the common-table evidence channel (M9):
//
//	Submit(meeting_id, type, body, submitter) → (evidence_id, tier)
//	List(meeting_id) → metadata-only listing (no token cost)
//	Read(evidence_id, chunk?) → full content via document_reader
//
// Required pipeline: PII scan via gemma.PIIScan BEFORE Astrolabe write.
// Architecture v2.3 + R-PII-01 risk register: every PII finding is logged
// to evidence_slots.source_ref.pii_redactions for audit (γ adds a second-
// line scanner; α relies on the regex-based StaticClient).
//
// α scope: T1/T2/T3 routing implemented; T4 URL passthrough is a stub
// (returns the URL with no fetch). Astrolabe push for T2 fires
// post-commit (fire-and-forget).
package evidence_slot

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
	"github.com/windborneos/matrix/internal/clients/gemma"
	"github.com/windborneos/matrix/internal/service/document_reader"
)

// SubmitReq carries one piece of evidence to a meeting's table.
type SubmitReq struct {
	MeetingID    string
	Type         string // benchmark / email / data / code / link / incident / decision_ref / external_doc
	Body         []byte // raw content; may be []byte("") if BlobRef or URL are set
	BlobRef      string // T3 only — caller has uploaded to Fly volume
	URL          string // T4 only
	ContentPreview string
	Submitter    string // agent_identity or user_id
}

// SubmitResp returns the durable evidence id + the tier chosen.
type SubmitResp struct {
	EvidenceID     string
	Tier           document_reader.Tier
	PIIRedactions  []gemma.PIIFinding
	AstrolabeRef   string // empty when not T2 or push hasn't fired
}

// EvidenceMeta is the metadata-only listing entry. Body is intentionally
// excluded so listing imposes no token cost on agents.
type EvidenceMeta struct {
	EvidenceID       string
	MeetingID        string
	Type             string
	ContentPreview   string
	Submitter        string
	SubmittedAt      time.Time
	ReferencedCount  int
	Tier             document_reader.Tier
}

// --- errors -----------------------------------------------------------------

var (
	ErrInvalidType   = errors.New("evidence_slot: type must be one of benchmark/email/data/code/link/incident/decision_ref/external_doc")
	ErrEmptyContent  = errors.New("evidence_slot: must provide Body, BlobRef, or URL")
	ErrPIIScanFailed = errors.New("evidence_slot: PII scan failed")
	ErrEvidenceNotFound = errors.New("evidence_slot: not found")
)

var validTypes = map[string]bool{
	"benchmark":     true,
	"email":         true,
	"data":          true,
	"code":          true,
	"link":          true,
	"incident":      true,
	"decision_ref":  true,
	"external_doc":  true,
}

// Service composes PG, Gemma (PII scan), Astrolabe (T2 push), and the
// document_reader tier router. Astrolabe push is fire-and-forget post-commit.
type Service struct {
	pool      *pgxpool.Pool
	gemma     gemma.Client
	astrolabe astrolabe.Client
	collection string
}

// New constructs a Service. gemma is required (PII scan is mandatory);
// astrolabe may be nil (T2 push silently degrades to PG-only storage).
func New(pool *pgxpool.Pool, g gemma.Client, a astrolabe.Client) *Service {
	return &Service{
		pool:       pool,
		gemma:      g,
		astrolabe:  a,
		collection: "stoa.dev.evidence.v1",
	}
}

// Submit routes the evidence to the right tier, runs PII scan on body
// payloads, and writes evidence_slots + (for T2) queues an Astrolabe
// push. Returns the chosen tier + any PII findings.
func (s *Service) Submit(ctx context.Context, req SubmitReq) (*SubmitResp, error) {
	if !validTypes[req.Type] {
		return nil, ErrInvalidType
	}
	if len(req.Body) == 0 && req.BlobRef == "" && req.URL == "" {
		return nil, ErrEmptyContent
	}
	if strings.TrimSpace(req.Submitter) == "" {
		return nil, fmt.Errorf("evidence_slot: submitter required")
	}

	tier, err := document_reader.Route(document_reader.RouteIn{
		Body:    req.Body,
		BlobRef: req.BlobRef,
		URL:     req.URL,
	})
	if err != nil {
		return nil, err
	}

	evidenceID := fmt.Sprintf("ev_%d", time.Now().UnixNano())

	// PII scan only for in-band body (T1/T2). T3/T4 reference external blobs;
	// the caller is responsible for scanning before upload to those tiers.
	var (
		piiReport      *gemma.PIIReport
		bodyForStorage = req.Body
	)
	if (tier == document_reader.TierT1 || tier == document_reader.TierT2) && len(req.Body) > 0 {
		if s.gemma == nil {
			return nil, fmt.Errorf("%w: gemma client not configured", ErrPIIScanFailed)
		}
		piiReport, err = s.gemma.PIIScan(ctx, string(req.Body))
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrPIIScanFailed, err)
		}
		// Replace body with redacted version when PII found.
		if piiReport.HasPII {
			bodyForStorage = []byte(piiReport.RedactedText)
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	sourceRef, _ := json.Marshal(map[string]interface{}{
		"tier": string(tier),
		"pii_redactions": func() []gemma.PIIFinding {
			if piiReport == nil {
				return nil
			}
			return piiReport.Findings
		}(),
	})

	contentHash := fmt.Sprintf("h_%d_%d", len(bodyForStorage), simpleHash(bodyForStorage))

	if _, err := tx.Exec(ctx, `
		INSERT INTO evidence_slots (
			evidence_id, meeting_id, type, source_ref, content_hash,
			content_preview, blob_ref, submitter
		) VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8)
	`, evidenceID, req.MeetingID, req.Type, string(sourceRef), contentHash,
		nullableString(req.ContentPreview),
		nullableString(req.BlobRef),
		req.Submitter); err != nil {
		return nil, fmt.Errorf("evidence_slot: insert: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("evidence_slot: commit: %w", err)
	}

	resp := &SubmitResp{
		EvidenceID: evidenceID,
		Tier:       tier,
	}
	if piiReport != nil {
		resp.PIIRedactions = piiReport.Findings
	}

	// Fire-and-forget Astrolabe push for T2 only.
	if tier == document_reader.TierT2 && s.astrolabe != nil {
		go s.pushEvidenceToAstrolabe(evidenceID, bodyForStorage, req)
		resp.AstrolabeRef = s.collection + "/" + evidenceID
	}
	return resp, nil
}

// List returns metadata for every piece of evidence in a meeting. No
// body content; agents reading this incur zero token cost.
func (s *Service) List(ctx context.Context, meetingID string) ([]EvidenceMeta, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT evidence_id, meeting_id, type, content_preview, submitter,
		       submitted_at, referenced_count, source_ref
		  FROM evidence_slots
		 WHERE meeting_id = $1
		 ORDER BY submitted_at ASC
	`, meetingID)
	if err != nil {
		return nil, fmt.Errorf("evidence_slot: list: %w", err)
	}
	defer rows.Close()

	out := []EvidenceMeta{}
	for rows.Next() {
		var (
			m         EvidenceMeta
			preview   *string
			sourceRef []byte
		)
		if err := rows.Scan(
			&m.EvidenceID, &m.MeetingID, &m.Type, &preview, &m.Submitter,
			&m.SubmittedAt, &m.ReferencedCount, &sourceRef,
		); err != nil {
			return nil, err
		}
		if preview != nil {
			m.ContentPreview = *preview
		}
		// Decode tier from source_ref JSON.
		if len(sourceRef) > 0 {
			var sr map[string]interface{}
			if json.Unmarshal(sourceRef, &sr) == nil {
				if t, ok := sr["tier"].(string); ok {
					m.Tier = document_reader.Tier(t)
				}
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// IncrementReferencedCount marks the evidence as cited (called by speak/
// pick handlers when an agent or human cites the evidence in a speech
// or rationale).
func (s *Service) IncrementReferencedCount(ctx context.Context, evidenceID string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE evidence_slots SET referenced_count = referenced_count + 1
		 WHERE evidence_id = $1
	`, evidenceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrEvidenceNotFound
	}
	return nil
}

// --- internals --------------------------------------------------------------

func (s *Service) pushEvidenceToAstrolabe(evidenceID string, body []byte, req SubmitReq) {
	if s.astrolabe == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	embedSource := req.ContentPreview
	if embedSource == "" {
		embedSource = truncate(string(body), 500)
	}
	_, _ = s.astrolabe.PostDocuments(ctx, astrolabe.PostDocumentsReq{
		CollectionID: s.collection,
		Texts:        []string{embedSource},
		DocumentIDs:  []string{evidenceID},
	})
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

func simpleHash(b []byte) uint64 {
	var h uint64 = 14695981039346656037
	for _, c := range b {
		h ^= uint64(c)
		h *= 1099511628211
	}
	return h
}

// Mute unused-import for pgx.ErrNoRows when this file is the only one
// in the package using pgx.
var _ = pgx.ErrNoRows
