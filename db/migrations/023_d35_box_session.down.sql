-- 023a_box_session.down.sql
-- Dev-only rollback. Production never runs .down.sql; forward-fix only.
--
-- Pre-condition: caller must have removed any rows where owner_type='session'
-- (see test_023a_box_session.sh). The constraint restoration below will fail
-- with a check_violation if such rows exist, which is the intended safety
-- net.

ALTER TABLE boxes
    DROP CONSTRAINT IF EXISTS boxes_owner_type_check;

ALTER TABLE boxes
    ADD CONSTRAINT boxes_owner_type_check
        CHECK (owner_type IN ('room', 'area', 'standalone'));
