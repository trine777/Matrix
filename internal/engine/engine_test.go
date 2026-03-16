package engine

import (
	"errors"
	"testing"
)

// ═══════════════════════════════════════════════════════════════════════════════
// Task Machine Tests (T1–T13)
// ═══════════════════════════════════════════════════════════════════════════════

func TestTask_AllTransitions(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		trigger string
		input   GuardInput
		wantID  string
		wantTo  string
	}{
		{"T1 accept", "created", TriggerAcceptTask,
			GuardInput{TaskType: "translate", AcceptedTaskTypes: []string{"translate"}},
			"T1", "accepted"},
		{"T2 reject", "created", TriggerRejectTask,
			GuardInput{TaskType: "translate", AcceptedTaskTypes: []string{"summarize"}},
			"T2", "failed"},
		{"T3 assign", "accepted", TriggerAssignAgent,
			GuardInput{AgentVerified: true},
			"T3", "assigned"},
		{"T4 enter", "assigned", TriggerEnterRoom,
			GuardInput{InstanceCreated: true},
			"T4", "in_progress"},
		{"T5a pending_review", "in_progress", TriggerInstanceCompleted,
			GuardInput{IsFinalNode: true, HumanReviewRequired: true},
			"T5a", "pending_review"},
		{"T5b auto_approved", "in_progress", TriggerInstanceCompleted,
			GuardInput{IsFinalNode: true, HumanReviewRequired: false},
			"T5b", "approved"},
		{"T6 instance_failed", "in_progress", TriggerInstanceFailed, GuardInput{}, "T6", "failed"},
		{"T7 abandon", "in_progress", TriggerAbandon, GuardInput{}, "T7", "failed"},
		{"T8 approve", "pending_review", TriggerApprove, GuardInput{}, "T8", "approved"},
		{"T9 force_select", "pending_review", TriggerForceSelect,
			GuardInput{Revision: 3, MaxRevisionRounds: 3},
			"T9", "approved"},
		{"T10 reject", "pending_review", TriggerReject,
			GuardInput{Revision: 1, MaxRevisionRounds: 3},
			"T10", "rejected"},
		{"T11 abandon_review", "pending_review", TriggerAbandon, GuardInput{}, "T11", "failed"},
		{"T12 restart", "rejected", TriggerRestart, GuardInput{}, "T12", "accepted"},
		{"T13 close", "approved", TriggerClose,
			GuardInput{ReviewExists: true},
			"T13", "closed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Apply(TaskTransitions, tc.from, tc.trigger, tc.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.ID != tc.wantID {
				t.Errorf("ID: want %s, got %s", tc.wantID, result.ID)
			}
			if result.To != tc.wantTo {
				t.Errorf("To: want %s, got %s", tc.wantTo, result.To)
			}
		})
	}
}

func TestTask_GuardRejections(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		trigger string
		input   GuardInput
	}{
		{"T1 type mismatch", "created", TriggerAcceptTask,
			GuardInput{TaskType: "translate", AcceptedTaskTypes: []string{"summarize"}}},
		{"T2 type matches", "created", TriggerRejectTask,
			GuardInput{TaskType: "translate", AcceptedTaskTypes: []string{"translate"}}},
		{"T3 unverified", "accepted", TriggerAssignAgent,
			GuardInput{AgentVerified: false}},
		{"T4 no instance", "assigned", TriggerEnterRoom,
			GuardInput{InstanceCreated: false}},
		{"T5 not final", "in_progress", TriggerInstanceCompleted,
			GuardInput{IsFinalNode: false}},
		{"T9 revision too low", "pending_review", TriggerForceSelect,
			GuardInput{Revision: 1, MaxRevisionRounds: 3}},
		{"T10 revision exhausted", "pending_review", TriggerReject,
			GuardInput{Revision: 3, MaxRevisionRounds: 3}},
		{"T13 no review", "approved", TriggerClose,
			GuardInput{ReviewExists: false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Apply(TaskTransitions, tc.from, tc.trigger, tc.input)
			if !errors.Is(err, ErrGuardRejected) {
				t.Fatalf("want ErrGuardRejected, got %v", err)
			}
		})
	}
}

func TestTask_TerminalStates(t *testing.T) {
	for _, state := range []string{"closed", "failed"} {
		if !IsTerminal(TaskTransitions, state) {
			t.Errorf("%s should be terminal", state)
		}
	}
	for _, state := range []string{"created", "accepted", "assigned", "in_progress", "pending_review", "approved", "rejected"} {
		if IsTerminal(TaskTransitions, state) {
			t.Errorf("%s should NOT be terminal", state)
		}
	}
}

