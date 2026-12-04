DROP INDEX IF EXISTS idx_admin_access_log_trace;
ALTER TABLE admin_access_log DROP COLUMN IF EXISTS trace_id;
