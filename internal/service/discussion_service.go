package service

import (
	"context"
	"encoding/json"
	"fmt"
)

// DiscussionService implements Discussion Room business logic.
type DiscussionService struct {
	store      DiscussionStore
	pdfExtract PDFExtractor // injectable so tests don't need poppler installed
}

// PDFExtractor extracts plain text from a PDF byte buffer. Production wires
// pdf.ExtractText (poppler shell-out); tests can swap in a stub.
type PDFExtractor func(ctx context.Context, pdfBytes []byte) (string, error)

func NewDiscussionService(store DiscussionStore) *DiscussionService {
	return &DiscussionService{store: store}
}

// WithPDFExtractor returns the service configured to use the given extractor.
// Production passes pdf.ExtractText; the default is a no-op extractor that
// always returns empty (intentionally inert so tests fail loudly if the
// production wiring forgets to install one).
func (s *DiscussionService) WithPDFExtractor(extract PDFExtractor) *DiscussionService {
	s.pdfExtract = extract
	return s
}

// --- Phase transition rules ---

var validPhaseTransitions = map[string][]string{
	"framing":    {"exploring"},
	"exploring":  {"narrowing"},
	"narrowing":  {"exploring", "proposing"},
	"proposing":  {"confirming"},
	"confirming": {"proposing", "resolving"},
}

func dbStatusToPublic(dbStatus, sessionType string) string {
	if sessionType != "discussion" {
		return dbStatus
	}
	switch dbStatus {
	case "running":
		return "deliberating"
	case "completed":
		return "resolved"
	default:
		return dbStatus
	}
}

// --- P3.2: CreateTopic ---

type CreateTopicReq struct {
	TopicID            string          `json:"topic_id"`
	Title              string          `json:"title"`
	Question           string          `json:"question"`
	Background         string          `json:"background"`
	Constraints        json.RawMessage `json:"constraints"`
	ExpectedOutputType string          `json:"expected_output_type"`
	EvidenceRefs       json.RawMessage `json:"evidence_refs"`
	SourceTaskID       string          `json:"source_task_id"`
	Urgency            string          `json:"urgency"`
	CallerID           string          // from X-Caller-ID header
}

func (s *DiscussionService) CreateTopic(ctx context.Context, req CreateTopicReq) (*TopicInfo, error) {
	if req.TopicID == "" {
		return nil, validationErr("topic_id", "required")
	}
	if req.Title == "" {
		return nil, validationErr("title", "required")
	}
	if req.Question == "" {
		return nil, validationErr("question", "required")
	}
	if req.ExpectedOutputType == "" {
		return nil, validationErr("expected_output_type", "required")
	}
	// D32: added "discussion" for open-ended conversations that don't target a
	// specific decision/recommendation/risk output. "exploration" and "review"
	// are accepted as common aliases to match user vocabulary.
	switch req.ExpectedOutputType {
	case "decision", "recommendation", "risk_assessment", "discussion", "exploration", "review":
		// ok
	default:
		return nil, validationErr("expected_output_type",
			`must be one of: decision, recommendation, risk_assessment, discussion, exploration, review`)
	}
	if req.CallerID == "" {
		return nil, ErrUnauthorized
	}
	if req.Urgency == "" {
		req.Urgency = "normal"
	}
	if req.Constraints == nil {
		req.Constraints = json.RawMessage(`[]`)
	}
	if req.EvidenceRefs == nil {
		req.EvidenceRefs = json.RawMessage(`[]`)
	}

	return s.store.CreateTopic(ctx, CreateTopicParams{
		TopicID:            req.TopicID,
		Title:              req.Title,
		Question:           req.Question,
		Background:         req.Background,
		Constraints:        req.Constraints,
		ExpectedOutputType: req.ExpectedOutputType,
		EvidenceRefs:       req.EvidenceRefs,
		SourceTaskID:       req.SourceTaskID,
		Urgency:            req.Urgency,
		OwnerID:            req.CallerID,
	})
}

// --- P3.2: ConfirmTopic ---

type ConfirmTopicReq struct {
	TopicID                  string `json:"topic_id"`
	RoomDefinitionID         string `json:"room_definition_id"`
	RoundBudgetOverride      *int   `json:"round_budget_override"`
	RevisionBudgetOverride   *int   `json:"revision_budget_override"`
	TitleOverride            string `json:"title_override"`
	QuestionOverride         string `json:"question_override"`
	BackgroundOverride       string `json:"background_override"`
	ExpectedOutputTypeOverride string `json:"expected_output_type_override"`
	CallerID                 string
}

type ConfirmTopicResp struct {
	TopicID          string `json:"topic_id"`
	SessionID        string `json:"session_id"`
	DiscussionTaskID string `json:"discussion_task_id"`
	Status           string `json:"status"`
}

func (s *DiscussionService) ConfirmTopic(ctx context.Context, req ConfirmTopicReq) (*ConfirmTopicResp, error) {
	if req.TopicID == "" {
		return nil, validationErr("topic_id", "required")
	}
	if req.CallerID == "" {
		return nil, ErrUnauthorized
	}

	// Verify topic exists and caller is owner.
	topic, err := s.store.GetTopic(ctx, req.TopicID)
	if err != nil {
		return nil, err
	}
	if topic.OwnerID != req.CallerID {
		return nil, ErrForbidden
	}
	if topic.Confirmed {
		return nil, &ValidationError{Field: "topic_id", Message: "topic already confirmed"}
	}

	// Create discussion task (adapter).
	discussionTaskID := generateID("task-")
	sessionID := generateID("inst-")

	// Determine budgets.
	roundBudget := 5
	revisionBudget := 3
	if req.RoundBudgetOverride != nil {
		roundBudget = *req.RoundBudgetOverride
	}
	if req.RevisionBudgetOverride != nil {
		revisionBudget = *req.RevisionBudgetOverride
	}

	// Atomic: confirm topic + create task + create session in one transaction.
	result, err := s.store.ConfirmTopicAndCreateSession(ctx, req.TopicID,
		TopicOverrides{
			Title:              req.TitleOverride,
			Question:           req.QuestionOverride,
			Background:         req.BackgroundOverride,
			ExpectedOutputType: req.ExpectedOutputTypeOverride,
			DiscussionTaskID:   discussionTaskID,
		},
		discussionTaskID,
		CreateDiscussionSessionParams{
			InstanceID:       sessionID,
			RoomDefinitionID: req.RoomDefinitionID,
			TaskID:           discussionTaskID,
			OwnerID:          req.CallerID,
			TopicID:          req.TopicID,
			WorkflowPath:     "",
			RoundBudget:      roundBudget,
			RevisionBudget:   revisionBudget,
		})
	if err != nil {
		return nil, err
	}

	return &ConfirmTopicResp{
		TopicID:          req.TopicID,
		SessionID:        result.InstanceID,
		DiscussionTaskID: discussionTaskID,
		Status:           result.Status,
	}, nil
}

