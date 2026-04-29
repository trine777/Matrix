-- 024_agent_owner.up.sql
-- D36 P1 · Agent ↔ user ownership.
--
-- Today an agent_id is a global string with no link to a human owner.
-- This migration lets us answer "show me MY agents" by stamping owner_user_id
-- on agent_lineages (the discussion-room registry) and auth_registry (the
-- per-room plugin registry).
--
-- NULL owner_user_id = system / legacy agent (created before user accounts
-- existed; visible only via admin paths). Backfill is deferred until tenant
-- migration (D37).
--
-- Pure-additive: no constraint changes, existing rows continue working.
-- Idempotent: ALTER ... ADD COLUMN IF NOT EXISTS.

-- 1. Discussion / lineage owner.
ALTER TABLE agent_lineages
    ADD COLUMN IF NOT EXISTS owner_user_id TEXT REFERENCES users(user_id);

CREATE INDEX IF NOT EXISTS idx_agent_lineages_owner
    ON agent_lineages (owner_user_id, updated_at DESC)
    WHERE owner_user_id IS NOT NULL;

-- 2. Plugin auth registry owner (which user granted this agent into this room).
ALTER TABLE auth_registry
    ADD COLUMN IF NOT EXISTS owner_user_id TEXT REFERENCES users(user_id);

CREATE INDEX IF NOT EXISTS idx_auth_registry_owner
    ON auth_registry (owner_user_id, granted_at DESC)
    WHERE owner_user_id IS NOT NULL;
