-- 019_metrics_events.up.sql
-- F1 变律 A2 (5-seat res-A3-simplified): append-only event table that is the
-- source of truth for per-(room, path) auto_metrics. Hourly materializer
-- patches room_definitions.workflow_paths[i].auto_metrics as a derived cache.
--
-- Feature-flag MATRIX_METRICS_EVENTS_BACKED selects the write path at runtime.
-- Flag off  → direct JSONB UPDATE with pg_advisory_xact_lock (MVP fallback).
-- Flag on   → INSERT INTO metrics_events; cron materializer rolls up.

CREATE TABLE IF NOT EXISTS metrics_events (
    event_id           TEXT PRIMARY KEY,
    room_definition_id TEXT NOT NULL
        REFERENCES room_definitions(room_definition_id) ON DELETE CASCADE,
    path_id            TEXT NOT NULL,
    event_type         TEXT NOT NULL,            -- workflow_run_ended | feedback_received | ...
    payload            JSONB NOT NULL DEFAULT '{}'::jsonb,
    emitted_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    materialized_at    TIMESTAMPTZ
);

-- Partial index: materializer's hot path hits only pending rows.
CREATE INDEX IF NOT EXISTS idx_metrics_events_pending
    ON metrics_events (room_definition_id, path_id, emitted_at)
    WHERE materialized_at IS NULL;

-- Secondary index for history queries (admin dashboards, room drill-down).
CREATE INDEX IF NOT EXISTS idx_metrics_events_by_room
    ON metrics_events (room_definition_id, emitted_at DESC);
