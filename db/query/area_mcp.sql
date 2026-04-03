-- name: MountMCP :one
INSERT INTO area_mcps (area_id, mcp_key, mcp_type, endpoint, config, status, mounted_at)
VALUES ($1, $2, $3, $4, $5, 'active', now())
RETURNING *;

-- name: UnmountMCP :exec
DELETE FROM area_mcps WHERE area_id = $1 AND mcp_key = $2;

-- name: DisableMCP :exec
UPDATE area_mcps SET status = 'disabled' WHERE area_id = $1 AND mcp_key = $2;

-- name: EnableMCP :exec
UPDATE area_mcps SET status = 'active' WHERE area_id = $1 AND mcp_key = $2;

-- name: ListAreaMCPs :many
SELECT * FROM area_mcps WHERE area_id = $1 ORDER BY mounted_at;

-- name: ListActiveAreaMCPs :many
SELECT * FROM area_mcps WHERE area_id = $1 AND status = 'active' ORDER BY mounted_at;

-- name: GetAreaMCP :one
SELECT * FROM area_mcps WHERE area_id = $1 AND mcp_key = $2;
