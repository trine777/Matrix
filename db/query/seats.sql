-- name: CreateSeat :one
INSERT INTO seats (
    seat_id, instance_id, status, ttl, grace_period, created_at
) VALUES (
    $1, $2, 'idle', $3, $4, now()
) RETURNING *;

-- name: GetSeat :one
SELECT * FROM seats WHERE seat_id = $1;

-- name: GetSeatByInstance :many
SELECT * FROM seats
WHERE instance_id = $1
ORDER BY created_at ASC;

-- name: UpdateSeatStatus :one
UPDATE seats
SET status = $2
WHERE seat_id = $1
RETURNING *;

-- name: ReserveSeat :one
UPDATE seats
SET status = 'reserved',
    agent_id = $2,
    lease_generation = lease_generation + 1,
    last_heartbeat = now()
WHERE seat_id = $1 AND status IN ('idle', 'released')
RETURNING *;

-- name: OccupySeat :one
UPDATE seats
SET status = 'occupied',
    last_heartbeat = now()
WHERE seat_id = $1 AND agent_id = $2 AND status = 'reserved'
RETURNING *;

-- name: UpdateHeartbeat :one
UPDATE seats
SET last_heartbeat = now()
WHERE seat_id = $1
  AND agent_id = $2
  AND lease_generation = $3
  AND status = 'occupied'
RETURNING *;

-- name: TakeoverSeat :one
UPDATE seats
SET agent_id = $2,
    status = 'reserved',
    lease_generation = lease_generation + 1,
    last_heartbeat = now()
WHERE seat_id = $1 AND status IN ('occupied', 'heartbeat_lost')
RETURNING *;

-- name: ReleaseSeat :one
UPDATE seats
SET status = 'released',
    agent_id = NULL
WHERE seat_id = $1
RETURNING *;

-- name: ListStaleSeats :many
SELECT * FROM seats
WHERE status = 'occupied'
  AND last_heartbeat < $1
ORDER BY last_heartbeat ASC;

-- name: ListHeartbeatLostSeats :many
SELECT * FROM seats
WHERE status = 'heartbeat_lost'
  AND last_heartbeat < $1
ORDER BY last_heartbeat ASC;
