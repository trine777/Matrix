-- 033_trace_events.up.sql
-- RSN-022 follow-up: persist plugin-side calls keyed by trace_id so that a
-- single task can be reconstructed across enter-room / contract / submit /
-- finish without relying on application logs.
--
-- admin_access_log already covers /api/admin/*; this table covers
-- /api/plugin/* (and any future non-admin surface). Append-only.
--
-- Retention: same as admin_access_log (13 months), cleaned by periodic job:
--   DELETE FROM matrix_trace_events WHERE ts < now() - interval '13 months';

CREATE TABLE IF NOT EXISTS matrix_trace_events (
    event_id    UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    ts          TIMESTAMPTZ  NOT NULL DEFAULT now(),
    trace_id    TEXT         NOT NULL,
    op          TEXT         NOT NULL,             -- e.g. matrix.enter_room
    caller_id   TEXT         NOT NULL DEFAULT '',
    framework   TEXT         NOT NULL DEFAULT '',
    model       TEXT         NOT NULL DEFAULT '',
    method      TEXT         NOT NULL,
    path        TEXT         NOT NULL,
    status_code INT,
    duration_ms BIGINT,
    refs        JSONB        NOT NULL DEFAULT '{}'::jsonb  -- task_id / instance_id / artifact_id / result
);

CREATE INDEX IF NOT EXISTS idx_matrix_trace_events_trace_ts
    ON matrix_trace_events (trace_id, ts);

CREATE INDEX IF NOT EXISTS idx_matrix_trace_events_ts
    ON matrix_trace_events (ts DESC);
