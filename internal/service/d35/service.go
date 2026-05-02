package d35

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/windborneos/matrix/internal/service/fsm"
)

// Service orchestrates D35-aware meetings. Composed against:
//   - DB pool for room_instances/resolutions writes
//   - Meeting FSM for state validation
//
// Phase E will add: decision_library, evidence_slot, astrolabe client.
// Phase F will add: recording_service, proposal_gen.
// Phase G will add: flywheel.reverse_trigger.
type Service struct {
	pool *pgxpool.Pool
}

// New constructs a Service. The pool must point at the Matrix DB with
// migrations 001..027 applied.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// loadHandle fetches the current state of a meeting from room_instances.
// Returns ErrMeetingNotFound if the row is absent or has NULL d35_state
// (i.e. it's a non-D35 room).
func (s *Service) loadHandle(ctx context.Context, q pgxQuerier, meetingID string) (*MeetingHandle, error) {
	var (
		topicID   *string
		d35State  *string
		status    string
		form      *string
	)
	err := q.QueryRow(ctx, `
		SELECT topic_id, d35_state, status, meeting_form
		  FROM room_instances
		 WHERE instance_id = $1
	`, meetingID).Scan(&topicID, &d35State, &status, &form)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMeetingNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("d35: load handle: %w", err)
	}
	if d35State == nil {
		// Not a D35 meeting (legacy room).
		return nil, ErrMeetingNotFound
	}
	h := &MeetingHandle{
		MeetingID: meetingID,
		D35State:  fsm.MeetingState(*d35State),
		Status:    status,
	}
	if topicID != nil {
		h.TopicID = *topicID
	}
	if form != nil {
		h.Form = MeetingForm(*form)
	}
	return h, nil
}

// applyTransition runs the Meeting FSM for (current, event), then
// persists the new d35_state + corresponding D21 status to room_instances.
// Caller is responsible for transaction lifecycle.
func (s *Service) applyTransition(
	ctx context.Context,
	tx pgx.Tx,
	meetingID string,
	event fsm.MeetingEvent,
) (fsm.MeetingState, error) {
	h, err := s.loadHandle(ctx, tx, meetingID)
	if err != nil {
		return "", err
	}
	next, err := fsm.MeetingTransition(h.D35State, event)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidStateTransition, err)
	}
	nextStatus := fsm.MeetingStatusFor(next)
	if _, err := tx.Exec(ctx, `
		UPDATE room_instances
		   SET d35_state = $1,
		       status    = $2,
		       updated_at = now()
		 WHERE instance_id = $3
	`, string(next), nextStatus, meetingID); err != nil {
		return "", fmt.Errorf("d35: persist transition: %w", err)
	}
	return next, nil
}

// pgxQuerier is the minimal interface satisfied by both *pgxpool.Pool
// and pgx.Tx — used by helpers that don't care which.
type pgxQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}
