-- === SkillSpec ===

-- name: CreateSkillSpec :one
INSERT INTO skill_specs (
    skill_spec_id, skill_key, version, status, supersedes_id,
    name, skeleton, expression, constraints, registered_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, now()
) RETURNING *;

-- name: GetSkillSpec :one
SELECT * FROM skill_specs WHERE skill_spec_id = $1;

-- name: GetStableSkillByKey :one
SELECT * FROM skill_specs
WHERE skill_key = $1 AND status = 'stable'
ORDER BY version DESC
LIMIT 1;

-- name: UpdateSkillSpecStatus :exec
UPDATE skill_specs
SET status = @status::asset_status,
    archived_at = CASE WHEN @status::asset_status = 'archived' THEN now() ELSE archived_at END
WHERE skill_spec_id = @skill_spec_id;

-- === CellSpec ===

-- name: CreateCellSpec :one
INSERT INTO cell_specs (
    cell_spec_id, cell_key, version, status, supersedes_id,
    goal, input_schema, output_schema, skill_refs,
    plan, retry_policy, exit_conditions, quality_checks, fallback_policy,
    registered_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, now()
) RETURNING *;

-- name: GetCellSpec :one
SELECT * FROM cell_specs WHERE cell_spec_id = $1;

-- name: GetStableCellByKey :one
SELECT * FROM cell_specs
WHERE cell_key = $1 AND status = 'stable'
ORDER BY version DESC
LIMIT 1;

-- name: UpdateCellSpecStatus :exec
UPDATE cell_specs
SET status = @status::asset_status,
    archived_at = CASE WHEN @status::asset_status = 'archived' THEN now() ELSE archived_at END
WHERE cell_spec_id = @cell_spec_id;

-- === NodeTemplate ===

-- name: CreateNodeTemplate :one
INSERT INTO node_templates (
    node_template_id, node_key, version, status, supersedes_id,
    name, node_type, main_cell_id, fallback_cell_id,
    output_required_fields, registered_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now()
) RETURNING *;

-- name: GetNodeTemplate :one
SELECT * FROM node_templates WHERE node_template_id = $1;

-- name: GetStableNodeByKey :one
SELECT * FROM node_templates
WHERE node_key = $1 AND status = 'stable'
ORDER BY version DESC
LIMIT 1;

-- name: UpdateNodeTemplateStatus :exec
UPDATE node_templates
SET status = @status::asset_status,
    archived_at = CASE WHEN @status::asset_status = 'archived' THEN now() ELSE archived_at END
WHERE node_template_id = @node_template_id;

-- === WorkflowTemplate ===

-- name: CreateWorkflowTemplate :one
INSERT INTO workflow_templates (
    workflow_template_id, workflow_key, version, status, supersedes_id,
    name, steps, registered_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, now()
) RETURNING *;

-- name: GetWorkflowTemplate :one
SELECT * FROM workflow_templates WHERE workflow_template_id = $1;

-- name: GetStableWorkflowByKey :one
SELECT * FROM workflow_templates
WHERE workflow_key = $1 AND status = 'stable'
ORDER BY version DESC
LIMIT 1;

-- name: UpdateWorkflowTemplateStatus :exec
UPDATE workflow_templates
SET status = @status::asset_status,
    archived_at = CASE WHEN @status::asset_status = 'archived' THEN now() ELSE archived_at END
WHERE workflow_template_id = @workflow_template_id;

-- === Petal ===

-- name: CreatePetal :one
INSERT INTO petals (
    petal_id, petal_key, version, status, supersedes_id,
    name, cell_refs, registered_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, now()
) RETURNING *;

-- name: GetPetal :one
SELECT * FROM petals WHERE petal_id = $1;

-- name: UpdatePetalStatus :exec
UPDATE petals
SET status = @status::asset_status,
    archived_at = CASE WHEN @status::asset_status = 'archived' THEN now() ELSE archived_at END
WHERE petal_id = @petal_id;

-- === RoomDefinition ===

-- name: CreateRoomDefinition :one
INSERT INTO room_definitions (
    room_definition_id, room_key, version, status, supersedes_id,
    accepted_task_types, input_schema, workflow_paths,
    capability_bindings, memory_slots, quality_gates, output_schema,
    seat_policy, instance_policy, review_policy,
    dispatch_rules, xingji_specs, owner_id, registered_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, now()
) RETURNING *;

-- name: GetRoomDefinition :one
SELECT * FROM room_definitions WHERE room_definition_id = $1;

-- name: GetStableRoomByKey :one
SELECT * FROM room_definitions
WHERE room_key = $1 AND status = 'stable'
ORDER BY version DESC
LIMIT 1;

-- name: UpdateRoomDefinitionStatus :exec
UPDATE room_definitions
SET status = @status::asset_status,
    archived_at = CASE WHEN @status::asset_status = 'archived' THEN now() ELSE archived_at END
WHERE room_definition_id = @room_definition_id;

-- name: ListRoomDefinitionsByKey :many
SELECT * FROM room_definitions
WHERE room_key = $1
ORDER BY version DESC;

-- name: ListRoomDefinitions :many
SELECT room_definition_id, room_key, version, status, accepted_task_types, registered_at
FROM room_definitions
ORDER BY registered_at DESC
LIMIT $1 OFFSET $2;
