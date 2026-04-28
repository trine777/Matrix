-- 023d_flywheel_alignment.down.sql
-- Dev-only rollback. Drops in reverse FK order.

DROP INDEX IF EXISTS idx_signoffs_target;
DROP TABLE IF EXISTS cross_signoffs;

DROP INDEX IF EXISTS idx_gate_violations_type;
DROP INDEX IF EXISTS idx_gate_violations_time;
DROP TABLE IF EXISTS alignment_gate_violations;

DROP INDEX IF EXISTS idx_evidence_meeting;
DROP TABLE IF EXISTS evidence_slots;

DROP TABLE IF EXISTS experience_builds_on;

DROP INDEX IF EXISTS idx_exp_cross_role;
DROP INDEX IF EXISTS idx_exp_role_state;
DROP TABLE IF EXISTS experience_records;

DROP TABLE IF EXISTS resolution_usage_stats;
DROP TABLE IF EXISTS resolution_supersede_chain;
