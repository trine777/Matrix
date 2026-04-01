-- 003_discussion_room.down.sql
-- Reverse Discussion Room support.
-- Note: Cannot remove enum values in PostgreSQL; they remain.

DROP TABLE IF EXISTS discussion_confirmations;
DROP TABLE IF EXISTS discussion_speeches;
DROP TABLE IF EXISTS seat_leases;
DROP TABLE IF EXISTS agent_runtimes;
DROP TABLE IF EXISTS agent_lineages;
DROP TABLE IF EXISTS resolutions;

ALTER TABLE room_instances DROP CONSTRAINT IF EXISTS fk_room_instances_topic;
DROP TABLE IF EXISTS topics;

ALTER TABLE room_instances DROP COLUMN IF EXISTS topic_id;
ALTER TABLE room_instances DROP COLUMN IF EXISTS session_type;
ALTER TABLE room_instances DROP COLUMN IF EXISTS extended_rounds;
ALTER TABLE room_instances DROP COLUMN IF EXISTS revision_budget_effective;
ALTER TABLE room_instances DROP COLUMN IF EXISTS round_budget_effective;
ALTER TABLE room_instances DROP COLUMN IF EXISTS revision_count;
ALTER TABLE room_instances DROP COLUMN IF EXISTS round_count;
ALTER TABLE room_instances DROP COLUMN IF EXISTS paused_from;
ALTER TABLE room_instances DROP COLUMN IF EXISTS owner_id;

ALTER TABLE room_definitions DROP COLUMN IF EXISTS seat_active_minor;
ALTER TABLE room_definitions DROP COLUMN IF EXISTS seat_version_major;
