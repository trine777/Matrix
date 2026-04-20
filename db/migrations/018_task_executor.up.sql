-- 018_task_executor.up.sql
-- P2.5 prereq: let task creators route tasks to specific agent runtimes
-- (claude-code / codex / gemini / human / any).
--
-- NULL executor = any agent can claim (backwards-compatible default).
-- executor_mode = 'required' blocks foreign agents at enter-room (412).
-- executor_mode = 'preferred' is advisory — foreign agents may claim after grace.

ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS executor      TEXT,
    ADD COLUMN IF NOT EXISTS executor_mode TEXT,
    -- Dispatch strategy (Gemma review #7): how the executor is reached.
    -- 'poll'   → a daemon polls /api/admin/tasks?executor=X and claims via enter-room
    -- 'invoke' → Matrix will push to an HTTP/MCP endpoint when task is accepted
    -- Unset == 'poll' for back-compat. Actual push logic lands in a later PR.
    ADD COLUMN IF NOT EXISTS dispatch      TEXT;

-- Partial index keeps lookups cheap (most tasks will have NULL executor early).
CREATE INDEX IF NOT EXISTS idx_tasks_executor
    ON tasks (executor, status)
    WHERE executor IS NOT NULL;
