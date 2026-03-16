-- 001_initial_schema.up.sql
-- Matrix v1 initial schema — maps persistence.md §0-§14.

-- === Enums ===

CREATE TYPE task_status AS ENUM (
    'created', 'accepted', 'assigned', 'in_progress',
    'pending_review', 'approved', 'rejected', 'closed', 'failed'
);

CREATE TYPE room_instance_status AS ENUM (
    'created', 'running', 'blocked', 'retrying',
    'completed', 'failed', 'archived'
);

CREATE TYPE seat_status AS ENUM (
    'idle', 'reserved', 'occupied',
    'heartbeat_lost', 'released', 'recycled'
);

CREATE TYPE asset_status AS ENUM (
    'candidate', 'stable', 'deprecated', 'archived'
);

CREATE TYPE node_type AS ENUM (
    'production', 'validation', 'alignment'
);

CREATE TYPE review_decision AS ENUM (
    'approved', 'rejected', 'force_select', 'auto_approved'
);

CREATE TYPE event_emitter AS ENUM (
    'xingji', 'state_machine', 'reviewer', 'system'
);

CREATE TYPE event_entity AS ENUM (
    'task', 'room_instance', 'seat'
);

CREATE TYPE auth_status AS ENUM (
    'active', 'revoked'
);

-- === Definition Assets (§0, §1, §8) ===
-- All W1 except status. See §13.

CREATE TABLE skill_specs (
    skill_spec_id   TEXT        PRIMARY KEY,
    skill_key       TEXT        NOT NULL,
    version         INTEGER     NOT NULL,
    status          asset_status NOT NULL DEFAULT 'candidate',
    supersedes_id   TEXT        REFERENCES skill_specs(skill_spec_id),
    name            TEXT        NOT NULL,
    skeleton        JSONB       NOT NULL,
    expression      JSONB       NOT NULL,
    constraints     JSONB       NOT NULL,
    registered_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at     TIMESTAMPTZ,
    UNIQUE (skill_key, version)
);

CREATE TABLE cell_specs (
    cell_spec_id    TEXT        PRIMARY KEY,
    cell_key        TEXT        NOT NULL,
    version         INTEGER     NOT NULL,
    status          asset_status NOT NULL DEFAULT 'candidate',
    supersedes_id   TEXT        REFERENCES cell_specs(cell_spec_id),
    goal            TEXT        NOT NULL,
    input_schema    JSONB       NOT NULL,
    output_schema   JSONB       NOT NULL,
    skill_refs      TEXT[]      NOT NULL,
    plan            JSONB       NOT NULL,
    retry_policy    JSONB       NOT NULL,
    exit_conditions JSONB       NOT NULL,
    quality_checks  JSONB,
    fallback_policy JSONB,
    registered_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at     TIMESTAMPTZ,
    UNIQUE (cell_key, version)
);

CREATE TABLE node_templates (
    node_template_id      TEXT        PRIMARY KEY,
    node_key              TEXT        NOT NULL,
    version               INTEGER     NOT NULL,
    status                asset_status NOT NULL DEFAULT 'candidate',
    supersedes_id         TEXT        REFERENCES node_templates(node_template_id),
    name                  TEXT        NOT NULL,
    node_type             node_type   NOT NULL,
    main_cell_id          TEXT        NOT NULL REFERENCES cell_specs(cell_spec_id),
    fallback_cell_id      TEXT        REFERENCES cell_specs(cell_spec_id),
    output_required_fields TEXT[]     NOT NULL,
    registered_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at           TIMESTAMPTZ,
    UNIQUE (node_key, version)
);

CREATE TABLE workflow_templates (
    workflow_template_id TEXT        PRIMARY KEY,
    workflow_key         TEXT        NOT NULL,
    version              INTEGER     NOT NULL,
    status               asset_status NOT NULL DEFAULT 'candidate',
    supersedes_id        TEXT        REFERENCES workflow_templates(workflow_template_id),
    name                 TEXT        NOT NULL,
    steps                JSONB       NOT NULL,  -- [{position, node_template_id, is_final}]
    registered_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at          TIMESTAMPTZ,
    UNIQUE (workflow_key, version)
);

