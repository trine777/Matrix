-- name: CreateArtifact :one
INSERT INTO artifacts (
    artifact_id, instance_id, node_id, artifact_type,
    artifact_revision, content, content_hash, created_by_agent_id,
    audit_meta, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, now()
) RETURNING *;

-- name: GetArtifact :one
SELECT * FROM artifacts WHERE artifact_id = $1;

-- name: ListArtifactsByInstanceNode :many
SELECT * FROM artifacts
WHERE instance_id = $1 AND node_id = $2
ORDER BY artifact_revision ASC;

-- name: GetLatestArtifact :one
SELECT * FROM artifacts
WHERE instance_id = $1 AND node_id = $2
ORDER BY artifact_revision DESC
LIMIT 1;

-- name: ListArtifactsByInstance :many
SELECT * FROM artifacts
WHERE instance_id = $1
ORDER BY node_id, artifact_revision ASC;
