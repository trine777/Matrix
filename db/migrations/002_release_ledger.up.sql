-- 002_release_ledger.up.sql
-- Release ledger for version-iteration publish workflow.
-- Maps DEVELOPMENT-EXECUTION §9.2 minimal schema.

CREATE TYPE release_status AS ENUM (
    'built',
    'validated',
    'dry_run_passed',
    'staged',
    'smoke_failed',
    'active',
    'superseded',
    'rolled_back',
    'failed'
);

CREATE TYPE lifecycle_action AS ENUM (
    'activate',
    'supersede',
    'rollback'
);

CREATE TYPE publish_action AS ENUM (
    'create',
    'replay',
    'skip',
    'reject',
    'supersede'
);

CREATE TYPE publish_outcome AS ENUM (
    'created',
    'replayed',
    'skipped',
    'failed'
);

CREATE TABLE releases (
    release_id              TEXT            PRIMARY KEY,
    target_env              TEXT            NOT NULL,
    bundle_id               TEXT            NOT NULL,
    bundle_key              TEXT            NOT NULL,
    bundle_version          TEXT            NOT NULL,
    status                  release_status  NOT NULL DEFAULT 'built',
    lifecycle_action        lifecycle_action,
    publish_profile         TEXT,
    created_at              TIMESTAMPTZ     NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ     NOT NULL DEFAULT now(),
    activated_at            TIMESTAMPTZ,
    supersedes_release_id   TEXT            REFERENCES releases(release_id),
    rollback_of_release_id  TEXT            REFERENCES releases(release_id),
    failure_reason          TEXT
);

CREATE INDEX idx_releases_env_status ON releases (target_env, status);
CREATE INDEX idx_releases_bundle_key ON releases (bundle_key);

-- At most one active release per (target_env, bundle_key).
-- Enforced at DB level to prevent concurrent promote/rollback races.
CREATE UNIQUE INDEX uq_releases_one_active_per_env_bundle
    ON releases (target_env, bundle_key)
    WHERE status = 'active';

CREATE TABLE publish_results (
    publish_result_id   TEXT            PRIMARY KEY,
    release_id          TEXT            NOT NULL REFERENCES releases(release_id),
    asset_type          TEXT            NOT NULL,
    asset_id            TEXT            NOT NULL,
    asset_key           TEXT            NOT NULL,
    asset_version       INTEGER         NOT NULL,
    action              publish_action  NOT NULL,
    result              publish_outcome  NOT NULL,
    message             TEXT,
    created_at          TIMESTAMPTZ     NOT NULL DEFAULT now()
);

CREATE INDEX idx_publish_results_release ON publish_results (release_id);
