-- Migration 004: Area — room cluster container with Flow rules
-- Depends on: 001 (room_definitions, artifacts, tasks, execution_event_logs), 003 (discussion room)

-- D2: output_type on artifacts (closed vocabulary, v1: artifact / resolution)
ALTER TABLE artifacts ADD COLUMN IF NOT EXISTS output_type TEXT NOT NULL DEFAULT 'artifact';
ALTER TABLE artifacts ADD CONSTRAINT chk_artifact_output_type CHECK (output_type IN ('artifact', 'resolution'));

-- D6: room_definitions needs owner_id for Room Owner permission checks
ALTER TABLE room_definitions ADD COLUMN IF NOT EXISTS owner_id TEXT;

-- areas
CREATE TABLE IF NOT EXISTS areas (
    area_id     TEXT        PRIMARY KEY,
    area_key    TEXT        NOT NULL UNIQUE,
    owner_id    TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- area_rooms: which room definitions are registered in which areas
CREATE TABLE IF NOT EXISTS area_rooms (
    area_id              TEXT    NOT NULL REFERENCES areas(area_id),
    room_definition_id   TEXT    NOT NULL REFERENCES room_definitions(room_definition_id),
    room_key             TEXT    NOT NULL,
    accept_inbound_flows BOOLEAN NOT NULL DEFAULT false,
    registered_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (area_id, room_definition_id),
    UNIQUE (area_id, room_key)
);

-- area_flows: declarative flow rules between rooms within an area
CREATE TABLE IF NOT EXISTS area_flows (
    flow_id              TEXT    PRIMARY KEY,
    area_id              TEXT    NOT NULL REFERENCES areas(area_id),
    source_room_key      TEXT    NOT NULL,
    source_output_type   TEXT    NOT NULL,
    source_schema_filter JSONB,
    target_room_key      TEXT    NOT NULL,
    target_task_type     TEXT    NOT NULL,
    enabled              BOOLEAN NOT NULL DEFAULT true,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_area_flows_area ON area_flows (area_id);
CREATE INDEX IF NOT EXISTS idx_area_flows_source ON area_flows (area_id, source_room_key, source_output_type);

-- Flow identity uniqueness: no two active rules with identical parameters
CREATE UNIQUE INDEX IF NOT EXISTS idx_area_flows_identity ON area_flows (
    area_id, source_room_key, source_output_type,
    COALESCE(source_schema_filter, '{}'::jsonb),
    target_room_key, target_task_type
) WHERE enabled = true;

-- area_flow_events: independent from execution_event_logs
-- (execution_event_logs has instance_id/task_id NOT NULL FKs and closed entity enum)
CREATE TABLE IF NOT EXISTS area_flow_events (
    event_id             TEXT        PRIMARY KEY,
    area_id              TEXT        NOT NULL REFERENCES areas(area_id),
    flow_id              TEXT        NOT NULL REFERENCES area_flows(flow_id),
    source_artifact_id   TEXT        NOT NULL,
    target_task_id       TEXT        NOT NULL,
    event_type           TEXT        NOT NULL DEFAULT 'flow_triggered',
    payload              JSONB,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_area_flow_events_area ON area_flow_events (area_id);
CREATE INDEX IF NOT EXISTS idx_area_flow_events_flow ON area_flow_events (flow_id);
