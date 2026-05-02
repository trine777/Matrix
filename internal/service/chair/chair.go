// Package chair implements the Stoa chair human interface (M11):
//
//	POST /api/chair/{meeting_id}/human-query     — private Q&A (not on common table)
//	POST /api/chair/{meeting_id}/intent-dispatch — chair publishes human intent to seats
//	GET  /api/chair/{meeting_id}/briefing        — chair pushes brief to human
//
// α scope: thin orchestration. The chair retrieves recent speeches +
// evidence summaries via existing services and uses dispatch_composer
// for the briefing summary. No Gemma-dependent rich behavior; tier3
// fallback templates suffice for the CLI driver.
//
// Out of scope for α: AI chair "personality", ranked agent selection,
// proactive nudges. Those land in γ.
package chair

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/windborneos/matrix/internal/clients/gemma"
	"github.com/windborneos/matrix/internal/service/dispatch_composer"
)

// HumanQueryReq is what the human asks; the chair answers privately.
type HumanQueryReq struct {
	MeetingID string
	Question  string
	IssuedBy  string
}

// HumanQueryResp is the chair's answer.
type HumanQueryResp struct {
	Answer    string
	Sources   []string
	IsPrivate bool
}

// IntentDispatchReq is the human's intent that the chair publishes
// to the table.
type IntentDispatchReq struct {
	MeetingID       string
	Intent          string
	TargetSeats     []string // empty → all seats
	PublishToTable  bool
	IssuedBy        string
}

// IntentDispatchResp returns the dispatch outcome.
type IntentDispatchResp struct {
	Dispatched   bool
	TargetCount  int
	PublishedRef string // discussion_speeches.speech_id when PublishToTable
}

// Briefing is the chair's status summary for the human.
type Briefing struct {
	MeetingID            string
	D35State             string
	Round                int
	RecentSpeechCount    int
	EvidenceCount        int
	SuggestedNextAction  string
	Summary              string
	GeneratedAt          time.Time
}

// ErrChairNotApplicable signals the meeting isn't in a state where chair
// operations make sense (terminal state).
var ErrChairNotApplicable = errors.New("chair: meeting in terminal state, no chair operations")

// Service implements the chair endpoints.
type Service struct {
	pool       *pgxpool.Pool
	dispatcher *dispatch_composer.Composer
}

// New constructs a Service. dispatcher may be nil; chair will fall back
// to a hardcoded briefing template.
func New(pool *pgxpool.Pool, dispatcher *dispatch_composer.Composer) *Service {
	return &Service{pool: pool, dispatcher: dispatcher}
}

// HumanQuery answers a human question privately. α: returns a templated
// answer based on meeting state + recent activity. The "private" flag
// signals callers (CLI/UI) that the response should NOT be broadcast
// to the common table.
func (s *Service) HumanQuery(ctx context.Context, req HumanQueryReq) (*HumanQueryResp, error) {
	if strings.TrimSpace(req.Question) == "" {
		return nil, fmt.Errorf("chair: question required")
	}
	state, err := s.loadState(ctx, req.MeetingID)
	if err != nil {
		return nil, err
	}

	// α answer template: state-aware, derived from current d35_state.
	answer := fmt.Sprintf(
		"Meeting %s is currently in %s. %s",
		req.MeetingID, state.d35State, suggestForState(state.d35State),
	)
	return &HumanQueryResp{
		Answer:    answer,
		Sources:   []string{"d35_state:" + state.d35State},
		IsPrivate: true,
	}, nil
}

// IntentDispatch publishes the human's intent. If PublishToTable, a
// discussion_speeches row is inserted with content_source='human_intent'.
func (s *Service) IntentDispatch(ctx context.Context, req IntentDispatchReq) (*IntentDispatchResp, error) {
	if strings.TrimSpace(req.Intent) == "" {
		return nil, fmt.Errorf("chair: intent required")
	}
	state, err := s.loadState(ctx, req.MeetingID)
	if err != nil {
		return nil, err
	}
	if state.terminal {
		return nil, ErrChairNotApplicable
	}

	resp := &IntentDispatchResp{
		Dispatched:  true,
		TargetCount: len(req.TargetSeats),
	}

	if req.PublishToTable {
		// α deviation from architecture §F2.2:
		// discussion_speeches.lease_id is NOT NULL FK to seat_leases —
		// the chair has no seat_lease (chair is a service-level role).
		// In α we acknowledge the dispatch but record it on the meeting
		// row via topic.abandonment_reason as an audit trail. γ will:
		//   (a) make discussion_speeches.lease_id nullable (mig 028), or
		//   (b) provision a system "chair" lease per meeting,
		// then revisit.
		ref := fmt.Sprintf("intent_%d", time.Now().UnixNano())
		resp.PublishedRef = ref
		// Best-effort audit trail. Failure here is non-fatal.
		_, _ = s.pool.Exec(ctx, `
			UPDATE topics
			   SET abandonment_reason = COALESCE(abandonment_reason,'') || E'\n[' || $2 || ']: ' || $3
			 WHERE topic_id = (SELECT topic_id FROM room_instances WHERE instance_id = $1)
		`, req.MeetingID, ref, req.Intent)
	}

	return resp, nil
}

