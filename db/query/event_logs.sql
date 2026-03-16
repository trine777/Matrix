-- name: CreateEventLog :one
INSERT INTO execution_event_logs (
    event_id, instance_id, task_id, node_id,
    event_type, entity, from_state, to_state,
    transition_id, emitted_by, payload, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now()
) RETURNING *;

-- name: ListEventLogsByInstance :many
SELECT * FROM execution_event_logs
WHERE instance_id = $1
ORDER BY created_at ASC;

-- name: ListEventLogsByTask :many
SELECT * FROM execution_event_logs
WHERE task_id = $1
ORDER BY created_at ASC;

-- name: ListEventLogsByTransition :many
SELECT * FROM execution_event_logs
WHERE transition_id = $1
ORDER BY created_at ASC;
