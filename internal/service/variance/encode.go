package variance

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
)

// outcomePayload is the wire shape for metrics_events.payload.
// Keep flat so SQL-level filters on event_type + payload->>'success'
// stay cheap for debugging.
type outcomePayload struct {
	Success       bool        `json:"success"`
	DurationMS    int64       `json:"duration_ms,omitempty"`
	FailureKind   FailureKind `json:"failure_kind,omitempty"`
	FailureReason string      `json:"failure_reason,omitempty"`
	TaskID        string      `json:"task_id,omitempty"`
	InstanceID    string      `json:"instance_id,omitempty"`
}

func marshalOutcome(out RunOutcome) ([]byte, error) {
	return json.Marshal(outcomePayload{
		Success:       out.Success,
		DurationMS:    out.DurationMS,
		FailureKind:   out.FailureKind,
		FailureReason: out.FailureReason,
		TaskID:        out.TaskID,
		InstanceID:    out.InstanceID,
	})
}

func unmarshalOutcome(payload []byte) (RunOutcome, error) {
	var p outcomePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return RunOutcome{}, err
	}
	return RunOutcome{
		Success:       p.Success,
		DurationMS:    p.DurationMS,
		FailureKind:   p.FailureKind,
		FailureReason: p.FailureReason,
		TaskID:        p.TaskID,
		InstanceID:    p.InstanceID,
	}, nil
}

// defaultEventID produces a 16-hex-byte random id with the "evt-" prefix,
// matching the existing generateID("evt-") convention used elsewhere in
// matrix without importing the service package (avoids a dependency cycle).
func defaultEventID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "evt-met-" + hex.EncodeToString(b[:])
}