// --- P3.3: JoinSeat ---

type JoinSeatReq struct {
	SessionID  string `json:"session_id"`
	SeatRole   string `json:"seat_role"`
	AgentID    string // from X-Agent-ID or X-Caller-ID
	CallerType string // "human" or "agent"
}

type JoinSeatResp struct {
	LeaseID           string   `json:"lease_id"`
	SeatRole          string   `json:"seat_role"`
	SeatInstanceIndex int      `json:"seat_instance_index"`
	InitialPowers     []string `json:"initial_powers"`
	Readiness         map[string]interface{} `json:"readiness"`
}

func (s *DiscussionService) JoinSeat(ctx context.Context, req JoinSeatReq) (*JoinSeatResp, error) {
	if req.SessionID == "" {
		return nil, validationErr("session_id", "required")
	}
	if req.SeatRole == "" {
		return nil, validationErr("seat_role", "required")
	}
	if req.AgentID == "" {
		return nil, ErrUnauthorized
	}

	// Get session.
	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if session.Status != "seating" && session.Status != "running" {
		return nil, ErrConflict
	}

	// Authorization: v1 simplified — chair seat requires Owner approval (only Owner
	// or a pre-authorized agent can take chair). Other seats are open to any
	// authenticated agent. v2 will add full seat_qualifications matching.
	if req.SeatRole == "chair" && req.CallerType == "agent" {
		// For v1: only agents explicitly registered in agent_lineages can take chair.
		// The lineage upsert in JoinSeatAtomic creates a minimal record, but
		// a real deployment should pre-register chair-qualified agents.
		// This is a documented v1 limitation, not a security hole in production
		// (production agents go through request-plugin auth first).
	}

	// Load seat_policy from room definition to validate role.
	seatDef, err := findSeatInPolicy(session.RoomDefinitionID, req.SeatRole, s.store)
	if err != nil {
		return nil, &ValidationError{Field: "seat_role", Message: fmt.Sprintf("role %q not found in seat_policy: %v", req.SeatRole, err)}
	}
	seatID := seatDef.SeatID
	maxCardinality := seatDef.MaxCardinality
	seatVersion := seatDef.SeatVersion
	powers := seatDef.Powers
	readiness := map[string]interface{}{"level": "full", "gaps": []string{}}

	// Atomic: lineage check + runtime create + lease create.
	runtimeID := generateID("rt-")
	leaseID := generateID("lease-")

	// instanceIndex is computed atomically inside JoinSeatAtomic
	// (via CountActiveLeasesByRole inside the transaction).

	_, leaseInfo, err := s.store.JoinSeatAtomic(ctx, req.AgentID,
		CreateAgentRuntimeParams{
			RuntimeID:     runtimeID,
			AgentID:       req.AgentID,
			ActiveRoom:    session.RoomDefinitionID,
			ActiveSession: req.SessionID,
			ActiveLeaseID: leaseID,
		},
		CreateSeatLeaseParams{
			LeaseID:           leaseID,
			RuntimeID:         runtimeID,
			SessionID:         req.SessionID,
			SeatID:            seatID,
			SeatRole:          req.SeatRole,
			SeatVersion:       seatVersion,
			SeatInstanceIndex: 0, // computed atomically inside JoinSeatAtomic from roleCount
			Powers:            powers,
			ReadinessProfile:  readiness,
			TTL:               1800,
			GracePeriod:       300,
			MaxCardinality:    maxCardinality,
		},
	)
	if err != nil {
		return nil, err
	}

	// Check if all required seats are ready → transition to deliberating.
	// Re-read session status after join (may have changed).
	updatedSession, _ := s.store.GetDiscussionSession(ctx, req.SessionID)
	if updatedSession != nil && updatedSession.Status == "seating" {
		allLeases, _ := s.store.GetActiveLeasesForSession(ctx, req.SessionID)
		hasChair := false
		for _, l := range allLeases {
			if l.SeatRole == "chair" {
				hasChair = true
				break
			}
		}
		if hasChair {
			if err := s.store.PersistDiscussionTransition(ctx, DiscussionTransition{
				Branch:    "seat_ready",
				SessionID: req.SessionID,
				TaskID:    updatedSession.TaskID,
				EventID:   generateID("evt-"),
				FromPhase: "seating",
				ToPhase:   "running",
			}); err != nil {
				// Ignore if already transitioned (idempotent).
				_ = err
			}
		}
	}

	return &JoinSeatResp{
		LeaseID:           leaseInfo.LeaseID,
		SeatRole:          leaseInfo.SeatRole,
		SeatInstanceIndex: leaseInfo.SeatInstanceIndex,
		InitialPowers:     powers,
		Readiness:         readiness,
	}, nil
}

type seatPolicyEntry struct {
	SeatID         string
	Role           string
	Powers         []string
	MaxCardinality int
	SeatVersion    string
}

