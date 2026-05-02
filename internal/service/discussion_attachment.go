package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// MaxPDFBytes caps a single PDF upload. 10 MB covers ~95% of business
// briefs; anything larger should be split or pre-trimmed by the owner.
const MaxPDFBytes = 10 * 1024 * 1024

// PDFEmptyExtractionBanner is the placeholder content used when
// pdftotext returns an empty string (typical for scanned/image-only PDFs).
// Per D35 v1.1 spec we accept-with-warning rather than reject so the
// owner can decide whether to OCR-and-reupload or proceed.
const PDFEmptyExtractionBanner = "**[PDF text extraction returned empty — agents may not be able to read this brief. " +
	"If this is a scanned PDF, please OCR it and re-upload as markdown or extract a text version.]**"

// MustReadError is returned by Speak/SubmitConfirmation when the caller
// has not yet acknowledged reading every briefing attachment. Mapped to
// HTTP 409 with a structured body listing the unread attachment IDs so
// the agent can fetch + ack them and retry.
type MustReadError struct {
	Unread []string
}

func (e *MustReadError) Error() string {
	return fmt.Sprintf("must read attachments: %s", strings.Join(e.Unread, ","))
}

// enforceReadGate is the shared check called by Speak and SubmitConfirmation.
// Returns nil when the caller may proceed.
//
// exemptIfHasSpoken=true (Speak): if the agent has already spoken at least
// once in this session, mid-session uploads don't retroactively block them.
// This prevents a confusing "your last speak worked, this one 409s" race
// when the owner attaches a new brief while the discussion is in flight.
//
// exemptIfHasSpoken=false (SubmitConfirmation): voting always checks. A
// vote is higher-stakes than a single utterance — the contract is that
// every brief must be read before a stance is recorded.
func (s *DiscussionService) enforceReadGate(ctx context.Context, session *DiscussionSessionInfo, lease *SeatLeaseInfo, exemptIfHasSpoken bool) error {
	if session.OwnerID == lease.AgentID {
		// Owner authored the briefs — never gated.
		return nil
	}
	if exemptIfHasSpoken {
		spoken, err := s.store.HasAgentSpoken(ctx, session.InstanceID, lease.AgentID)
		if err == nil && spoken {
			return nil
		}
	}
	unread, err := s.store.ListUnreadAttachments(ctx, session.InstanceID, lease.AgentID)
	if err != nil || len(unread) == 0 {
		return nil
	}
	ids := make([]string, len(unread))
	for i, a := range unread {
		ids[i] = a.AttachmentID
	}
	return &MustReadError{Unread: ids}
}

// MaxAttachmentsPerSession caps how many briefing files a topic owner can
// attach to one discussion session. Three is the product decision (D35);
// the schema enforces it via CHECK + UNIQUE(session_id, ordinal).
const MaxAttachmentsPerSession = 3

// MaxAttachmentBytes caps a single attachment body size. Markdown only,
// stored inline in box_items.content. 200 KiB ≈ 30k Chinese chars or
// 50k English words — comfortably above any realistic briefing.
const MaxAttachmentBytes = 200 * 1024

// --- AttachFile ---

type AttachFileReq struct {
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
	Content   string `json:"content"` // markdown
	CallerID  string // from header — must match topic owner
	// UserID is optionally populated from the D36 session cookie so admins
	// can audit which logged-in human uploaded a brief, even if the topic
	// owner ID is a generic caller string. Empty for legacy/agent uploads.
	UserID string
}

