-- name: CreateTopic :one
INSERT INTO topics (topic_id, title, question, background, constraints, expected_output_type, evidence_refs, source_task_id, urgency, owner_id, confirmed, discussion_task_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, now())
RETURNING *;

-- name: GetTopic :one
SELECT * FROM topics WHERE topic_id = $1;

-- name: ConfirmTopic :exec
UPDATE topics SET confirmed = true, discussion_task_id = $2 WHERE topic_id = $1;

-- name: UpdateTopicFields :exec
UPDATE topics SET title = COALESCE(NULLIF(sqlc.arg(new_title)::text, ''), title),
                  question = COALESCE(NULLIF(sqlc.arg(new_question)::text, ''), question),
                  background = COALESCE(NULLIF(sqlc.arg(new_background)::text, ''), background),
                  expected_output_type = COALESCE(NULLIF(sqlc.arg(new_expected_output_type)::text, ''), expected_output_type)
WHERE topic_id = sqlc.arg(topic_id);

-- name: ListTopicsByOwner :many
SELECT * FROM topics WHERE owner_id = $1 ORDER BY created_at DESC;

-- name: ListUnconfirmedTopicsByOwner :many
SELECT * FROM topics WHERE owner_id = $1 AND confirmed = false ORDER BY created_at DESC;

-- name: CreateResolution :one
INSERT INTO resolutions (resolution_id, session_id, topic_id, resolution_type, rounds_used, revisions_used, human_reviewed, consensus_points, divergence_points, seat_confirmations, escalation_reason, escalation_source, risks, assumptions, action_items, evidence_chain, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, now())
RETURNING *;

-- name: GetResolutionBySession :one
SELECT * FROM resolutions WHERE session_id = $1;

-- name: SetHumanReviewed :exec
UPDATE resolutions SET human_reviewed = true WHERE resolution_id = $1;

-- name: FinalizeResolution :exec
UPDATE resolutions SET finalized_at = now() WHERE resolution_id = $1;

-- name: CreateAgentLineage :one
INSERT INTO agent_lineages (agent_id, capabilities, seat_qualifications, capacity, history_summary, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, now(), now())
RETURNING *;

-- name: GetAgentLineage :one
SELECT * FROM agent_lineages WHERE agent_id = $1;

-- name: CreateAgentRuntime :one
INSERT INTO agent_runtimes (runtime_id, agent_id, active_room, active_session, active_lease_id, status, created_at)
VALUES ($1, $2, $3, $4, $5, $6, now())
RETURNING *;

-- name: GetAgentRuntime :one
SELECT * FROM agent_runtimes WHERE runtime_id = $1;

-- name: CountActiveDiscussionRuntimes :one
SELECT COUNT(*) FROM agent_runtimes ar
JOIN room_instances ri ON ar.active_session = ri.instance_id
WHERE ar.agent_id = $1 AND ar.status = 'active' AND ri.session_type = 'discussion';

-- name: ReleaseAgentRuntime :exec
UPDATE agent_runtimes SET status = 'released', released_at = now(), active_lease_id = NULL, active_session = NULL, active_room = NULL
WHERE runtime_id = $1;

-- name: CreateSeatLease :one
INSERT INTO seat_leases (lease_id, runtime_id, session_id, seat_id, seat_role, seat_version, agent_id, seat_instance_index, powers, readiness_profile, granted_at, last_heartbeat, ttl, grace_period)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now(), now(), $11, $12)
RETURNING *;

-- name: GetSeatLease :one
SELECT * FROM seat_leases WHERE lease_id = $1;

-- name: GetActiveLeasesBySession :many
SELECT * FROM seat_leases WHERE session_id = $1 AND released_at IS NULL ORDER BY seat_role, seat_instance_index;

-- name: GetAllLeasesBySession :many
SELECT * FROM seat_leases WHERE session_id = $1 ORDER BY seat_role, seat_instance_index;

-- name: CountActiveLeasesByRole :one
SELECT COUNT(*) FROM seat_leases WHERE session_id = $1 AND seat_role = $2 AND released_at IS NULL;

-- name: ReleaseSeatLease :exec
UPDATE seat_leases SET released_at = now(), release_reason = $2 WHERE lease_id = $1;

-- name: UpdateLeaseHeartbeat :exec
UPDATE seat_leases SET last_heartbeat = now() WHERE lease_id = $1 AND released_at IS NULL;

-- name: UpdateLeasePowers :exec
UPDATE seat_leases SET powers = $2 WHERE lease_id = $1;

-- name: GetExpiredLeases :many
SELECT * FROM seat_leases
WHERE released_at IS NULL
  AND last_heartbeat < now() - (ttl + grace_period) * interval '1 second'