CREATE TABLE petals (
    petal_id      TEXT        PRIMARY KEY,
    petal_key     TEXT        NOT NULL,
    version       INTEGER     NOT NULL,
    status        asset_status NOT NULL DEFAULT 'candidate',
    supersedes_id TEXT        REFERENCES petals(petal_id),
    name          TEXT        NOT NULL,
    cell_refs     TEXT[]      NOT NULL,
    registered_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at   TIMESTAMPTZ,
    UNIQUE (petal_key, version)
);

CREATE TABLE room_definitions (
    room_definition_id  TEXT           PRIMARY KEY,
    room_key            TEXT           NOT NULL,
    version             INTEGER        NOT NULL,
    status              asset_status   NOT NULL DEFAULT 'candidate',
    supersedes_id       TEXT           REFERENCES room_definitions(room_definition_id),
    accepted_task_types TEXT[]         NOT NULL,
    input_schema        JSONB          NOT NULL,
    workflow_paths      JSONB          NOT NULL,
    capability_bindings JSONB          NOT NULL,
    memory_slots        JSONB          NOT NULL,
    quality_gates       JSONB          NOT NULL,
    output_schema       JSONB          NOT NULL,
    seat_policy         JSONB          NOT NULL,
    instance_policy     JSONB          NOT NULL,
    review_policy       JSONB,
    dispatch_rules      JSONB          NOT NULL,
    xingji_specs        JSONB          NOT NULL,
    registered_at       TIMESTAMPTZ    NOT NULL DEFAULT now(),
    archived_at         TIMESTAMPTZ,
    UNIQUE (room_key, version)
);

-- === Runtime Entities (§2-§7) ===

CREATE TABLE tasks (
    task_id                   TEXT           PRIMARY KEY,
    task_type                 TEXT           NOT NULL,
    requester_id              TEXT           NOT NULL,
    idempotency_key           TEXT           NOT NULL UNIQUE,
    intent_hint               TEXT,
    input_payload             JSONB          NOT NULL,
    requested_room_key        TEXT,
    matched_room_definition_id TEXT          REFERENCES room_definitions(room_definition_id),
    status                    task_status    NOT NULL DEFAULT 'created',
    current_review_ref        TEXT,
    created_at                TIMESTAMPTZ    NOT NULL DEFAULT now(),
    updated_at                TIMESTAMPTZ    NOT NULL DEFAULT now(),
    -- Derived caches (D)
    instance_refs             TEXT[],
    current_revision          INTEGER        NOT NULL DEFAULT 0,
    score                     DOUBLE PRECISION
);

CREATE INDEX idx_tasks_status ON tasks (status);
CREATE INDEX idx_tasks_task_type ON tasks (task_type);
CREATE INDEX idx_tasks_requester ON tasks (requester_id);

CREATE TABLE room_instances (
    instance_id        TEXT                 PRIMARY KEY,
    room_definition_id TEXT                 NOT NULL REFERENCES room_definitions(room_definition_id),
    task_id            TEXT                 NOT NULL REFERENCES tasks(task_id),
    requester_id       TEXT                 NOT NULL,
    revision           INTEGER              NOT NULL,
    workflow_path      TEXT                 NOT NULL,
    current_node       TEXT                 NOT NULL DEFAULT '',
    completed_nodes    TEXT[]               NOT NULL DEFAULT '{}',
    retry_count        INTEGER              NOT NULL DEFAULT 0,
    status             room_instance_status NOT NULL DEFAULT 'created',
    resumable          BOOLEAN              NOT NULL DEFAULT false,
    blocked_reason     TEXT,
    blocked_at         TIMESTAMPTZ,
    failure_reason     TEXT,
    path_resolution    JSONB                NOT NULL,
    task_local_memory  JSONB                NOT NULL DEFAULT '{}',
    room_local_cache   JSONB                NOT NULL DEFAULT '{}',
    gate_status        JSONB                NOT NULL DEFAULT '{}',
    flags              TEXT[]               NOT NULL DEFAULT '{}',
    created_at         TIMESTAMPTZ          NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ          NOT NULL DEFAULT now(),
    -- Derived (D)
    pending_nodes      TEXT[],
    UNIQUE (task_id, revision)
);

