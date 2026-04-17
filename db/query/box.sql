-- name: CreateBox :one
INSERT INTO boxes (box_id, box_key, version, owner_type, owner_id, storage_policy, status, created_at)
VALUES ($1, $2, $3, $4, $5, $6, 'active', now())
RETURNING *;

-- name: GetBox :one
SELECT * FROM boxes WHERE box_id = $1;

-- name: GetBoxByKey :one
SELECT * FROM boxes WHERE box_key = $1;

-- name: GetBoxByOwner :one
SELECT * FROM boxes WHERE owner_type = $1 AND owner_id = $2 AND status != 'archived' LIMIT 1;

-- name: SealBox :exec
UPDATE boxes SET status = 'sealed'
WHERE box_id = $1 AND status = 'active';

-- name: ArchiveBox :exec
UPDATE boxes SET status = 'archived'
WHERE box_id = $1 AND status IN ('active', 'sealed');

-- name: CreateBoxItem :one
INSERT INTO box_items (item_id, box_id, source_type, source_ref, format, content, content_hash, blob_ref, metadata, stored_by, stored_at, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now(), 'available')
RETURNING *;

-- name: ListBoxItems :many
SELECT * FROM box_items
WHERE box_id = $1 AND status != 'deleted'
ORDER BY stored_at DESC;

-- name: GetBoxItem :one
SELECT * FROM box_items WHERE item_id = $1;

-- name: CountBoxItems :one
SELECT COUNT(*) FROM box_items WHERE box_id = $1 AND status != 'deleted';

-- name: RecordBoxConsume :exec
INSERT INTO box_consumers (consume_id, item_id, consumer_type, consumer_id, consumed_at, purpose)
VALUES ($1, $2, $3, $4, now(), $5);

-- name: MarkItemConsumed :exec
UPDATE box_items SET status = 'consumed'
WHERE item_id = $1 AND status = 'available';
