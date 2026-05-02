-- 023c_agent_lock_solo.down.sql
-- Dev-only rollback. Drops in reverse dependency order.

DROP INDEX IF EXISTS idx_lock_transfer_caller;
DROP TABLE IF EXISTS lock_transfer_audit;

DROP INDEX IF EXISTS idx_solo_task;
DROP INDEX IF EXISTS idx_solo_meeting;
DROP TABLE IF EXISTS solo_branch_sessions;

DROP INDEX IF EXISTS idx_agent_locks_parked;
DROP INDEX IF EXISTS idx_agent_locks_expiring;
DROP INDEX IF EXISTS idx_agent_locks_lease;
DROP INDEX IF EXISTS idx_agent_locks_instance;
DROP TABLE IF EXISTS agent_locks;

-- seat_leases: drop the parked-aware CHECK and the state column.
DROP INDEX IF EXISTS idx_seat_leases_state;
ALTER TABLE seat_leases DROP CONSTRAINT IF EXISTS seat_leases_state_check;
ALTER TABLE seat_leases DROP COLUMN IF EXISTS state;

-- agent_tokens: revert ALTER.
ALTER TABLE agent_tokens DROP COLUMN IF EXISTS capabilities;
ALTER TABLE agent_tokens DROP COLUMN IF EXISTS is_system;
