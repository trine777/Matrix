package agent_lock

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// TransferLockToSolo moves an agent_lock from a main meeting to a solo
// session. The previous main lease is parked (state='parked'); the new
// solo lease becomes the active locked_to_instance.
//
// γ-deferred behavior in α (Solo Branch full e2e is post-α). Implemented
// here for state-machine completeness and so Phase B's race tests can
// verify the transfer is atomic.
//
// Transaction guarantees:
//   - Row-level FOR UPDATE on the agent_locks row before any update.
//   - Validates ExpectedMainInstance matches current locked_to_instance.
//   - Validates main room_instances.d35_state == 'solo_branched'.
//   - main seat_lease.state flips to 'parked'.
//   - INSERTs lock_transfer_audit row in same tx.
func TransferLockToSolo(
	ctx context.Context,
	tx pgx.Tx,
	req TransferToSoloReq,
) error {
	// 1. Lock + read current lock row.
	var lockedTo string
	var prevLeaseID *string
	err := tx.QueryRow(ctx, `
		SELECT locked_to_instance, seat_lease_id FROM agent_locks
		 WHERE caller_id = $1 AND framework = $2 AND model = $3
		 FOR UPDATE
	`, req.Triple.CallerID, req.Triple.Framework, req.Triple.Model).
		Scan(&lockedTo, &prevLeaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrLockNotFound
	}
	if err != nil {
		return fmt.Errorf("agent_lock: read lock: %w", err)
	}
	if lockedTo != req.ExpectedMainInstance {
		return fmt.Errorf("%w: expected %s, found %s",
			ErrUnexpectedLockState, req.ExpectedMainInstance, lockedTo)
	}

	// 2. Validate main meeting is in solo_branched state.
	var d35State *string
	err = tx.QueryRow(ctx, `
		SELECT d35_state FROM room_instances WHERE instance_id = $1
	`, req.ExpectedMainInstance).Scan(&d35State)
	if err != nil {
		return fmt.Errorf("agent_lock: read main meeting state: %w", err)
	}
	if d35State == nil || *d35State != "solo_branched" {
		st := "<nil>"
		if d35State != nil {
			st = *d35State
		}
		return fmt.Errorf("%w: main d35_state must be solo_branched, got %s",
			ErrUnexpectedLockState, st)
	}

	// 3. Park the main lease (state → 'parked').
	if prevLeaseID != nil && *prevLeaseID != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE seat_leases SET state = 'parked' WHERE lease_id = $1
		`, *prevLeaseID); err != nil {
			return fmt.Errorf("agent_lock: park main lease: %w", err)
		}
	}

	// 4. Update agent_lock to point at solo, parking main info.
	if _, err := tx.Exec(ctx, `
		UPDATE agent_locks
		   SET locked_to_instance     = $4,
		       seat_lease_id          = $5,
		       parked_main_instance   = $6,
		       parked_main_lease_id   = $7,
		       acquired_at            = now()
		 WHERE caller_id = $1 AND framework = $2 AND model = $3
	`, req.Triple.CallerID, req.Triple.Framework, req.Triple.Model,
		req.SoloInstance, req.SoloLeaseID, req.ExpectedMainInstance, prevLeaseID,
	); err != nil {
		return fmt.Errorf("agent_lock: update lock to solo: %w", err)
	}

	// 5. Audit row.
	if _, err := tx.Exec(ctx, `
		INSERT INTO lock_transfer_audit (
			transfer_id, caller_id, framework, model, direction,
			from_instance, to_instance, transferred_at
		) VALUES ($1, $2, $3, $4, 'to_solo', $5, $6, now())
	`,
		fmt.Sprintf("xfer_%s_%d", req.Triple.CallerID, time.Now().UnixNano()),
		req.Triple.CallerID, req.Triple.Framework, req.Triple.Model,
		req.ExpectedMainInstance, req.SoloInstance,
	); err != nil {
		return fmt.Errorf("agent_lock: write audit: %w", err)
	}

	return nil
}

// TransferLockBackToMain reverses TransferLockToSolo: lock returns to
// the parked main instance; the parked seat_lease state flips back to
// 'active'. Solo session must already be 'released'.
func TransferLockBackToMain(
	ctx context.Context,
	tx pgx.Tx,
	req TransferBackToMainReq,
) error {
	var lockedTo string
	var parkedMainInst, parkedMainLease, soloLeaseID *string
	err := tx.QueryRow(ctx, `
		SELECT locked_to_instance, parked_main_instance, parked_main_lease_id, seat_lease_id
		  FROM agent_locks
		 WHERE caller_id = $1 AND framework = $2 AND model = $3
		 FOR UPDATE
	`, req.Triple.CallerID, req.Triple.Framework, req.Triple.Model).
		Scan(&lockedTo, &parkedMainInst, &parkedMainLease, &soloLeaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrLockNotFound
	}
	if err != nil {
		return fmt.Errorf("agent_lock: read lock: %w", err)
	}
	if lockedTo != req.ExpectedSoloInstance {
		return fmt.Errorf("%w: expected solo=%s, found %s",
			ErrUnexpectedLockState, req.ExpectedSoloInstance, lockedTo)
	}
	if parkedMainInst == nil || *parkedMainInst == "" {
		return fmt.Errorf("%w: no parked main instance", ErrUnexpectedLockState)
	}

	// Solo session must be released.
	if req.SoloSessionID != "" {
		var soloState string
		err = tx.QueryRow(ctx, `
			SELECT state FROM solo_branch_sessions WHERE solo_id = $1
		`, req.SoloSessionID).Scan(&soloState)
		if err != nil {
			return fmt.Errorf("agent_lock: read solo session: %w", err)
		}
		if soloState != "released" {
			return fmt.Errorf("%w: solo session not released (state=%s)",
				ErrUnexpectedLockState, soloState)
		}
	}

	// Restore main lease to active.
	if parkedMainLease != nil && *parkedMainLease != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE seat_leases
			   SET state = 'active', last_heartbeat = now()
			 WHERE lease_id = $1
		`, *parkedMainLease); err != nil {
			return fmt.Errorf("agent_lock: restore main lease: %w", err)
		}
	}

	// Solo lease → released.
	if soloLeaseID != nil && *soloLeaseID != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE seat_leases
			   SET state = 'released', released_at = now(), release_reason = 'solo_completed'
			 WHERE lease_id = $1
		`, *soloLeaseID); err != nil {
			return fmt.Errorf("agent_lock: release solo lease: %w", err)
		}
	}

	// Move lock back to main.
	if _, err := tx.Exec(ctx, `
		UPDATE agent_locks
		   SET locked_to_instance     = $4,
		       seat_lease_id          = $5,
		       parked_main_instance   = NULL,
		       parked_main_lease_id   = NULL
		 WHERE caller_id = $1 AND framework = $2 AND model = $3
	`, req.Triple.CallerID, req.Triple.Framework, req.Triple.Model,
		*parkedMainInst, *parkedMainLease,
	); err != nil {
		return fmt.Errorf("agent_lock: update lock back: %w", err)
	}

	// Audit.
	if _, err := tx.Exec(ctx, `
		INSERT INTO lock_transfer_audit (
			transfer_id, caller_id, framework, model, direction,
			from_instance, to_instance, solo_session_id, transferred_at
		) VALUES ($1, $2, $3, $4, 'back_to_main', $5, $6, $7, now())
	`,
		fmt.Sprintf("xfer_%s_%d", req.Triple.CallerID, time.Now().UnixNano()),
		req.Triple.CallerID, req.Triple.Framework, req.Triple.Model,
		req.ExpectedSoloInstance, *parkedMainInst, nullOrString(req.SoloSessionID),
	); err != nil {
		return fmt.Errorf("agent_lock: write audit: %w", err)
	}

	return nil
}

func nullOrString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}
