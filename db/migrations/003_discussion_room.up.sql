-- 003_discussion_room.up.sql
-- Discussion Room support: enums, table extensions, new tables.

-- === 1. Enum extensions ===
-- Note: ALTER TYPE ... ADD VALUE cannot run inside a transaction.
-- Each statement must be its own top-level command.

ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'seating';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'concluding';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'paused';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'seat_failed';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'stalled';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'extended';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'no_consensus';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'escalated';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'cancelled';

-- === 2. room_instances extensions ===

ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS owner_id TEXT;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS paused_from TEXT;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS round_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS revision_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS round_budget_effective INTEGER NOT NULL DEFAULT 5;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS revision_budget_effective INTEGER NOT NULL DEFAULT 3;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS extended_rounds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS session_type TEXT NOT NULL DEFAULT 'execution';
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS topic_id TEXT;

-- === 3. room_definitions extensions (seat versioning) ===

ALTER TABLE room_definitions ADD COLUMN IF NOT EXISTS seat_version_major INTEGER NOT NULL DEFAULT 1;
ALTER TABLE room_definitions ADD COLUMN IF NOT EXISTS seat_active_minor TEXT NOT NULL DEFAULT '1.0';

-- === 4. topics ===

CREATE TABLE IF NOT EXISTS topics (
    topic_id              TEXT        PRIMARY KEY,
    title                 TEXT        NOT NULL,
    question              TEXT        NOT NULL,
    background            TEXT,
    constraints           JSONB       NOT NULL DEFAULT '[]',
    expected_output_type  TEXT        NOT NULL,
    evidence_refs         JSONB       NOT NULL DEFAULT '[]',
    source_task_id        TEXT        REFERENCES tasks(task_id),
    urgency               TEXT        NOT NULL DEFAULT 'normal',
    owner_id              TEXT        NOT NULL,
    confirmed             BOOLEAN     NOT NULL DEFAULT false,
    discussion_task_id    TEXT        REFERENCES tasks(task_id),
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_topics_owner ON topics (owner_id);
CREATE INDEX IF NOT EXISTS idx_topics_source_task ON topics (source_task_id) WHERE source_task_id IS NOT NULL;

-- FK: room_instances.topic_id -> topics.topic_id
ALTER TABLE room_instances
    ADD CONSTRAINT fk_room_instances_topic
    FOREIGN KEY (topic_id) REFERENCES topics(topic_id);

-- === 5. resolutions ===

CREATE TABLE IF NOT EXISTS resolutions (
    resolution_id        TEXT        PRIMARY KEY,
    session_id           TEXT        NOT NULL REFERENCES room_instances(instance_id),
    topic_id             TEXT        NOT NULL REFERENCES topics(topic_id),
    resolution_type      TEXT        NOT NULL,
    rounds_used          INTEGER     NOT NULL DEFAULT 0,
    revisions_used       INTEGER     NOT NULL DEFAULT 0,
    human_reviewed       BOOLEAN     NOT NULL DEFAULT false,
    consensus_points     JSONB,
    divergence_points    JSONB,
    seat_confirmations   JSONB,
    escalation_reason    TEXT,
    escalation_source    TEXT,
    risks                JSONB,
    assumptions          JSONB,
    action_items         JSONB,
    evidence_chain       JSONB,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    finalized_at         TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_resolutions_session ON resolutions (session_id);
CREATE INDEX IF NOT EXISTS idx_resolutions_topic ON resolutions (topic_id);

-- === 6. agent_lineages ===

CREATE TABLE IF NOT EXISTS agent_lineages (
    agent_id            TEXT        PRIMARY KEY,
    capabilities        JSONB       NOT NULL DEFAULT '[]',
    seat_qualifications JSONB       NOT NULL DEFAULT '[]',
    capacity            INTEGER     NOT NULL DEFAULT 3,
    history_summary     JSONB       NOT NULL DEFAULT '{}',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- === 7. agent_runtimes ===

CREATE TABLE IF NOT EXISTS agent_runtimes (
    runtime_id        TEXT        PRIMARY KEY,
    agent_id          TEXT        NOT NULL REFERENCES agent_lineages(agent_id),
    active_room       TEXT,
    active_session    TEXT        REFERENCES room_instances(instance_id),
    active_lease_id   TEXT,
    status            TEXT        NOT NULL DEFAULT 'idle',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    released_at       TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_agent_runtimes_agent ON agent_runtimes (agent_id);
CREATE INDEX IF NOT EXISTS idx_agent_runtimes_session ON agent_runtimes (active_session) WHERE active_session IS NOT NULL;

-- === 8. seat_leases ===

CREATE TABLE IF NOT EXISTS seat_leases (
    lease_id            TEXT        PRIMARY KEY,
    runtime_id          TEXT        NOT NULL REFERENCES agent_runtimes(runtime_id),
    session_id          TEXT        NOT NULL REFERENCES room_instances(instance_id),
    seat_id             TEXT        NOT NULL,
    seat_role           TEXT        NOT NULL,
    seat_version        TEXT        NOT NULL,
    agent_id            TEXT        NOT NULL CHECK (agent_id <> ''),
    seat_instance_index INTEGER     NOT NULL DEFAULT 0,
    powers              JSONB       NOT NULL DEFAULT '[]',
    readiness_profile   JSONB       NOT NULL DEFAULT '{}',
    granted_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    released_at         TIMESTAMPTZ,
    release_reason      TEXT,
    last_heartbeat      TIMESTAMPTZ NOT NULL DEFAULT now(),
    ttl                 INTEGER     NOT NULL DEFAULT 300,
    grace_period        INTEGER     NOT NULL DEFAULT 30
);

CREATE INDEX IF NOT EXISTS idx_seat_leases_session ON seat_leases (session_id);
CREATE INDEX IF NOT EXISTS idx_seat_leases_runtime ON seat_leases (runtime_id);
CREATE INDEX IF NOT EXISTS idx_seat_leases_seat ON seat_leases (seat_id, session_id);

-- Partial unique: only one active lease per (session, seat_id, seat_instance_index).
CREATE UNIQUE INDEX IF NOT EXISTS uq_seat_leases_active
    ON seat_leases (session_id, seat_id, seat_instance_index)
    WHERE released_at IS NULL;

-- === 9. discussion_speeches ===

CREATE TABLE IF NOT EXISTS discussion_speeches (
    speech_id         TEXT        PRIMARY KEY,
    session_id        TEXT        NOT NULL REFERENCES room_instances(instance_id),
    lease_id          TEXT        NOT NULL REFERENCES seat_leases(lease_id),
    seat_role         TEXT        NOT NULL,
    phase             TEXT        NOT NULL,
    round             INTEGER     NOT NULL DEFAULT 0,
    content           TEXT        NOT NULL,
    evidence_ref      TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_speeches_session ON discussion_speeches (session_id, created_at);

-- === 10. discussion_confirmations ===

CREATE TABLE IF NOT EXISTS discussion_confirmations (
    confirmation_id     TEXT        PRIMARY KEY,
    session_id          TEXT        NOT NULL REFERENCES room_instances(instance_id),
    lease_id            TEXT        NOT NULL REFERENCES seat_leases(lease_id),
    seat_role           TEXT        NOT NULL,
    seat_id             TEXT        NOT NULL,
    seat_instance_index INTEGER     NOT NULL DEFAULT 0,
    revision            INTEGER     NOT NULL DEFAULT 1,
    stance              TEXT        NOT NULL,
    reason              TEXT        NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (session_id, seat_id, revision)
);

CREATE INDEX IF NOT EXISTS idx_confirmations_session ON discussion_confirmations (session_id);
