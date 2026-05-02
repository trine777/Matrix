-- 027_attachment_blobs.up.sql
-- D35 v1.1 · Original PDF blob storage for briefing attachments.
--
-- v1 stored only markdown (in box_items.content). v1.1 lets the topic
-- owner upload a PDF; the server runs pdftotext to fill content with
-- extracted markdown so non-LLM agents can read it via the existing
-- read-gate path. The original PDF is kept here for:
--   1. audit (proof of what the owner uploaded),
--   2. human re-download via GET /attachment/{id}/raw,
--   3. potential re-extraction with a better tool later.
--
-- Storage choice: postgres bytea. Attachment cap is 10 MB and ≤3 per
-- session, so worst case is ~30 MB per discussion. R2 is overkill at
-- this scale; bytea keeps backups + transactions unified with the rest
-- of D35 state.
--
-- Idempotent: CREATE TABLE IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS attachment_blobs (
    attachment_id      TEXT        PRIMARY KEY REFERENCES discussion_attachments(attachment_id) ON DELETE CASCADE,
    mime_type          TEXT        NOT NULL,
    size_bytes         BIGINT      NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 10485760),
    original_filename  TEXT        NOT NULL,
    sha256             TEXT        NOT NULL,
    blob               BYTEA       NOT NULL,
    stored_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Quick lookup by sha256 for dedup checks (cheap; only 3 attachments per
-- session means deduplication is opportunistic, not a hard constraint).
CREATE INDEX IF NOT EXISTS idx_attachment_blobs_sha
    ON attachment_blobs (sha256);
