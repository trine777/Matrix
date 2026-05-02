package service

import (
	"context"
	"fmt"
	"strings"
)

// MustReadError is returned by Speak when the caller has not yet
// acknowledged reading every briefing attachment. Mapped to HTTP 409 with
// a structured body listing the unread attachment IDs so the agent can
// fetch + ack them and retry.
type MustReadError struct {
	Unread []string
}

func (e *MustReadError) Error() string {
	return fmt.Sprintf("must read attachments: %s", strings.Join(e.Unread, ","))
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
		AttachmentID: generateID("att-"),
		SessionID:    req.SessionID,
		Ordinal:      ordinal,
		Title:        req.Title,
		Content:      req.Content,
		UploadedBy:   req.CallerID,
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

func (s *DiscussionService) ListAttachments(ctx context.Context, sessionID, callerID string) ([]AttachmentInfo, error) {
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
	return atts, nil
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
