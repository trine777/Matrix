package pgstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/windborneos/matrix/internal/service"
)

// --- Attachments (D35) ---
//
// Storage layout:
//   discussion_attachments  (link table: session_id × box_item × ordinal)
//   box_items               (content + format + content_hash)
//   box_consumers           (read audit, purpose='discussion_read')
//
// A per-session box is lazily created the first time anyone attaches a
// file to that session, with owner_type='room', owner_id=session_id,
// box_key='discussion/<session_id>'. Box reuse means content lives in
// exactly one place and we get free dedup on (box_id, content_hash).

const discussionReadPurpose = "discussion_read"

func (s *DiscussionStore) CreateDiscussionAttachment(ctx context.Context, p service.CreateAttachmentParams) (*service.AttachmentInfo, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := New(tx)

	// 1. Find or lazily create the session's box.
	boxID, err := ensureSessionBox(ctx, q, p.SessionID)
	if err != nil {
		return nil, err
	}

	// 2. Insert the markdown body as a box_item.
	itemID := "box-itm-" + p.AttachmentID
	contentHash, err := writeAttachmentBoxItem(ctx, q, itemID, boxID, p.Title, p.Content, p.UploadedBy)
	if err != nil {
		return nil, err
	}

	// 3. Link it via discussion_attachments. uploaded_by_user_id is optional;
	//    NULL when the request didn't carry a session cookie.
	var userID *string
	if p.UploadedByUserID != "" {
		uid := p.UploadedByUserID
		userID = &uid
	}
	row := q.db.QueryRow(ctx,
		`INSERT INTO discussion_attachments (attachment_id, session_id, item_id, ordinal, title, uploaded_by, uploaded_by_user_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING attachment_id, session_id, item_id, ordinal, title, uploaded_by, uploaded_at`,
		p.AttachmentID, p.SessionID, itemID, p.Ordinal, p.Title, p.UploadedBy, userID,
	)
	var att service.AttachmentInfo
	if err := row.Scan(&att.AttachmentID, &att.SessionID, &att.ItemID, &att.Ordinal, &att.Title, &att.UploadedBy, &att.UploadedAt); err != nil {
		return nil, err
	}
	att.Format = "markdown"
	if p.SourceFormat == "pdf" {
		att.Format = "pdf"
	}
	att.ContentHash = contentHash

	// 4. Persist the original blob when present (PDF uploads only). Keeps
	//    audit trail intact for D30 (HMAC verifies upload integrity later)
	//    and powers the human GET /attachment/{id}/raw download path.
	if p.Blob != nil {
		if _, err := q.db.Exec(ctx,
			`INSERT INTO attachment_blobs (attachment_id, mime_type, size_bytes, original_filename, sha256, blob)
			 VALUES ($1, $2, $3, $4, $5, $6)`,
			p.AttachmentID, p.Blob.MimeType, p.Blob.SizeBytes, p.Blob.OriginalFilename, p.Blob.SHA256, p.Blob.Bytes,
		); err != nil {
			return nil, fmt.Errorf("persist attachment blob: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &att, nil
}

// GetAttachmentBlob returns the original bytes (typically a PDF) for an
// attachment. Returns ErrNotFound when the attachment was uploaded as
// markdown-direct (no blob row was ever written).
func (s *DiscussionStore) GetAttachmentBlob(ctx context.Context, attachmentID string) (*service.AttachmentBlob, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT mime_type, size_bytes, original_filename, sha256, blob
		 FROM attachment_blobs WHERE attachment_id = $1`, attachmentID)
	var b service.AttachmentBlob
	if err := row.Scan(&b.MimeType, &b.SizeBytes, &b.OriginalFilename, &b.SHA256, &b.Bytes); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}
	return &b, nil
}

func (s *DiscussionStore) ReplaceDiscussionAttachment(ctx context.Context, p service.ReplaceAttachmentParams) (*service.AttachmentInfo, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := New(tx)

	// 1. Look up the current row + the box that owns its item.
	var oldItemID, boxID string
	if err := tx.QueryRow(ctx,
		`SELECT a.item_id, bi.box_id
		 FROM discussion_attachments a
		 JOIN box_items bi ON bi.item_id = a.item_id
		 WHERE a.attachment_id = $1 AND a.session_id = $2`,
		p.AttachmentID, p.SessionID,
	).Scan(&oldItemID, &boxID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}

	// 2. Soft-delete the old box_item — its read records on box_consumers stay
	//    (audit trail) but they no longer match the new item_id, which is what
	//    forces every agent to re-ack.
	if _, err := tx.Exec(ctx,
		`UPDATE box_items SET status = 'deleted' WHERE item_id = $1`, oldItemID); err != nil {
		return nil, err
	}

	// 3. Write the new box_item.
	newItemID := "box-itm-" + p.AttachmentID + "-r" + nowSuffix(ctx, tx)
	contentHash, err := writeAttachmentBoxItem(ctx, q, newItemID, boxID, p.Title, p.Content, p.UpdatedBy)
	if err != nil {
		return nil, err
	}

	// 4. Swap the link's item_id + title (ordinal + uploaded_by stay).
	row := tx.QueryRow(ctx,
		`UPDATE discussion_attachments
		    SET item_id = $1, title = $2
		  WHERE attachment_id = $3 AND session_id = $4
		  RETURNING attachment_id, session_id, item_id, ordinal, title, uploaded_by, uploaded_at`,
		newItemID, p.Title, p.AttachmentID, p.SessionID,
	)
	var att service.AttachmentInfo
	if err := row.Scan(&att.AttachmentID, &att.SessionID, &att.ItemID, &att.Ordinal, &att.Title, &att.UploadedBy, &att.UploadedAt); err != nil {
		return nil, err
	}
	att.Format = "markdown"
	att.ContentHash = contentHash

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &att, nil
}

// writeAttachmentBoxItem inserts a markdown body into box_items and returns
// its content_hash. Shared by CreateDiscussionAttachment and ReplaceDiscussionAttachment.
func writeAttachmentBoxItem(ctx context.Context, q *Queries, itemID, boxID, title, content, storedBy string) (string, error) {
	hashSum := sha256.Sum256([]byte(content))
	contentHash := hex.EncodeToString(hashSum[:])
	sourceRef, _ := json.Marshal(map[string]string{
		"caller_id": storedBy,
		"title":     title,
		"kind":      "discussion_attachment",
	})
	if _, err := q.db.Exec(ctx,
		`INSERT INTO box_items (item_id, box_id, source_type, source_ref, format, content, content_hash, blob_ref, metadata, stored_by, status)
		 VALUES ($1, $2, 'external', $3, 'markdown', $4::text::jsonb, $5, NULL, '{}'::jsonb, $6, 'available')`,
		itemID, boxID, sourceRef, asJSONString(content), contentHash, storedBy,
	); err != nil {
		return "", err
	}
	return contentHash, nil
}

// nowSuffix returns a millisecond-precision timestamp string, used to make
// the new box_item id unique across rapid update cycles. We can't reuse the
// old item_id (it's soft-deleted) and don't want to require a new attachment_id.
func nowSuffix(ctx context.Context, tx pgx.Tx) string {
	var ms int64
	_ = tx.QueryRow(ctx, `SELECT (extract(epoch from clock_timestamp()) * 1000)::bigint`).Scan(&ms)
	return fmt.Sprintf("%d", ms)
}

// attachmentSelectColumns is the shared SELECT projection used by
// ListDiscussionAttachments + GetDiscussionAttachment + ListUnreadAttachments.
// LEFT JOIN attachment_blobs lets us derive the source format ('pdf' when a
// blob exists, 'markdown' otherwise) without touching the schema.
const attachmentSelectColumns = `
	a.attachment_id, a.session_id, a.item_id, a.ordinal, a.title,
	a.uploaded_by, a.uploaded_at, bi.content_hash,
	CASE WHEN ab.attachment_id IS NULL THEN 'markdown' ELSE 'pdf' END AS source_format`

func (s *DiscussionStore) ListDiscussionAttachments(ctx context.Context, sessionID string) ([]service.AttachmentInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+attachmentSelectColumns+`
		 FROM discussion_attachments a
		 JOIN box_items bi ON bi.item_id = a.item_id
		 LEFT JOIN attachment_blobs ab ON ab.attachment_id = a.attachment_id
		 WHERE a.session_id = $1 AND bi.status != 'deleted'
		 ORDER BY a.ordinal`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []service.AttachmentInfo{}
	for rows.Next() {
		var a service.AttachmentInfo
		if err := rows.Scan(&a.AttachmentID, &a.SessionID, &a.ItemID, &a.Ordinal, &a.Title,
			&a.UploadedBy, &a.UploadedAt, &a.ContentHash, &a.Format); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *DiscussionStore) GetDiscussionAttachment(ctx context.Context, attachmentID string) (*service.AttachmentInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+attachmentSelectColumns+`
		 FROM discussion_attachments a
		 JOIN box_items bi ON bi.item_id = a.item_id
		 LEFT JOIN attachment_blobs ab ON ab.attachment_id = a.attachment_id
		 WHERE a.attachment_id = $1 AND bi.status != 'deleted'`, attachmentID)
	var a service.AttachmentInfo
	if err := row.Scan(&a.AttachmentID, &a.SessionID, &a.ItemID, &a.Ordinal, &a.Title,
		&a.UploadedBy, &a.UploadedAt, &a.ContentHash, &a.Format); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}
	return &a, nil
}

func (s *DiscussionStore) GetAttachmentContent(ctx context.Context, attachmentID string) (string, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT bi.content::text
		 FROM discussion_attachments a
		 JOIN box_items bi ON bi.item_id = a.item_id
		 WHERE a.attachment_id = $1 AND bi.status != 'deleted'`, attachmentID)
	var raw string
	if err := row.Scan(&raw); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", service.ErrNotFound
		}
		return "", err
	}
	// box_items.content is jsonb where we stored a JSON string; unwrap.
	var s2 string
	if err := json.Unmarshal([]byte(raw), &s2); err != nil {
		// Fall back to raw if it isn't a JSON-quoted string for some reason.
		return raw, nil
	}
	return s2, nil
}

