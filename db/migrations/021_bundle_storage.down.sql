-- 021_bundle_storage.down.sql
-- Reverse P1.0. Order: drop FK columns first, then dependent table, then base table.

ALTER TABLE room_definitions DROP COLUMN IF EXISTS compile_id;
ALTER TABLE room_definitions DROP COLUMN IF EXISTS bundle_sha;

DROP TABLE IF EXISTS compile_runs;
DROP TABLE IF EXISTS bundle_blobs;
