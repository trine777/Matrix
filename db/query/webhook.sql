-- === Webhook events (P1.2) ===

-- name: InsertWebhookEvent :one
INSERT INTO webhook_events (
    event_id, source, event_type, delivery_id, commit_sha,
    action, conclusion, target_url, payload, received_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, now()
)
ON CONFLICT (source, delivery_id) WHERE delivery_id IS NOT NULL DO NOTHING
RETURNING *;

-- name: GetWebhookEvent :one
SELECT * FROM webhook_events WHERE event_id = $1;

-- name: ListWebhookEventsByCommitSHA :many
SELECT * FROM webhook_events
WHERE commit_sha = $1
ORDER BY received_at DESC
LIMIT 50;

-- name: ListWebhookEventsByTaskID :many
SELECT DISTINCT w.*
FROM webhook_events w
JOIN artifacts a ON w.commit_sha = a.audit_meta ->> 'commit_sha'
JOIN room_instances i ON a.instance_id = i.instance_id
WHERE i.task_id = $1
ORDER BY w.received_at DESC
LIMIT 50;
