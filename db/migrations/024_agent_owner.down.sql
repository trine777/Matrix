-- 024_agent_owner.down.sql · revert D36 P1 owner columns.

DROP INDEX IF EXISTS idx_auth_registry_owner;
ALTER TABLE auth_registry  DROP COLUMN IF EXISTS owner_user_id;

DROP INDEX IF EXISTS idx_agent_lineages_owner;
ALTER TABLE agent_lineages DROP COLUMN IF EXISTS owner_user_id;