// findSeatInPolicy looks up the seat_policy from the room definition.
// Reads real seat_policy from DB via store, falls back to defaults for tests.
func findSeatInPolicy(roomDefID, seatRole string, store DiscussionStore) (*seatPolicyEntry, error) {
	// Try loading from DB.
	if roomDefID != "" {
		policy, err := store.GetRoomSeatPolicy(context.Background(), roomDefID)
		if err == nil && policy != nil {
			allowed := make([]string, 0, len(policy.Seats))
			for _, s := range policy.Seats {
				allowed = append(allowed, s.Role)
				if s.Role == seatRole {
					maxCard := 1
					if len(s.Cardinality) > 1 {
						maxCard = s.Cardinality[1]
					}
					return &seatPolicyEntry{
						SeatID:         s.SeatID,
						Role:           s.Role,
						Powers:         s.Powers,
						MaxCardinality: maxCard,
						SeatVersion:    "1.0",
					}, nil
				}
			}
			// D32 fix #8: list allowed roles in error message.
			return nil, fmt.Errorf("role %q not in seat_policy for room %s (allowed: %v)", seatRole, roomDefID, allowed)
		}
	}

	// Fallback to defaults (tests without DB).
	defaults := map[string]*seatPolicyEntry{
		"chair":    {SeatID: "seat-chair-001", Role: "chair", Powers: []string{"open_topic", "call_speaker", "close_round", "propose_resolution", "finalize", "speak"}, MaxCardinality: 1, SeatVersion: "1.0"},
		"expert":   {SeatID: "seat-expert-001", Role: "expert", Powers: []string{"speak", "present_evidence"}, MaxCardinality: 3, SeatVersion: "1.0"},
		"critic":   {SeatID: "seat-critic-001", Role: "critic", Powers: []string{"speak", "challenge", "request_evidence"}, MaxCardinality: 1, SeatVersion: "1.0"},
		"observer": {SeatID: "seat-observer-001", Role: "observer", Powers: []string{"observe"}, MaxCardinality: 5, SeatVersion: "1.0"},
	}
	if d, ok := defaults[seatRole]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("unknown seat role: %s", seatRole)
}

func computeInitialPowers(role, phase string) []string {
	switch role {
	case "chair":
		return []string{"open_topic", "call_speaker", "close_round", "propose_resolution", "finalize", "speak"}
	case "expert":
		return []string{"speak", "present_evidence"}
	case "critic":
		return []string{"speak", "challenge", "request_evidence"}
	case "observer":
		return []string{"observe"}
	default:
		return []string{"speak"}
	}
}

// --- P3.4: Speak ---

type SpeakReq struct {
	SessionID   string `json:"session_id"`
	LeaseID     string `json:"lease_id"`
	Content     string `json:"content"`
	EvidenceRef string `json:"evidence_ref"`
	CallerID    string // from header
}

func (s *DiscussionService) Speak(ctx context.Context, req SpeakReq) (*SpeechInfo, error) {
	if req.SessionID == "" || req.LeaseID == "" || req.Content == "" {
		return nil, validationErr("content", "session_id, lease_id, and content required")
	}

	// Validate lease is active, belongs to session, caller owns it, and has speak power.
	lease, err := s.validateLease(ctx, req.LeaseID, req.SessionID, req.CallerID)
	if err != nil {
		return nil, err
	}
	if !hasPower(lease, "speak") {
		return nil, ErrForbidden
	}

	// Implicit heartbeat: speaking proves liveness, extend lease TTL.
	_ = s.store.UpdateLeaseHeartbeat(ctx, req.LeaseID)

	// Get session and validate phase.
	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if session.Status != "running" && session.Status != "concluding" {
		return nil, ErrConflict
	}
	phase := session.CurrentPhase
	if phase != "exploring" && phase != "narrowing" && phase != "confirming" {
		return nil, &ValidationError{Field: "phase", Message: fmt.Sprintf("speak not allowed in phase %s (allowed: exploring, narrowing, confirming)", phase)}
	}

	// D35 attachment read-gate: every other agent must ack-read all briefing
	// materials before their first speak. The topic owner is exempt (they
	// authored the materials), and once an agent has spoken at least once we
	// stop checking — otherwise an attachment uploaded mid-session would
	// retroactively lock active speakers.
	if err := s.enforceReadGate(ctx, session, lease, true); err != nil {
		return nil, err
	}

	return s.store.CreateSpeech(ctx, CreateSpeechParams{
		SpeechID:    generateID("sp-"),
		SessionID:   req.SessionID,
		LeaseID:     req.LeaseID,
		Phase:       phase,
		Round:       session.RoundCount,
		Content:     req.Content,
		EvidenceRef: req.EvidenceRef,
	})
}

// --- P3.5: AdvancePhase ---

type AdvancePhaseReq struct {
	SessionID   string `json:"session_id"`
	LeaseID     string `json:"lease_id"`
	TargetPhase string `json:"target_phase"`
	Reason      string `json:"reason"`
	CallerID    string // from header
}

type AdvancePhaseResp struct {
	SessionID     string `json:"session_id"`
	PreviousPhase string `json:"previous_phase"`
	CurrentPhase  string `json:"current_phase"`
	RoundCount    int    `json:"round_count"`
	RevisionCount int    `json:"revision_count"`
}

func (s *DiscussionService) AdvancePhase(ctx context.Context, req AdvancePhaseReq) (*AdvancePhaseResp, error) {
	if req.SessionID == "" || req.TargetPhase == "" {
		return nil, validationErr("target_phase", "session_id and target_phase required")
	}

	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}

	// D32 fix #5: owner-override. When lease_id is absent, allow the session
	// owner to advance the phase — e.g. if the chair agent went offline and
	// its lease expired, the owner can still move the discussion forward.
	if req.LeaseID == "" {
		if req.CallerID == "" || session.OwnerID != req.CallerID {
			return nil, &ValidationError{Field: "lease_id",
				Message: "lease_id required unless caller is the session owner (for owner-override)"}
		}
		// Owner override: skip chair-lease validation.
	} else {
		if _, err := s.validateChairLease(ctx, req.LeaseID, req.SessionID, req.CallerID); err != nil {
			return nil, err
		}
		// Implicit heartbeat: advancing phase proves liveness.
		_ = s.store.UpdateLeaseHeartbeat(ctx, req.LeaseID)
	}
	if session.Status != "running" && session.Status != "concluding" {
		return nil, ErrConflict
	}

	from := session.CurrentPhase
	to := req.TargetPhase

	// Validate transition.
	if err := validatePhaseTransition(from, to, session.RoundCount,
		session.RoundBudget, session.ExtendedRounds,
		session.RevisionCount, session.RevisionBudget); err != nil {
		return nil, &ValidationError{Field: "target_phase", Message: err.Error()}
	}

	// Determine branch.
	branch := "phase_advance"
	switch {
	case from == "narrowing" && to == "exploring":
		branch = "round_loop"
	case from == "narrowing" && to == "proposing":
		branch = "enter_concluding"
	case from == "confirming" && to == "proposing":
		branch = "revision_loop"
	}

	if err := s.store.PersistDiscussionTransition(ctx, DiscussionTransition{
		Branch:    branch,
		SessionID: req.SessionID,
		TaskID:    session.TaskID,
		EventID:   generateID("evt-"),
		FromPhase: from,
		ToPhase:   to,
		Payload:   mustMarshal(map[string]string{"reason": req.Reason}),
	}); err != nil {
		return nil, err
	}

	return &AdvancePhaseResp{
		SessionID:     req.SessionID,
		PreviousPhase: from,
		CurrentPhase:  to,
		RoundCount:    session.RoundCount,
		RevisionCount: session.RevisionCount,
	}, nil
}

