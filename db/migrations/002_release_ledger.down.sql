-- 002_release_ledger.down.sql
DROP TABLE IF EXISTS publish_results;
DROP TABLE IF EXISTS releases;
DROP TYPE IF EXISTS publish_outcome;
DROP TYPE IF EXISTS publish_action;
DROP TYPE IF EXISTS lifecycle_action;
DROP TYPE IF EXISTS release_status;
