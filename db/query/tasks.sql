-- name: CreateTask :one
INSERT INTO tasks (
    task_id, task_type, requester_id, idempotency_key,
    intent_hint, input_payload, requested_room_key,
    executor, executor_mode, dispatch,
    status, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
    'created', now(), now()
) ON CONFLICT (idempotency_key) DO NOTHING
RETURNING *;

-- name: GetTask :one
SELECT * FROM tasks WHERE task_id = $1;

-- name: GetTaskByIdempotencyKey :one
SELECT * FROM tasks WHERE idempotency_key = $1;

-- name: GetTaskForUpdate :one
SELECT * FROM tasks WHERE task_id = $1 FOR UPDATE;

-- name: UpdateTaskStatus :one
UPDATE tasks
SET status = $2, updated_at = now()
WHERE task_id = $1
RETURNING *;

-- name: SetMatchedRoomDefinition :one
UPDATE tasks
SET matched_room_definition_id = $2, updated_at = now()
WHERE task_id = $1 AND matched_room_definition_id IS NULL
RETURNING *;

-- name: UpdateTaskReviewRef :exec
UPDATE tasks
SET current_review_ref = $2, updated_at = now()
WHERE task_id = $1;

-- name: UpdateTaskDerivedCaches :exec
UPDATE tasks
SET instance_refs = $2,
    current_revision = $3,
    score = $4,
    updated_at = now()
WHERE task_id = $1;

-- name: ListTasksByStatus :many
SELECT * FROM tasks
WHERE status = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: ListTasksByRequester :many
SELECT * FROM tasks
WHERE requester_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: ListTasks :many
SELECT * FROM tasks
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: ListTasksByExecutor :many
-- Worker poll: returns tasks pinned to this executor + open tasks (NULL
-- executor or 'any') that no specific agent has claimed. Optional status
-- filter — pass empty string to ignore.
SELECT * FROM tasks
WHERE (executor = $1 OR executor IS NULL OR executor = 'any')
  AND ($2::text = '' OR status = $2::task_status)
ORDER BY created_at ASC
LIMIT $3 OFFSET $4;
