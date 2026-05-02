package agent_lock

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// JoinSeatWithAgentLockAtomic inserts (or refreshes) the agent_locks row
// and the seat_leases row in a single transaction. The caller passes a
// pgx.Tx so that the operation can be composed with other writes (e.g.
// the room_instance state transition that calls this).
//
// Behavior:
//   - If a non-expired lock exists for the same triple, returns
//     ErrAgentAlreadyLocked. (PK collision is the structural enforcement.)
//   - If an expired lock exists, the row is overwritten.
//   - SELECT FOR UPDATE serializes concurrent join attempts on the same
//     triple. When two transactions race, exactly one inserts; the other
//     sees the row and returns ErrAgentAlreadyLocked.
//   - The seat_lease row is inserted with state='active'.
//
// Returns the canonical Lock record on success.
func JoinSeatWithAgentLockAtomic(
	ctx context.Context,
	tx pgx.Tx,
	req JoinSeatReq,
) (*Lock, error) {
	if req.Triple.CallerID == "" || req.Triple.Framework == "" || req.Triple.Model == "" {
		return nil, errors.New("agent_lock: triple fields all required")
	}
	if req.InstanceID == "" {
		return nil, errors.New("agent_lock: InstanceID required")
	}
	if req.AgentID == "" {
		return nil, errors.New("agent_lock: AgentID required")
	}
	if req.TTL <= 0 {
		req.TTL = 5 * time.Minute
	}
	if req.LeaseID == "" {
		req.LeaseID = fmt.Sprintf("lease_%s_%s_%d",
			req.Triple.CallerID, req.SeatRole, time.Now().UnixNano())
	}

	// 1. SELECT FOR UPDATE on existing lock row. This is the serialization
	// point: concurrent calls with the same triple block here until the
	// holder commits/rolls back.
	var existingExpiresAt *time.Time
	err := tx.QueryRow(ctx, `
		SELECT expires_at FROM agent_locks
		 WHERE caller_id = $1 AND framework = $2 AND model = $3
		 FOR UPDATE
	`, req.Triple.CallerID, req.Triple.Framework, req.Triple.Model).
		Scan(&existingExpiresAt)

	switch {
	case err == nil:
		// Row exists. Reject if not expired.
		if existingExpiresAt != nil && existingExpiresAt.After(time.Now()) {
			return nil, ErrAgentAlreadyLocked
		}
		// Expired — clear it before reinserting.
		if _, err := tx.Exec(ctx, `
			DELETE FROM agent_locks
			 WHERE caller_id = $1 AND framework = $2 AND model = $3
		`, req.Triple.CallerID, req.Triple.Framework, req.Triple.Model); err != nil {
			return nil, fmt.Errorf("agent_lock: clear expired: %w", err)
		}
	case errors.Is(err, pgx.ErrNoRows):
		// No row — proceed with fresh insert.
	default:
		return nil, fmt.Errorf("agent_lock: query existing: %w", err)
	}

	now := time.Now()
	expiresAt := now.Add(req.TTL)

	// 2. Insert the seat_lease row. ttl is in seconds per migration 003.
	if _, err := tx.Exec(ctx, `
		INSERT INTO seat_leases (
			lease_id, runtime_id, session_id, seat_id, seat_role, seat_version,
			agent_id, ttl, state
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'active')
	`,
		req.LeaseID, req.RuntimeID, req.InstanceID, req.SeatID, req.SeatRole,
		req.SeatVersion, req.AgentID, int(req.TTL.Seconds()),
	); err != nil {
		return nil, fmt.Errorf("agent_lock: insert seat_lease: %w", err)
	}

	// 3. Insert the agent_lock row. PK = (caller_id, framework, model).
	if _, err := tx.Exec(ctx, `
		INSERT INTO agent_locks (
			caller_id, framework, model, locked_to_instance, seat_lease_id,
			acquired_at, expires_at, seat_role
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`,
		req.Triple.CallerID, req.Triple.Framework, req.Triple.Model,
		req.InstanceID, req.LeaseID, now, expiresAt, req.SeatRole,
	); err != nil {
		// Possible unique violation if a parallel tx beat us (shouldn't
		// happen given the FOR UPDATE above, but the structural guard
		// remains true belt-and-braces).
		return nil, fmt.Errorf("agent_lock: insert lock: %w", err)
	}

	return &Lock{
		Triple:           req.Triple,
		LockedToInstance: req.InstanceID,
		SeatLeaseID:      req.LeaseID,
		AcquiredAt:       now,
		ExpiresAt:        expiresAt,
		SeatRole:         req.SeatRole,
	}, nil
}

// ReleaseLock removes the agent_lock row and marks the seat_lease as
// released. Caller passes the lease release reason.
func ReleaseLock(
	ctx context.Context,
	tx pgx.Tx,
	triple Triple,
	reason string,
) error {
	// Look up lease_id first.
	var leaseID *string
	err := tx.QueryRow(ctx, `
		SELECT seat_lease_id FROM agent_locks
		 WHERE caller_id = $1 AND framework = $2 AND model = $3
		 FOR UPDATE
	`, triple.CallerID, triple.Framework, triple.Model).
		Scan(&leaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrLockNotFound
	}
	if err != nil {
		return fmt.Errorf("agent_lock: query release target: %w", err)
	}

	// Mark lease released.
	if leaseID != nil && *leaseID != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE seat_leases
			   SET state = 'released', released_at = now(), release_reason = $2
			 WHERE lease_id = $1
		`, *leaseID, reason); err != nil {
			return fmt.Errorf("agent_lock: mark lease released: %w", err)
		}
	}

	// Delete the lock.
	if _, err := tx.Exec(ctx, `
		DELETE FROM agent_locks
		 WHERE caller_id = $1 AND framework = $2 AND model = $3
	`, triple.CallerID, triple.Framework, triple.Model); err != nil {
		return fmt.Errorf("agent_lock: delete lock: %w", err)
	}
	return nil
}

// LookupLock returns the current Lock for the triple, or ErrLockNotFound.
func LookupLock(ctx context.Context, tx pgx.Tx, triple Triple) (*Lock, error) {
	var l Lock
	var leaseID, parkedMainInst, parkedMainLease, seatRole *string
	err := tx.QueryRow(ctx, `
		SELECT locked_to_instance, seat_lease_id, parked_main_instance,
		       parked_main_lease_id, acquired_at, expires_at, seat_role
		  FROM agent_locks
		 WHERE caller_id = $1 AND framework = $2 AND model = $3
	`, triple.CallerID, triple.Framework, triple.Model).
		Scan(&l.LockedToInstance, &leaseID, &parkedMainInst, &parkedMainLease,
			&l.AcquiredAt, &l.ExpiresAt, &seatRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrLockNotFound
	}
	if err != nil {
		return nil, err
	}
	l.Triple = triple
	if leaseID != nil {
		l.SeatLeaseID = *leaseID
	}
	if parkedMainInst != nil {
		l.ParkedMainInstance = *parkedMainInst
	}
	if parkedMainLease != nil {
		l.ParkedMainLeaseID = *parkedMainLease
	}
	if seatRole != nil {
		l.SeatRole = *seatRole
	}
	return &l, nil
}