CREATE INDEX idx_room_instances_task ON room_instances (task_id);
CREATE INDEX idx_room_instances_status ON room_instances (status);

CREATE TABLE seats (
    seat_id          TEXT        PRIMARY KEY,
    instance_id      TEXT        NOT NULL REFERENCES room_instances(instance_id),
    agent_id         TEXT,
    status           seat_status NOT NULL DEFAULT 'idle',
    lease_generation INTEGER     NOT NULL DEFAULT 0,
    ttl              INTEGER     NOT NULL DEFAULT 300,
    grace_period     INTEGER     NOT NULL DEFAULT 30,
    last_heartbeat   TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_seats_instance ON seats (instance_id);
CREATE INDEX idx_seats_agent ON seats (agent_id) WHERE agent_id IS NOT NULL;
CREATE INDEX idx_seats_status ON seats (status);

CREATE TABLE artifacts (
    artifact_id       TEXT        PRIMARY KEY,
    instance_id       TEXT        NOT NULL REFERENCES room_instances(instance_id),
    node_id           TEXT        NOT NULL,
    artifact_type     TEXT        NOT NULL,
    artifact_revision INTEGER     NOT NULL,
    content           JSONB       NOT NULL,
    content_hash      TEXT        NOT NULL,
    created_by_agent_id TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (instance_id, node_id, artifact_revision)
);

CREATE INDEX idx_artifacts_instance_node ON artifacts (instance_id, node_id);

CREATE TABLE review_records (
    review_id            TEXT            PRIMARY KEY,
    task_id              TEXT            NOT NULL REFERENCES tasks(task_id),
    instance_id          TEXT            REFERENCES room_instances(instance_id),
    round                INTEGER         NOT NULL,
    decision             review_decision NOT NULL,
    reviewer_id          TEXT            NOT NULL,
    score                DOUBLE PRECISION,
    feedback             TEXT,
    selected_artifact_id TEXT            REFERENCES artifacts(artifact_id),
    created_at           TIMESTAMPTZ     NOT NULL DEFAULT now()
);

CREATE INDEX idx_review_records_task ON review_records (task_id);
CREATE INDEX idx_review_records_task_round ON review_records (task_id, round);

CREATE TABLE execution_event_logs (
    event_id      TEXT           PRIMARY KEY,
    instance_id   TEXT           NOT NULL REFERENCES room_instances(instance_id),
    task_id       TEXT           NOT NULL REFERENCES tasks(task_id),
    node_id       TEXT,
    event_type    TEXT           NOT NULL,
    entity        event_entity   NOT NULL,
    from_state    TEXT,
    to_state      TEXT,
    transition_id TEXT,
    emitted_by    event_emitter  NOT NULL,
    payload       JSONB,
    created_at    TIMESTAMPTZ    NOT NULL DEFAULT now()
);

CREATE INDEX idx_event_logs_instance ON execution_event_logs (instance_id);
CREATE INDEX idx_event_logs_task ON execution_event_logs (task_id);
CREATE INDEX idx_event_logs_created ON execution_event_logs (created_at);

-- === Auth (§9, §10) ===

CREATE TABLE auth_registry (
    agent_id           TEXT        NOT NULL,
    room_definition_id TEXT        NOT NULL REFERENCES room_definitions(room_definition_id),
    credential_hash    TEXT        NOT NULL,
    status             auth_status NOT NULL DEFAULT 'active',
    granted_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at         TIMESTAMPTZ,
    PRIMARY KEY (agent_id, room_definition_id)
);

CREATE TABLE review_acl (
    reviewer_id        TEXT        NOT NULL,
    room_definition_id TEXT        NOT NULL REFERENCES room_definitions(room_definition_id),
    status             auth_status NOT NULL DEFAULT 'active',
    granted_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (reviewer_id, room_definition_id)
);

-- === Idempotency (§12) ===

CREATE TABLE idempotency_records (
    key         TEXT        PRIMARY KEY,
    endpoint    TEXT        NOT NULL,
    body_hash   TEXT        NOT NULL,
    response    JSONB       NOT NULL,
    status_code INTEGER     NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- TTL index for idempotency record cleanup
CREATE INDEX idx_idempotency_created ON idempotency_records (created_at);
