package engine

import (
	"context"
	"fmt"
)

// Store abstracts persistence for the state machine executor.
// Implementations live in internal/store/postgres; engine depends only on this interface.
type Store interface {
	// Read current entity status.
	GetTaskStatus(ctx context.Context, taskID string) (string, error)
	GetInstanceStatus(ctx context.Context, instanceID string) (string, error)
	GetSeatStatus(ctx context.Context, seatID string) (string, error)

	// Write state transition + append event log, atomically.
	WriteTransition(ctx context.Context, p WriteTransitionParams) error

	// Relationship resolution for cascades.
	SeatInstanceID(ctx context.Context, seatID string) (string, error)
	InstanceTaskID(ctx context.Context, instanceID string) (string, error)
	InstanceSeatIDs(ctx context.Context, instanceID string) ([]string, error)
	ActiveInstanceID(ctx context.Context, taskID string) (string, error)

	// Policy lookup for T5a/T5b split.
	HumanReviewRequired(ctx context.Context, instanceID string) (bool, error)
}

// WriteTransitionParams captures everything needed to persist a state transition.
type WriteTransitionParams struct {
	Entity       string // "task", "room_instance", "seat"
	EntityID     string
	TransitionID string
	FromState    string
	ToState      string
	Trigger      string
	TaskID       string // for event log context
	InstanceID   string // for event log context
}

// ApplyResult describes the outcome of a transition, including any cascaded transitions.
type ApplyResult struct {
	TransitionID string
	Entity       string
	EntityID     string
	From         string
	To           string
	Cascaded     []ApplyResult
}

// Executor applies state machine transitions with guard checks, persistence,
// event logging, and automatic cross-machine cascades.
type Executor struct {
	store Store
}

// NewExecutor creates an Executor backed by the given store.
func NewExecutor(store Store) *Executor {
	return &Executor{store: store}
}

// ApplyTaskTransition loads current task state, validates the transition,
// persists the change + event log, and executes cascades.
func (e *Executor) ApplyTaskTransition(
	ctx context.Context, taskID string, trigger string, input GuardInput,
) (ApplyResult, error) {
	status, err := e.store.GetTaskStatus(ctx, taskID)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("get task status: %w", err)
	}

	tr, err := Apply(TaskTransitions, status, trigger, input)
	if err != nil {
		return ApplyResult{}, err
	}

	// Resolve instance_id for event log context.
	instanceID, _ := e.store.ActiveInstanceID(ctx, taskID) // best-effort

	wp := WriteTransitionParams{
		Entity:       "task",
		EntityID:     taskID,
		TransitionID: tr.ID,
		FromState:    tr.From,
		ToState:      tr.To,
		Trigger:      trigger,
		TaskID:       taskID,
		InstanceID:   instanceID,
	}
	if err := e.store.WriteTransition(ctx, wp); err != nil {
		return ApplyResult{}, fmt.Errorf("write transition %s: %w", tr.ID, err)
	}

	result := ApplyResult{
		TransitionID: tr.ID,
		Entity:       "task",
		EntityID:     taskID,
		From:         tr.From,
		To:           tr.To,
	}

	// Execute cascades.
	cascaded, err := e.executeCascades(ctx, tr.ID, taskID, instanceID, "", input)
	if err != nil {
		return result, fmt.Errorf("cascade from %s: %w", tr.ID, err)
	}
	result.Cascaded = cascaded

	return result, nil
}

// ApplyInstanceTransition loads current instance state, validates the transition,
// persists the change + event log, and executes cascades.
func (e *Executor) ApplyInstanceTransition(
	ctx context.Context, instanceID string, trigger string, input GuardInput,
) (ApplyResult, error) {
	status, err := e.store.GetInstanceStatus(ctx, instanceID)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("get instance status: %w", err)
	}

	tr, err := Apply(InstanceTransitions, status, trigger, input)
	if err != nil {
		return ApplyResult{}, err
	}

	taskID, _ := e.store.InstanceTaskID(ctx, instanceID)

	wp := WriteTransitionParams{
		Entity:       "room_instance",
		EntityID:     instanceID,
		TransitionID: tr.ID,
		FromState:    tr.From,
		ToState:      tr.To,
		Trigger:      trigger,
		TaskID:       taskID,
		InstanceID:   instanceID,
	}
	if err := e.store.WriteTransition(ctx, wp); err != nil {
		return ApplyResult{}, fmt.Errorf("write transition %s: %w", tr.ID, err)
	}

	result := ApplyResult{
		TransitionID: tr.ID,
		Entity:       "room_instance",
		EntityID:     instanceID,
		From:         tr.From,
		To:           tr.To,
	}

	cascaded, err := e.executeCascades(ctx, tr.ID, taskID, instanceID, "", input)
	if err != nil {
		return result, fmt.Errorf("cascade from %s: %w", tr.ID, err)
	}
	result.Cascaded = cascaded

	return result, nil
}