func TestTask_RejectedTransient(t *testing.T) {
	// T10 → rejected, then T12 → accepted. Rejected is transient (no hanging).
	r1, err := Apply(TaskTransitions, "pending_review", TriggerReject,
		GuardInput{Revision: 1, MaxRevisionRounds: 3})
	if err != nil {
		t.Fatal(err)
	}
	if r1.To != "rejected" {
		t.Fatalf("T10 should go to rejected, got %s", r1.To)
	}
	r2, err := Apply(TaskTransitions, "rejected", TriggerRestart, GuardInput{})
	if err != nil {
		t.Fatal(err)
	}
	if r2.To != "accepted" {
		t.Fatalf("T12 should go to accepted, got %s", r2.To)
	}
}

func TestTask_NoIllegalTransitions(t *testing.T) {
	tests := []struct {
		from    string
		trigger string
	}{
		{"closed", TriggerAcceptTask},
		{"failed", TriggerRestart},
		{"created", TriggerClose},
		{"accepted", TriggerApprove},
		{"in_progress", TriggerClose},
	}
	for _, tc := range tests {
		_, err := Apply(TaskTransitions, tc.from, tc.trigger, GuardInput{})
		if !errors.Is(err, ErrNoTransition) {
			t.Errorf("%s + %s: want ErrNoTransition, got %v", tc.from, tc.trigger, err)
		}
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// RoomInstance Machine Tests (R1–R20)
// ═══════════════════════════════════════════════════════════════════════════════

func TestInstance_AllTransitions(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		trigger string
		input   GuardInput
		wantID  string
		wantTo  string
	}{
		{"R1 start ok", "created", TriggerStart,
			GuardInput{ChainAssemblyOk: true},
			"R1", "running"},
		{"R12 start soft fail", "created", TriggerStart,
			GuardInput{ContextSoftFail: true},
			"R12", "blocked"},
		{"R13 start hard fail", "created", TriggerStartFailed, GuardInput{}, "R13", "failed"},

		{"R2 gate pass non-final", "running", TriggerGatePassed,
			GuardInput{IsFinalNode: false},
			"R2", "running"},
		{"R3 gate pass final", "running", TriggerGatePassed,
			GuardInput{IsFinalNode: true},
			"R3", "completed"},
		{"R4 gate fail retry", "running", TriggerGateFailed,
			GuardInput{RetryCount: 1, MaxRetries: 3},
			"R4", "retrying"},
		{"R5 gate fail exhausted", "running", TriggerGateFailed,
			GuardInput{RetryCount: 3, MaxRetries: 3},
			"R5", "failed"},
		{"R6 blocked_detected", "running", TriggerBlockedDetected, GuardInput{}, "R6", "blocked"},
		{"R7 abandon_running", "running", TriggerAbandon, GuardInput{}, "R7", "failed"},
		{"R18 seat_lost running", "running", TriggerSeatLost, GuardInput{}, "R18", "blocked"},

		{"R8 unblocked", "blocked", TriggerUnblocked, GuardInput{}, "R8", "running"},
		{"R9 abandon_blocked", "blocked", TriggerAbandon, GuardInput{}, "R9", "failed"},
		{"R19 blocked_timeout", "blocked", TriggerBlockedTimeout,
			GuardInput{BlockedDuration: 3600, MaxBlockedDuration: 3600},
			"R19", "failed"},
		{"R20 resume_hard_failure", "blocked", TriggerResumeHardFailure, GuardInput{}, "R20", "failed"},

		{"R10 retry ok", "retrying", TriggerRetryReady,
			GuardInput{ContextFetchOk: true},
			"R10", "running"},
		{"R14 retry soft fail", "retrying", TriggerRetryReady,
			GuardInput{ContextFetchOk: false, ContextSoftFail: true},
			"R14", "blocked"},
		{"R15 retry hard fail", "retrying", TriggerRetrySetupFailed, GuardInput{}, "R15", "failed"},
		{"R11 abandon_retrying", "retrying", TriggerAbandon, GuardInput{}, "R11", "failed"},
		{"R18 seat_lost retrying", "retrying", TriggerSeatLost, GuardInput{}, "R18", "blocked"},

		{"R16 archive completed", "completed", TriggerArchive, GuardInput{}, "R16", "archived"},
		{"R17 archive failed", "failed", TriggerArchive, GuardInput{}, "R17", "archived"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Apply(InstanceTransitions, tc.from, tc.trigger, tc.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.ID != tc.wantID {
				t.Errorf("ID: want %s, got %s", tc.wantID, result.ID)
			}
			if result.To != tc.wantTo {
				t.Errorf("To: want %s, got %s", tc.wantTo, result.To)
			}
		})
	}
}

func TestInstance_TerminalStates(t *testing.T) {
	if !IsTerminal(InstanceTransitions, "archived") {
		t.Error("archived should be terminal")
	}
	// completed and failed are quasi-terminal (only → archived).
	triggers := ValidTriggers(InstanceTransitions, "completed")
	if len(triggers) != 1 || triggers[0] != TriggerArchive {
		t.Errorf("completed should only have archive trigger, got %v", triggers)
	}
	triggers = ValidTriggers(InstanceTransitions, "failed")
	if len(triggers) != 1 || triggers[0] != TriggerArchive {
		t.Errorf("failed should only have archive trigger, got %v", triggers)
	}
}

func TestInstance_GuardRejections(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		trigger string
		input   GuardInput
	}{
		{"R19 not yet timeout", "blocked", TriggerBlockedTimeout,
			GuardInput{BlockedDuration: 1000, MaxBlockedDuration: 3600}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Apply(InstanceTransitions, tc.from, tc.trigger, tc.input)
			if !errors.Is(err, ErrGuardRejected) {
				t.Fatalf("want ErrGuardRejected, got %v", err)
			}
		})
	}
}

