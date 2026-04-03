-- Migration 005: Box — product delivery warehouse
-- Depends on: 004_area (areas table for owner_type=area references)

-- boxes
CREATE TABLE IF NOT EXISTS boxes (
    box_id          TEXT        PRIMARY KEY,
    box_key         TEXT        NOT NULL,
    version         INTEGER     NOT NULL DEFAULT 1,
    owner_type      TEXT        NOT NULL CHECK (owner_type IN ('room', 'area', 'standalone')),
    owner_id        TEXT        NOT NULL DEFAULT '',
    storage_policy  JSONB       NOT NULL DEFAULT '{"allowed_formats":["json","markdown"],"max_items":1000}',
    status          TEXT        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'sealed', 'archived')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (box_key, version)
);

-- box_items
CREATE TABLE IF NOT EXISTS box_items (
    item_id         TEXT        PRIMARY KEY,
    box_id          TEXT        NOT NULL REFERENCES boxes(box_id),
    source_type     TEXT        NOT NULL CHECK (source_type IN ('artifact', 'external', 'derived')),
    source_ref      JSONB       NOT NULL,
    format          TEXT        NOT NULL,
    content         JSONB,
    content_hash    TEXT        NOT NULL,
    blob_ref        TEXT,
    metadata        JSONB       NOT NULL DEFAULT '{}',
    stored_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    status          TEXT        NOT NULL DEFAULT 'available' CHECK (status IN ('available', 'consumed', 'expired', 'deleted'))
);

CREATE INDEX IF NOT EXISTS idx_box_items_box ON box_items (box_id);
CREATE INDEX IF NOT EXISTS idx_box_items_status ON box_items (box_id, status);

-- dedup: same artifact cannot be stored twice in same box
CREATE UNIQUE INDEX IF NOT EXISTS idx_box_items_source_dedup ON box_items (box_id, (source_ref->>'artifact_id'))
    WHERE source_type = 'artifact' AND status != 'deleted';

-- box_consumers (audit trail)
CREATE TABLE IF NOT EXISTS box_consumers (
    consume_id      TEXT        PRIMARY KEY,
    item_id         TEXT        NOT NULL REFERENCES box_items(item_id),
    consumer_type   TEXT        NOT NULL CHECK (consumer_type IN ('room', 'agent', 'user', 'external')),
    consumer_id     TEXT        NOT NULL,
    consumed_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    purpose         TEXT
);

CREATE INDEX IF NOT EXISTS idx_box_consumers_item ON box_consumers (item_id);
