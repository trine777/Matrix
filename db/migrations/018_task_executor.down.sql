-- 018_task_executor.down.sql
DROP INDEX IF EXISTS idx_tasks_executor;
ALTER TABLE tasks DROP COLUMN IF EXISTS dispatch;
ALTER TABLE tasks DROP COLUMN IF EXISTS executor_mode;
ALTER TABLE tasks DROP COLUMN IF EXISTS executor;