ORDER BY last_heartbeat;

-- name: ValidateActiveLease :one
SELECT lease_id FROM seat_leases
WHERE lease_id = $1 AND session_id = $2 AND released_at IS NULL;

-- name: CreateSpeechFromLease :one
INSERT INTO discussion_speeches (speech_id, session_id, lease_id, seat_role, phase, round, content, evidence_ref, created_at)
SELECT sqlc.arg(speech_id), sl.session_id, sl.lease_id, sl.seat_role,
       sqlc.arg(phase), sqlc.arg(round)::integer, sqlc.arg(content), sqlc.arg(evidence_ref),
       now()
FROM seat_leases sl
WHERE sl.lease_id = sqlc.arg(lease_id) AND sl.session_id = sqlc.arg(session_id) AND sl.released_at IS NULL
RETURNING *;

-- name: GetSpeechesBySession :many
SELECT * FROM discussion_speeches WHERE session_id = $1 ORDER BY created_at;

-- name: CreateConfirmationFromLease :one
INSERT INTO discussion_confirmations (confirmation_id, session_id, lease_id, seat_role, seat_id, seat_instance_index, revision, stance, reason, created_at)
SELECT sqlc.arg(confirmation_id), sl.session_id, sl.lease_id, sl.seat_role, sl.seat_id, sl.seat_instance_index,
       sqlc.arg(revision)::integer, sqlc.arg(stance), sqlc.arg(reason),
       now()
FROM seat_leases sl
WHERE sl.lease_id = sqlc.arg(lease_id) AND sl.session_id = sqlc.arg(session_id) AND sl.released_at IS NULL
RETURNING *;

-- name: GetConfirmationsBySessionRevision :many
SELECT * FROM discussion_confirmations WHERE session_id = $1 AND revision = $2 ORDER BY seat_role, seat_instance_index;

-- name: UpdateDiscussionInstancePhase :exec
UPDATE room_instances SET task_local_memory = jsonb_set(task_local_memory, '{current_phase}', to_jsonb(sqlc.arg(new_phase)::text))
WHERE instance_id = sqlc.arg(instance_id);

-- name: IncrementRoundCount :exec
UPDATE room_instances SET round_count = round_count + 1 WHERE instance_id = $1;

-- name: IncrementRevisionCount :exec
UPDATE room_instances SET revision_count = revision_count + 1 WHERE instance_id = $1;

-- name: UpdateExtendedRounds :exec
UPDATE room_instances SET extended_rounds = extended_rounds + sqlc.arg(amount)::integer WHERE instance_id = sqlc.arg(instance_id);

-- name: SetPausedFrom :exec
UPDATE room_instances SET paused_from = $2 WHERE instance_id = $1;

-- name: GetPausedFrom :one
SELECT paused_from FROM room_instances WHERE instance_id = $1;

-- name: ClearPausedFrom :exec
UPDATE room_instances SET paused_from = NULL WHERE instance_id = $1;

-- name: GetDiscussionInstance :one
SELECT ri.*, t.topic_id as disc_topic_id, t.title as topic_title, t.question as topic_question,
       t.expected_output_type as topic_expected_output_type, t.constraints as topic_constraints,
       t.evidence_refs as topic_evidence_refs, t.owner_id as topic_owner_id
FROM room_instances ri
LEFT JOIN topics t ON ri.topic_id = t.topic_id
WHERE ri.instance_id = $1;

-- name: CreateSeatInvitation :exec
INSERT INTO seat_invitations (
    invite_id, session_id, seat_role, persona, created_by,
    token_hash, status, expires_at
) VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7);

-- name: RedeemSeatInvitation :one
UPDATE seat_invitations
   SET status = 'redeemed', redeemed_by = $2, redeemed_at = now()
 WHERE token_hash = $1
   AND status = 'pending'
   AND expires_at > now()
RETURNING *;

-- name: GetSeatInvitation :one
SELECT * FROM seat_invitations WHERE invite_id = $1;

-- name: RevokeSeatInvitation :exec
UPDATE seat_invitations
   SET status = 'revoked'
 WHERE invite_id = $1 AND status = 'pending';

-- name: ListSeatInvitationsBySession :many
SELECT * FROM seat_invitations
 WHERE session_id = $1
 ORDER BY created_at DESC;

-- name: GetSessionChairAgentID :one
SELECT agent_id FROM seat_leases
 WHERE session_id = $1 AND seat_role = 'chair' AND released_at IS NULL
 LIMIT 1;

-- name: GetTopicOwnerBySession :one
SELECT t.owner_id
FROM room_instances ri
JOIN topics t ON t.discussion_task_id = ri.task_id
WHERE ri.instance_id = $1;
