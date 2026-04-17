-- 017_webhook_events.down.sql
DROP INDEX IF EXISTS idx_webhook_events_source_type;
DROP INDEX IF EXISTS idx_webhook_events_received;
DROP INDEX IF EXISTS idx_webhook_events_commit_sha;
DROP INDEX IF EXISTS uq_webhook_events_delivery;
DROP TABLE IF EXISTS webhook_events;
