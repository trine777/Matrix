-- 031_service_tokens.up.sql
-- L1 product · service-level tokens for trusted-proxy integrations.
--
-- Pattern: an external service (e.g. FYD) authenticates its own users
-- (Clerk / Auth0 / etc.), then calls Matrix on their behalf using:
--
--   Authorization: Bearer <svc_xxx>
--   X-On-Behalf-Of: <opaque user_id from FYD's namespace>
--
-- Matrix verifies the service token, validates the on-behalf-of value
-- against the service's pre-registered regex, and treats the resulting
-- caller_id as the effective identity for the request. Resource owner
-- checks (session.owner_id == caller_id, etc.) keep working unchanged —
-- they just see the FYD user_id instead of a Matrix user_id.
--
-- Why a regex per service: prevents one compromised service token from
-- impersonating users registered through a different service. FYD's
-- caller_pattern would be e.g. '^u01[0-9A-Z]{25}$' (its ulid format);
-- a different shell app would use a different pattern.

CREATE TABLE IF NOT EXISTS service_tokens (
    name             TEXT        PRIMARY KEY,
    token_hash       TEXT        NOT NULL UNIQUE,  -- sha256(raw)
    caller_pattern   TEXT        NOT NULL,         -- regex; X-On-Behalf-Of must match
    description      TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by       TEXT,                         -- admin who created it
    revoked_at       TIMESTAMPTZ                   -- soft-revoke; verify rejects when set
);

-- Verify path looks up by token_hash; the unique constraint already
-- backs that lookup. Revoked-token check is fast on the same row.
