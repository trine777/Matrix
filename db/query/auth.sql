-- === Auth Registry (§9) ===

-- name: CreateAuthEntry :one
INSERT INTO auth_registry (
    agent_id, room_definition_id, credential_hash, status, granted_at
) VALUES (
    $1, $2, $3, 'active', now()
) RETURNING *;

-- name: GetAuthEntry :one
SELECT * FROM auth_registry
WHERE agent_id = $1 AND room_definition_id = $2;

-- name: RevokeAuthEntry :exec
UPDATE auth_registry
SET status = 'revoked', revoked_at = now()
WHERE agent_id = $1 AND room_definition_id = $2;

-- name: CheckAgentAuth :one
SELECT * FROM auth_registry
WHERE agent_id = $1 AND room_definition_id = $2 AND status = 'active';

-- === Review ACL (§10) ===

-- name: CreateReviewACL :one
INSERT INTO review_acl (
    reviewer_id, room_definition_id, status, granted_at
) VALUES (
    $1, $2, 'active', now()
) RETURNING *;

-- name: CheckReviewerACL :one
SELECT * FROM review_acl
WHERE reviewer_id = $1 AND room_definition_id = $2 AND status = 'active';

-- name: RevokeReviewACL :exec
UPDATE review_acl
SET status = 'revoked'
WHERE reviewer_id = $1 AND room_definition_id = $2;

-- === Idempotency (§12) ===

-- name: GetIdempotencyRecord :one
SELECT * FROM idempotency_records WHERE key = $1;

-- name: CreateIdempotencyRecord :one
INSERT INTO idempotency_records (
    key, endpoint, body_hash, response, status_code, created_at
) VALUES (
    $1, $2, $3, $4, $5, now()
) RETURNING *;

-- name: DeleteExpiredIdempotencyRecords :exec
DELETE FROM idempotency_records
WHERE created_at < $1;
