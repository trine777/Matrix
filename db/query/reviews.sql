-- name: CreateReviewRecord :one
INSERT INTO review_records (
    review_id, task_id, instance_id, round, decision,
    reviewer_id, score, feedback, selected_artifact_id,
    created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, now()
) RETURNING *;

-- name: GetReviewRecord :one
SELECT * FROM review_records WHERE review_id = $1;

-- name: ListReviewsByTask :many
SELECT * FROM review_records
WHERE task_id = $1
ORDER BY round ASC;

-- name: GetLatestReview :one
SELECT * FROM review_records
WHERE task_id = $1
ORDER BY round DESC
LIMIT 1;
