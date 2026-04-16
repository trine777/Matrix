-- D21: Plugin Protocol v2 — 服务端协议加固
-- 1. Prevent multiple running instances per task (Codex H-1: eliminates TOCTOU race)
CREATE UNIQUE INDEX IF NOT EXISTS idx_one_running_instance_per_task
  ON room_instances (task_id)
  WHERE status = 'running';

-- 2. Add block_reason to room_instances for explicit needs_input / context_unavailable (G4)
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS block_reason TEXT;
