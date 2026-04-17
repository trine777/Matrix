-- name: CreateArea :one
INSERT INTO areas (area_id, area_key, owner_id, created_at)
VALUES ($1, $2, $3, now())
RETURNING *;

-- name: GetArea :one
SELECT * FROM areas WHERE area_id = $1;

-- name: RegisterAreaRoom :exec
INSERT INTO area_rooms (area_id, room_definition_id, room_key, accept_inbound_flows, registered_at)
VALUES ($1, $2, $3, false, now());

-- name: DeregisterAreaRoom :exec
DELETE FROM area_rooms
WHERE area_id = $1 AND room_definition_id = $2;

-- name: DisableFlowsByRoomKey :execrows
UPDATE area_flows SET enabled = false
WHERE area_id = $1
  AND (source_room_key = $2 OR target_room_key = $2)
  AND enabled = true;

-- name: GetAreaRooms :many
SELECT * FROM area_rooms WHERE area_id = $1 ORDER BY registered_at;

-- name: GetAreaRoomByKey :one
SELECT * FROM area_rooms WHERE area_id = $1 AND room_key = $2;

-- name: GetAreaRoomByDefID :many
SELECT * FROM area_rooms WHERE room_definition_id = $1;

-- name: GetAreaRoomByAreaAndDef :one
SELECT * FROM area_rooms WHERE area_id = $1 AND room_definition_id = $2;

-- name: SetRoomInbound :exec
UPDATE area_rooms SET accept_inbound_flows = $3
WHERE area_id = $1 AND room_definition_id = $2;

-- name: CreateAreaFlow :one
INSERT INTO area_flows (flow_id, area_id, source_room_key, source_output_type, source_schema_filter, target_type, target_room_key, target_task_type, target_box_id, enabled, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true, now())
RETURNING *;

-- name: FindDisabledFlow :one
SELECT * FROM area_flows
WHERE area_id = $1
  AND source_room_key = $2
  AND source_output_type = $3
  AND COALESCE(source_schema_filter, '{}'::jsonb) = COALESCE($4::jsonb, '{}'::jsonb)
  AND target_room_key = $5
  AND target_task_type = $6
  AND enabled = false
LIMIT 1;

-- name: FindDisabledBoxFlow :one
SELECT * FROM area_flows
WHERE area_id = $1
  AND source_room_key = $2
  AND source_output_type = $3
  AND COALESCE(source_schema_filter, '{}'::jsonb) = COALESCE($4::jsonb, '{}'::jsonb)
  AND target_type = 'box'
  AND target_box_id = $5
  AND enabled = false
LIMIT 1;

-- name: ReviveFlow :one
UPDATE area_flows SET enabled = true
WHERE flow_id = $1 AND enabled = false
RETURNING *;

-- name: ListAreaFlows :many
SELECT * FROM area_flows WHERE area_id = $1 ORDER BY created_at;

-- name: ListEnabledFlowsBySource :many
SELECT * FROM area_flows
WHERE area_id = $1 AND source_room_key = $2 AND source_output_type = $3 AND enabled = true;

-- name: GetAreaFlow :one
SELECT * FROM area_flows WHERE flow_id = $1;

-- name: CreateAreaFlowEvent :one
INSERT INTO area_flow_events (event_id, area_id, flow_id, source_artifact_id, target_task_id, event_type, payload, created_at)
VALUES ($1, $2, $3, $4, $5, 'flow_triggered', $6, now())
RETURNING *;

