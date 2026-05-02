-- 026_attachment_uploader_user.down.sql
DROP INDEX IF EXISTS idx_discussion_attachments_uploader_user;
ALTER TABLE discussion_attachments DROP COLUMN IF EXISTS uploaded_by_user_id;
