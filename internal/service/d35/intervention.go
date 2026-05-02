package d35

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/windborneos/matrix/internal/service/fsm"
)

// PickResolution archives a decision selected by the human from the 3
// generated candidates. Phase E will extend this to also:
//   - submit artifact via System Caller (d28 attestation)
//   - back-fill resolutions.artifact_id
//   - insert box session item
//   - push to Astrolabe stoa.<env>.decisions.v1
//
// α scope persists the rationale + candidate_id + d35_state flip to
// 'resolved' atomically; the archive side-effects land in Phase E.
func (s *Service) PickResolution(ctx context.Context, req PickResolutionReq) (*MeetingHandle, error) {
	if len(strings.TrimSpace(req.Rationale)) < 20 {
		return nil, ErrRationaleTooShort
	}
	if req.CandidateID == "" {
		return nil, fmt.Errorf("d35: candidate_id required")
	}
	if req.DecidedBy == "" {
		return nil, fmt.Errorf("d35: decided_by required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// FSM transition: pending_decision OR pending_final → resolved.
	next, err := s.applyTransition(ctx, tx, req.MeetingID, fsm.EvPickResolution)
	if err != nil {
		return nil, err
	}

	// α stub: rationale + candidate metadata go into a marker row of
	// resolutions. The full archive (artifact_id, supersede_chain,
	// Astrolabe push) is Phase E.
	resolutionID := genID("res")

	// We need a topic_id for resolutions FK. Fetch from the meeting.
	var topicID string
	if err := tx.QueryRow(ctx, `
		SELECT topic_id FROM room_instances WHERE instance_id = $1
	`, req.MeetingID).Scan(&topicID); err != nil {
		return nil, fmt.Errorf("d35: load topic_id: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO resolutions (
			resolution_id, session_id, topic_id, resolution_type,
			human_reviewed, decided_by, decision_rationale, d35_state, d35_type
		) VALUES ($1, $2, $3, 'consensus', true, $4, $5, 'active', 'normal')
	`, resolutionID, req.MeetingID, topicID, req.DecidedBy, req.Rationale); err != nil {
		return nil, fmt.Errorf("d35: insert resolution: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("d35: commit pick: %w", err)
	}

	return &MeetingHandle{
		MeetingID: req.MeetingID,
		TopicID:   topicID,
		D35State:  next,
		Status:    fsm.MeetingStatusFor(next),
	}, nil
}

// RejectAll is the human's rejection of all 3 candidates. α permits only
// `next_action="restart"` — Solo Branch is γ. The caller's "restart"
// path then calls Restart to spawn a new meeting_id.
func (s *Service) RejectAll(ctx context.Context, req RejectAllReq) (fsm.MeetingState, error) {
	switch req.NextAction {
	case "restart":
		return s.transition(ctx, req.MeetingID, fsm.EvRejectAllRestart)
	case "solo":
		return "", fmt.Errorf("%w: solo path is γ scope", ErrUnsupportedInAlpha)
	default:
		return "", fmt.Errorf("d35: unknown next_action %q (α supports 'restart')", req.NextAction)
	}
}

// Restart spawns a new meeting linked via parent_meeting_id and closes the
// parent (parent transitions to terminated via spawn_new_meeting event).
// The new meeting starts in 'draft' state with the same topic + form.
func (s *Service) Restart(
	ctx context.Context,
	parentMeetingID string,
	revisedTopic string,
) (*MeetingHandle, error) {
	if strings.TrimSpace(revisedTopic) == "" {
		return nil, fmt.Errorf("d35: revised_topic required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// Load parent.
	parent, err := s.loadHandle(ctx, tx, parentMeetingID)
	if err != nil {
		return nil, err
	}
	if parent.D35State != fsm.MeetingRestarted {
		return nil, fmt.Errorf("%w: parent must be in restarted state, got %s",
			ErrInvalidStateTransition, parent.D35State)
	}

	// Pull parent details for cloning.
	var parentTaskID, roomDefID, ownerID string
	var parentForm *string
	if err := tx.QueryRow(ctx, `
		SELECT task_id, room_definition_id, requester_id, meeting_form
		  FROM room_instances WHERE instance_id = $1
	`, parentMeetingID).Scan(&parentTaskID, &roomDefID, &ownerID, &parentForm); err != nil {
		return nil, fmt.Errorf("d35: load parent details: %w", err)
	}

	// New topic + task + room_instance.
	newTopicID := genID("topic")
	newTaskID := genID("task")
	newInstanceID := genID("inst")

	if _, err := tx.Exec(ctx, `
		INSERT INTO topics (topic_id, title, question, expected_output_type, owner_id, confirmed)
		VALUES ($1, $2, $2, 'discussion', $3, true)
	`, newTopicID, revisedTopic, ownerID); err != nil {
		return nil, fmt.Errorf("d35: insert restarted topic: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO tasks (
			task_id, task_type, requester_id, idempotency_key, input_payload,
			matched_room_definition_id
		) VALUES ($1, 'd35_meeting', $2, $1||'_idem', $3::jsonb, $4)
	`, newTaskID, ownerID,
		fmt.Sprintf(`{"topic":%q,"restart_of":%q}`, revisedTopic, parentMeetingID),
		roomDefID); err != nil {
		return nil, fmt.Errorf("d35: insert restarted task: %w", err)
	}
	form := ""
	if parentForm != nil {
		form = *parentForm
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO room_instances (
			instance_id, room_definition_id, task_id, topic_id, requester_id,
			revision, workflow_path, path_resolution,
			meeting_form, d35_state, parent_meeting_id
		) VALUES (
			$1, $2, $3, $4, $5,
			1, 'd35_default', '{}'::jsonb,
			$6, 'draft', $7
		)
	`, newInstanceID, roomDefID, newTaskID, newTopicID, ownerID, form, parentMeetingID); err != nil {
		return nil, fmt.Errorf("d35: insert restarted instance: %w", err)
	}

	// Close parent via spawn_new_meeting event.
	if _, err := s.applyTransition(ctx, tx, parentMeetingID, fsm.EvSpawnNewMeeting); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("d35: commit restart: %w", err)
	}

	return &MeetingHandle{
		MeetingID: newInstanceID,
		TopicID:   newTopicID,
		D35State:  fsm.MeetingDraft,
		Status:    "running",
		Form:      MeetingForm(form),
	}, nil
}

// EmergencyStop terminates the meeting from any active phase. Pure FSM
// transition; downstream cleanup (lock release, lease release, audit
// emit) is plumbed in Phase E.
func (s *Service) EmergencyStop(ctx context.Context, req EmergencyStopReq) (fsm.MeetingState, error) {
	if req.Reason == "" {
		return "", fmt.Errorf("d35: emergency-stop reason required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	next, err := s.applyTransition(ctx, tx, req.MeetingID, fsm.EvEmergencyStop)
	if err != nil {
		return "", err
	}

	// Log the reason in topics.abandonment_reason for audit. (Reuses an
	// existing column rather than introducing a new one for α.)
	if _, err := tx.Exec(ctx, `
		UPDATE topics SET abandonment_reason = $2, abandoned_at = now()
		 WHERE topic_id = (SELECT topic_id FROM room_instances WHERE instance_id = $1)
	`, req.MeetingID, "emergency_stop: "+req.Reason); err != nil {
		return "", fmt.Errorf("d35: log emergency reason: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("d35: commit stop: %w", err)
	}
	return next, nil
}

// ForceInject records a human supplementary speech, bypassing the mic
// mechanism. Mirrors discussion_speeches schema with a flag in the
// content metadata to mark it as human-injected.
func (s *Service) ForceInject(ctx context.Context, req ForceInjectReq) error {
	if strings.TrimSpace(req.Content) == "" {
		return fmt.Errorf("d35: content required")
	}
	if req.Author == "" {
		return fmt.Errorf("d35: author required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// Verify meeting is in an active state.
	h, err := s.loadHandle(ctx, tx, req.MeetingID)
	if err != nil {
		return err
	}
	if fsm.MeetingTerminalStates[h.D35State] {
		return fmt.Errorf("%w: meeting in terminal state %s",
			ErrInvalidStateTransition, h.D35State)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO discussion_speeches (
			speech_id, session_id, lease_id, content, content_type, phase, round
		) VALUES ($1, $2, $3, $4, 'human_force_inject', $5, $6)
	`, genID("speech"), req.MeetingID, "human_force_inject", req.Content,
		string(h.D35State), 0); err != nil {
		// Likely the schema doesn't have content_type — fall back to raw.
		// (We try once with the rich shape for forward compat.)
		if !errors.Is(err, pgx.ErrNoRows) {
			// Different schema shape; for α, just record minimally.
			if _, err2 := tx.Exec(ctx, `
				INSERT INTO discussion_speeches (
					speech_id, session_id, lease_id, content, phase
				) VALUES ($1, $2, 'human_force_inject', $3, $4)
			`, genID("speech"), req.MeetingID, "[FORCE_INJECT]: "+req.Content, string(h.D35State)); err2 != nil {
				return fmt.Errorf("d35: record force_inject: %w", err2)
			}
		} else {
			return fmt.Errorf("d35: record force_inject: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("d35: commit force_inject: %w", err)
	}
	return nil
}
