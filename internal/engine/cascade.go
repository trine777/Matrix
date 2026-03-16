package engine

// CascadeRule defines a cross-machine side effect triggered by a transition.
type CascadeRule struct {
	SourceID      string // transition ID that triggers the cascade (e.g. "S7")
	TargetMachine string // "task", "room_instance", or "seat"
	TargetTrigger string // trigger to fire on the target machine
}

// Cascades defines all cross-machine event propagation rules (§4 of state-machines.md).
var Cascades = []CascadeRule{
	// Seat → RoomInstance
	{SourceID: "S7", TargetMachine: "room_instance", TargetTrigger: TriggerSeatLost},

	// RoomInstance → Task
	{SourceID: "R3", TargetMachine: "task", TargetTrigger: TriggerInstanceCompleted},
	{SourceID: "R5", TargetMachine: "task", TargetTrigger: TriggerInstanceFailed},
	{SourceID: "R13", TargetMachine: "task", TargetTrigger: TriggerInstanceFailed},
	{SourceID: "R15", TargetMachine: "task", TargetTrigger: TriggerInstanceFailed},
	{SourceID: "R19", TargetMachine: "task", TargetTrigger: TriggerInstanceFailed},
	{SourceID: "R20", TargetMachine: "task", TargetTrigger: TriggerInstanceFailed},

	// Task → RoomInstance (abandon cascade)
	{SourceID: "T7", TargetMachine: "room_instance", TargetTrigger: TriggerAbandon},

	// RoomInstance → Seat (instance done releases seats)
	{SourceID: "R3", TargetMachine: "seat", TargetTrigger: TriggerInstanceDone},
	{SourceID: "R5", TargetMachine: "seat", TargetTrigger: TriggerInstanceDone},
	{SourceID: "R7", TargetMachine: "seat", TargetTrigger: TriggerInstanceDone},
	{SourceID: "R9", TargetMachine: "seat", TargetTrigger: TriggerInstanceDone},
	{SourceID: "R11", TargetMachine: "seat", TargetTrigger: TriggerInstanceDone},
	{SourceID: "R13", TargetMachine: "seat", TargetTrigger: TriggerInstanceDone},
	{SourceID: "R15", TargetMachine: "seat", TargetTrigger: TriggerInstanceDone},
	{SourceID: "R19", TargetMachine: "seat", TargetTrigger: TriggerInstanceDone},
	{SourceID: "R20", TargetMachine: "seat", TargetTrigger: TriggerInstanceDone},

	// Rejected → restart is internal to Task (T10 → T12), no cross-machine cascade.
}

// CascadesFor returns all cascade rules triggered by the given transition ID.
func CascadesFor(transitionID string) []CascadeRule {
	var rules []CascadeRule
	for _, c := range Cascades {
		if c.SourceID == transitionID {
			rules = append(rules, c)
		}
	}
	return rules
}
