-- Migration 008: Agent Mesh v0.1a — users, RBAC, agent tokens, audit
-- Depends on: 004_area (areas table)
-- Decisions: D14 (plugin mode), D15 (agent token), D16 (audit), D17 (RBAC)

-- users: user accounts
CREATE TABLE IF NOT EXISTS users (
    user_id       TEXT        PRIMARY KEY,
    email         TEXT        UNIQUE NOT NULL,
    password_hash TEXT        NOT NULL,
    display_name  TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- user_area_roles: per-area role assignment (D17)
CREATE TABLE IF NOT EXISTS user_area_roles (
    user_id          TEXT    NOT NULL REFERENCES users(user_id),
    area_id          TEXT    NOT NULL REFERENCES areas(area_id),
    role             TEXT    NOT NULL,
    accessible_rooms TEXT[]  NOT NULL DEFAULT '{}',
    granted_by       TEXT,
    granted_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, area_id, role),
    CONSTRAINT chk_uar_role CHECK (role IN ('admin', 'user'))
);

CREATE INDEX IF NOT EXISTS idx_uar_user ON user_area_roles (user_id);
CREATE INDEX IF NOT EXISTS idx_uar_area ON user_area_roles (area_id);

-- agent_tokens: agent authentication tokens (D15)
CREATE TABLE IF NOT EXISTS agent_tokens (
    token_id              TEXT        PRIMARY KEY,
    area_id               TEXT        NOT NULL REFERENCES areas(area_id),
    created_by            TEXT        NOT NULL REFERENCES users(user_id),
    display_name          TEXT        NOT NULL,
    token_hash            TEXT        NOT NULL,
    scope_rooms           TEXT[]      NOT NULL,
    scope_task_types      TEXT[]      NOT NULL,
    permission_level      TEXT        NOT NULL DEFAULT 'P2',
    max_concurrency       INT         NOT NULL DEFAULT 1,
    monthly_budget_usd    NUMERIC,
    per_task_max_cost_usd NUMERIC,
    status                TEXT        NOT NULL DEFAULT 'active',
    expires_at            TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at            TIMESTAMPTZ,
    CONSTRAINT chk_token_perm   CHECK (permission_level IN ('P1', 'P2')),
    CONSTRAINT chk_token_status CHECK (status IN ('active', 'suspended', 'revoked', 'expired'))
);

CREATE INDEX IF NOT EXISTS idx_agent_tokens_area    ON agent_tokens (area_id);
CREATE INDEX IF NOT EXISTS idx_agent_tokens_creator ON agent_tokens (created_by);
CREATE INDEX IF NOT EXISTS idx_agent_tokens_status  ON agent_tokens (status) WHERE status = 'active';
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_tokens_hash ON agent_tokens (token_hash) WHERE status = 'active';

-- audit_events: append-only operation audit log (D16)
CREATE TABLE IF NOT EXISTS audit_events (
    event_id    TEXT        PRIMARY KEY,
    token_id    TEXT,
    user_id     TEXT,
    agent_id    TEXT,
    area_id     TEXT        NOT NULL,
    room_id     TEXT,
    instance_id TEXT,
    event_type  TEXT        NOT NULL,
    payload     JSONB,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_audit_area_time ON audit_events (area_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_token     ON audit_events (token_id, created_at DESC) WHERE token_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_audit_type      ON audit_events (event_type, created_at DESC);
