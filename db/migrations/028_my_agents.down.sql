-- 028_my_agents.down.sql
DROP INDEX IF EXISTS idx_agent_lineages_secret_hash;
ALTER TABLE agent_lineages DROP COLUMN IF EXISTS agent_secret_hash;
ALTER TABLE agent_lineages DROP COLUMN IF EXISTS default_seat_role;
ALTER TABLE agent_lineages DROP COLUMN IF EXISTS display_name;
