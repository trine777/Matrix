-- 023c_agent_lock_solo.up.sql
-- Stoa W1 PR3 · agent_tokens + seat_leases ALTER + 3 new tables.
--
-- Spec:
--   docs/03-architecture-v2.3.md §3.1 (agent_locks/solo_branch_sessions)
--   docs/03-architecture-v2.3.md §3.4.1 (System Caller — agent_tokens ALTER)
--   docs/03-architecture-v2.3.md §3.4.2 (Lock Transfer — seat_leases ALTER + lock_transfer_audit)
--   work/W01-migration-023.md PR 3
--
-- Architectural inference: the v2.3 doc references a `seat_leases.state`
-- column that does not exist in the Matrix baseline (mig 003 uses
-- `released_at IS NULL` to denote active). To realize the parked-lease
-- semantics (reaper skips parked, lock transfer toggles state), we add the
-- `state` column here, backfill it from `released_at`, and constrain it to
-- the four states named in §3.4.2.
--
-- Idempotent: every change uses IF NOT EXISTS / DROP IF EXISTS / WHERE
-- guards. Safe to re-run.

-- ============================================
-- ALTER agent_tokens · System Caller capability columns
-- ============================================
ALTER TABLE agent_tokens ADD COLUMN IF NOT EXISTS is_system    BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE agent_tokens ADD COLUMN IF NOT EXISTS capabilities JSONB   NOT NULL DEFAULT '[]';

-- ============================================
-- ALTER seat_leases · add state column with 'parked' value
-- ============================================
ALTER TABLE seat_leases ADD COLUMN IF NOT EXISTS state TEXT;

-- Backfill from existing released_at semantics. Rows whose released_at is
-- NOT NULL are post-release; everything else is active.
UPDATE seat_leases
   SET state = CASE WHEN released_at IS NOT NULL THEN 'released' ELSE 'active' END
 WHERE state IS NULL;

ALTER TABLE seat_leases ALTER COLUMN state SET DEFAULT 'active';
ALTER TABLE seat_leases ALTER COLUMN state SET NOT NULL;

ALTER TABLE seat_leases DROP CONSTRAINT IF EXISTS seat_leases_state_check;
ALTER TABLE seat_leases ADD  CONSTRAINT seat_leases_state_check
    CHECK (state IN ('active','parked','released','expired'));

CREATE INDEX IF NOT EXISTS idx_seat_leases_state
    ON seat_leases(state);

-- ============================================
-- New table · agent_locks (D27 triple PK; same-tx with seat_leases)
-- ============================================
CREATE TABLE IF NOT EXISTS agent_locks (
    caller_id              TEXT        NOT NULL,
    framework              TEXT        NOT NULL,
    model                  TEXT        NOT NULL,
    locked_to_instance     TEXT        NOT NULL REFERENCES room_instances(instance_id),
    seat_lease_id          TEXT        REFERENCES seat_leases(lease_id),
    parked_main_instance   TEXT        REFERENCES room_instances(instance_id),
    parked_main_lease_id   TEXT        REFERENCES seat_leases(lease_id),
    acquired_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at             TIMESTAMPTZ NOT NULL,
    seat_role              TEXT,
    PRIMARY KEY (caller_id, framework, model)
);

CREATE INDEX IF NOT EXISTS idx_agent_locks_instance
    ON agent_locks(locked_to_instance);
CREATE INDEX IF NOT EXISTS idx_agent_locks_lease
    ON agent_locks(seat_lease_id) WHERE seat_lease_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_agent_locks_expiring
    ON agent_locks(expires_at);
CREATE INDEX IF NOT EXISTS idx_agent_locks_parked
    ON agent_locks(parked_main_instance) WHERE parked_main_instance IS NOT NULL;

-- ============================================
-- New table · solo_branch_sessions (1 solo = 1 task)
-- ============================================
CREATE TABLE IF NOT EXISTS solo_branch_sessions (
    solo_id          TEXT        PRIMARY KEY,
    meeting_id       TEXT        NOT NULL REFERENCES room_instances(instance_id),
    caller_id        TEXT        NOT NULL,
    framework        TEXT        NOT NULL,
    model            TEXT        NOT NULL,
    task_id          TEXT        NOT NULL REFERENCES tasks(task_id),
    state            TEXT        NOT NULL DEFAULT 'locked'
        CHECK (state IN ('locked','deducing','producing','released')),
    rounds_consumed  INTEGER     NOT NULL DEFAULT 0,
    rounds_budget    INTEGER     NOT NULL DEFAULT 20,
    candidates       JSONB,
    reasoning_trace  JSONB,
    started_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at      TIMESTAMPTZ,
    UNIQUE (meeting_id, caller_id, framework, model)
);

CREATE INDEX IF NOT EXISTS idx_solo_meeting ON solo_branch_sessions(meeting_id);
CREATE INDEX IF NOT EXISTS idx_solo_task    ON solo_branch_sessions(task_id);

-- ============================================
-- New table · lock_transfer_audit (transfer chain audit)
-- ============================================
CREATE TABLE IF NOT EXISTS lock_transfer_audit (
    transfer_id     TEXT        PRIMARY KEY,
    caller_id       TEXT        NOT NULL,
    framework       TEXT        NOT NULL,
    model           TEXT        NOT NULL,
    direction       TEXT        NOT NULL CHECK (direction IN ('to_solo','back_to_main')),
    from_instance   TEXT        NOT NULL,
    to_instance     TEXT        NOT NULL,
    solo_session_id TEXT        REFERENCES solo_branch_sessions(solo_id),
    transferred_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_lock_transfer_caller
    ON lock_transfer_audit(caller_id, framework, model, transferred_at);
