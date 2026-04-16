-- Migration 016: D29 Phase 1 — artifact audit metadata.
-- Adds structured audit trail fields to artifacts: commit_sha, branch_name,
-- new_functions/new_apis claims, changed_files, codex_reviews history.
--
-- This is a declarative audit record. The server validates format only —
-- substantive verification (does the function actually exist?) happens in
-- CI / code review stages. Value: immutable audit trail + input for reviewers.

ALTER TABLE artifacts
    ADD COLUMN IF NOT EXISTS audit_meta JSONB NOT NULL DEFAULT '{}'::jsonb;

-- Index on commit_sha for future "find artifacts by commit" queries.
CREATE INDEX IF NOT EXISTS idx_artifacts_commit_sha
    ON artifacts ((audit_meta->>'commit_sha'))
    WHERE audit_meta ? 'commit_sha';
