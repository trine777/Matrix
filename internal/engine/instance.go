package engine

import (
	"errors"
	"fmt"
)

// RoomInstance triggers.
const (
	TriggerStart             = "start"
	TriggerStartFailed       = "start_failed"
	TriggerGatePassed        = "gate_passed"
	TriggerGateFailed        = "gate_failed"
	TriggerBlockedDetected   = "blocked_detected"
	TriggerUnblocked         = "unblocked"
	TriggerRetryReady        = "retry_ready"
	TriggerRetrySetupFailed  = "retry_setup_failed"
	TriggerArchive           = "archive"
	TriggerSeatLost          = "seat_lost"
	TriggerBlockedTimeout    = "blocked_timeout"
	TriggerResumeHardFailure = "resume_hard_failure"
)

// InstanceTransitions is the complete RoomInstance state machine (R1–R20).
var InstanceTransitions = []Transition{
	{ID: "R1", From: "created", Trigger: TriggerStart, To: "running", Guard: guardR1},
	{ID: "R12", From: "created", Trigger: TriggerStart, To: "blocked", Guard: guardR12},
	{ID: "R13", From: "created", Trigger: TriggerStartFailed, To: "failed"},

	{ID: "R2", From: "running", Trigger: TriggerGatePassed, To: "running", Guard: guardR2},
	{ID: "R3", From: "running", Trigger: TriggerGatePassed, To: "completed", Guard: guardR3},
	{ID: "R4", From: "running", Trigger: TriggerGateFailed, To: "retrying", Guard: guardR4},
	{ID: "R5", From: "running", Trigger: TriggerGateFailed, To: "failed", Guard: guardR5},
	{ID: "R6", From: "running", Trigger: TriggerBlockedDetected, To: "blocked"},
	{ID: "R7", From: "running", Trigger: TriggerAbandon, To: "failed"},
	{ID: "R18", From: "running", Trigger: TriggerSeatLost, To: "blocked"},

	{ID: "R8", From: "blocked", Trigger: TriggerUnblocked, To: "running"},
	{ID: "R9", From: "blocked", Trigger: TriggerAbandon, To: "failed"},
	{ID: "R19", From: "blocked", Trigger: TriggerBlockedTimeout, To: "failed", Guard: guardR19},
	{ID: "R20", From: "blocked", Trigger: TriggerResumeHardFailure, To: "failed"},

	{ID: "R10", From: "retrying", Trigger: TriggerRetryReady, To: "running", Guard: guardR10},
	{ID: "R14", From: "retrying", Trigger: TriggerRetryReady, To: "blocked", Guard: guardR14},
	{ID: "R15", From: "retrying", Trigger: TriggerRetrySetupFailed, To: "failed"},
	{ID: "R11", From: "retrying", Trigger: TriggerAbandon, To: "failed"},
	{ID: "R18", From: "retrying", Trigger: TriggerSeatLost, To: "blocked"},

	{ID: "R16", From: "completed", Trigger: TriggerArchive, To: "archived"},
	{ID: "R17", From: "failed", Trigger: TriggerArchive, To: "archived"},
}

func guardR1(input GuardInput) error {
	if !input.ChainAssemblyOk {
		return errors.New("chain_assembly failed")
	}
	if input.ContextSoftFail {
		return errors.New("context soft failure; use R12 path")
	}
	return nil
}

func guardR12(input GuardInput) error {
	if !input.ContextSoftFail {
		return errors.New("no context soft failure; use R1 path")
	}
	return nil
}

func guardR2(input GuardInput) error {
	if input.IsFinalNode {
		return errors.New("is final node; use R3")
	}
	return nil
}

func guardR3(input GuardInput) error {
	if !input.IsFinalNode {
		return errors.New("not final node; use R2")
	}
	return nil
}

func guardR4(input GuardInput) error {
	if input.RetryCount >= input.MaxRetries {
		return fmt.Errorf("retry_count %d >= max_retries %d; use R5", input.RetryCount, input.MaxRetries)
	}
	return nil
}

func guardR5(input GuardInput) error {
	if input.RetryCount < input.MaxRetries {
		return fmt.Errorf("retry_count %d < max_retries %d; use R4", input.RetryCount, input.MaxRetries)
	}
	return nil
}

func guardR10(input GuardInput) error {
	if !input.ContextFetchOk {
		return errors.New("context_fetch not ok")
	}
	return nil
}

func guardR14(input GuardInput) error {
	if input.ContextFetchOk {
		return errors.New("context_fetch ok; use R10")
	}
	if !input.ContextSoftFail {
		return errors.New("not a soft failure")
	}
	return nil
}

func guardR19(input GuardInput) error {
	if input.BlockedDuration < input.MaxBlockedDuration {
		return fmt.Errorf("blocked_duration %d < max %d", input.BlockedDuration, input.MaxBlockedDuration)
	}
	return nil
}
