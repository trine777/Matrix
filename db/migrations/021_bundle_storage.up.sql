-- 021_bundle_storage.up.sql
-- P1.0 of build/ governance — content-addressable bundle storage.
--
-- Replaces directory-as-bundle pattern (build/<room>/) with DB-resident,
-- content-addressed artifacts. See docs/00-VISION.md L4 governance roadmap
-- and discussion in build/ governance thread.
--
-- Pure-additive schema: existing room_definitions rows continue to work
-- unchanged (bundle_sha NULLABLE). compile-room dual-write (P1.1) and
-- read-switch (P1.2) ship later.
--
-- Idempotent: all CREATE/ALTER use IF NOT EXISTS.

-- 1. Content-addressable artifact store.
--    Append-only: a bundle is identified by sha256(content).
--    Same content_sha INSERT is a no-op (PK conflict).
CREATE TABLE IF NOT EXISTS bundle_blobs (
    content_sha     BYTEA       PRIMARY KEY,
    content         BYTEA       NOT NULL,
    size_bytes      INT         NOT NULL,
    compression     TEXT,                       -- 'zstd' | 'gzip' | NULL
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 2. One row per compile attempt. Audit trail: source → compiler → bundle.
--    Failed compiles also recorded (status='failed' or 'invalid'); bundle_sha
--    NULL when no artifact produced. status='success' implies bundle_sha set.
CREATE TABLE IF NOT EXISTS compile_runs (
    compile_id            UUID        PRIMARY KEY,
    source_manifest_sha   BYTEA       NOT NULL,                    -- sha256(manifest YAML bytes)
    source_commit_sha     TEXT,                                    -- git sha of repo at compile time
    source_manifest_path  TEXT,                                    -- e.g. 'manifests/seo-engine.yaml'
    compiler_version      TEXT        NOT NULL,
    bundle_sha            BYTEA       REFERENCES bundle_blobs(content_sha),
    status                TEXT        NOT NULL,                    -- 'success' | 'failed' | 'invalid'
    checks_json           JSONB       NOT NULL DEFAULT '[]'::jsonb, -- 20 validate-rule results
    duration_ms           INT,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by            TEXT,                                    -- caller_id (D27 三元组)
    CONSTRAINT compile_runs_status_chk CHECK (status IN ('success','failed','invalid')),
    CONSTRAINT compile_runs_success_has_bundle CHECK (
        status <> 'success' OR bundle_sha IS NOT NULL
    )
);

CREATE INDEX IF NOT EXISTS idx_compile_runs_source_sha
    ON compile_runs (source_manifest_sha);

CREATE INDEX IF NOT EXISTS idx_compile_runs_bundle_sha
    ON compile_runs (bundle_sha) WHERE bundle_sha IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_compile_runs_created_at
    ON compile_runs (created_at DESC);

-- 3. Wire room_definitions to bundle store. NULLABLE — existing rows keep
--    pointing to filesystem build/<room>/ until P1.2 read-switch.
ALTER TABLE room_definitions
    ADD COLUMN IF NOT EXISTS bundle_sha BYTEA
        REFERENCES bundle_blobs(content_sha);

ALTER TABLE room_definitions
    ADD COLUMN IF NOT EXISTS compile_id UUID
        REFERENCES compile_runs(compile_id);

-- Audit query helper: "which rooms reference this bundle?"
CREATE INDEX IF NOT EXISTS idx_room_definitions_bundle_sha
    ON room_definitions (bundle_sha) WHERE bundle_sha IS NOT NULL;