func (s *DiscussionStore) DeleteDiscussionAttachment(ctx context.Context, sessionID, attachmentID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var itemID string
	if err := tx.QueryRow(ctx,
		`SELECT item_id FROM discussion_attachments WHERE attachment_id = $1 AND session_id = $2`,
		attachmentID, sessionID).Scan(&itemID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return service.ErrNotFound
		}
		return err
	}

	if _, err := tx.Exec(ctx,
		`DELETE FROM discussion_attachments WHERE attachment_id = $1`, attachmentID); err != nil {
		return err
	}
	// Soft-delete the box_item so the read-audit chain and unique index on
	// (attachment_id, item_id) stay sound; reusing the box item id is then
	// blocked at the box layer too.
	if _, err := tx.Exec(ctx,
		`UPDATE box_items SET status = 'deleted' WHERE item_id = $1`, itemID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *DiscussionStore) CountDiscussionAttachments(ctx context.Context, sessionID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM discussion_attachments WHERE session_id = $1`, sessionID).Scan(&n)
	return n, err
}

func (s *DiscussionStore) NextAttachmentOrdinal(ctx context.Context, sessionID string) (int, error) {
	var maxOrd int
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(ordinal), 0) FROM discussion_attachments WHERE session_id = $1`, sessionID).Scan(&maxOrd)
	if err != nil {
		return 0, err
	}
	return maxOrd + 1, nil
}

