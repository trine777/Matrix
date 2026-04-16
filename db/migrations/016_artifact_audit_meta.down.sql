-- Rollback migration 016.
DROP INDEX IF EXISTS idx_artifacts_commit_sha;
ALTER TABLE artifacts DROP COLUMN IF EXISTS audit_meta;