func TestInstance_EveryNonTerminalHasOutEdge(t *testing.T) {
	for _, state := range []string{"created", "running", "blocked", "retrying"} {
		triggers := ValidTriggers(InstanceTransitions, state)
		if len(triggers) == 0 {
			t.Errorf("state %s has no outgoing triggers", state)
		}
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Seat Machine Tests (S1–S10)
// ═══════════════════════════════════════════════════════════════════════════════

func TestSeat_AllTransitions(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		trigger string
		input   GuardInput
		wantID  string
		wantTo  string
	}{
		{"S1 reserve", "idle", TriggerReserve,
			GuardInput{AgentIDValid: true},
			"S1", "reserved"},
		{"S2 occupy", "reserved", TriggerOccupy, GuardInput{}, "S2", "occupied"},
		{"S3 timeout", "reserved", TriggerTimeout, GuardInput{}, "S3", "released"},
		{"S4 heartbeat", "occupied", TriggerHeartbeat,
			GuardInput{LeaseGeneration: 1, ExpectedGeneration: 1},
			"S4", "occupied"},
		{"S5 heartbeat_timeout", "occupied", TriggerHeartbeatTimeout, GuardInput{}, "S5", "heartbeat_lost"},
		{"S6 grace recover", "heartbeat_lost", TriggerHeartbeat,
			GuardInput{InGracePeriod: true, LeaseGeneration: 1, ExpectedGeneration: 1},
			"S6", "occupied"},
		{"S7 grace_timeout", "heartbeat_lost", TriggerGraceTimeout, GuardInput{}, "S7", "released"},
		{"S8 force from reserved", "reserved", TriggerForceRelease,
			GuardInput{InstanceStatus: "completed"},
			"S8", "released"},
		{"S8 force from occupied", "occupied", TriggerForceRelease,
			GuardInput{InstanceStatus: "failed"},
			"S8", "released"},
		{"S8 force from heartbeat_lost", "heartbeat_lost", TriggerForceRelease,
			GuardInput{InstanceStatus: "blocked"},
			"S8", "released"},
		{"S8 admin override", "occupied", TriggerForceRelease,
			GuardInput{InstanceStatus: "running", IsAdminOverride: true},
			"S8", "released"},
		{"S9 done from reserved", "reserved", TriggerInstanceDone, GuardInput{}, "S9", "released"},
		{"S9 done from occupied", "occupied", TriggerInstanceDone, GuardInput{}, "S9", "released"},
		{"S9 done from heartbeat_lost", "heartbeat_lost", TriggerInstanceDone, GuardInput{}, "S9", "released"},
		{"S10 recycle", "released", TriggerRecycle, GuardInput{}, "S10", "recycled"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Apply(SeatTransitions, tc.from, tc.trigger, tc.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.ID != tc.wantID {
				t.Errorf("ID: want %s, got %s", tc.wantID, result.ID)
			}
			if result.To != tc.wantTo {
				t.Errorf("To: want %s, got %s", tc.wantTo, result.To)
			}
		})
	}
}

func TestSeat_GuardRejections(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		trigger string
		input   GuardInput
	}{
		{"S1 invalid agent", "idle", TriggerReserve,
			GuardInput{AgentIDValid: false}},
		{"S4 lease mismatch", "occupied", TriggerHeartbeat,
			GuardInput{LeaseGeneration: 2, ExpectedGeneration: 1}},
		{"S6 expired grace", "heartbeat_lost", TriggerHeartbeat,
			GuardInput{InGracePeriod: false, LeaseGeneration: 1, ExpectedGeneration: 1}},
		{"S6 lease mismatch", "heartbeat_lost", TriggerHeartbeat,
			GuardInput{InGracePeriod: true, LeaseGeneration: 2, ExpectedGeneration: 1}},
		{"S8 running no admin", "occupied", TriggerForceRelease,
			GuardInput{InstanceStatus: "running", IsAdminOverride: false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Apply(SeatTransitions, tc.from, tc.trigger, tc.input)
			if !errors.Is(err, ErrGuardRejected) {
				t.Fatalf("want ErrGuardRejected, got %v", err)
			}
		})
	}
}

