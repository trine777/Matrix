package engine

import (
	"errors"
	"fmt"
)

// Seat triggers.
const (
	TriggerReserve          = "reserve"
	TriggerOccupy           = "occupy"
	TriggerTimeout          = "timeout"
	TriggerHeartbeat        = "heartbeat"
	TriggerHeartbeatTimeout = "heartbeat_timeout"
	TriggerGraceTimeout     = "grace_timeout"
	TriggerForceRelease     = "force_release"
	TriggerInstanceDone     = "instance_done"
	TriggerRecycle          = "recycle"
)

// SeatTransitions is the complete Seat state machine (S1–S10).
var SeatTransitions = []Transition{
	{ID: "S1", From: "idle", Trigger: TriggerReserve, To: "reserved", Guard: guardS1},
	{ID: "S2", From: "reserved", Trigger: TriggerOccupy, To: "occupied"},
	{ID: "S3", From: "reserved", Trigger: TriggerTimeout, To: "released"},
	{ID: "S4", From: "occupied", Trigger: TriggerHeartbeat, To: "occupied", Guard: guardS4},
	{ID: "S5", From: "occupied", Trigger: TriggerHeartbeatTimeout, To: "heartbeat_lost"},
	{ID: "S6", From: "heartbeat_lost", Trigger: TriggerHeartbeat, To: "occupied", Guard: guardS6},
	{ID: "S7", From: "heartbeat_lost", Trigger: TriggerGraceTimeout, To: "released"},

	// S8: force_release from multiple states
	{ID: "S8", From: "reserved", Trigger: TriggerForceRelease, To: "released", Guard: guardS8},
	{ID: "S8", From: "occupied", Trigger: TriggerForceRelease, To: "released", Guard: guardS8},
	{ID: "S8", From: "heartbeat_lost", Trigger: TriggerForceRelease, To: "released", Guard: guardS8},

	// S9: instance_done from multiple states
	{ID: "S9", From: "reserved", Trigger: TriggerInstanceDone, To: "released"},
	{ID: "S9", From: "occupied", Trigger: TriggerInstanceDone, To: "released"},
	{ID: "S9", From: "heartbeat_lost", Trigger: TriggerInstanceDone, To: "released"},

	{ID: "S10", From: "released", Trigger: TriggerRecycle, To: "recycled"},
}

func guardS1(input GuardInput) error {
	if !input.AgentIDValid {
		return errors.New("agent_id not valid")
	}
	return nil
}

func guardS4(input GuardInput) error {
	if input.LeaseGeneration != input.ExpectedGeneration {
		return fmt.Errorf("lease_generation mismatch: got %d, want %d",
			input.LeaseGeneration, input.ExpectedGeneration)
	}
	return nil
}

func guardS6(input GuardInput) error {
	if !input.InGracePeriod {
		return errors.New("grace period expired")
	}
	if input.LeaseGeneration != input.ExpectedGeneration {
		return fmt.Errorf("lease_generation mismatch: got %d, want %d",
			input.LeaseGeneration, input.ExpectedGeneration)
	}
	return nil
}

// guardS8: force_release only when instance is in a non-running state, or admin override.
var s8AllowedStatuses = map[string]bool{
	"completed": true,
	"failed":    true,
	"blocked":   true,
	"archived":  true,
}

func guardS8(input GuardInput) error {
	if input.IsAdminOverride {
		return nil
	}
	if !s8AllowedStatuses[input.InstanceStatus] {
		return fmt.Errorf("instance status %q not in {completed, failed, blocked, archived} and no admin_override",
			input.InstanceStatus)
	}
	return nil
}
