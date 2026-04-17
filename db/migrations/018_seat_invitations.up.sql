-- Migration 018: D31 Seat Invitation Protocol.
-- Enables independent agents (Claude Code instances, Cursor, humans via web,
-- other LLM backends) to each take one seat in a discussion room, so persona
-- bias is not shared across the same runtime.
--
-- Chair creates an invite per seat. The plain token is returned only at
-- creation; the server stores SHA256(token). The invited agent redeems the
-- token atomically, receiving the persona spec (name, system_prompt,
-- model_hint, biases) which it uses to configure its own runtime.

CREATE TABLE IF NOT EXISTS seat_invitations (
    invite_id     TEXT PRIMARY KEY,
    session_id    TEXT NOT NULL REFERENCES room_instances(instance_id),
    seat_role     TEXT NOT NULL,
    persona       JSONB NOT NULL,
    created_by    TEXT NOT NULL,
    token_hash    TEXT NOT NULL UNIQUE,
    status        TEXT NOT NULL CHECK (status IN ('pending','redeemed','expired','revoked')),
    expires_at    TIMESTAMPTZ NOT NULL,
    redeemed_by   TEXT,
    redeemed_at   TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_seat_invitations_session
    ON seat_invitations (session_id, status);

CREATE INDEX IF NOT EXISTS idx_seat_invitations_pending_expiry
    ON seat_invitations (expires_at)
    WHERE status = 'pending';