func TestSeat_TerminalStates(t *testing.T) {
	if !IsTerminal(SeatTransitions, "recycled") {
		t.Error("recycled should be terminal")
	}
	for _, state := range []string{"idle", "reserved", "occupied", "heartbeat_lost", "released"} {
		if IsTerminal(SeatTransitions, state) {
			t.Errorf("%s should NOT be terminal", state)
		}
	}
}

func TestSeat_LeaseGenerationPreventsStaleHeartbeat(t *testing.T) {
	// Stale heartbeat with old generation should fail.
	_, err := Apply(SeatTransitions, "occupied", TriggerHeartbeat,
		GuardInput{LeaseGeneration: 0, ExpectedGeneration: 1})
	if !errors.Is(err, ErrGuardRejected) {
		t.Fatal("stale heartbeat should be rejected")
	}
	// Correct generation should pass.
	_, err = Apply(SeatTransitions, "occupied", TriggerHeartbeat,
		GuardInput{LeaseGeneration: 1, ExpectedGeneration: 1})
	if err != nil {
		t.Fatalf("valid heartbeat should pass: %v", err)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Cascade Tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestCascade_S7TriggersR18(t *testing.T) {
	rules := CascadesFor("S7")
	if len(rules) != 1 {
		t.Fatalf("S7 should have 1 cascade, got %d", len(rules))
	}
	if rules[0].TargetMachine != "room_instance" || rules[0].TargetTrigger != TriggerSeatLost {
		t.Errorf("S7 cascade: want room_instance/seat_lost, got %s/%s",
			rules[0].TargetMachine, rules[0].TargetTrigger)
	}
	// Verify R18 actually handles seat_lost from running.
	result, err := Apply(InstanceTransitions, "running", TriggerSeatLost, GuardInput{})
	if err != nil {
		t.Fatalf("R18 should accept seat_lost: %v", err)
	}
	if result.To != "blocked" {
		t.Errorf("R18 should go to blocked, got %s", result.To)
	}
}

func TestCascade_R3TriggersTaskAndSeat(t *testing.T) {
	rules := CascadesFor("R3")
	if len(rules) != 2 {
		t.Fatalf("R3 should have 2 cascades (task + seat), got %d", len(rules))
	}
	var gotTask, gotSeat bool
	for _, r := range rules {
		if r.TargetMachine == "task" && r.TargetTrigger == TriggerInstanceCompleted {
			gotTask = true
		}
		if r.TargetMachine == "seat" && r.TargetTrigger == TriggerInstanceDone {
			gotSeat = true
		}
	}
	if !gotTask || !gotSeat {
		t.Errorf("R3 cascades: task=%v seat=%v", gotTask, gotSeat)
	}
}

func TestCascade_InstanceFailedCascadesToTaskAndSeat(t *testing.T) {
	// R5, R13, R15, R19, R20 should all cascade to task (instance_failed) + seat (instance_done).
	for _, id := range []string{"R5", "R13", "R15", "R19", "R20"} {
		rules := CascadesFor(id)
		var gotTask, gotSeat bool
		for _, r := range rules {
			if r.TargetMachine == "task" && r.TargetTrigger == TriggerInstanceFailed {
				gotTask = true
			}
			if r.TargetMachine == "seat" && r.TargetTrigger == TriggerInstanceDone {
				gotSeat = true
			}
		}
		if !gotTask {
			t.Errorf("%s should cascade to task/instance_failed", id)
		}
		if !gotSeat {
			t.Errorf("%s should cascade to seat/instance_done", id)
		}
	}
}

func TestCascade_T7CascadesToInstance(t *testing.T) {
	rules := CascadesFor("T7")
	if len(rules) != 1 {
		t.Fatalf("T7 should have 1 cascade, got %d", len(rules))
	}
	if rules[0].TargetMachine != "room_instance" || rules[0].TargetTrigger != TriggerAbandon {
		t.Errorf("T7 cascade: want room_instance/abandon, got %s/%s",
			rules[0].TargetMachine, rules[0].TargetTrigger)
	}
}

func TestCascade_AbandonDoesNotCascadeToTask(t *testing.T) {
	// R7, R9, R11 are abandon-triggered fails. Per spec, "abandon 由 Task 下发，不回传".
	for _, id := range []string{"R7", "R9", "R11"} {
		rules := CascadesFor(id)
		for _, r := range rules {
			if r.TargetMachine == "task" {
				t.Errorf("%s should not cascade to task (abandon comes from task)", id)
			}
		}
	}
}
