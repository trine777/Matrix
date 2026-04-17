-- 014_fix_confirmation_unique.up.sql
-- Fix: UNIQUE(session_id, seat_id, revision) blocks multiple experts from voting.
-- Same seat_id (seat-expert-001) can have instances 0/1/2, each should vote independently.
--
-- Idempotent: safe to re-run. Uses DO block + pg_constraint check since
-- ADD CONSTRAINT does not support IF NOT EXISTS.

ALTER TABLE discussion_confirmations
    DROP CONSTRAINT IF EXISTS discussion_confirmations_session_id_seat_id_revision_key;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'discussion_confirmations_session_seat_instance_revision_key'
    ) THEN
        ALTER TABLE discussion_confirmations
            ADD CONSTRAINT discussion_confirmations_session_seat_instance_revision_key
            UNIQUE (session_id, seat_id, seat_instance_index, revision);
    END IF;
END $$;
