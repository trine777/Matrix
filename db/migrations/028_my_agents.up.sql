-- 028_my_agents.up.sql
-- L1 product reframe · "我的 Agent" — user-owned agent identities.
--
-- Context: D17-D's area+scope token model is being hidden as an advanced
-- feature. The visible product is single Discussion Room. Plugin support
-- stays open, but the user flow becomes:
--
--   register email+pw → log in → create "my agent" (name + seat role) →
--   plugin daemon uses agent_secret → daemon joins discussion room with
--   the seat role bound to the agent.
--
-- D36 already added agent_lineages.owner_user_id linking agents to users.
-- This migration extends agent_lineages with the user-facing identity
-- fields and a credential hash for plugin authentication.
--
-- Pure-additive: existing rows (legacy plugin agents) keep working —
-- display_name + default_seat_role NULL just means "not user-owned".
-- Idempotent: ADD COLUMN IF NOT EXISTS.

ALTER TABLE agent_lineages
    ADD COLUMN IF NOT EXISTS display_name TEXT;

ALTER TABLE agent_lineages
    ADD COLUMN IF NOT EXISTS default_seat_role TEXT;

-- agent_secret_hash stores the bcrypt hash of the raw secret. The raw
-- secret is returned ONCE to the user at creation time and never again.
-- Plugin daemons present it via "Authorization: AgentSecret <raw>".
ALTER TABLE agent_lineages
    ADD COLUMN IF NOT EXISTS agent_secret_hash TEXT;

-- Index on the truncated hash prefix is sufficient for the secret
-- introspection lookup (we hash the incoming raw, then full-equality match).
CREATE INDEX IF NOT EXISTS idx_agent_lineages_secret_hash
    ON agent_lineages (agent_secret_hash)
    WHERE agent_secret_hash IS NOT NULL;