func (s *DiscussionService) AttachFile(ctx context.Context, req AttachFileReq) (*AttachmentInfo, error) {
	if req.SessionID == "" {
		return nil, validationErr("session_id", "required")
	}
	if req.Title == "" {
		return nil, validationErr("title", "required")
	}
	if req.Content == "" {
		return nil, validationErr("content", "required")
	}
	if len(req.Content) > MaxAttachmentBytes {
		return nil, validationErr("content", "exceeds 200KiB limit")
	}
	if req.CallerID == "" {
		return nil, ErrUnauthorized
	}

	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if session.OwnerID != req.CallerID {
		// Only the topic owner may upload briefing materials.
		return nil, ErrForbidden
	}
	// Lock attachments after framing — past that point other agents may have
	// already read & spoken on the existing set, and adding new material
	// silently would bypass the read gate.
	if session.CurrentPhase != "framing" && session.CurrentPhase != "exploring" {
		return nil, &ValidationError{
			Field:   "phase",
			Message: "attachments locked: only allowed during framing or exploring",
		}
	}

	count, err := s.store.CountDiscussionAttachments(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if count >= MaxAttachmentsPerSession {
		return nil, &ValidationError{
			Field:   "attachments",
			Message: "limit reached: maximum 3 attachments per session",
		}
	}

	ordinal, err := s.store.NextAttachmentOrdinal(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}

	return s.store.CreateDiscussionAttachment(ctx, CreateAttachmentParams{
		AttachmentID:     generateID("att-"),
		SessionID:        req.SessionID,
		Ordinal:          ordinal,
		Title:            req.Title,
		Content:          req.Content,
		UploadedBy:       req.CallerID,
		UploadedByUserID: req.UserID,
	})
}

// --- AttachPDF ---

type AttachPDFReq struct {
	SessionID        string
	Title            string
	OriginalFilename string
	MimeType         string // expected: application/pdf
	Bytes            []byte
	CallerID         string
	UserID           string // optional, from cookie
}

// AttachPDF runs pdftotext on the uploaded bytes synchronously, producing
// markdown content that satisfies the existing read-gate path (agents are
// non-LLM workers that consume structured text, not raw PDFs). The
// original bytes are persisted alongside for audit + human re-download.
//
// Empty extraction (scanned/image-only PDF) is accepted with a warning
// banner per D35 v1.1 product call.
func (s *DiscussionService) AttachPDF(ctx context.Context, req AttachPDFReq) (*AttachmentInfo, error) {
	if req.SessionID == "" {
		return nil, validationErr("session_id", "required")
	}
	if req.Title == "" {
		return nil, validationErr("title", "required")
	}
	if req.MimeType != "application/pdf" {
		return nil, validationErr("mime_type", "must be application/pdf")
	}
	if len(req.Bytes) == 0 {
		return nil, validationErr("content", "empty file")
	}
	if int64(len(req.Bytes)) > MaxPDFBytes {
		return nil, &ValidationError{
			Field:   "content",
			Message: fmt.Sprintf("file size %d bytes exceeds 10MiB limit", len(req.Bytes)),
		}
	}
	if req.CallerID == "" {
		return nil, ErrUnauthorized
	}

	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if session.OwnerID != req.CallerID {
		return nil, ErrForbidden
	}
	if session.CurrentPhase != "framing" && session.CurrentPhase != "exploring" {
		return nil, &ValidationError{
			Field:   "phase",
			Message: "attachments locked: only allowed during framing or exploring",
		}
	}

	count, err := s.store.CountDiscussionAttachments(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if count >= MaxAttachmentsPerSession {
		return nil, &ValidationError{
			Field:   "attachments",
			Message: "limit reached: maximum 3 attachments per session",
		}
	}

	// Sync extraction. Empty result is benign per the spec; non-nil err
	// (timeout, malformed PDF, missing binary) is fatal. The extractor is
	// injected so tests don't need poppler installed.
	if s.pdfExtract == nil {
		return nil, fmt.Errorf("pdf extractor not configured (call WithPDFExtractor)")
	}
	extracted, err := s.pdfExtract(ctx, req.Bytes)
	if err != nil {
		return nil, &ValidationError{
			Field:   "content",
			Message: fmt.Sprintf("PDF extraction failed: %v", err),
		}
	}
	content := strings.TrimSpace(extracted)
	if content == "" {
		content = PDFEmptyExtractionBanner
	} else {
		// Wrap in a markdown code fence so pdftotext's whitespace-laden
		// layout survives downstream rendering verbatim. Agents that need
		// the raw plaintext can strip the fence trivially.
		content = "```pdf-extract\n" + extracted + "\n```"
	}

	ordinal, err := s.store.NextAttachmentOrdinal(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}

	hashSum := sha256.Sum256(req.Bytes)
	filename := req.OriginalFilename
	if filename == "" {
		filename = fmt.Sprintf("brief-%d.pdf", ordinal)
	}

	return s.store.CreateDiscussionAttachment(ctx, CreateAttachmentParams{
		AttachmentID:     generateID("att-"),
		SessionID:        req.SessionID,
		Ordinal:          ordinal,
		Title:            req.Title,
		Content:          content,
		UploadedBy:       req.CallerID,
		UploadedByUserID: req.UserID,
		SourceFormat:     "pdf",
		Blob: &AttachmentBlob{
			MimeType:         req.MimeType,
			OriginalFilename: filename,
			SizeBytes:        int64(len(req.Bytes)),
			SHA256:           hex.EncodeToString(hashSum[:]),
			Bytes:            req.Bytes,
		},
	})
}

// --- UpdateAttachment ---

type UpdateAttachmentReq struct {
	SessionID    string `json:"session_id"`
	AttachmentID string `json:"attachment_id"`
	Title        string `json:"title"`
	Content      string `json:"content"` // markdown, replaces prior body
	CallerID     string // header
}

// UpdateAttachment lets the owner replace an attachment's body during
// framing or exploring. The link row stays (same attachment_id, same
// ordinal) but the underlying box_item is rewritten — all prior reads are
// invalidated, so every non-owner agent must re-ack.
func (s *DiscussionService) UpdateAttachment(ctx context.Context, req UpdateAttachmentReq) (*AttachmentInfo, error) {
	if req.SessionID == "" || req.AttachmentID == "" {
		return nil, validationErr("attachment_id", "session_id and attachment_id required")
	}
	if req.Title == "" {
		return nil, validationErr("title", "required")
	}
	if req.Content == "" {
		return nil, validationErr("content", "required")
	}
	if len(req.Content) > MaxAttachmentBytes {
		return nil, validationErr("content", "exceeds 200KiB limit")
	}
	if req.CallerID == "" {
		return nil, ErrUnauthorized
	}

	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if session.OwnerID != req.CallerID {
		return nil, ErrForbidden
	}
	// Same upload window as AttachFile: framing or exploring.
	if session.CurrentPhase != "framing" && session.CurrentPhase != "exploring" {
		return nil, &ValidationError{
			Field:   "phase",
			Message: "update locked: only allowed during framing or exploring",
		}
	}
	att, err := s.store.GetDiscussionAttachment(ctx, req.AttachmentID)
	if err != nil {
		return nil, err
	}
	if att.SessionID != req.SessionID {
		return nil, validationErr("attachment_id", "does not belong to this session")
	}

	return s.store.ReplaceDiscussionAttachment(ctx, ReplaceAttachmentParams{
		AttachmentID: req.AttachmentID,
		SessionID:    req.SessionID,
		Title:        req.Title,
		Content:      req.Content,
		UpdatedBy:    req.CallerID,
	})
}

// --- DeleteAttachment ---

type DeleteAttachmentReq struct {
	SessionID    string `json:"session_id"`
	AttachmentID string `json:"attachment_id"`
	CallerID     string // header
}

func (s *DiscussionService) DeleteAttachment(ctx context.Context, req DeleteAttachmentReq) error {
	if req.SessionID == "" || req.AttachmentID == "" {
		return validationErr("attachment_id", "session_id and attachment_id required")
	}
	if req.CallerID == "" {
		return ErrUnauthorized
	}

	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return err
	}
	if session.OwnerID != req.CallerID {
		return ErrForbidden
	}
	// Stricter than upload: deletion is only allowed in framing, since once
	// agents start reading and ack-ing in exploring, removing material
	// would invalidate their context without notice.
	if session.CurrentPhase != "framing" {
		return &ValidationError{
			Field:   "phase",
			Message: "delete locked: attachments can only be removed during framing",
		}
	}
	return s.store.DeleteDiscussionAttachment(ctx, req.SessionID, req.AttachmentID)
}

// --- AcknowledgeRead ---

type AcknowledgeReadReq struct {
	SessionID    string `json:"session_id"`
	AttachmentID string `json:"attachment_id"`
	LeaseID      string `json:"lease_id"`
	CallerID     string // header — should match the lease holder
}

func (s *DiscussionService) AcknowledgeRead(ctx context.Context, req AcknowledgeReadReq) error {
	if req.SessionID == "" || req.AttachmentID == "" || req.LeaseID == "" {
		return validationErr("ack", "session_id, attachment_id, lease_id required")
	}
	if req.CallerID == "" {
		return ErrUnauthorized
	}

	// Lease validation: ensures caller actually holds an active seat in this
	// session (so random agents can't pretend to read).
	lease, err := s.validateLease(ctx, req.LeaseID, req.SessionID, req.CallerID)
	if err != nil {
		return err
	}

	att, err := s.store.GetDiscussionAttachment(ctx, req.AttachmentID)
	if err != nil {
		return err
	}
	if att.SessionID != req.SessionID {
		return validationErr("attachment_id", "does not belong to this session")
	}

	// Idempotent: the unique partial index on box_consumers swallows duplicates.
	return s.store.RecordAttachmentRead(ctx, req.AttachmentID, lease.AgentID)
}

// --- ListAttachments / ListUnread / GetContent ---

func (s *DiscussionService) ListAttachments(ctx context.Context, sessionID, callerID string, withContent bool) ([]AttachmentInfo, error) {
	if sessionID == "" {
		return nil, validationErr("session_id", "required")
	}
	if err := s.checkSessionVisibility(ctx, sessionID, callerID); err != nil {
		return nil, err
	}
	atts, err := s.store.ListDiscussionAttachments(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if atts == nil {
		atts = []AttachmentInfo{}
	}
	if withContent {
		s.hydrateContent(ctx, atts)
	}
	return atts, nil
}

// hydrateContent fills in the Content field for each attachment. Best-effort:
// any individual fetch failure leaves Content empty rather than failing the
// whole call, since the metadata is still useful.
func (s *DiscussionService) hydrateContent(ctx context.Context, atts []AttachmentInfo) {
	for i := range atts {
		c, err := s.store.GetAttachmentContent(ctx, atts[i].AttachmentID)
		if err == nil {
			atts[i].Content = c
		}
	}
}

// GetAttachmentBlob returns the original PDF bytes if this attachment was
// uploaded as a binary; ErrNotFound if it's a markdown-only attachment.
// Visibility rules match GetAttachmentContent.
func (s *DiscussionService) GetAttachmentBlob(ctx context.Context, attachmentID, callerID string) (*AttachmentBlob, error) {
	if attachmentID == "" {
		return nil, validationErr("attachment_id", "required")
	}
	if callerID == "" {
		return nil, ErrUnauthorized
	}
	att, err := s.store.GetDiscussionAttachment(ctx, attachmentID)
	if err != nil {
		return nil, err
	}
	if err := s.checkSessionVisibility(ctx, att.SessionID, callerID); err != nil {
		return nil, err
	}
	return s.store.GetAttachmentBlob(ctx, attachmentID)
}

func (s *DiscussionService) GetAttachmentContent(ctx context.Context, attachmentID, callerID string) (string, error) {
	if attachmentID == "" {
		return "", validationErr("attachment_id", "required")
	}
	if callerID == "" {
		return "", ErrUnauthorized
	}
	att, err := s.store.GetDiscussionAttachment(ctx, attachmentID)
	if err != nil {
		return "", err
	}
	if err := s.checkSessionVisibility(ctx, att.SessionID, callerID); err != nil {
		return "", err
	}
	return s.store.GetAttachmentContent(ctx, attachmentID)
}

// checkSessionVisibility · same authz rule as GetSession: caller must be
// session owner or hold an active lease. Used by attachment list/content
// endpoints so reading material is gated behind in-room presence.
func (s *DiscussionService) checkSessionVisibility(ctx context.Context, sessionID, callerID string) error {
	if callerID == "" {
		return ErrUnauthorized
	}
	session, err := s.store.GetDiscussionSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.OwnerID == callerID {
		return nil
	}
	leases, _ := s.store.GetActiveLeasesForSession(ctx, sessionID)
	for _, l := range leases {
		if l.AgentID == callerID {
			return nil
		}
	}
	return ErrForbidden
}