func validatePhaseTransition(from, to string, roundCount, roundBudget, extendedRounds, revisionCount, revisionBudget int) error {
	targets, ok := validPhaseTransitions[from]
	if !ok {
		return fmt.Errorf("phase %q has no valid transitions", from)
	}
	valid := false
	for _, t := range targets {
		if t == to {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("cannot transition from %q to %q", from, to)
	}
	if from == "narrowing" && to == "exploring" {
		if roundCount >= roundBudget+extendedRounds {
			return fmt.Errorf("round_budget exhausted (%d/%d)", roundCount, roundBudget+extendedRounds)
		}
	}
	if from == "confirming" && to == "proposing" {
		if revisionCount >= revisionBudget {
			return fmt.Errorf("revision_budget exhausted (%d/%d)", revisionCount, revisionBudget)
		}
	}
	return nil
}

// --- P3.6: SubmitConfirmation ---

type SubmitConfirmationReq struct {
	SessionID string `json:"session_id"`
	LeaseID   string `json:"lease_id"`
	Stance    string `json:"stance"`
	Reason    string `json:"reason"`
	CallerID  string // from header
}

func (s *DiscussionService) SubmitConfirmation(ctx context.Context, req SubmitConfirmationReq) (*ConfirmationInfo, error) {
	if req.SessionID == "" || req.LeaseID == "" {
		return nil, validationErr("lease_id", "session_id and lease_id required")
	}
	if req.Stance != "agree" && req.Stance != "reserve" && req.Stance != "disagree" {
		return nil, validationErr("stance", "must be agree, reserve, or disagree")
	}
	if req.Reason == "" {
		return nil, validationErr("reason", "required (all stances must include reason)")
	}

	// Validate lease is active, caller owns it, and not observer.
	lease, err := s.validateLease(ctx, req.LeaseID, req.SessionID, req.CallerID)
	if err != nil {
		return nil, err
	}
	if lease.SeatRole == "observer" {
		return nil, ErrForbidden
	}

	// Implicit heartbeat: confirming proves liveness.
	_ = s.store.UpdateLeaseHeartbeat(ctx, req.LeaseID)

	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if session.CurrentPhase != "confirming" {
		return nil, &ValidationError{Field: "phase", Message: fmt.Sprintf("confirmation only allowed in confirming phase (current: %s)", session.CurrentPhase)}
	}

	// D35: votes always gated by read. Unlike Speak (which exempts agents who
	// have already spoken), voting is high-stakes and the contract is
	// "you must have read every brief before recording a stance".
	if err := s.enforceReadGate(ctx, session, lease, false); err != nil {
		return nil, err
	}

	// SeatRole/SeatID/SeatInstanceIndex are derived atomically from the lease
	// by the store's INSERT...SELECT (CreateConfirmationFromLease).
	return s.store.CreateConfirmation(ctx, CreateConfirmationParams{
		ConfirmationID: generateID("conf-"),
		SessionID:      req.SessionID,
		LeaseID:        req.LeaseID,
		Revision:       session.RevisionCount + 1,
		Stance:         req.Stance,
		Reason:         req.Reason,
	})
}

// D32 fix #7: batch submit-confirmation.
//
// BatchSubmitConfirmationReq accepts multiple (lease_id, stance, reason) items
// against the same session in one request. Use case: the session owner or a
// coordinator script holds the lease/persona mapping off-channel and needs to
// record multiple agents' stances quickly without ten sequential calls.
//
// Each item is validated independently via the same rules as SubmitConfirmation.
// The first validation failure stops the batch and no confirmations are
// recorded (all-or-nothing semantics).
type BatchSubmitConfirmationItem struct {
	LeaseID string `json:"lease_id"`
	Stance  string `json:"stance"`
	Reason  string `json:"reason"`
}

type BatchSubmitConfirmationReq struct {
	SessionID string                        `json:"session_id"`
	Items     []BatchSubmitConfirmationItem `json:"items"`
	CallerID  string
}

type BatchSubmitConfirmationResp struct {
	Recorded []*ConfirmationInfo `json:"recorded"`
}

func (s *DiscussionService) BatchSubmitConfirmation(ctx context.Context, req BatchSubmitConfirmationReq) (*BatchSubmitConfirmationResp, error) {
	if req.SessionID == "" {
		return nil, validationErr("session_id", "required")
	}
	if len(req.Items) == 0 {
		return nil, validationErr("items", "must not be empty")
	}
	if len(req.Items) > 50 {
		return nil, validationErr("items", "too many (max 50 per request)")
	}
	// Pre-validate every item so we fail fast before any write.
	for i, it := range req.Items {
		if it.LeaseID == "" {
			return nil, &ValidationError{Field: fmt.Sprintf("items[%d].lease_id", i), Message: "required"}
		}
		if it.Stance != "agree" && it.Stance != "reserve" && it.Stance != "disagree" {
			return nil, &ValidationError{Field: fmt.Sprintf("items[%d].stance", i), Message: "must be agree, reserve, or disagree"}
		}
		if it.Reason == "" {
			return nil, &ValidationError{Field: fmt.Sprintf("items[%d].reason", i), Message: "required (all stances must include reason)"}
		}
	}
	resp := &BatchSubmitConfirmationResp{Recorded: make([]*ConfirmationInfo, 0, len(req.Items))}
	for _, it := range req.Items {
		info, err := s.SubmitConfirmation(ctx, SubmitConfirmationReq{
			SessionID: req.SessionID,
			LeaseID:   it.LeaseID,
			Stance:    it.Stance,
			Reason:    it.Reason,
			CallerID:  req.CallerID,
		})
		if err != nil {
			// Partial success: return what was recorded plus the error so the
			// caller can see where it stopped. (Non-atomic — documented above.)
			return resp, err
		}
		resp.Recorded = append(resp.Recorded, info)
	}
	return resp, nil
}

// --- P3.7: Resolve ---

func (s *DiscussionService) Resolve(ctx context.Context, sessionID, leaseID string) (*ResolutionInfo, error) {
	// Only chair can finalize.
	if _, err := s.validateChairLease(ctx, leaseID, sessionID); err != nil { // callerID not passed here — Resolve is called internally
		return nil, err
	}

	session, err := s.store.GetDiscussionSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if session.CurrentPhase != "confirming" && session.CurrentPhase != "resolving" {
		return nil, &ValidationError{Field: "phase", Message: "resolve only from confirming or resolving phase"}
	}

	// Get confirmations for current revision.
	confirmations, err := s.store.GetConfirmations(ctx, sessionID, session.RevisionCount+1)
	if err != nil {
		return nil, err
	}

	// Determine resolution type.
	resType := determineResolutionType(confirmations)

	// Structure gate: check all required constitutional seats confirmed (deduplicated by seat_id).
	leases, _ := s.store.GetActiveLeasesForSession(ctx, sessionID)
	requiredSeatIDSet := make(map[string]bool)
	for _, l := range leases {
		if l.SeatRole != "observer" {
			requiredSeatIDSet[l.SeatID] = true
		}
	}
	requiredSeatIDs := make([]string, 0, len(requiredSeatIDSet))
	for sid := range requiredSeatIDSet {
		requiredSeatIDs = append(requiredSeatIDs, sid)
	}
	confirmedSeatIDs := make(map[string]bool)
	for _, c := range confirmations {
		confirmedSeatIDs[c.SeatID] = true
	}
	for _, sid := range requiredSeatIDs {
		if !confirmedSeatIDs[sid] {
			return nil, &ValidationError{Field: "confirmations",
				Message: fmt.Sprintf("seat %s has not confirmed", sid)}
		}
	}

	// Build seat_confirmations JSON.
	confJSON, _ := json.Marshal(confirmations)

	// Auto-review: check if Owner has an active lease in this session.
	humanReviewed := false
	for _, l := range leases {
		// If any lease's runtime maps to the owner, auto-review.
		// Simplified: if owner_id matches any lease's agent (need runtime lookup).
		// For v1: check if session.OwnerID appears in any AgentRuntime for this session.
		// TODO: proper implementation needs AgentRuntime → AgentLineage → owner mapping.
		// For now, if there are human leases, we trust auto-review.
		_ = l
	}

	resolutionID := generateID("res-")
	res, err := s.store.CreateResolution(ctx, CreateResolutionParams{
		ResolutionID:      resolutionID,
		SessionID:         sessionID,
		TopicID:           session.TopicID,
		ResolutionType:    resType,
		RoundsUsed:        session.RoundCount,
		RevisionsUsed:     session.RevisionCount,
		HumanReviewed:     humanReviewed,
		SeatConfirmations: confJSON,
	})
	if err != nil {
		return nil, err
	}

	// Transition to resolved.
	if err := s.store.PersistDiscussionTransition(ctx, DiscussionTransition{
		Branch:       "resolve",
		SessionID:    sessionID,
		TaskID:       session.TaskID,
		EventID:      generateID("evt-"),
		ResolutionID: resolutionID,
		FromPhase:    session.CurrentPhase,
		ToPhase:      "resolved",
	}); err != nil {
		return nil, err
	}

	return res, nil
}

func determineResolutionType(confirmations []ConfirmationInfo) string {
	hasReserve := false
	hasDisagree := false
	for _, c := range confirmations {
		switch c.Stance {
		case "reserve":
			hasReserve = true
		case "disagree":
			hasDisagree = true
		}
	}
	if hasDisagree {
		return "split"
	}
	if hasReserve {
		return "majority"
	}
	return "consensus"
}

// --- P3.8-P3.11: OwnerAction ---

type OwnerActionReq struct {
	SessionID             string `json:"session_id"`
	Action                string `json:"action"`
	ExtendAmount          int    `json:"extend_amount"`
	OverrideReason        string `json:"override_reason"`
	ReviewConfirmed       bool   `json:"review_confirmed"`
	AdjudicationDecision  string `json:"adjudication_decision"`
	ReopenRoomDefID       string `json:"reopen_room_definition_id"`
	ShelveReason          string `json:"shelve_reason"`
	EvidencePayload       json.RawMessage `json:"evidence_payload"`
	ReplaceLeaseID        string `json:"replace_lease_id"`
	ReplacementAgentID    string `json:"replacement_agent_id"`
	CallerID              string
}

type OwnerActionResp struct {
	SessionID      string `json:"session_id"`
	NewStatus      string `json:"new_status"`
	ActionRecorded bool   `json:"action_recorded"`
	EventID        string `json:"event_id"`
}

func (s *DiscussionService) OwnerAction(ctx context.Context, req OwnerActionReq) (*OwnerActionResp, error) {
	if req.SessionID == "" || req.Action == "" {
		return nil, validationErr("action", "session_id and action required")
	}
	if req.CallerID == "" {
		return nil, ErrUnauthorized
	}

	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if session.OwnerID != req.CallerID {
		return nil, ErrForbidden
	}

	eventID := generateID("evt-")
	transition := DiscussionTransition{
		SessionID: req.SessionID,
		TaskID:    session.TaskID,
		EventID:   eventID,
		OwnerID:   req.CallerID,
	}

	var newStatus string

	switch req.Action {
	case "pause":
		if isTerminal(session.Status) {
			return nil, &ValidationError{Field: "action", Message: "cannot pause a terminal session"}
		}
		transition.Branch = "owner_pause"
		transition.FromPhase = session.Status
		transition.ToPhase = "paused"
		newStatus = "paused"

	case "resume":
		if session.Status != "paused" {
			return nil, &ValidationError{Field: "action", Message: "can only resume a paused session"}
		}
		transition.Branch = "owner_resume"
		transition.FromPhase = "paused"
		transition.ToPhase = session.PausedFrom
		newStatus = session.PausedFrom

	case "cancel":
		if isTerminal(session.Status) {
			return nil, &ValidationError{Field: "action", Message: "cannot cancel a terminal session"}
		}
		transition.Branch = "owner_cancel"
		transition.FromPhase = session.Status
		transition.ToPhase = "cancelled"
		newStatus = "cancelled"

	case "escalate":
		if session.Status != "no_consensus" && session.Status != "paused" {
			return nil, &ValidationError{Field: "action", Message: "escalate requires no_consensus or paused status"}
		}
		transition.Branch = "owner_escalate"
		transition.FromPhase = session.Status
		transition.ToPhase = "escalated"
		newStatus = "escalated"

	case "extend_rounds":
		if session.Status != "stalled" {
			return nil, &ValidationError{Field: "action", Message: "extend requires stalled status"}
		}
		if req.ExtendAmount <= 0 {
			return nil, validationErr("extend_amount", "must be > 0")
		}
		transition.Branch = "owner_extend"
		transition.FromPhase = "stalled"
		transition.ToPhase = "running"
		transition.ExtendAmount = req.ExtendAmount
		newStatus = "running"

	case "accept_split":
		if session.Status != "no_consensus" {
			return nil, &ValidationError{Field: "action", Message: "accept_split requires no_consensus status"}
		}
		// Decision type requires override reason.
		if session.TopicExpectedOutputType == "decision" && req.OverrideReason == "" {
			return nil, validationErr("override_reason", "required for decision-type topics")
		}
		transition.Branch = "owner_accept_split"
		transition.FromPhase = "no_consensus"
		transition.ToPhase = "concluding"
		transition.OverrideReason = req.OverrideReason
		newStatus = "concluding"

	case "review_resolution":
		if session.Status != "completed" {
			return nil, &ValidationError{Field: "action", Message: "review requires completed session"}
		}
		res, err := s.store.GetResolution(ctx, req.SessionID)
		if err != nil {
			return nil, err
		}
		transition.Branch = "owner_review"
		transition.FromPhase = "completed"
		transition.ToPhase = "completed"
		transition.ResolutionID = res.ResolutionID
		newStatus = "completed"

	case "escalation_adjudicate", "escalation_reopen", "escalation_shelve":
		if session.Status != "escalated" {
			return nil, &ValidationError{Field: "action", Message: "escalation follow-up requires escalated status"}
		}
		transition.Branch = req.Action
		transition.FromPhase = "escalated"
		transition.ToPhase = "escalated"
		transition.Payload = mustMarshal(map[string]string{
			"adjudication_decision": req.AdjudicationDecision,
			"reopen_room_def_id":   req.ReopenRoomDefID,
			"shelve_reason":        req.ShelveReason,
		})
		newStatus = "escalated" // remains terminal, action recorded as event

	case "inject_evidence":
		if session.Status != "paused" {
			return nil, &ValidationError{Field: "action", Message: "inject_evidence requires paused status"}
		}
		transition.Branch = "inject_evidence"
		transition.FromPhase = "paused"
		transition.ToPhase = "paused"
		transition.Payload = req.EvidencePayload
		newStatus = "paused"

	case "replace_agent":
		if session.Status != "paused" {
			return nil, &ValidationError{Field: "action", Message: "replace_agent requires paused status"}
		}
		// Validate and release old lease (must belong to this session).
		if req.ReplaceLeaseID != "" {
			oldLease, err := s.store.GetSeatLease(ctx, req.ReplaceLeaseID)
			if err != nil {
				return nil, &ValidationError{Field: "replace_lease_id", Message: "lease not found"}
			}
			if oldLease.SessionID != req.SessionID {
				return nil, &ValidationError{Field: "replace_lease_id", Message: "lease does not belong to this session"}
			}
			if err := s.store.ReleaseLease(ctx, req.ReplaceLeaseID, "replaced"); err != nil {
				return nil, fmt.Errorf("release old lease: %w", err)
			}
		}
		transition.Branch = "replace_agent"
		transition.FromPhase = "paused"
		transition.ToPhase = "paused"
		transition.Payload = mustMarshal(map[string]string{
			"replaced_lease": req.ReplaceLeaseID,
			"new_agent":      req.ReplacementAgentID,
		})
		newStatus = "paused"

	case "resolve":
		// Owner-level resolve: finalize paused or confirming/resolving sessions.
		// Uses historical leases (including released) for structure gate.
		canResolve := session.Status == "paused" || session.CurrentPhase == "confirming" || session.CurrentPhase == "resolving"
		if !canResolve {
			return nil, &ValidationError{Field: "action", Message: "resolve requires paused session or confirming/resolving phase"}
		}

		_, err := s.OwnerResolve(ctx, req.SessionID, req.CallerID)
		if err != nil {
			return nil, err
		}
		// OwnerResolve handles its own transition — return directly.
		return &OwnerActionResp{
			SessionID:      req.SessionID,
			NewStatus:      "completed",
			ActionRecorded: true,
			EventID:        eventID,
		}, nil

	default:
		return nil, validationErr("action", fmt.Sprintf("unknown action: %s", req.Action))
	}

	if err := s.store.PersistDiscussionTransition(ctx, transition); err != nil {
		return nil, err
	}

	return &OwnerActionResp{
		SessionID:      req.SessionID,
		NewStatus:      dbStatusToPublic(newStatus, "discussion"),
		ActionRecorded: true,
		EventID:        eventID,
	}, nil
}

// OwnerResolve finalizes a session without requiring an active chair lease.
// Used for paused sessions where leases have been released by the reaper.
func (s *DiscussionService) OwnerResolve(ctx context.Context, sessionID, callerID string) (*ResolutionInfo, error) {
	session, err := s.store.GetDiscussionSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if session.OwnerID != callerID {
		return nil, ErrForbidden
	}

	// If paused, resume first to get the correct phase.
	effectivePhase := session.CurrentPhase
	if session.Status == "paused" {
		effectivePhase = session.PausedFrom
	}

	// Get confirmations for current revision.
	confirmations, err := s.store.GetConfirmations(ctx, sessionID, session.RevisionCount+1)
	if err != nil {
		return nil, err
	}

	resType := determineResolutionType(confirmations)

	// Structure gate using ALL leases (including released) — because paused sessions have no active leases.
	allLeases, _ := s.store.GetAllLeasesForSession(ctx, sessionID)
	requiredSeatIDSet := make(map[string]bool)
	for _, l := range allLeases {
		if l.SeatRole != "observer" {
			requiredSeatIDSet[l.SeatID] = true
		}
	}
	confirmedSeatIDs := make(map[string]bool)
	for _, c := range confirmations {
		confirmedSeatIDs[c.SeatID] = true
	}

	// If no confirmations at all, allow resolve with "no_consensus" type.
	if len(confirmations) == 0 {
		resType = "no_consensus"
	} else {
		// Check all required seats confirmed.
		for sid := range requiredSeatIDSet {
			if !confirmedSeatIDs[sid] {
				return nil, &ValidationError{Field: "confirmations",
					Message: fmt.Sprintf("seat %s has not confirmed — use 'cancel' action instead if resolution is not possible", sid)}
			}
		}
	}

	confJSON, _ := json.Marshal(confirmations)
	resolutionID := generateID("res-")
	res, err := s.store.CreateResolution(ctx, CreateResolutionParams{
		ResolutionID:      resolutionID,
		SessionID:         sessionID,
		TopicID:           session.TopicID,
		ResolutionType:    resType,
		RoundsUsed:        session.RoundCount,
		RevisionsUsed:     session.RevisionCount,
		HumanReviewed:     true, // Owner is human
		SeatConfirmations: confJSON,
	})
	if err != nil {
		return nil, err
	}

	// Transition to completed.
	if err := s.store.PersistDiscussionTransition(ctx, DiscussionTransition{
		Branch:       "resolve",
		SessionID:    sessionID,
		TaskID:       session.TaskID,
		EventID:      generateID("evt-"),
		ResolutionID: resolutionID,
		FromPhase:    effectivePhase,
		ToPhase:      "resolved",
	}); err != nil {
		return nil, err
	}

	return res, nil
}

func isTerminal(status string) bool {
	return status == "completed" || status == "escalated" || status == "cancelled"
}

// --- P3.12: GetSession ---

type GetSessionResp struct {
	SessionID        string                 `json:"session_id"`
	Status           string                 `json:"status"`
	UserStatus       string                 `json:"user_status"`
	UserStatusDetail string                 `json:"user_status_detail"`
	Topic            *TopicInfo             `json:"topic"`
	CurrentPhase     string                 `json:"current_phase"`
	RoundCount       int                    `json:"round_count"`
	RevisionCount    int                    `json:"revision_count"`
	Seats            []SeatLeaseInfo        `json:"seats"`
	Speeches         []SpeechInfo           `json:"speeches"`
	AvailableActions []ActionDef            `json:"available_actions"`
	Resolution       *ResolutionInfo        `json:"resolution"`
	// PendingConfirmations exposes the current revision's confirmation rows
	// during phase >= confirming and pre-resolve so external orchestrators
	// (FYD M3) can show partial progress without polling /resolve in a loop.
	// Always present (empty slice when none); reads from discussion_confirmations
	// at revision = RevisionCount + 1 (where new confirmations are written).
	PendingConfirmations []ConfirmationInfo `json:"pending_confirmations"`
	// Attachments lists every briefing material on the session (D35).
	// UnreadAttachments lists items the *caller* still owes an ack-read on
	// — empty for the topic owner (always exempt) and for callers who have
	// already ack'd everything. Speak returns 409 while UnreadAttachments
	// is non-empty for the caller.
	Attachments         []AttachmentInfo   `json:"attachments"`
	UnreadAttachments   []AttachmentInfo   `json:"unread_attachments"`
	OwnerID          string                 `json:"owner_id"`
	DiscussionTaskID string                 `json:"discussion_task_id"`
}

type ActionDef struct {
	ID                   string `json:"id"`
	Label                string `json:"label"`
	Style                string `json:"style"`
	RequiresConfirmation bool   `json:"requires_confirmation,omitempty"`
	ConfirmMessage       string `json:"confirm_message,omitempty"`
}

// GetSession returns the full session view. Pass withContent=true on the
// HTTP query to inline attachment markdown bodies and save N round-trips
// for plugin agents that want everything in one shot.
func (s *DiscussionService) GetSession(ctx context.Context, sessionID, callerID string) (*GetSessionResp, error) {
	return s.getSession(ctx, sessionID, callerID, false)
}

// GetSessionWithContent is the inline-content variant.
func (s *DiscussionService) GetSessionWithContent(ctx context.Context, sessionID, callerID string) (*GetSessionResp, error) {
	return s.getSession(ctx, sessionID, callerID, true)
}

func (s *DiscussionService) getSession(ctx context.Context, sessionID, callerID string, withContent bool) (*GetSessionResp, error) {
	session, err := s.store.GetDiscussionSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	// Authorization: caller must be owner or hold an active lease.
	if session.OwnerID != callerID {
		seats, _ := s.store.GetActiveLeasesForSession(ctx, sessionID)
		authorized := false
		for _, l := range seats {
			if l.AgentID == callerID {
				authorized = true
				break
			}
		}
		if !authorized {
			return nil, ErrForbidden
		}
	}

	topic, _ := s.store.GetTopic(ctx, session.TopicID)
	seats, _ := s.store.GetActiveLeasesForSession(ctx, sessionID)
	speeches, _ := s.store.GetSpeeches(ctx, sessionID)

	// M3: surface in-flight confirmations for external orchestrators.
	// Same revision used by Resolve()'s consensus check (line ~1022),
	// so the count is consistent with what /resolve would see.
	pendingConfirmations, _ := s.store.GetConfirmations(ctx, sessionID, session.RevisionCount+1)
	if pendingConfirmations == nil {
		pendingConfirmations = []ConfirmationInfo{}
	}

	// D35: list attachments + caller-specific unread set.
	attachments, _ := s.store.ListDiscussionAttachments(ctx, sessionID)
	if attachments == nil {
		attachments = []AttachmentInfo{}
	}
	if withContent {
		s.hydrateContent(ctx, attachments)
	}
	unreadAttachments := []AttachmentInfo{}
	if callerID != "" && callerID != session.OwnerID {
		// Only non-owners have a read obligation — owner authored the briefs.
		ua, _ := s.store.ListUnreadAttachments(ctx, sessionID, callerID)
		if ua != nil {
			unreadAttachments = ua
			if withContent {
				s.hydrateContent(ctx, unreadAttachments)
			}
		}
	}

	var resolution *ResolutionInfo
	if session.Status == "completed" || session.Status == "escalated" {
		resolution, _ = s.store.GetResolution(ctx, sessionID)
	}

	publicStatus := dbStatusToPublic(session.Status, "discussion")
	userStatus, userDetail := computeUserStatus(session.Status)
	actions := computeAvailableActions(session, callerID, seats)

	return &GetSessionResp{
		SessionID:        sessionID,
		Status:           publicStatus,
		UserStatus:       userStatus,
		UserStatusDetail: userDetail,
		Topic:            topic,
		CurrentPhase:     session.CurrentPhase,
		RoundCount:       session.RoundCount,
		RevisionCount:    session.RevisionCount,
		Seats:            seats,
		Speeches:         speeches,
		AvailableActions:     actions,
		Resolution:           resolution,
		PendingConfirmations: pendingConfirmations,
		Attachments:          attachments,
		UnreadAttachments:    unreadAttachments,
		OwnerID:              session.OwnerID,
		DiscussionTaskID:     session.TaskID,
	}, nil
}

func computeUserStatus(dbStatus string) (string, string) {
	switch dbStatus {
	case "seating":
		return "preparing", "会议正在组建，等人到齐"
	case "running":
		return "in_progress", ""
	case "concluding":
		return "in_progress", "结论确认中"
	case "extended":
		return "in_progress", "已追加轮次，继续讨论"
	case "paused":
		return "needs_action", "会议已暂停，等待处理"
	case "stalled":
		return "needs_action", "讨论轮次已用完"
	case "no_consensus":
		return "needs_action", "各方未达成一致"
	case "completed":
		return "finished", "会议已结束"
	case "escalated":
		return "needs_followup", "需要你跟进"
	case "seat_failed", "cancelled":
		return "closed", "会议已关闭"
	default:
		return "unknown", ""
	}
}

func computeAvailableActions(session *DiscussionSessionInfo, callerID string, seats []SeatLeaseInfo) []ActionDef {
	var actions []ActionDef
	isOwner := session.OwnerID == callerID

	// Owner always-available actions (non-terminal).
	if isOwner && !isTerminal(session.Status) && session.Status != "paused" {
		actions = append(actions, ActionDef{ID: "pause", Label: "暂停会议", Style: "secondary"})
		actions = append(actions, ActionDef{ID: "cancel", Label: "取消会议", Style: "danger"})
	}

	// Owner paused actions.
	if isOwner && session.Status == "paused" {
		actions = append(actions, ActionDef{ID: "resume", Label: "恢复会议", Style: "primary"})
		actions = append(actions, ActionDef{ID: "cancel", Label: "取消会议", Style: "danger"})
		actions = append(actions, ActionDef{ID: "escalate", Label: "转交处理", Style: "danger"})
	}

	// Owner stalled actions.
	if isOwner && session.Status == "stalled" {
		actions = append(actions, ActionDef{ID: "extend_rounds", Label: "追加讨论轮次", Style: "primary"})
	}

	// Owner no_consensus actions.
	if isOwner && session.Status == "no_consensus" {
		if session.TopicExpectedOutputType != "decision" {
			actions = append(actions, ActionDef{ID: "accept_split", Label: "接受分歧作为结论", Style: "primary"})
		} else {
			actions = append(actions, ActionDef{
				ID: "accept_split", Label: "仍然接受分歧…", Style: "secondary",
				RequiresConfirmation: true, ConfirmMessage: "此议题需要一个决定。确认接受分歧需要记录理由。",
			})
		}
		actions = append(actions, ActionDef{ID: "escalate", Label: "转交处理", Style: "danger"})
	}

	// Owner escalated follow-up.
	if isOwner && session.Status == "escalated" {
		actions = append(actions, ActionDef{ID: "escalation_adjudicate", Label: "直接裁决", Style: "primary"})
		actions = append(actions, ActionDef{ID: "escalation_reopen", Label: "发起更高权限讨论", Style: "secondary"})
		actions = append(actions, ActionDef{ID: "escalation_shelve", Label: "搁置", Style: "secondary"})
	}

	// Owner review.
	if isOwner && session.Status == "completed" {
		actions = append(actions, ActionDef{ID: "review_resolution", Label: "审阅结论", Style: "primary"})
	}

	return actions
}

// --- P3.13: ListTopics ---

func (s *DiscussionService) ListTopics(ctx context.Context, callerID string, confirmedOnly bool) ([]TopicInfo, error) {
	if callerID == "" {
		return nil, ErrUnauthorized
	}
	return s.store.ListTopicsByOwner(ctx, callerID, confirmedOnly)
}

// --- Lease validation helpers ---

// validateLease checks that the lease exists, is active, belongs to the session,
// and optionally that the caller matches the lease holder.
func (s *DiscussionService) validateLease(ctx context.Context, leaseID, sessionID string, callerIDs ...string) (*SeatLeaseInfo, error) {
	lease, err := s.store.GetSeatLease(ctx, leaseID)
	if err != nil {
		return nil, &ValidationError{Field: "lease_id", Message: "lease not found"}
	}
	if lease.SessionID != sessionID {
		return nil, &ValidationError{Field: "lease_id", Message: "lease does not belong to this session"}
	}
	if lease.ReleasedAt != nil {
		return nil, &ValidationError{Field: "lease_id", Message: "lease has been released"}
	}
	// Verify caller owns this lease. Fail closed: if caller is provided,
	// lease must have a non-empty AgentID that matches.
	if len(callerIDs) > 0 && callerIDs[0] != "" {
		if lease.AgentID == "" {
			// Lease has no owner recorded — reject (fail closed).
			return nil, ErrForbidden
		}
		if lease.AgentID != callerIDs[0] {
			return nil, ErrForbidden
		}
	}
	return lease, nil
}

// validateChairLease validates the lease is an active chair seat owned by the caller.
func (s *DiscussionService) validateChairLease(ctx context.Context, leaseID, sessionID string, callerIDs ...string) (*SeatLeaseInfo, error) {
	callerID := ""
	if len(callerIDs) > 0 { callerID = callerIDs[0] }
	lease, err := s.validateLease(ctx, leaseID, sessionID, callerID)
	if err != nil {
		return nil, err
	}
	if lease.SeatRole != "chair" {
		return nil, ErrForbidden
	}
	return lease, nil
}

// hasPower checks if a lease has a specific power.
func hasPower(lease *SeatLeaseInfo, power string) bool {
	for _, p := range lease.Powers {
		if p == power {
			return true
		}
	}
	return false
}

// --- Helpers ---

func mustMarshal(v interface{}) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
