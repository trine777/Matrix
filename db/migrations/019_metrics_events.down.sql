-- 019_metrics_events.down.sql
DROP INDEX IF EXISTS idx_metrics_events_by_room;
DROP INDEX IF EXISTS idx_metrics_events_pending;
DROP TABLE IF EXISTS metrics_events;
