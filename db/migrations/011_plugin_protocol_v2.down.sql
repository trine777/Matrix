DROP INDEX IF EXISTS idx_one_running_instance_per_task;
ALTER TABLE room_instances DROP COLUMN IF EXISTS block_reason;
