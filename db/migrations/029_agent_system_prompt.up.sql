-- 029_agent_system_prompt.up.sql
-- L1 product · let user define how Claude Code "speaks as" their agent.
--
-- Plugin daemon flow (self-hosted, see PROTOCOL-attachment-readgate.md
-- and follow-up): user creates agent → secret → plugin daemon receives
-- "speak" / "vote" actions → invokes Claude Code with this system_prompt
-- prepended. The daemon never decides persona on its own; the persona is
-- whatever the user wrote.
--
-- Pure-additive: NULL system_prompt is fine — daemon falls back to a
-- generic "you are a participant in a structured discussion" prompt.
-- Idempotent: ADD COLUMN IF NOT EXISTS.

ALTER TABLE agent_lineages
    ADD COLUMN IF NOT EXISTS system_prompt TEXT;