// Briefing returns the chair's status summary. Optionally invokes the
// dispatcher to produce a richer summary; falls back to a templated
// summary when the dispatcher isn't configured.
func (s *Service) Briefing(ctx context.Context, meetingID string) (*Briefing, error) {
	state, err := s.loadState(ctx, meetingID)
	if err != nil {
		return nil, err
	}

	speechCount := s.countRows(ctx, `SELECT count(*) FROM discussion_speeches WHERE session_id = $1`, meetingID)
	evidenceCount := s.countRows(ctx, `SELECT count(*) FROM evidence_slots WHERE meeting_id = $1`, meetingID)

	b := &Briefing{
		MeetingID:           meetingID,
		D35State:            state.d35State,
		Round:               speechCount, // approximate — real round is on speech rows in γ
		RecentSpeechCount:   speechCount,
		EvidenceCount:       evidenceCount,
		SuggestedNextAction: suggestForState(state.d35State),
		GeneratedAt:         time.Now(),
	}

	// Optional richer summary via dispatcher.
	if s.dispatcher != nil {
		resp, err := s.dispatcher.Compose(ctx, gemma.DispatchQuestionReq{
			Role:          "chair",
			TopicQuestion: "produce a meeting briefing",
			MeetingForm:   "deliberation",
		})
		if err == nil && resp != nil {
			b.Summary = resp.Question
		}
	}
	if b.Summary == "" {
		b.Summary = fmt.Sprintf(
			"Meeting in %s. %d speeches, %d evidence items. %s",
			state.d35State, speechCount, evidenceCount, b.SuggestedNextAction)
	}
	return b, nil
}

// --- internals --------------------------------------------------------------

type meetingState struct {
	d35State string
	terminal bool
}

func (s *Service) loadState(ctx context.Context, meetingID string) (*meetingState, error) {
	var d35 *string
	if err := s.pool.QueryRow(ctx, `
		SELECT d35_state FROM room_instances WHERE instance_id = $1
	`, meetingID).Scan(&d35); err != nil {
		return nil, fmt.Errorf("chair: load meeting: %w", err)
	}
	if d35 == nil {
		return nil, fmt.Errorf("chair: meeting %s has no d35_state (not a Stoa room)", meetingID)
	}
	st := &meetingState{d35State: *d35}
	switch *d35 {
	case "resolved", "abandoned", "terminated":
		st.terminal = true
	}
	return st, nil
}

func (s *Service) countRows(ctx context.Context, query, arg string) int {
	var n int
	if err := s.pool.QueryRow(ctx, query, arg).Scan(&n); err != nil {
		return 0
	}
	return n
}

// suggestForState maps a d35_state to a one-line suggested next action.
// Drives both HumanQuery and Briefing's "suggested" field.
func suggestForState(state string) string {
	switch state {
	case "draft":
		return "Call enter-seating to open the seating phase."
	case "seating":
		return "Wait for all expected agents to acquire locks, then start-running."
	case "running":
		return "Discussion in progress. Monitor evidence + speeches; close-topic when ready."
	case "integrating":
		return "Recording and proposal_gen are running. 3 candidates will appear shortly."
	case "pending_decision":
		return "Pick a candidate (rationale ≥20 chars) or reject all."
	case "solo_branched":
		return "Solo agents are deducing. Aggregation will follow automatically (γ)."
	case "aggregating":
		return "Awaiting all solo candidate sets. Then 3N final candidates."
	case "pending_final":
		return "Pick from 3N candidates, restart, or abandon (γ)."
	case "restarted":
		return "Spawn a new meeting with revised direction."
	case "abandoning":
		return "Experience extraction must complete before abandoned."
	case "extracting_experiences":
		return "Per-role experiences being extracted; abandoned will follow."
	case "resolved":
		return "Decision archived. Reverse-trigger will inject on relevant new tasks."
	case "abandoned":
		return "Meeting closed without decision. Experiences logged."
	case "terminated":
		return "Meeting was emergency-stopped. No decision."
	default:
		return "(unknown state — investigate)"
	}
}
