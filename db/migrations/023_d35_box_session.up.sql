-- 023a_box_session.up.sql
-- Stoa W1 PR1 · extend boxes.owner_type to allow 'session'.
--
-- Spec:
--   docs/03-architecture-v2.3.md §3.1 ALTER 1
--   work/W01-migration-023.md PR 1
--
-- Rationale: D35 archives every binding decision into a Box owned by the
-- meeting session (owner_type='session', owner_id=room_instance_id), so the
-- decision artifact can be queried, bound, and inherited (the four effects
-- of a binding decision per PRD constraint 1).
--
-- Risk: low. Single CHECK constraint swap, no row scan needed: PG only
-- validates the new predicate against existing rows, all of which already
-- match the broader set. Lock duration measured in ms.
--
-- Idempotent: DROP CONSTRAINT IF EXISTS is no-op when the constraint has
-- already been replaced; the subsequent ADD installs the (same) extended
-- predicate. Safe to re-run.

ALTER TABLE boxes
    DROP CONSTRAINT IF EXISTS boxes_owner_type_check;

ALTER TABLE boxes
    ADD CONSTRAINT boxes_owner_type_check
        CHECK (owner_type IN ('room', 'area', 'standalone', 'session'));
