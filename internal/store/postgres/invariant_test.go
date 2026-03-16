package pgstore

import (
	"strings"
	"testing"
)

// W1 fields per entity, from persistence.md §13.
// Any UPDATE SET clause that mentions a W1 field is a spec violation.

var taskW1Fields = []string{
	"task_id", "task_type", "requester_id", "idempotency_key",
	"input_payload", "requested_room_key", "created_at", "intent_hint",
}

var roomInstanceW1Fields = []string{
	"instance_id", "room_definition_id", "task_id", "requester_id",
	"revision", "workflow_path", "path_resolution", "created_at",
}

var seatW1Fields = []string{
	"seat_id", "instance_id", "created_at",
}

// allUpdateSQL collects every SQL constant that contains "UPDATE ... SET".
// These are the only statements that can mutate existing rows.
var allUpdateSQL = map[string]string{
	// tasks
	"updateTaskStatus":           updateTaskStatus,
	"setMatchedRoomDefinition":   setMatchedRoomDefinition,
	"updateTaskReviewRef":        updateTaskReviewRef,
	"updateTaskDerivedCaches":    updateTaskDerivedCaches,
	// room_instances
	"updateRoomInstanceStatus":     updateRoomInstanceStatus,
	"updateRoomInstanceNode":       updateRoomInstanceNode,
	"setRoomInstanceBlocked":       setRoomInstanceBlocked,
	"clearRoomInstanceBlocked":     clearRoomInstanceBlocked,
	"setRoomInstanceFailed":        setRoomInstanceFailed,
	"updateRoomInstanceRetryCount": updateRoomInstanceRetryCount,
	"updateRoomInstanceMemory":     updateRoomInstanceMemory,
	"updateRoomInstanceGateStatus": updateRoomInstanceGateStatus,
	// seats
	"updateSeatStatus": updateSeatStatus,
	"reserveSeat":      reserveSeat,
	"occupySeat":       occupySeat,
	"updateHeartbeat":  updateHeartbeat,
	"takeoverSeat":     takeoverSeat,
	"releaseSeat":      releaseSeat,
}

// extractSetClause returns the "SET ... WHERE" portion of an UPDATE statement.
func extractSetClause(sql string) string {
	upper := strings.ToUpper(sql)
	setIdx := strings.Index(upper, "SET ")
	if setIdx < 0 {
		return ""
	}
	whereIdx := strings.Index(upper[setIdx:], "WHERE ")
	if whereIdx < 0 {
		return sql[setIdx:]
	}
	return sql[setIdx : setIdx+whereIdx]
}

func TestW1_TaskFieldsNeverInUpdateSET(t *testing.T) {
	for name, sql := range allUpdateSQL {
		if !strings.Contains(strings.ToLower(sql), "tasks") {
			continue
		}
		setClause := extractSetClause(sql)
		for _, field := range taskW1Fields {
			// "matched_room_definition_id" UPDATE is SO-guarded (WHERE IS NULL), not W1-guarded.
			// But it's not in taskW1Fields, so no exception needed.
			if strings.Contains(setClause, field) {
				t.Errorf("%s: SET clause modifies W1 field %q: %s", name, field, setClause)
			}
		}
	}
}

func TestW1_RoomInstanceFieldsNeverInUpdateSET(t *testing.T) {
	for name, sql := range allUpdateSQL {
		if !strings.Contains(strings.ToLower(sql), "room_instances") {
			continue
		}
		setClause := extractSetClause(sql)
		for _, field := range roomInstanceW1Fields {
			if strings.Contains(setClause, field) {
				t.Errorf("%s: SET clause modifies W1 field %q: %s", name, field, setClause)
			}
		}
	}
}

func TestW1_SeatFieldsNeverInUpdateSET(t *testing.T) {
	for name, sql := range allUpdateSQL {
		if !strings.Contains(strings.ToLower(sql), "seats") {
			continue
		}
		setClause := extractSetClause(sql)
		for _, field := range seatW1Fields {
			if strings.Contains(setClause, field) {
				t.Errorf("%s: SET clause modifies W1 field %q: %s", name, field, setClause)
			}
		}
	}
}

func TestW1_ArtifactsHaveNoUpdateQueries(t *testing.T) {
	for name, sql := range allUpdateSQL {
		if strings.Contains(strings.ToLower(sql), "artifacts") {
			t.Errorf("%s: artifacts are fully W1 (append-only) but has UPDATE: %s", name, sql)
		}
	}
}

func TestW1_ReviewRecordsHaveNoUpdateQueries(t *testing.T) {
	for name, sql := range allUpdateSQL {
		if strings.Contains(strings.ToLower(sql), "review_records") {
			t.Errorf("%s: review_records are fully W1 (append-only) but has UPDATE: %s", name, sql)
		}
	}
}

func TestW1_EventLogsHaveNoUpdateQueries(t *testing.T) {
	for name, sql := range allUpdateSQL {
		if strings.Contains(strings.ToLower(sql), "execution_event_logs") {
			t.Errorf("%s: event_logs are fully W1 (append-only) but has UPDATE: %s", name, sql)
		}
	}
}

func TestSO_MatchedRoomDefinitionHasNullGuard(t *testing.T) {
	// The SQL must contain "WHERE ... matched_room_definition_id IS NULL"
	// to enforce set-once semantics at the database level.
	sql := setMatchedRoomDefinition
	if !strings.Contains(sql, "matched_room_definition_id IS NULL") {
		t.Errorf("SetMatchedRoomDefinition SQL missing IS NULL guard: %s", sql)
	}
}

func TestW1_DefinitionAssetsOnlyUpdateStatus(t *testing.T) {
	// Definition asset UPDATE queries should only SET status and archived_at.
	// Collected from definitions.sql.go.
	defUpdates := map[string]string{
		"updateSkillSpecStatus":        updateSkillSpecStatus,
		"updateCellSpecStatus":         updateCellSpecStatus,
		"updateNodeTemplateStatus":     updateNodeTemplateStatus,
		"updateWorkflowTemplateStatus": updateWorkflowTemplateStatus,
		"updatePetalStatus":            updatePetalStatus,
		"updateRoomDefinitionStatus":   updateRoomDefinitionStatus,
	}

	allowedFields := map[string]bool{
		"status":      true,
		"archived_at": true,
	}

	for name, sql := range defUpdates {
		setClause := extractSetClause(sql)
		// Parse field names from "SET field1 = ..., field2 = ..."
		// Remove "SET " prefix, then split on ","
		stripped := strings.TrimPrefix(strings.TrimSpace(setClause), "SET ")
		assignments := strings.Split(stripped, ",")
		for _, a := range assignments {
			a = strings.TrimSpace(a)
			eqIdx := strings.Index(a, "=")
			if eqIdx < 0 {
				continue
			}
			field := strings.TrimSpace(a[:eqIdx])
			if !allowedFields[field] {
				t.Errorf("%s: SET clause modifies non-status field %q (all definition fields except status are W1)", name, field)
			}
		}
	}
}