func (s *DiscussionStore) RecordAttachmentRead(ctx context.Context, attachmentID, agentID string) error {
	var itemID string
	if err := s.pool.QueryRow(ctx,
		`SELECT item_id FROM discussion_attachments WHERE attachment_id = $1`, attachmentID).Scan(&itemID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return service.ErrNotFound
		}
		return err
	}
	// ON CONFLICT references the partial unique index by its predicate so a
	// repeat ack is a no-op without raising 23505.
	consumeID := "bcr-" + attachmentID + "-" + agentID
	_, err := s.pool.Exec(ctx,
		`INSERT INTO box_consumers (consume_id, item_id, consumer_type, consumer_id, purpose)
		 VALUES ($1, $2, 'agent', $3, $4)
		 ON CONFLICT (item_id, consumer_id) WHERE purpose = 'discussion_read' DO NOTHING`,
		consumeID, itemID, agentID, discussionReadPurpose)
	return err
}

// HasAgentSpoken returns true if this agent already has at least one
// speech in the session — used to exempt active speakers from the
// attachment read-gate when material is uploaded mid-session.
func (s *DiscussionStore) HasAgentSpoken(ctx context.Context, sessionID, agentID string) (bool, error) {
	var found bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM discussion_speeches sp
		   JOIN seat_leases sl ON sl.lease_id = sp.lease_id
		   WHERE sp.session_id = $1 AND sl.agent_id = $2
		 )`,
		sessionID, agentID,
	).Scan(&found)
	if err != nil {
		return false, err
	}
	return found, nil
}

func (s *DiscussionStore) ListUnreadAttachments(ctx context.Context, sessionID, agentID string) ([]service.AttachmentInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+attachmentSelectColumns+`
		 FROM discussion_attachments a
		 JOIN box_items bi ON bi.item_id = a.item_id
		 LEFT JOIN attachment_blobs ab ON ab.attachment_id = a.attachment_id
		 WHERE a.session_id = $1 AND bi.status != 'deleted'
		   AND NOT EXISTS (
		       SELECT 1 FROM box_consumers c
		       WHERE c.item_id = a.item_id
		         AND c.consumer_id = $2
		         AND c.purpose = $3
		   )
		 ORDER BY a.ordinal`, sessionID, agentID, discussionReadPurpose)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []service.AttachmentInfo{}
	for rows.Next() {
		var a service.AttachmentInfo
		if err := rows.Scan(&a.AttachmentID, &a.SessionID, &a.ItemID, &a.Ordinal, &a.Title,
			&a.UploadedBy, &a.UploadedAt, &a.ContentHash, &a.Format); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ensureSessionBox returns the box_id for this discussion session, creating
// it on demand. Called inside the attachment transaction so that a concurrent
// uploader doesn't double-create.
func ensureSessionBox(ctx context.Context, q *Queries, sessionID string) (string, error) {
	boxKey := "discussion/" + sessionID

	// Fast path: the box already exists.
	var boxID string
	err := q.db.QueryRow(ctx,
		`SELECT box_id FROM boxes WHERE box_key = $1 AND version = 1`, boxKey,
	).Scan(&boxID)
	if err == nil {
		return boxID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	// Slow path: insert. Concurrent inserts collide on UNIQUE(box_key, version);
	// DO NOTHING + final SELECT both win and lose return the same id.
	candidate := "box-disc-" + sessionID
	if _, err := q.db.Exec(ctx,
		`INSERT INTO boxes (box_id, box_key, version, owner_type, owner_id, storage_policy, status)
		 VALUES ($1, $2, 1, 'room', $3, '{"allowed_formats":["markdown"],"max_items":3}'::jsonb, 'active')
		 ON CONFLICT (box_key, version) DO NOTHING`,
		candidate, boxKey, sessionID,
	); err != nil {
		return "", fmt.Errorf("ensure session box: %w", err)
	}
	if err := q.db.QueryRow(ctx,
		`SELECT box_id FROM boxes WHERE box_key = $1 AND version = 1`, boxKey,
	).Scan(&boxID); err != nil {
		return "", err
	}
	return boxID, nil
}

// asJSONString turns a Go string into its JSON-quoted representation so it
// can be inserted into a jsonb column via $n::text::jsonb.
func asJSONString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
