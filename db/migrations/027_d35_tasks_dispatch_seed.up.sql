-- 023e_tasks_dispatch_seed.up.sql
-- Stoa W1 PR5 · ALTER tasks for dispatch_question persistence + System
-- Caller token seed.
--
-- Spec:
--   docs/03-architecture-v2.3.md §3.1 ALTER 5 (tasks dispatch columns)
--   docs/03-architecture-v2.3.md §3.4.1 (System Caller seed)
--   work/W01-migration-023.md PR 5
--
-- Architectural inference: §3.4.1 shows an INSERT INTO agent_tokens with
-- columns (caller_id, framework, model) that do not exist in the Matrix
-- baseline. D27 triples live on HTTP headers + artifact bodies, not on
-- agent_tokens rows; attestation_gate maps the System Caller token_id to
-- its canonical triple at request-handle time. The migration therefore
-- seeds the token using only baseline-compatible columns, plus is_system /
-- capabilities (added in 023c). A `system` area + `system` user are
-- seeded too because agent_tokens.area_id and agent_tokens.created_by are
-- NOT NULL FKs.
--
-- Token hash: a deploy-time deterministic placeholder. Production
-- deployments rotate via secrets injection (see runbook 8.x).
--
-- Idempotent: ADD COLUMN IF NOT EXISTS, CREATE INDEX IF NOT EXISTS,
-- INSERT ... ON CONFLICT DO NOTHING. Safe to re-run.

-- ============================================
-- ALTER 5. tasks · dispatch_question persistence (v2.3)
-- ============================================
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS dispatch_question TEXT;

ALTER TABLE tasks ADD COLUMN IF NOT EXISTS dispatch_quality TEXT
    CHECK (dispatch_quality IS NULL OR dispatch_quality IN
        ('gemma_high','gemma_low','human_overridden','fallback'));

ALTER TABLE tasks ADD COLUMN IF NOT EXISTS dispatch_metadata JSONB;

CREATE INDEX IF NOT EXISTS idx_tasks_dispatch_quality
    ON tasks(dispatch_quality) WHERE dispatch_quality IS NOT NULL;

-- ============================================
-- Seed · System Caller (matrix-system / internal / d35-resolver)
-- ============================================
-- Self-referencing seed targets: system area + system user. Both
-- intentionally minimal; downstream code identifies them by the well-known
-- ids 'area_system' / 'usr_system'.
INSERT INTO users (user_id, email, password_hash, display_name)
VALUES ('usr_system', 'system@stoa.internal', 'system-no-login', 'system')
ON CONFLICT (user_id) DO NOTHING;

INSERT INTO areas (area_id, area_key, owner_id)
VALUES ('area_system', 'system', 'usr_system')
ON CONFLICT (area_id) DO NOTHING;

-- The agent_tokens row is the durable identity Stoa uses when archiving
-- decisions / experiences without a human counterparty. Its token_id is
-- well-known; capabilities encode the scopes attestation_gate matches
-- against artifact_type per ARCH-016. token_hash here is a deterministic
-- placeholder; production substitutes via secrets injection at deploy.
INSERT INTO agent_tokens (
    token_id, area_id, created_by, display_name, token_hash,
    scope_rooms, scope_task_types,
    permission_level, max_concurrency, status,
    is_system, capabilities, created_at
) VALUES (
    'agt_system_d35_resolver',
    'area_system', 'usr_system',
    'matrix-system|internal|d35-resolver',
    'placeholder-rotate-on-deploy',
    ARRAY[]::TEXT[], ARRAY[]::TEXT[],
    'P1', 1, 'active',
    true,
    '["d35.archive_decision","d35.archive_experience","d35.abandon_seal"]'::jsonb,
    now()
) ON CONFLICT (token_id) DO NOTHING;
