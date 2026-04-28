-- 023d_flywheel_alignment.up.sql
-- Stoa W1 PR4 · 7 new tables (flywheel + alignment).
--
-- Spec:
--   docs/03-architecture-v2.3.md §3.1 (新表 1/2/5/6/7/8/9)
--   work/W01-migration-023.md PR 4
--
-- Pure additive (no ALTER, no FK back into existing tables besides the
-- references already permitted by 023b). All tables use CREATE TABLE
-- IF NOT EXISTS. Safe to re-run.

-- ============================================
-- 1. resolution_supersede_chain (decision lineage)
-- ============================================
CREATE TABLE IF NOT EXISTS resolution_supersede_chain (
    chain_id            TEXT        PRIMARY KEY,
    parent_id           TEXT        NOT NULL REFERENCES resolutions(resolution_id),
    child_id            TEXT        NOT NULL REFERENCES resolutions(resolution_id),
    relation            TEXT        NOT NULL CHECK (relation IN
        ('supersedes','partial_supersedes','builds_on')),
    reason              TEXT,
    forged_via_session  TEXT        REFERENCES room_instances(instance_id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (parent_id, child_id, relation)
);

-- ============================================
-- 2. resolution_usage_stats (flywheel #2 #4 #5 reverse-trigger telemetry)
-- ============================================
CREATE TABLE IF NOT EXISTS resolution_usage_stats (
    resolution_id           TEXT        PRIMARY KEY REFERENCES resolutions(resolution_id),
    enforced_count          INTEGER     NOT NULL DEFAULT 0,
    referenced_count        INTEGER     NOT NULL DEFAULT 0,
    bypassed_count          INTEGER     NOT NULL DEFAULT 0,
    escalated_count         INTEGER     NOT NULL DEFAULT 0,
    cited_in_meeting_count  INTEGER     NOT NULL DEFAULT 0,
    last_updated            TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============================================
-- 3. experience_records (per-role lessons; body lives in Astrolabe)
-- ============================================
CREATE TABLE IF NOT EXISTS experience_records (
    experience_id       TEXT        PRIMARY KEY,
    role                TEXT        NOT NULL,
    caller_id           TEXT        NOT NULL,
    framework           TEXT        NOT NULL,
    model               TEXT        NOT NULL,
    source_meeting      TEXT        NOT NULL REFERENCES room_instances(instance_id),
    source_topic        TEXT        NOT NULL,
    abandonment_reason  TEXT,
    lesson_summary      TEXT        NOT NULL,
    astrolabe_doc_id    TEXT        NOT NULL,
    cross_role_visible  BOOLEAN     NOT NULL DEFAULT false,
    injection_priority  TEXT        NOT NULL DEFAULT 'warm'
        CHECK (injection_priority IN ('cold','warm','hot')),
    state               TEXT        NOT NULL DEFAULT 'active'
        CHECK (state IN ('active','dormant','challenged','superseded','expired','deprecated')),
    reference_count     INTEGER     NOT NULL DEFAULT 0,
    bypass_count        INTEGER     NOT NULL DEFAULT 0,
    cited_count         INTEGER     NOT NULL DEFAULT 0,
    last_referenced_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    effect_feedback     JSONB       DEFAULT '{"verdict":"pending"}',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_exp_role_state
    ON experience_records(role, state);
CREATE INDEX IF NOT EXISTS idx_exp_cross_role
    ON experience_records(cross_role_visible) WHERE cross_role_visible = true;

-- ============================================
-- 4. experience_builds_on (#6 nested inheritance)
-- ============================================
CREATE TABLE IF NOT EXISTS experience_builds_on (
    parent_exp_id  TEXT        NOT NULL REFERENCES experience_records(experience_id),
    child_exp_id   TEXT        NOT NULL REFERENCES experience_records(experience_id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (parent_exp_id, child_exp_id)
);

-- ============================================
-- 5. evidence_slots (common-table evidence channel)
-- ============================================
CREATE TABLE IF NOT EXISTS evidence_slots (
    evidence_id       TEXT        PRIMARY KEY,
    meeting_id        TEXT        NOT NULL REFERENCES room_instances(instance_id),
    type              TEXT        NOT NULL CHECK (type IN
        ('benchmark','email','data','code','link','incident','decision_ref','external_doc')),
    source_ref        JSONB       NOT NULL,
    content_hash      TEXT        NOT NULL,
    content_preview   TEXT,
    blob_ref          TEXT,
    submitter         TEXT        NOT NULL,
    submitted_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    referenced_count  INTEGER     NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_evidence_meeting
    ON evidence_slots(meeting_id);

-- ============================================
-- 6. alignment_gate_violations (PR-PP-09 audit)
-- ============================================
CREATE TABLE IF NOT EXISTS alignment_gate_violations (
    violation_id      TEXT        PRIMARY KEY,
    trigger_point     TEXT        NOT NULL,
    violation_type    TEXT        NOT NULL CHECK (violation_type IN
        ('rationale_missing','evidence_missing','cross_area_unsigned',
         'cross_role_unsigned','abandon_without_extraction')),
    offending_id      TEXT        NOT NULL,
    offending_field   TEXT,
    requested_by      TEXT        NOT NULL,
    blocked           BOOLEAN     NOT NULL,
    bypass_used       BOOLEAN     NOT NULL DEFAULT false,
    bypass_reason     TEXT,
    occurred_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_gate_violations_time
    ON alignment_gate_violations(occurred_at);
CREATE INDEX IF NOT EXISTS idx_gate_violations_type
    ON alignment_gate_violations(violation_type);

-- ============================================
-- 7. cross_signoffs (cross_area + cross_role)
-- ============================================
CREATE TABLE IF NOT EXISTS cross_signoffs (
    signoff_id    TEXT        PRIMARY KEY,
    target_type   TEXT        NOT NULL CHECK (target_type IN ('decision','experience')),
    target_id     TEXT        NOT NULL,
    signoff_type  TEXT        NOT NULL CHECK (signoff_type IN ('cross_area','cross_role')),
    signed_by     TEXT        NOT NULL,
    rationale     TEXT,
    signed_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_signoffs_target
    ON cross_signoffs(target_type, target_id);
