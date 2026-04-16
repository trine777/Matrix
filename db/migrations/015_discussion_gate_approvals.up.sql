CREATE TABLE IF NOT EXISTS discussion_gate_approvals (
    approval_id           TEXT        PRIMARY KEY,
    instance_id           TEXT        NOT NULL REFERENCES room_instances(instance_id),
    node_id               TEXT        NOT NULL,
    gate_id               TEXT        NOT NULL,
    artifact_id           TEXT        NOT NULL,
    discussion_session_id TEXT        NOT NULL,
    confirmed_count       INTEGER     NOT NULL,
    resolution_type       TEXT        NOT NULL DEFAULT 'consensus',
    status                TEXT        NOT NULL CHECK (status IN ('approved', 'rejected', 'superseded')),
    superseded            BOOLEAN     NOT NULL DEFAULT false,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_gate_approvals_active
    ON discussion_gate_approvals (instance_id, node_id, gate_id)
    WHERE superseded = false;
CREATE INDEX idx_gate_approvals_lookup
    ON discussion_gate_approvals (instance_id, node_id, gate_id, artifact_id, status)
    WHERE superseded = false;
