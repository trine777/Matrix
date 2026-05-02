-- 026_attachment_uploader_user.up.sql
-- D35 follow-up · link uploads to D36 user accounts.
--
-- discussion_attachments.uploaded_by carries a free-form caller_id (agent or
-- human caller header), which works for plugin agents but loses the human
-- user identity when the topic owner is a real user logged in via cookie.
-- This column adds the optional user_id, populated when the request carries
-- a valid session cookie. NULL = legacy/agent upload (no logged-in user).
--
-- Pure-additive: existing rows keep working.
-- Idempotent: ADD COLUMN IF NOT EXISTS.

ALTER TABLE discussion_attachments
    ADD COLUMN IF NOT EXISTS uploaded_by_user_id TEXT REFERENCES users(user_id);

CREATE INDEX IF NOT EXISTS idx_discussion_attachments_uploader_user
    ON discussion_attachments (uploaded_by_user_id, uploaded_at DESC)
    WHERE uploaded_by_user_id IS NOT NULL;
