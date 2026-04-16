-- 014_fix_confirmation_unique.down.sql
ALTER TABLE discussion_confirmations
    DROP CONSTRAINT IF EXISTS discussion_confirmations_session_seat_instance_revision_key;

ALTER TABLE discussion_confirmations
    ADD CONSTRAINT discussion_confirmations_session_id_seat_id_revision_key
    UNIQUE (session_id, seat_id, revision);
