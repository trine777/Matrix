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
	contentBytes := []byte(p.Content)
	contentHash := sha256.Sum256(contentBytes)
	itemID := "box-itm-" + p.AttachmentID
	sourceRef, _ := json.Marshal(map[string]string{
		"caller_id": p.UploadedBy,
		"title":     p.Title,
		"kind":      "discussion_attachment",
	})
	if _, err := q.db.Exec(ctx,
		`INSERT INTO box_items (item_id, box_id, source_type, source_ref, format, content, content_hash, blob_ref, metadata, stored_by, status)
		 VALUES ($1, $2, 'external', $3, 'markdown', $4::text::jsonb, $5, NULL, '{}'::jsonb, $6, 'available')`,
		itemID, boxID, sourceRef, asJSONString(p.Content), hex.EncodeToString(contentHash[:]), p.UploadedBy,
	); err != nil {
		return nil, err
	}

	// 3. Link it via discussion_attachments.
	row := q.db.QueryRow(ctx,
		`INSERT INTO discussion_attachments (attachment_id, session_id, item_id, ordinal, title, uploaded_by)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 RETURNING attachment_id, session_id, item_id, ordinal, title, uploaded_by, uploaded_at`,
		p.AttachmentID, p.SessionID, itemID, p.Ordinal, p.Title, p.UploadedBy,
	)
	var att service.AttachmentInfo
	if err := row.Scan(&att.AttachmentID, &att.SessionID, &att.ItemID, &att.Ordinal, &att.Title, &att.UploadedBy, &att.UploadedAt); err != nil {
		return nil, err
	}
	att.Format = "markdown"
	att.ContentHash = hex.EncodeToString(contentHash[:])

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &att, nil
}

func (s *DiscussionStore) ListDiscussionAttachments(ctx context.Context, sessionID string) ([]service.AttachmentInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT a.attachment_id, a.session_id, a.item_id, a.ordinal, a.title,
		        a.uploaded_by, a.uploaded_at, bi.format, bi.content_hash
		 FROM discussion_attachments a
		 JOIN box_items bi ON bi.item_id = a.item_id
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
			&a.UploadedBy, &a.UploadedAt, &a.Format, &a.ContentHash); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *DiscussionStore) GetDiscussionAttachment(ctx context.Context, attachmentID string) (*service.AttachmentInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT a.attachment_id, a.session_id, a.item_id, a.ordinal, a.title,
		        a.uploaded_by, a.uploaded_at, bi.format, bi.content_hash
		 FROM discussion_attachments a
		 JOIN box_items bi ON bi.item_id = a.item_id
		 WHERE a.attachment_id = $1 AND bi.status != 'deleted'`, attachmentID)
	var a service.AttachmentInfo
	if err := row.Scan(&a.AttachmentID, &a.SessionID, &a.ItemID, &a.Ordinal, &a.Title,
		&a.UploadedBy, &a.UploadedAt, &a.Format, &a.ContentHash); err != nil {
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

func (s *DiscussionStore) ListUnreadAttachments(ctx context.Context, sessionID, agentID string) ([]service.AttachmentInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT a.attachment_id, a.session_id, a.item_id, a.ordinal, a.title,
		        a.uploaded_by, a.uploaded_at, bi.format, bi.content_hash
		 FROM discussion_attachments a
		 JOIN box_items bi ON bi.item_id = a.item_id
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
			&a.UploadedBy, &a.UploadedAt, &a.Format, &a.ContentHash); err != nil {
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
