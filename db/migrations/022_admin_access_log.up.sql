-- 022_admin_access_log.up.sql
-- D34 admin endpoint auth — audit log table.
--
-- Append-only record of every /api/admin/* request, regardless of auth outcome.
-- Captures D27 triple (caller_id × framework × model) so admin actions retain
-- attribution even with shared MATRIX_ADMIN_TOKEN.
--
-- Retention: 13 months (annual audit cycle); cleaned by periodic job:
--   DELETE FROM admin_access_log WHERE ts < now() - interval '13 months';
--
-- Idempotent: CREATE TABLE / INDEX use IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS admin_access_log (
    log_id      UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    ts          TIMESTAMPTZ  NOT NULL DEFAULT now(),
    caller_id   TEXT         NOT NULL,
    framework   TEXT         NOT NULL,
    model       TEXT         NOT NULL,
    method      TEXT         NOT NULL,
    path        TEXT         NOT NULL,
    auth_mode   TEXT         NOT NULL,                 -- 'warn' | 'enforce'
    auth_ok     BOOLEAN      NOT NULL,
    status_code INT,
    ua          TEXT,
    remote_addr INET,
    CONSTRAINT admin_access_log_auth_mode_chk
        CHECK (auth_mode IN ('warn','enforce'))
);

CREATE INDEX IF NOT EXISTS idx_admin_access_log_ts
    ON admin_access_log (ts DESC);

CREATE INDEX IF NOT EXISTS idx_admin_access_log_caller_ts
    ON admin_access_log (caller_id, ts DESC);

CREATE INDEX IF NOT EXISTS idx_admin_access_log_path_ts
    ON admin_access_log (path, ts DESC);

-- Partial index for forensic queries: "show me all unauthorized attempts".
CREATE INDEX IF NOT EXISTS idx_admin_access_log_unauthorized
    ON admin_access_log (ts DESC)
    WHERE auth_ok = false;
