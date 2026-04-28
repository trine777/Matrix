-- 023b_room_topics_resolutions.up.sql
-- Stoa W1 PR2 · ALTER room_instances + topics + resolutions for D35.
--
-- Spec:
--   docs/03-architecture-v2.3.md §3.1 ALTER 2/3/4
--   work/W01-migration-023.md PR 2
--
-- Highest blast radius of W1: largest tables (resolutions in particular),
-- but every ADD COLUMN is nullable or has a literal default — PG 16 fast
-- path, no rewrite, lock duration < 50ms on staging-sized tables.
--
-- Idempotent: every ADD COLUMN uses IF NOT EXISTS; CREATE INDEX uses
-- IF NOT EXISTS. Safe to re-run.

-- ============================================
-- ALTER 2. room_instances · D35 semantic layer columns
-- ============================================
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS meeting_form TEXT
    CHECK (meeting_form IS NULL OR meeting_form IN
        ('consensus_building','deliberation','review','debate',
         'brainstorm','retrospective','exploratory'));

ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS d35_state TEXT
    CHECK (d35_state IS NULL OR d35_state IN
        ('draft','seating','running','integrating','pending_decision',
         'solo_branched','aggregating','pending_final','restarted',
         'abandoning','extracting_experiences','abandoned',
         'resolved','terminated'));

ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS solo_branch_used
    BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS parent_meeting_id
    TEXT REFERENCES room_instances(instance_id);

ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS box_id
    TEXT REFERENCES boxes(box_id);

ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS time_box_soft  TIMESTAMPTZ;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS time_box_hard  TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_room_instances_d35_state
    ON room_instances(d35_state) WHERE d35_state IS NOT NULL;

-- ============================================
-- ALTER 3. topics · abandonment semantics
-- ============================================
ALTER TABLE topics ADD COLUMN IF NOT EXISTS abandonment_reason TEXT;
ALTER TABLE topics ADD COLUMN IF NOT EXISTS abandoned_at       TIMESTAMPTZ;

-- ============================================
-- ALTER 4. resolutions · D35 binding-decision columns + attestation hook
-- ============================================
ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS decided_by TEXT;

ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS decision_rationale TEXT
    CHECK (decision_rationale IS NULL OR LENGTH(decision_rationale) >= 20);

ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS agent_advisory_tally JSONB DEFAULT '{}';
ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS binding_scope        JSONB DEFAULT '[]';
ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS cross_area_ref       JSONB DEFAULT '{"enabled":false}';
ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS expires_at           TIMESTAMPTZ;

ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS d35_state TEXT DEFAULT 'active'
    CHECK (d35_state IN ('active','dormant','challenged','superseded','expired','deprecated'));

ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS d35_type TEXT DEFAULT 'normal'
    CHECK (d35_type IN ('normal','meta_unresolvable','challenge_outcome'));

ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS last_referenced_at TIMESTAMPTZ DEFAULT now();
ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS forged_in_divergent_mode BOOLEAN DEFAULT false;

-- D28 attestation chain: resolution archival flows through plugin
-- submit_artifact; artifact_id is back-filled afterward.
ALTER TABLE resolutions ADD COLUMN IF NOT EXISTS artifact_id
    TEXT REFERENCES artifacts(artifact_id);

CREATE INDEX IF NOT EXISTS idx_resolutions_d35_state
    ON resolutions(d35_state, last_referenced_at);

CREATE INDEX IF NOT EXISTS idx_resolutions_scope
    ON resolutions USING gin (binding_scope);
