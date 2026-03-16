package engine

import (
	"errors"
	"fmt"
	"slices"
)

// Task triggers.
const (
	TriggerAcceptTask        = "accept_task"
	TriggerRejectTask        = "reject_task"
	TriggerAssignAgent       = "assign_agent"
	TriggerEnterRoom         = "enter_room"
	TriggerInstanceCompleted = "instance_completed"
	TriggerInstanceFailed    = "instance_failed"
	TriggerAbandon           = "abandon"
	TriggerApprove           = "approve"
	TriggerForceSelect       = "force_select"
	TriggerReject            = "reject"
	TriggerRestart           = "restart"
	TriggerClose             = "close"
)

// TaskTransitions is the complete Task state machine (T1–T13).
var TaskTransitions = []Transition{
	{ID: "T1", From: "created", Trigger: TriggerAcceptTask, To: "accepted", Guard: guardT1},
	{ID: "T2", From: "created", Trigger: TriggerRejectTask, To: "failed", Guard: guardT2},
	{ID: "T3", From: "accepted", Trigger: TriggerAssignAgent, To: "assigned", Guard: guardT3},
	{ID: "T4", From: "assigned", Trigger: TriggerEnterRoom, To: "in_progress", Guard: guardT4},
	{ID: "T5a", From: "in_progress", Trigger: TriggerInstanceCompleted, To: "pending_review", Guard: guardT5a},
	{ID: "T5b", From: "in_progress", Trigger: TriggerInstanceCompleted, To: "approved", Guard: guardT5b},
	{ID: "T6", From: "in_progress", Trigger: TriggerInstanceFailed, To: "failed"},
	{ID: "T7", From: "in_progress", Trigger: TriggerAbandon, To: "failed"},
	{ID: "T8", From: "pending_review", Trigger: TriggerApprove, To: "approved"},
	{ID: "T9", From: "pending_review", Trigger: TriggerForceSelect, To: "approved", Guard: guardT9},
	{ID: "T10", From: "pending_review", Trigger: TriggerReject, To: "rejected", Guard: guardT10},
	{ID: "T11", From: "pending_review", Trigger: TriggerAbandon, To: "failed"},
	{ID: "T12", From: "rejected", Trigger: TriggerRestart, To: "accepted"},
	{ID: "T13", From: "approved", Trigger: TriggerClose, To: "closed", Guard: guardT13},
}

func guardT1(input GuardInput) error {
	if !slices.Contains(input.AcceptedTaskTypes, input.TaskType) {
		return fmt.Errorf("task_type %q not in accepted_task_types", input.TaskType)
	}
	return nil
}

func guardT2(input GuardInput) error {
	if slices.Contains(input.AcceptedTaskTypes, input.TaskType) {
		return errors.New("task_type matches accepted_task_types; use accept_task instead")
	}
	return nil
}

func guardT3(input GuardInput) error {
	if !input.AgentVerified {
		return errors.New("agent not verified")
	}
	return nil
}

func guardT4(input GuardInput) error {
	if !input.InstanceCreated {
		return errors.New("RoomInstance not created")
	}
	return nil
}

func guardT5a(input GuardInput) error {
	if !input.IsFinalNode {
		return errors.New("not final node")
	}
	if !input.HumanReviewRequired {
		return errors.New("human_review_required=false; use T5b path")
	}
	return nil
}

func guardT5b(input GuardInput) error {
	if !input.IsFinalNode {
		return errors.New("not final node")
	}
	if input.HumanReviewRequired {
		return errors.New("human_review_required=true; use T5a path")
	}
	return nil
}

func guardT9(input GuardInput) error {
	if input.Revision < input.MaxRevisionRounds {
		return fmt.Errorf("revision %d < max_revision_rounds %d; reject first", input.Revision, input.MaxRevisionRounds)
	}
	return nil
}

func guardT10(input GuardInput) error {
	if input.Revision >= input.MaxRevisionRounds {
		return fmt.Errorf("revision %d >= max_revision_rounds %d; use force_select", input.Revision, input.MaxRevisionRounds)
	}
	return nil
}

func guardT13(input GuardInput) error {
	if !input.ReviewExists {
		return errors.New("no ReviewRecord exists")
	}
	return nil
}
