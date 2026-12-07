-- RSN-022: 跨系统追踪 id（matrix / box / wm 共用 X-Trace-ID）
ALTER TABLE admin_access_log ADD COLUMN IF NOT EXISTS trace_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_admin_access_log_trace ON admin_access_log(trace_id);
