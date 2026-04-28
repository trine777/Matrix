// Package agent_lock implements the same-transaction coupling between
// agent_locks (D27 triple PK) and seat_leases that Stoa requires to
// guarantee an agent never holds locks in two D35 meetings concurrently.
//
// Spec:
//   - stoa/contracts/fsm.lock.v1.yaml
//   - docs/03-architecture-v2.3.md §3.1 (agent_locks table) + §3.4.2 (lock transfer)
//
// Phase B α scope:
//   - JoinSeatWithAgentLockAtomic   — single-tx insert/update of agent_locks + seat_leases
//   - TransferLockToSolo            — γ behavior; α-implemented for state-machine completeness
//   - TransferLockBackToMain        — γ behavior; α-implemented
//
// All three are pure pgx.Tx-accepting helpers. The caller (a service
// layer) opens the transaction, decides what to do on failure, and
// commits.
package agent_lock

import (
	"errors"
	"time"
)

// Triple is the D27 caller identifier composite — the primary key of agent_locks.
type Triple struct {
	CallerID  string
	Framework string
	Model     string
}

// Lock mirrors one agent_locks row.
type Lock struct {
	Triple             Triple
	LockedToInstance   string
	SeatLeaseID        string // may be empty until lease created
	ParkedMainInstance string // empty when not in solo
	ParkedMainLeaseID  string
	AcquiredAt         time.Time
	ExpiresAt          time.Time
	SeatRole           string
}

// JoinSeatReq is the input to JoinSeatWithAgentLockAtomic.
type JoinSeatReq struct {
	Triple      Triple
	InstanceID  string        // room_instances.instance_id
	LeaseID     string        // optional caller-provided; auto-generated if empty
	RuntimeID   string        // existing agent_runtimes.runtime_id
	SeatID      string        // seat label (e.g. "chair", "backend_1")
	SeatRole    string        // role label (matches seat_leases.seat_role)
	SeatVersion string        // seat config version
	AgentID     string        // agent_lineages.agent_id (for seat_leases NOT NULL FK)
	TTL         time.Duration // how long the lease is valid
}

// TransferToSoloReq carries the params for moving a lock from a main
// meeting into a solo session.
type TransferToSoloReq struct {
	Triple              Triple
	ExpectedMainInstance string // must currently equal locked_to_instance
	SoloInstance        string
	SoloLeaseID         string
}

// TransferBackToMainReq restores a lock from solo to its parked main.
type TransferBackToMainReq struct {
	Triple                Triple
	ExpectedSoloInstance  string // must currently equal locked_to_instance
	SoloSessionID         string // for audit linkage
}

// --- errors -----------------------------------------------------------------

// ErrAgentAlreadyLocked is returned when the (caller_id, framework, model)
// triple already holds a non-expired lock to a different instance.
var ErrAgentAlreadyLocked = errors.New("agent_lock: triple already locked to another instance")

// ErrLockNotFound is returned by Transfer helpers when no row exists for
// the requested triple.
var ErrLockNotFound = errors.New("agent_lock: no lock row for triple")

// ErrUnexpectedLockState is returned when the caller asserts the lock is
// in a particular state (e.g. locked_to_instance == X) and PG disagrees.
var ErrUnexpectedLockState = errors.New("agent_lock: row state does not match assertion")
