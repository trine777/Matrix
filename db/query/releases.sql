-- === Releases ===

-- name: CreateRelease :one
INSERT INTO releases (
    release_id, target_env, bundle_id, bundle_key, bundle_version,
    status, lifecycle_action, publish_profile,
    supersedes_release_id, rollback_of_release_id,
    created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now(), now()
) RETURNING *;

-- name: GetRelease :one
SELECT * FROM releases WHERE release_id = $1;

-- name: UpdateReleaseStatus :one
UPDATE releases
SET status = @status, updated_at = now(),
    activated_at = CASE WHEN @status::release_status = 'active'::release_status THEN now() ELSE activated_at END,
    failure_reason = @failure_reason
WHERE release_id = @release_id
RETURNING *;

-- name: GetActiveRelease :one
SELECT * FROM releases
WHERE target_env = $1 AND bundle_key = $2 AND status = 'active'
ORDER BY activated_at DESC
LIMIT 1;

-- name: ListReleasesByBundleKey :many
SELECT * FROM releases
WHERE bundle_key = $1
ORDER BY created_at DESC;

-- name: ListReleasesByEnv :many
SELECT * FROM releases
WHERE target_env = $1
ORDER BY created_at DESC;

-- === Publish Results ===

-- name: CreatePublishResult :one
INSERT INTO publish_results (
    publish_result_id, release_id, asset_type, asset_id, asset_key,
    asset_version, action, result, message, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, now()
) RETURNING *;

-- name: ListPublishResultsByRelease :many
SELECT * FROM publish_results
WHERE release_id = $1
ORDER BY created_at;
