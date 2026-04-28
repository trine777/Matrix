-- 023b_room_topics_resolutions.down.sql
-- Dev-only rollback. Drops in reverse order: indexes → columns. FKs follow
-- the column drop. Production never runs .down.sql; forward-fix only.

DROP INDEX IF EXISTS idx_resolutions_scope;
DROP INDEX IF EXISTS idx_resolutions_d35_state;
DROP INDEX IF EXISTS idx_room_instances_d35_state;

-- resolutions
ALTER TABLE resolutions DROP COLUMN IF EXISTS artifact_id;
ALTER TABLE resolutions DROP COLUMN IF EXISTS forged_in_divergent_mode;
ALTER TABLE resolutions DROP COLUMN IF EXISTS last_referenced_at;
ALTER TABLE resolutions DROP COLUMN IF EXISTS d35_type;
ALTER TABLE resolutions DROP COLUMN IF EXISTS d35_state;
ALTER TABLE resolutions DROP COLUMN IF EXISTS expires_at;
ALTER TABLE resolutions DROP COLUMN IF EXISTS cross_area_ref;
ALTER TABLE resolutions DROP COLUMN IF EXISTS binding_scope;
ALTER TABLE resolutions DROP COLUMN IF EXISTS agent_advisory_tally;
ALTER TABLE resolutions DROP COLUMN IF EXISTS decision_rationale;
ALTER TABLE resolutions DROP COLUMN IF EXISTS decided_by;

-- topics
ALTER TABLE topics DROP COLUMN IF EXISTS abandoned_at;
ALTER TABLE topics DROP COLUMN IF EXISTS abandonment_reason;

-- room_instances
ALTER TABLE room_instances DROP COLUMN IF EXISTS time_box_hard;
ALTER TABLE room_instances DROP COLUMN IF EXISTS time_box_soft;
ALTER TABLE room_instances DROP COLUMN IF EXISTS box_id;
ALTER TABLE room_instances DROP COLUMN IF EXISTS parent_meeting_id;
ALTER TABLE room_instances DROP COLUMN IF EXISTS solo_branch_used;
ALTER TABLE room_instances DROP COLUMN IF EXISTS d35_state;
ALTER TABLE room_instances DROP COLUMN IF EXISTS meeting_form;
