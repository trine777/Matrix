-- === Room Evolution Queries ===

-- name: GetMaxWorkflowVersionByKey :one
SELECT COALESCE(MAX(version), 0)::int FROM workflow_templates WHERE workflow_key = $1;

-- name: GetMaxRoomVersionByKey :one
SELECT COALESCE(MAX(version), 0)::int FROM room_definitions WHERE room_key = $1;
