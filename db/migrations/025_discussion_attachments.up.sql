-- 025_discussion_attachments.up.sql
-- D35 · Discussion Room file attachments.
--
-- Lets the topic owner upload up to 3 markdown briefing materials per session,
-- and forces every other seat-holding agent to acknowledge reading them
-- before they may speak. This is a hard gate — speak returns 409
-- (must_read_attachments) until ack_read is called for each unread item.
--
-- Storage strategy (reuses Box):
-- - A per-session box is lazily created with owner_type='room', owner_id=session_id,
--   box_key='discussion/<session_id>'. Re-attaching a deleted box_item is fine
--   because we link via (session_id, ordinal) which is unique.
-- - The markdown body lives in box_items.content (format='markdown'), so there
--   is exactly one source of truth for content + content_hash + audit.
-- - Read audit reuses box_consumers: consumer_type='agent', consumer_id=agent_id
--   (caller_id), purpose='discussion_read'. One row per (item_id, agent_id);
--   we enforce that uniqueness via a partial index because box_consumers has
--   no natural unique key.
--
-- Idempotent: CREATE TABLE / INDEX use IF NOT EXISTS.

-- 1. Per-session attachment registry (link table, not content store).
CREATE TABLE IF NOT EXISTS discussion_attachments (
    attachment_id   TEXT        PRIMARY KEY,
    session_id      TEXT        NOT NULL REFERENCES room_instances(instance_id),
    item_id         TEXT        NOT NULL REFERENCES box_items(item_id),
    ordinal         INTEGER     NOT NULL CHECK (ordinal BETWEEN 1 AND 3),
    title           TEXT        NOT NULL,
    uploaded_by     TEXT        NOT NULL,
    uploaded_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (session_id, ordinal),
    UNIQUE (session_id, item_id)
);

CREATE INDEX IF NOT EXISTS idx_discussion_attachments_session
    ON discussion_attachments (session_id, ordinal);

-- 2. Idempotent read audit on box_consumers.
--    One ack per (item_id, consumer_id) when purpose='discussion_read'.
--    A repeated POST /api/discussion/acknowledge-read becomes a no-op.
CREATE UNIQUE INDEX IF NOT EXISTS uq_box_consumers_discussion_read
    ON box_consumers (item_id, consumer_id)
    WHERE purpose = 'discussion_read';
