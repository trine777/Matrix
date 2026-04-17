-- 017_webhook_events.up.sql
-- P1.2 Matrix-as-spine — record CI/deploy webhooks so remote callers can
-- reconstruct pipeline state from Matrix alone.

CREATE TABLE IF NOT EXISTS webhook_events (
    event_id     TEXT        PRIMARY KEY,
    source       TEXT        NOT NULL,
    event_type   TEXT        NOT NULL,
    delivery_id  TEXT,
    commit_sha   TEXT,
    action       TEXT,
    conclusion   TEXT,
    target_url   TEXT,
    payload      JSONB       NOT NULL,
    received_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_webhook_events_delivery
    ON webhook_events (source, delivery_id)
    WHERE delivery_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_webhook_events_commit_sha
    ON webhook_events (commit_sha)
    WHERE commit_sha IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_webhook_events_received
    ON webhook_events (received_at DESC);

CREATE INDEX IF NOT EXISTS idx_webhook_events_source_type
    ON webhook_events (source, event_type);
