-- name: CreateRoomInstance :one
INSERT INTO room_instances (
    instance_id, room_definition_id, task_id, requester_id,
    revision, workflow_path, current_node, path_resolution,
    status, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    'created', now(), now()
) RETURNING *;

-- name: GetRoomInstance :one
SELECT * FROM room_instances WHERE instance_id = $1;

-- name: GetRoomInstanceByTaskRevision :one
SELECT * FROM room_instances
WHERE task_id = $1 AND revision = $2;

-- name: ListRoomInstancesByTask :many
SELECT * FROM room_instances
WHERE task_id = $1
ORDER BY revision ASC;

-- name: UpdateRoomInstanceStatus :one
UPDATE room_instances
SET status = $2, updated_at = now()
WHERE instance_id = $1
RETURNING *;

-- name: UpdateRoomInstanceNode :exec
UPDATE room_instances
SET current_node = $2,
    completed_nodes = $3,
    pending_nodes = $4,
    retry_count = $5,
    updated_at = now()
WHERE instance_id = $1;

-- name: SetRoomInstanceBlocked :exec
UPDATE room_instances
SET status = 'blocked',
    resumable = $2,
    blocked_reason = $3,
    blocked_at = now(),
    updated_at = now()
WHERE instance_id = $1;

-- name: ClearRoomInstanceBlocked :exec
UPDATE room_instances
SET status = 'running',
    resumable = false,
    blocked_reason = NULL,
    blocked_at = NULL,
    updated_at = now()
WHERE instance_id = $1;

-- name: SetRoomInstanceFailed :exec
UPDATE room_instances
SET status = 'failed',
    failure_reason = $2,
    updated_at = now()
WHERE instance_id = $1;

-- name: UpdateRoomInstanceRetryCount :exec
UPDATE room_instances
SET retry_count = $2,
    status = 'retrying',
    updated_at = now()
WHERE instance_id = $1;

-- name: UpdateRoomInstanceMemory :exec
UPDATE room_instances
SET task_local_memory = $2,
    room_local_cache = $3,
    updated_at = now()
WHERE instance_id = $1;

-- name: UpdateRoomInstanceGateStatus :exec
UPDATE room_instances
SET gate_status = $2, updated_at = now()
WHERE instance_id = $1;

-- name: ListCompletedInstancesByTask :many
SELECT * FROM room_instances
WHERE task_id = $1
  AND status = 'completed'
ORDER BY revision ASC;

-- name: ListBlockedInstances :many
SELECT * FROM room_instances
WHERE status = 'blocked'
  AND blocked_at < $1
ORDER BY blocked_at ASC;
