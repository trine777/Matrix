-- 025_discussion_attachments.down.sql
DROP INDEX IF EXISTS uq_box_consumers_discussion_read;
DROP INDEX IF EXISTS idx_discussion_attachments_session;
DROP TABLE IF EXISTS discussion_attachments;
