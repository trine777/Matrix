package d35

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/windborneos/matrix/internal/service/fsm"
)

// CreateMeeting creates a D35-aware room_instance + topic in a single
// transaction. The instance starts in d35_state='draft' and the
// underlying tasks/room_instances rows are minimally populated; further
// fixtures (room_definition, requester) are caller-provided via existing
// Matrix services in production.
//
// α scope: this minimal helper does direct INSERTs against the schema
// landed by migrations 023..027. It bypasses the legacy DiscussionService
// CreateTopic path because Stoa meetings have a different lifecycle
// (D35 14-state FSM vs the existing 4-phase model).
func (s *Service) CreateMeeting(
	ctx context.Context,
	req CreateMeetingReq,
	roomDefinitionID string, // existing room_definition that classifies as D35
) (*MeetingHandle, error) {
	if !req.MeetingForm.IsValid() {
		return nil, ErrInvalidMeetingForm
	}
	if strings.TrimSpace(req.Topic) == "" {
		return nil, fmt.Errorf("d35: topic required")
	}
	if req.OwnerID == "" {
		return nil, fmt.Errorf("d35: owner_id required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	topicID := genID("topic")
	taskID := genID("task")
	instanceID := genID("inst")

	// 1. Topic (mig 003 schema; D35 columns added by 023b are nullable).
	if _, err := tx.Exec(ctx, `
		INSERT INTO topics (
			topic_id, title, question, expected_output_type, owner_id, confirmed
		) VALUES ($1, $2, $3, $4, $5, true)
	`, topicID, req.Topic, req.Topic, req.ExpectedOutputType, req.OwnerID); err != nil {
		return nil, fmt.Errorf("d35: insert topic: %w", err)
	}

	// 2. Task (mig 001 schema). idempotency_key must be unique; derive
	// from instance_id which is itself a fresh genID.
	if _, err := tx.Exec(ctx, `
		INSERT INTO tasks (
			task_id, task_type, requester_id, idempotency_key, input_payload,
			matched_room_definition_id
		) VALUES ($1, 'd35_meeting', $2, $1||'_idem', $3::jsonb, $4)
	`, taskID, req.OwnerID,
		fmt.Sprintf(`{"topic":%q,"meeting_form":%q}`, req.Topic, req.MeetingForm),
		roomDefinitionID); err != nil {
		return nil, fmt.Errorf("d35: insert task: %w", err)
	}

	// 3. Room instance with D35 columns set. d35_state starts at 'draft'.
	// topic_id is wired so downstream PickResolution / EmergencyStop can
	// trace back to the topic without an extra join.
	bindingScopeJSON := bindingScopeAsJSON(req.BindingScope)
	if _, err := tx.Exec(ctx, `
		INSERT INTO room_instances (
			instance_id, room_definition_id, task_id, topic_id, requester_id,
			revision, workflow_path, path_resolution,
			meeting_form, d35_state, time_box_soft, time_box_hard
		) VALUES (
			$1, $2, $3, $4, $5,
			1, 'd35_default', '{}'::jsonb,
			$6, 'draft', $7, $8
		)
	`,
		instanceID, roomDefinitionID, taskID, topicID, req.OwnerID,
		string(req.MeetingForm),
		nullableTime(req.TimeBoxSoft), nullableTime(req.TimeBoxHard),
	); err != nil {
		return nil, fmt.Errorf("d35: insert room_instance: %w", err)
	}

	// 4. (binding_scope persistence is on the resolution row when picked,
	//    not on the meeting itself — meeting just carries its scope intent
	//    forward via topic. We log it for downstream Phase E archive use.)
	_ = bindingScopeJSON

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("d35: commit create: %w", err)
	}

	return &MeetingHandle{
		MeetingID: instanceID,
		TopicID:   topicID,
		D35State:  fsm.MeetingDraft,
		Status:    "running",
		Form:      req.MeetingForm,
		CreatedAt: time.Now(),
	}, nil
}

// EnterSeating transitions a draft meeting to seating phase. After this,
// agents may JoinSeatWithAgentLockAtomic.
func (s *Service) EnterSeating(ctx context.Context, meetingID string) (fsm.MeetingState, error) {
	return s.transition(ctx, meetingID, fsm.EvStartSeating)
}

// StartRunning marks the meeting as running (called by chair after
// self-check passes that all expected seats are filled).
func (s *Service) StartRunning(ctx context.Context, meetingID string) (fsm.MeetingState, error) {
	return s.transition(ctx, meetingID, fsm.EvAllSeatedSelfCheck)
}

// CloseTopic moves running → integrating. Phase F will then trigger
// recording_service + proposal_gen asynchronously and return 3 candidates.
func (s *Service) CloseTopic(ctx context.Context, meetingID string) (fsm.MeetingState, error) {
	return s.transition(ctx, meetingID, fsm.EvCloseTopic)
}

// MarkCandidatesReturned is called by the proposal_gen orchestrator
// (Phase F) after 3 candidates are produced. integrating → pending_decision.
func (s *Service) MarkCandidatesReturned(ctx context.Context, meetingID string) (fsm.MeetingState, error) {
	return s.transition(ctx, meetingID, fsm.EvCandidatesReturned)
}

// GetState returns the current meeting handle.
func (s *Service) GetState(ctx context.Context, meetingID string) (*MeetingHandle, error) {
	return s.loadHandle(ctx, s.pool, meetingID)
}

// transition is the common path: open tx, apply FSM event, commit.
func (s *Service) transition(
	ctx context.Context,
	meetingID string,
	event fsm.MeetingEvent,
) (fsm.MeetingState, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	next, err := s.applyTransition(ctx, tx, meetingID, event)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("d35: commit transition: %w", err)
	}
	return next, nil
}

// --- helpers ----------------------------------------------------------------

func genID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func nullableTime(t time.Time) interface{} {
	if t.IsZero() {
		return nil
	}
	return t
}

func bindingScopeAsJSON(scope []string) string {
	if len(scope) == 0 {
		return "[]"
	}
	out := "["
	for i, s := range scope {
		if i > 0 {
			out += ","
		}
		// Naive escape; production should use json.Marshal. For α this is internal.
		out += fmt.Sprintf("%q", s)
	}
	return out + "]"
}
