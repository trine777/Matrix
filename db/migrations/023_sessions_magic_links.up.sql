-- 023_sessions_magic_links.up.sql
-- D36 · Shared auth: DB-backed sessions + Magic Link tokens.
--
-- Background: migration 008 already created users + password_hash + JWT auth.
-- D36 adds (a) revocable DB-backed sessions, (b) one-time magic link tokens,
-- so Discussion Room L1 + FYD W2 can share a single account flow without
-- forcing every user through password registration.
--
-- Pure-additive: existing /api/auth/{register,login} (password+JWT) continue
-- to work; new /api/auth/magic-link-* endpoints add a parallel cookie-based
-- session path. The two paths converge on the same `users` row identified
-- by email.
--
-- Idempotent: CREATE TABLE / INDEX use IF NOT EXISTS.

-- 1. DB-backed sessions (cookie value = session_id).
--    Replaces JWT for new login paths so logout can revoke server-side.
CREATE TABLE IF NOT EXISTS sessions (
    session_id   TEXT         PRIMARY KEY,           -- 256-bit random, hex
    user_id      TEXT         NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ  NOT NULL,
    revoked_at   TIMESTAMPTZ,                        -- non-NULL = logged out
    user_agent   TEXT,
    ip_addr      INET
);

CREATE INDEX IF NOT EXISTS idx_sessions_user
    ON sessions (user_id);

CREATE INDEX IF NOT EXISTS idx_sessions_active
    ON sessions (expires_at)
    WHERE revoked_at IS NULL;

-- 2. Magic link tokens (one-time, short-lived).
--    Stored as hash; raw value only appears in the email link.
CREATE TABLE IF NOT EXISTS magic_link_tokens (
    token_hash   TEXT         PRIMARY KEY,           -- HashToken(raw)
    email        TEXT         NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ  NOT NULL,
    used_at      TIMESTAMPTZ,                        -- single-use guard
    ip_addr      INET
);

CREATE INDEX IF NOT EXISTS idx_magic_link_email
    ON magic_link_tokens (email, created_at DESC);

-- Partial index for sweeping expired/used tokens.
CREATE INDEX IF NOT EXISTS idx_magic_link_alive
    ON magic_link_tokens (expires_at)
    WHERE used_at IS NULL;

-- 3. Discussion room L1 readiness columns (forward-compat for D37 tenant).
--    Discussion sessions live in room_instances with session_type='discussion';
--    visibility is set per-topic so all instances of the same topic share it
--    (rare to want different visibility within one topic's lifecycle).
ALTER TABLE topics
    ADD COLUMN IF NOT EXISTS created_by_user_id TEXT REFERENCES users(user_id);

ALTER TABLE topics
    ADD COLUMN IF NOT EXISTS visibility TEXT NOT NULL DEFAULT 'public';

DO $$ BEGIN
    ALTER TABLE topics ADD CONSTRAINT topics_visibility_chk
        CHECK (visibility IN ('public', 'private'));
EXCEPTION
    WHEN duplicate_object THEN NULL;
END $$;

CREATE INDEX IF NOT EXISTS idx_topics_creator
    ON topics (created_by_user_id, created_at DESC)
    WHERE created_by_user_id IS NOT NULL;