// ApplySeatTransition loads current seat state, validates the transition,
// persists the change + event log, and executes cascades.
func (e *Executor) ApplySeatTransition(
	ctx context.Context, seatID string, trigger string, input GuardInput,
) (ApplyResult, error) {
	status, err := e.store.GetSeatStatus(ctx, seatID)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("get seat status: %w", err)
	}

	tr, err := Apply(SeatTransitions, status, trigger, input)
	if err != nil {
		return ApplyResult{}, err
	}

	instanceID, _ := e.store.SeatInstanceID(ctx, seatID)
	taskID, _ := e.store.InstanceTaskID(ctx, instanceID)

	wp := WriteTransitionParams{
		Entity:       "seat",
		EntityID:     seatID,
		TransitionID: tr.ID,
		FromState:    tr.From,
		ToState:      tr.To,
		Trigger:      trigger,
		TaskID:       taskID,
		InstanceID:   instanceID,
	}
	if err := e.store.WriteTransition(ctx, wp); err != nil {
		return ApplyResult{}, fmt.Errorf("write transition %s: %w", tr.ID, err)
	}

	result := ApplyResult{
		TransitionID: tr.ID,
		Entity:       "seat",
		EntityID:     seatID,
		From:         tr.From,
		To:           tr.To,
	}

	cascaded, err := e.executeCascades(ctx, tr.ID, taskID, instanceID, seatID, input)
	if err != nil {
		return result, fmt.Errorf("cascade from %s: %w", tr.ID, err)
	}
	result.Cascaded = cascaded

	return result, nil
}

// executeCascades processes all cascade rules for the given source transition.
func (e *Executor) executeCascades(
	ctx context.Context,
	sourceTransitionID, taskID, instanceID, seatID string,
	parentInput GuardInput,
) ([]ApplyResult, error) {
	rules := CascadesFor(sourceTransitionID)
	if len(rules) == 0 {
		return nil, nil
	}

	var results []ApplyResult

	for _, rule := range rules {
		var r ApplyResult
		var err error

		switch rule.TargetMachine {
		case "task":
			if taskID == "" {
				continue
			}
			input := e.buildCascadeInput(ctx, rule, instanceID, parentInput)
			r, err = e.ApplyTaskTransition(ctx, taskID, rule.TargetTrigger, input)

		case "room_instance":
			if instanceID == "" {
				continue
			}
			r, err = e.ApplyInstanceTransition(ctx, instanceID, rule.TargetTrigger, parentInput)

		case "seat":
			// Release all seats for the instance.
			if instanceID == "" {
				continue
			}
			seatIDs, serr := e.store.InstanceSeatIDs(ctx, instanceID)
			if serr != nil {
				return results, fmt.Errorf("get seats for instance %s: %w", instanceID, serr)
			}
			for _, sid := range seatIDs {
				sr, serr := e.ApplySeatTransition(ctx, sid, rule.TargetTrigger, parentInput)
				if serr != nil {
					// Seat may already be released/recycled — not fatal.
					continue
				}
				results = append(results, sr)
			}
			continue
		}

		if err != nil {
			return results, fmt.Errorf("cascade %s→%s/%s: %w",
				sourceTransitionID, rule.TargetMachine, rule.TargetTrigger, err)
		}
		results = append(results, r)
	}

	return results, nil
}

// buildCascadeInput builds the GuardInput needed for a cascaded transition.
func (e *Executor) buildCascadeInput(
	ctx context.Context,
	rule CascadeRule,
	instanceID string,
	parentInput GuardInput,
) GuardInput {
	input := parentInput

	// R3 → Task needs IsFinalNode + HumanReviewRequired for T5a/T5b split.
	if rule.TargetTrigger == TriggerInstanceCompleted {
		input.IsFinalNode = true // R3 guard already verified this.
		if instanceID != "" {
			hr, err := e.store.HumanReviewRequired(ctx, instanceID)
			if err == nil {
				input.HumanReviewRequired = hr
			}
		}
	}

	return input
}
