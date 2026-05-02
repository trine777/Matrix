// Package d35 is the orchestration layer for D35-aware meetings (Stoa).
//
// Scope (α):
//   - Meeting lifecycle: create / seating / running / integrating /
//     pending_decision / resolved / restarted / terminated
//   - Human interventions: pick_resolution / reject_all / force_inject /
//     emergency_stop / restart
//   - State-machine integration via internal/service/fsm (Meeting FSM)
//   - Lock acquisition via internal/service/agent_lock (M8)
//
// Out of scope (γ): Solo Branch, abandon path, experience extraction,
// alignment_gate middleware, full chair endpoints.
//
// Deliberate non-refactor: this package layers atop the existing
// internal/service.DiscussionService instead of replacing it. Existing
// 7 room types' behavior is unchanged. ARCH-001's "package per service"
// goal is honored at orientation level (D35 lives in d35/), with the
// 1314-LOC discussion_service refactor deferred to γ.
package d35

import (
	"errors"
	"time"

	"github.com/windborneos/matrix/internal/service/fsm"
)

// MeetingForm enumerates the discussion shapes per architecture v2.3.
// Mirrors the CHECK constraint added by migration 023b.
type MeetingForm string

const (
	FormConsensusBuilding MeetingForm = "consensus_building"
	FormDeliberation      MeetingForm = "deliberation"
	FormReview            MeetingForm = "review"
	FormDebate            MeetingForm = "debate"
	FormBrainstorm        MeetingForm = "brainstorm"
	FormRetrospective     MeetingForm = "retrospective"
	FormExploratory       MeetingForm = "exploratory"
)

// IsValid reports whether the form is one of the seven canonical values.
func (f MeetingForm) IsValid() bool {
	switch f {
	case FormConsensusBuilding, FormDeliberation, FormReview, FormDebate,
		FormBrainstorm, FormRetrospective, FormExploratory:
		return true
	}
	return false
}

// CreateMeetingReq is the input to Service.CreateMeeting.
type CreateMeetingReq struct {
	Topic              string
	MeetingForm        MeetingForm
	ExpectedOutputType string // delegated to existing CreateTopic
	OwnerID            string
	BindingScope       []string // area_ids
	TimeBoxSoft        time.Time
	TimeBoxHard        time.Time
}

// MeetingHandle identifies a meeting in subsequent calls. Mirrors the
// underlying room_instance + topic relationship.
type MeetingHandle struct {
	MeetingID  string // = room_instances.instance_id
	TopicID    string
	D35State   fsm.MeetingState
	Status     string
	Form       MeetingForm
	CreatedAt  time.Time
}

// PickResolutionReq archives a decision picked by the human.
type PickResolutionReq struct {
	MeetingID   string
	CandidateID string
	Rationale   string // ≥20 chars (DB CHECK enforces)
	DecidedBy   string // human user_id
}

// RejectAllReq registers a human reject-all on the 3 candidates.
type RejectAllReq struct {
	MeetingID  string
	NextAction string // α: "restart" only; γ adds "solo"
	Reason     string
}

// ForceInjectReq is a human supplementary speech (bypasses mic).
type ForceInjectReq struct {
	MeetingID string
	Content   string
	Author    string // user_id
}

// EmergencyStopReq is the safety override.
type EmergencyStopReq struct {
	MeetingID string
	Reason    string
	IssuedBy  string
}

// --- errors -----------------------------------------------------------------

// ErrMeetingNotFound — no room_instance with the given id (or it lacks
// d35_state, i.e. is a non-D35 room).
var ErrMeetingNotFound = errors.New("d35: meeting not found")

// ErrInvalidMeetingForm — meeting_form is not one of the 7 canonical values.
var ErrInvalidMeetingForm = errors.New("d35: invalid meeting_form")

// ErrInvalidStateTransition — current d35_state does not allow the requested operation.
var ErrInvalidStateTransition = errors.New("d35: invalid state transition")

// ErrRationaleTooShort — pick_resolution rationale must be ≥20 chars.
var ErrRationaleTooShort = errors.New("d35: rationale must be at least 20 characters")

// ErrUnsupportedInAlpha — feature is gated to γ release.
var ErrUnsupportedInAlpha = errors.New("d35: feature not implemented in α (γ scope)")
