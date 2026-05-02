-- 030_users_auth_provider.up.sql
-- L1 product · track which auth provider a user last used.
--
-- Existing rows are password-registered (the only path before this), so
-- backfill 'password' as the default. Future rows from Google exchange
-- (POST /api/auth/google-exchange) will UPSERT with auth_provider='google'.
--
-- This is a hint, not a hard constraint — a user who originally registered
-- with email+password can still sign in via Google later as long as the
-- email matches; same user_id, the column just records the latest path.
--
-- Pure-additive: NULL existing rows are normalized to 'password' via the
-- DEFAULT clause + UPDATE. Idempotent: ADD COLUMN IF NOT EXISTS.

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS auth_provider TEXT NOT NULL DEFAULT 'password';

-- Backfill: any pre-existing row was password-only.
UPDATE users SET auth_provider = 'password'
WHERE auth_provider IS NULL OR auth_provider = '';
