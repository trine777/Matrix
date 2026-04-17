package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/service"
)

// DiscussionStore implements service.DiscussionStore backed by PostgreSQL.
type DiscussionStore struct {
	pool Pool
	repo *Repository
}

func NewDiscussionStore(pool Pool, repo *Repository) *DiscussionStore {
	return &DiscussionStore{pool: pool, repo: repo}
}

// --- Topic ---

func (s *DiscussionStore) CreateTopic(ctx context.Context, p service.CreateTopicParams) (*service.TopicInfo, error) {
	q := New(s.pool)
	t, err := q.CreateTopic(ctx, CreateTopicParams{
		TopicID:            p.TopicID,
		Title:              p.Title,
		Question:           p.Question,
		Background:         pgtype.Text{String: p.Background, Valid: p.Background != ""},
		Constraints:        p.Constraints,
		ExpectedOutputType: p.ExpectedOutputType,
		EvidenceRefs:       p.EvidenceRefs,
		SourceTaskID:       pgtype.Text{String: p.SourceTaskID, Valid: p.SourceTaskID != ""},
		Urgency:            p.Urgency,
		OwnerID:            p.OwnerID,
		Confirmed:          false,
		DiscussionTaskID:   pgtype.Text{},
	})
	if err != nil {
		return nil, err
	}
	return topicToInfo(&t), nil
}

func (s *DiscussionStore) GetTopic(ctx context.Context, topicID string) (*service.TopicInfo, error) {
	q := New(s.pool)
	t, err := q.GetTopic(ctx, topicID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return topicToInfo(&t), nil
}

func (s *DiscussionStore) ConfirmTopic(ctx context.Context, topicID string, overrides service.TopicOverrides) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := New(tx)

	// Apply overrides if any.
	if overrides.Title != "" || overrides.Question != "" || overrides.Background != "" || overrides.ExpectedOutputType != "" {
		if err := q.UpdateTopicFields(ctx, UpdateTopicFieldsParams{
			TopicID:               topicID,
			NewTitle:              overrides.Title,
			NewQuestion:           overrides.Question,
			NewBackground:         overrides.Background,
			NewExpectedOutputType: overrides.ExpectedOutputType,
		}); err != nil {
			return err
		}
	}

	if err := q.ConfirmTopic(ctx, ConfirmTopicParams{
		TopicID:          topicID,
		DiscussionTaskID: pgtype.Text{String: overrides.DiscussionTaskID, Valid: overrides.DiscussionTaskID != ""},
	}); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (s *DiscussionStore) ListTopicsByOwner(ctx context.Context, ownerID string, confirmedOnly bool) ([]service.TopicInfo, error) {
	q := New(s.pool)
	var rows []Topic
	var err error
	if !confirmedOnly {
		// Show all topics (both confirmed and unconfirmed).
		rows, err = q.ListTopicsByOwner(ctx, ownerID)
	} else {
		// Show only unconfirmed (pending confirmation).
		rows, err = q.ListUnconfirmedTopicsByOwner(ctx, ownerID)
	}
	if err != nil {
		return nil, err
	}
	result := make([]service.TopicInfo, len(rows))
	for i := range rows {
		result[i] = *topicToInfo(&rows[i])
	}
	return result, nil
}

// --- Task adapter ---

func (s *DiscussionStore) CreateDiscussionTask(ctx context.Context, taskID, topicID, ownerID, roomDefID string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO tasks (task_id, task_type, requester_id, idempotency_key, input_payload, matched_room_definition_id, status)
		 VALUES ($1, 'discussion', $2, $3, $4, $5, 'in_progress')`,
		taskID, ownerID, "disc-"+taskID,
		json.RawMessage(fmt.Sprintf(`{"topic_id":"%s"}`, topicID)),
		roomDefID)
	return err
}

// --- Atomic confirm + create session ---

func (s *DiscussionStore) ConfirmTopicAndCreateSession(ctx context.Context, topicID string, overrides service.TopicOverrides, taskID string, sessionP service.CreateDiscussionSessionParams) (*service.SessionResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// 1. Apply topic overrides.
	if overrides.Title != "" || overrides.Question != "" || overrides.Background != "" || overrides.ExpectedOutputType != "" {
		if err := q.UpdateTopicFields(ctx, UpdateTopicFieldsParams{
			TopicID:               topicID,
			NewTitle:              overrides.Title,
			NewQuestion:           overrides.Question,
			NewBackground:         overrides.Background,
			NewExpectedOutputType: overrides.ExpectedOutputType,
		}); err != nil {
			return nil, err
		}
	}

	// 2. Create adapter task FIRST (topics.discussion_task_id has FK to tasks).
	// Must exist before ConfirmTopic sets the FK reference.
	_, err = tx.Exec(ctx,
		`INSERT INTO tasks (task_id, task_type, requester_id, idempotency_key, input_payload, matched_room_definition_id, status)
		 VALUES ($1, 'discussion', $2, $3, $4, $5, 'in_progress')`,
		taskID, sessionP.OwnerID, "disc-"+taskID,
		json.RawMessage(fmt.Sprintf(`{"topic_id":"%s"}`, topicID)),
		sessionP.RoomDefinitionID)
	if err != nil {
		return nil, fmt.Errorf("create discussion task: %w", err)
	}

	// 3. Confirm topic (now safe — task exists for FK).
	if err := q.ConfirmTopic(ctx, ConfirmTopicParams{
		TopicID:          topicID,
		DiscussionTaskID: pgtype.Text{String: overrides.DiscussionTaskID, Valid: overrides.DiscussionTaskID != ""},
	}); err != nil {
		return nil, fmt.Errorf("confirm topic: %w", err)
	}

	// 4. Create session instance.
	_, err = tx.Exec(ctx,
		`INSERT INTO room_instances (instance_id, room_definition_id, task_id, requester_id,
		 revision, workflow_path, current_node, status, path_resolution, task_local_memory,
		 owner_id, session_type, topic_id, round_budget_effective, revision_budget_effective)
		 VALUES ($1, $2, $3, $4, 1, $5, '', 'seating', '{}', $6, $7, 'discussion', $8, $9, $10)`,
		sessionP.InstanceID, sessionP.RoomDefinitionID, taskID, sessionP.OwnerID, sessionP.WorkflowPath,
		json.RawMessage(`{"current_phase":"framing","round_count":0,"revision_count":0}`),
		sessionP.OwnerID, topicID, sessionP.RoundBudget, sessionP.RevisionBudget)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &service.SessionResult{
		InstanceID: sessionP.InstanceID,
		Status:     "seating",
	}, nil
}

// --- Session ---

func (s *DiscussionStore) CreateDiscussionSession(ctx context.Context, p service.CreateDiscussionSessionParams) (*service.SessionResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// Create room_instance with status=seating, session_type=discussion.
	// Using raw SQL because the sqlc-generated CreateRoomInstance doesn't accept
	// status or task_local_memory (they use defaults for execution rooms).
	_, err = tx.Exec(ctx,
		`INSERT INTO room_instances (instance_id, room_definition_id, task_id, requester_id,
		 revision, workflow_path, current_node, status, path_resolution, task_local_memory,
		 owner_id, session_type, topic_id, round_budget_effective, revision_budget_effective)
		 VALUES ($1, $2, $3, $4, 1, $5, '', 'seating', '{}', $6, $7, 'discussion', $8, $9, $10)`,
		p.InstanceID, p.RoomDefinitionID, p.TaskID, p.OwnerID, p.WorkflowPath,
		json.RawMessage(`{"current_phase":"framing","round_count":0,"revision_count":0}`),
		p.OwnerID, p.TopicID, p.RoundBudget, p.RevisionBudget)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &service.SessionResult{
		InstanceID: p.InstanceID,
		Status:     "seating",
	}, nil
}

func (s *DiscussionStore) GetDiscussionSession(ctx context.Context, sessionID string) (*service.DiscussionSessionInfo, error) {
	q := New(s.pool)
	row, err := q.GetDiscussionInstance(ctx, sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return discussionInstanceToInfo(&row), nil
}

// --- SeatLease ---

// JoinSeatAtomic performs lineage exclusivity check + runtime creation + lease creation
// inside a single transaction to prevent race conditions.
func (s *DiscussionStore) JoinSeatAtomic(ctx context.Context, agentID string, runtimeP service.CreateAgentRuntimeParams, leaseP service.CreateSeatLeaseParams) (*service.AgentRuntimeInfo, *service.SeatLeaseInfo, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)
	q := New(tx)

	// Lock the session row to serialize all concurrent join-seat for this session.
	_, err = tx.Exec(ctx, `SELECT 1 FROM room_instances WHERE instance_id=$1 FOR UPDATE`, leaseP.SessionID)
	if err != nil {
		return nil, nil, fmt.Errorf("lock session: %w", err)
	}
	// Upsert agent lineage (auto-create if not exists, satisfies FK).
	_, err = tx.Exec(ctx,
		`INSERT INTO agent_lineages (agent_id) VALUES ($1) ON CONFLICT (agent_id) DO NOTHING`, agentID)
	if err != nil {
		return nil, nil, fmt.Errorf("upsert lineage: %w", err)
	}
	// Lock the agent row for lineage exclusivity.
	_, err = tx.Exec(ctx, `SELECT 1 FROM agent_lineages WHERE agent_id=$1 FOR UPDATE`, agentID)
	if err != nil {
		return nil, nil, fmt.Errorf("lock agent lineage: %w", err)
	}

	// Check lineage exclusivity under row lock.
	count, err := q.CountActiveDiscussionRuntimes(ctx, agentID)
	if err != nil {
		return nil, nil, err
	}
	if count > 0 {
		return nil, nil, fmt.Errorf("agent lineage %s already has an active discussion runtime", agentID)
	}

	// Check role cardinality under transaction — maxCardinality passed from service layer.
	roleCount, err := q.CountActiveLeasesByRole(ctx, CountActiveLeasesByRoleParams{
		SessionID: leaseP.SessionID,
		SeatRole:  leaseP.SeatRole,
	})
	if err != nil {
		return nil, nil, err
	}
	if leaseP.MaxCardinality > 0 && int(roleCount) >= leaseP.MaxCardinality {
		return nil, nil, fmt.Errorf("seat role %s at max cardinality (%d)", leaseP.SeatRole, leaseP.MaxCardinality)
	}

	// Create runtime.
	rt, err := q.CreateAgentRuntime(ctx, CreateAgentRuntimeParams{
		RuntimeID:     runtimeP.RuntimeID,
		AgentID:       runtimeP.AgentID,
		ActiveRoom:    pgtype.Text{String: runtimeP.ActiveRoom, Valid: runtimeP.ActiveRoom != ""},
		ActiveSession: pgtype.Text{String: runtimeP.ActiveSession, Valid: runtimeP.ActiveSession != ""},
		ActiveLeaseID: pgtype.Text{String: runtimeP.ActiveLeaseID, Valid: runtimeP.ActiveLeaseID != ""},
		Status:        "active",
	})
	if err != nil {
		return nil, nil, err
	}

	// Create lease.
	powersJSON, _ := json.Marshal(leaseP.Powers)
	readinessJSON, _ := json.Marshal(leaseP.ReadinessProfile)
	lease, err := q.CreateSeatLease(ctx, CreateSeatLeaseParams{
		LeaseID:           leaseP.LeaseID,
		RuntimeID:         leaseP.RuntimeID,
		SessionID:         leaseP.SessionID,
		SeatID:            leaseP.SeatID,
		SeatRole:          leaseP.SeatRole,
		SeatVersion:       leaseP.SeatVersion,
		AgentID:           agentID,
		SeatInstanceIndex: int32(roleCount),
		Powers:            powersJSON,
		ReadinessProfile:  readinessJSON,
		Ttl:               int32(leaseP.TTL),
		GracePeriod:       int32(leaseP.GracePeriod),
	})
	if err != nil {
		return nil, nil, err
	}

	// Update runtime with lease_id.
	_, _ = tx.Exec(ctx, `UPDATE agent_runtimes SET active_lease_id=$2 WHERE runtime_id=$1`, rt.RuntimeID, lease.LeaseID)

	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}

	rtInfo := &service.AgentRuntimeInfo{
		RuntimeID:     rt.RuntimeID,
		AgentID:       rt.AgentID,
		ActiveSession: runtimeP.ActiveSession,
		ActiveLeaseID: lease.LeaseID,
		Status:        rt.Status,
	}
	leaseInfo := seatLeaseToInfo(&lease)
	return rtInfo, leaseInfo, nil
}

func (s *DiscussionStore) CreateSeatLease(ctx context.Context, p service.CreateSeatLeaseParams) (*service.SeatLeaseInfo, error) {
	q := New(s.pool)
	powersJSON, _ := json.Marshal(p.Powers)
	readinessJSON, _ := json.Marshal(p.ReadinessProfile)
	lease, err := q.CreateSeatLease(ctx, CreateSeatLeaseParams{
		LeaseID:           p.LeaseID,
		RuntimeID:         p.RuntimeID,
		SessionID:         p.SessionID,
		SeatID:            p.SeatID,
		SeatRole:          p.SeatRole,
		SeatVersion:       p.SeatVersion,
		AgentID:           p.AgentID, // caller must provide agentID
		SeatInstanceIndex: int32(p.SeatInstanceIndex),
		Powers:            powersJSON,
		ReadinessProfile:  readinessJSON,
		Ttl:               int32(p.TTL),
		GracePeriod:       int32(p.GracePeriod),
	})
	if err != nil {
		return nil, err
	}
	return seatLeaseToInfo(&lease), nil
}

func (s *DiscussionStore) GetSeatLease(ctx context.Context, leaseID string) (*service.SeatLeaseInfo, error) {
	q := New(s.pool)
	l, err := q.GetSeatLease(ctx, leaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return seatLeaseToInfo(&l), nil
}

func (s *DiscussionStore) GetActiveLeasesForSession(ctx context.Context, sessionID string) ([]service.SeatLeaseInfo, error) {
	q := New(s.pool)
	rows, err := q.GetActiveLeasesBySession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	result := make([]service.SeatLeaseInfo, len(rows))
	for i := range rows {
		result[i] = *seatLeaseToInfo(&rows[i])
	}
	return result, nil
}

func (s *DiscussionStore) GetAllLeasesForSession(ctx context.Context, sessionID string) ([]service.SeatLeaseInfo, error) {
	q := New(s.pool)
	rows, err := q.GetAllLeasesBySession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	result := make([]service.SeatLeaseInfo, len(rows))
	for i := range rows {
		result[i] = *seatLeaseToInfo(&rows[i])
	}
	return result, nil
}

func (s *DiscussionStore) CheckLineageExclusivity(ctx context.Context, agentID string) (bool, error) {
	q := New(s.pool)
	count, err := q.CountActiveDiscussionRuntimes(ctx, agentID)
	if err != nil {
		return false, err
	}
	return count == 0, nil
}

func (s *DiscussionStore) CountActiveLeasesByRole(ctx context.Context, sessionID, seatRole string) (int64, error) {
	q := New(s.pool)
	return q.CountActiveLeasesByRole(ctx, CountActiveLeasesByRoleParams{
		SessionID: sessionID,
		SeatRole:  seatRole,
	})
}

func (s *DiscussionStore) ReleaseLease(ctx context.Context, leaseID, reason string) error {
	q := New(s.pool)
	return q.ReleaseSeatLease(ctx, ReleaseSeatLeaseParams{
		LeaseID:       leaseID,
		ReleaseReason: pgtype.Text{String: reason, Valid: true},
	})
}

// --- AgentRuntime ---

func (s *DiscussionStore) CreateAgentRuntime(ctx context.Context, p service.CreateAgentRuntimeParams) (*service.AgentRuntimeInfo, error) {
	q := New(s.pool)
	rt, err := q.CreateAgentRuntime(ctx, CreateAgentRuntimeParams{
		RuntimeID:     p.RuntimeID,
		AgentID:       p.AgentID,
		ActiveRoom:    pgtype.Text{String: p.ActiveRoom, Valid: p.ActiveRoom != ""},
		ActiveSession: pgtype.Text{String: p.ActiveSession, Valid: p.ActiveSession != ""},
		ActiveLeaseID: pgtype.Text{String: p.ActiveLeaseID, Valid: p.ActiveLeaseID != ""},
		Status:        "active",
	})
	if err != nil {
		return nil, err
	}
	return &service.AgentRuntimeInfo{
		RuntimeID:     rt.RuntimeID,
		AgentID:       rt.AgentID,
		ActiveSession: p.ActiveSession,
		ActiveLeaseID: p.ActiveLeaseID,
		Status:        rt.Status,
	}, nil
}

func (s *DiscussionStore) ReleaseAgentRuntime(ctx context.Context, runtimeID string) error {
	q := New(s.pool)
	return q.ReleaseAgentRuntime(ctx, runtimeID)
}

// --- Speech ---

// CreateSpeech persists a speech record. Seat identity is derived atomically from the lease.
// NOTE: Phase validation (only exploring/narrowing/confirming) is the service layer's responsibility.
func (s *DiscussionStore) CreateSpeech(ctx context.Context, p service.CreateSpeechParams) (*service.SpeechInfo, error) {
	q := New(s.pool)
	// Atomic: derive seat_role from lease + validate active in one INSERT...SELECT.
	sp, err := q.CreateSpeechFromLease(ctx, CreateSpeechFromLeaseParams{
		SpeechID:    p.SpeechID,
		Phase:       p.Phase,
		Round:       int32(p.Round),
		Content:     p.Content,
		EvidenceRef: pgtype.Text{String: p.EvidenceRef, Valid: p.EvidenceRef != ""},
		LeaseID:     p.LeaseID,
		SessionID:   p.SessionID,
	})
	if err != nil {
		return nil, err
	}
	return &service.SpeechInfo{
		SpeechID:    sp.SpeechID,
		SessionID:   sp.SessionID,
		SeatRole:    sp.SeatRole,
		Phase:       sp.Phase,
		Round:       int(sp.Round),
		Content:     sp.Content,
		EvidenceRef: sp.EvidenceRef.String,
		CreatedAt:   sp.CreatedAt,
	}, nil
}

func (s *DiscussionStore) GetSpeeches(ctx context.Context, sessionID string) ([]service.SpeechInfo, error) {
	q := New(s.pool)
	rows, err := q.GetSpeechesBySession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	result := make([]service.SpeechInfo, len(rows))
	for i, r := range rows {
		result[i] = service.SpeechInfo{
			SpeechID:    r.SpeechID,
			SessionID:   r.SessionID,
			SeatRole:    r.SeatRole,
			Phase:       r.Phase,
			Round:       int(r.Round),
			Content:     r.Content,
			EvidenceRef: r.EvidenceRef.String,
			CreatedAt:   r.CreatedAt,
		}
	}
	return result, nil
}

// --- Confirmation ---

// CreateConfirmation persists a confirmation record. Seat identity is derived atomically from the lease.
// NOTE: Phase validation (only confirming) and revision validation are the service layer's responsibility.
func (s *DiscussionStore) CreateConfirmation(ctx context.Context, p service.CreateConfirmationParams) (*service.ConfirmationInfo, error) {
	q := New(s.pool)
	// Atomic: derive seat identity from lease + validate active in one INSERT...SELECT.
	c, err := q.CreateConfirmationFromLease(ctx, CreateConfirmationFromLeaseParams{
		ConfirmationID: p.ConfirmationID,
		Revision:       int32(p.Revision),
		Stance:         p.Stance,
		Reason:         p.Reason,
		LeaseID:        p.LeaseID,
		SessionID:      p.SessionID,
	})
	if err != nil {
		return nil, err
	}
	return &service.ConfirmationInfo{
		ConfirmationID:   c.ConfirmationID,
		SessionID:        c.SessionID,
		SeatRole:         c.SeatRole,
		SeatID:           c.SeatID,
		SeatInstanceIndex: int(c.SeatInstanceIndex),
		Revision:         int(c.Revision),
		Stance:           c.Stance,
		Reason:           c.Reason,
		CreatedAt:        c.CreatedAt,
	}, nil
}

func (s *DiscussionStore) GetConfirmations(ctx context.Context, sessionID string, revision int) ([]service.ConfirmationInfo, error) {
	q := New(s.pool)
	rows, err := q.GetConfirmationsBySessionRevision(ctx, GetConfirmationsBySessionRevisionParams{
		SessionID: sessionID,
		Revision:  int32(revision),
	})
	if err != nil {
		return nil, err
	}
	result := make([]service.ConfirmationInfo, len(rows))
	for i, r := range rows {
		result[i] = service.ConfirmationInfo{
			ConfirmationID:   r.ConfirmationID,
			SessionID:        r.SessionID,
			SeatRole:         r.SeatRole,
			SeatID:           r.SeatID,
			SeatInstanceIndex: int(r.SeatInstanceIndex),
			Revision:         int(r.Revision),
			Stance:           r.Stance,
			Reason:           r.Reason,
			CreatedAt:        r.CreatedAt,
		}
	}
	return result, nil
}

// --- Resolution ---

func (s *DiscussionStore) CreateResolution(ctx context.Context, p service.CreateResolutionParams) (*service.ResolutionInfo, error) {
	q := New(s.pool)
	r, err := q.CreateResolution(ctx, CreateResolutionParams{
		ResolutionID:     p.ResolutionID,
		SessionID:        p.SessionID,
		TopicID:          p.TopicID,
		ResolutionType:   p.ResolutionType,
		RoundsUsed:       int32(p.RoundsUsed),
		RevisionsUsed:    int32(p.RevisionsUsed),
		HumanReviewed:    p.HumanReviewed,
		ConsensusPoints:  p.ConsensusPoints,
		DivergencePoints: p.DivergencePoints,
		SeatConfirmations: p.SeatConfirmations,
		EscalationReason: pgtype.Text{String: p.EscalationReason, Valid: p.EscalationReason != ""},
		EscalationSource: pgtype.Text{String: p.EscalationSource, Valid: p.EscalationSource != ""},
		Risks:            p.Risks,
		Assumptions:      p.Assumptions,
		ActionItems:      p.ActionItems,
		EvidenceChain:    p.EvidenceChain,
	})
	if err != nil {
		return nil, err
	}
	return resolutionToInfo(&r), nil
}

func (s *DiscussionStore) GetResolution(ctx context.Context, sessionID string) (*service.ResolutionInfo, error) {
	q := New(s.pool)
	r, err := q.GetResolutionBySession(ctx, sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return resolutionToInfo(&r), nil
}

func (s *DiscussionStore) SetHumanReviewed(ctx context.Context, resolutionID string) error {
	q := New(s.pool)
	return q.SetHumanReviewed(ctx, resolutionID)
}

func (s *DiscussionStore) FinalizeResolution(ctx context.Context, resolutionID string) error {
	q := New(s.pool)
	return q.FinalizeResolution(ctx, resolutionID)
}

// --- Phase / Budget helpers ---

func (s *DiscussionStore) UpdatePhase(ctx context.Context, instanceID, phase string) error {
	q := New(s.pool)
	return q.UpdateDiscussionInstancePhase(ctx, UpdateDiscussionInstancePhaseParams{
		InstanceID: instanceID,
		NewPhase:   phase,
	})
}

func (s *DiscussionStore) IncrementRoundCount(ctx context.Context, instanceID string) error {
	q := New(s.pool)
	return q.IncrementRoundCount(ctx, instanceID)
}

func (s *DiscussionStore) IncrementRevisionCount(ctx context.Context, instanceID string) error {
	q := New(s.pool)
	return q.IncrementRevisionCount(ctx, instanceID)
}

func (s *DiscussionStore) UpdateExtendedRounds(ctx context.Context, instanceID string, amount int) error {
	q := New(s.pool)
	return q.UpdateExtendedRounds(ctx, UpdateExtendedRoundsParams{
		InstanceID: instanceID,
		Amount:     int32(amount),
	})
}

func (s *DiscussionStore) SetPausedFrom(ctx context.Context, instanceID, fromStatus string) error {
	q := New(s.pool)
	return q.SetPausedFrom(ctx, SetPausedFromParams{
		InstanceID: instanceID,
		PausedFrom: pgtype.Text{String: fromStatus, Valid: true},
	})
}

func (s *DiscussionStore) ClearPausedFrom(ctx context.Context, instanceID string) error {
	q := New(s.pool)
	return q.ClearPausedFrom(ctx, instanceID)
}

// --- Room definition ---

func (s *DiscussionStore) GetRoomSeatPolicy(ctx context.Context, roomDefID string) (*service.SeatPolicy, error) {
	var raw json.RawMessage
	err := s.pool.QueryRow(ctx,
		`SELECT seat_policy FROM room_definitions WHERE room_definition_id = $1`, roomDefID).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var policy service.SeatPolicy
	if err := json.Unmarshal(raw, &policy); err != nil {
		return nil, fmt.Errorf("parse seat_policy: %w", err)
	}
	return &policy, nil
}

// --- Heartbeat ---

func (s *DiscussionStore) UpdateLeaseHeartbeat(ctx context.Context, leaseID string) error {
	q := New(s.pool)
	return q.UpdateLeaseHeartbeat(ctx, leaseID)
}

func (s *DiscussionStore) GetExpiredLeases(ctx context.Context) ([]service.SeatLeaseInfo, error) {
	q := New(s.pool)
	rows, err := q.GetExpiredLeases(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]service.SeatLeaseInfo, len(rows))
	for i := range rows {
		result[i] = *seatLeaseToInfo(&rows[i])
	}
	return result, nil
}

// --- PersistDiscussionTransition ---

func (s *DiscussionStore) PersistDiscussionTransition(ctx context.Context, p service.DiscussionTransition) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := New(tx)

	switch p.Branch {
	case "seat_ready":
		// seating → running
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusRunning,
		})

	case "seat_timeout":
		// seating → seat_failed → cancelled (two-step, both persisted)
		if _, e := q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusSeatFailed,
		}); e != nil {
			return e
		}
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusCancelled,
		})
		if err != nil {
			return err
		}
		// Clean up partially-joined participants.
		cleanupSessionParticipants(ctx, q, p.SessionID, "seat_timeout")
		closeDiscussionTask(ctx, tx, p.TaskID)
		err = nil

	case "phase_advance", "round_loop", "enter_concluding", "revision_loop":
		// Update phase in task_local_memory.
		if err := q.UpdateDiscussionInstancePhase(ctx, UpdateDiscussionInstancePhaseParams{
			InstanceID: p.SessionID,
			NewPhase:   p.ToPhase,
		}); err != nil {
			return err
		}
		if p.Branch == "round_loop" {
			err = q.IncrementRoundCount(ctx, p.SessionID)
		} else if p.Branch == "revision_loop" {
			err = q.IncrementRevisionCount(ctx, p.SessionID)
		} else if p.Branch == "enter_concluding" {
			_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
				InstanceID: p.SessionID,
				Status:     RoomInstanceStatusConcluding,
			})
		}

	case "resolve":
		// concluding → completed + finalize resolution + close discussion task + release leases
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusCompleted,
		})
		if err != nil {
			return err
		}
		if p.ResolutionID != "" {
			if err := q.FinalizeResolution(ctx, p.ResolutionID); err != nil {
				return err
			}
		}
		cleanupSessionParticipants(ctx, q, p.SessionID, "session_ended")
		closeDiscussionTask(ctx, tx, p.TaskID)
		err = nil

	case "round_exhausted":
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusStalled,
		})

	case "revision_exhausted", "disagree_deadlock":
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusNoConsensus,
		})

	case "owner_pause", "integrity_pause":
		// Record paused_from, then transition.
		currentStatus := p.FromPhase // reusing FromPhase to carry current status
		if err := q.SetPausedFrom(ctx, SetPausedFromParams{
			InstanceID: p.SessionID,
			PausedFrom: pgtype.Text{String: currentStatus, Valid: true},
		}); err != nil {
			return err
		}
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusPaused,
		})

	case "owner_resume":
		// paused → {paused_from}: read old value, clear, then transition
		pf, getErr := q.GetPausedFrom(ctx, p.SessionID)
		if getErr != nil {
			return getErr
		}
		if !pf.Valid || pf.String == "" {
			return fmt.Errorf("owner_resume: no paused_from recorded for session %s", p.SessionID)
		}
		if err := q.ClearPausedFrom(ctx, p.SessionID); err != nil {
			return err
		}
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatus(pf.String),
		})

	case "owner_extend":
		// stalled → extended → running (two-step, both persisted)
		if _, e := q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusExtended,
		}); e != nil {
			return e
		}
		if err := q.UpdateExtendedRounds(ctx, UpdateExtendedRoundsParams{
			InstanceID: p.SessionID,
			Amount:     int32(p.ExtendAmount),
		}); err != nil {
			return err
		}
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusRunning,
		})

	case "owner_accept_split":
		// no_consensus → concluding (will go through finalize path)
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusConcluding,
		})

	case "owner_escalate":
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusEscalated,
		})
		if err != nil {
			return err
		}
		cleanupSessionParticipants(ctx, q, p.SessionID, "session_ended")
		closeDiscussionTask(ctx, tx, p.TaskID)
		err = nil

	case "owner_cancel":
		_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.SessionID,
			Status:     RoomInstanceStatusCancelled,
		})
		if err != nil {
			return err
		}
		cleanupSessionParticipants(ctx, q, p.SessionID, "cancelled")
		closeDiscussionTask(ctx, tx, p.TaskID)
		err = nil

	case "owner_review":
		// completed → completed (just set human_reviewed)
		if p.ResolutionID != "" {
			err = q.SetHumanReviewed(ctx, p.ResolutionID)
		}

	case "auto_review":
		// Inline in resolve — set human_reviewed during finalize
		if p.ResolutionID != "" {
			err = q.SetHumanReviewed(ctx, p.ResolutionID)
		}

	case "escalation_adjudicate", "escalation_reopen", "escalation_shelve":
		// Post-escalation follow-up: record as event only, no status change.
		err = nil

	case "inject_evidence":
		// Paused: inject evidence, record as event. No status change.
		err = nil

	case "replace_agent":
		// Paused: replace agent, record as event. Lease release done at service layer.
		err = nil

	default:
		return fmt.Errorf("unknown discussion transition branch: %s", p.Branch)
	}

	if err != nil {
		return err
	}

	// Write event log.
	_, err = q.CreateEventLog(ctx, CreateEventLogParams{
		EventID:    p.EventID,
		InstanceID: p.SessionID,
		TaskID:     p.TaskID,
		NodeID:     pgtype.Text{},
		EventType:  "discussion_transition",
		Entity:     EventEntityRoomInstance,
		FromState:  pgtype.Text{String: p.FromPhase, Valid: p.FromPhase != ""},
		ToState:    pgtype.Text{String: p.ToPhase, Valid: p.ToPhase != ""},
		TransitionID: pgtype.Text{String: p.Branch, Valid: true},
		EmittedBy:  EventEmitterSystem,
		Payload:    p.Payload,
	})
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// --- Idempotency (delegate to repo) ---

func (s *DiscussionStore) CheckIdempotency(ctx context.Context, key, bodyHash string) (*service.IdempotencyHit, error) {
	q := New(s.pool)
	rec, err := q.GetIdempotencyRecord(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if rec.BodyHash != bodyHash {
		return nil, service.ErrIdempotencyMiss
	}
	return &service.IdempotencyHit{
		Response:   rec.Response,
		StatusCode: int(rec.StatusCode),
	}, nil
}

func (s *DiscussionStore) RecordIdempotency(ctx context.Context, key, endpoint, bodyHash string, response json.RawMessage, statusCode int) error {
	q := New(s.pool)
	_, err := q.CreateIdempotencyRecord(ctx, CreateIdempotencyRecordParams{
		Key:        key,
		Endpoint:   endpoint,
		BodyHash:   bodyHash,
		Response:   response,
		StatusCode: int32(statusCode),
	})
	return err
}

// --- Session cleanup helper (used by terminal branches) ---

// cleanupSessionParticipants releases all active leases and their runtimes.
func cleanupSessionParticipants(ctx context.Context, q *Queries, sessionID, reason string) {
	leases, _ := q.GetActiveLeasesBySession(ctx, sessionID)
	for _, l := range leases {
		_ = q.ReleaseSeatLease(ctx, ReleaseSeatLeaseParams{
			LeaseID:       l.LeaseID,
			ReleaseReason: pgtype.Text{String: reason, Valid: true},
		})
		_ = q.ReleaseAgentRuntime(ctx, l.RuntimeID)
	}
}

// closeDiscussionTask closes the adapter task.
func closeDiscussionTask(ctx context.Context, tx pgx.Tx, taskID string) {
	if taskID != "" {
		_, _ = tx.Exec(ctx, `UPDATE tasks SET status='closed', updated_at=now() WHERE task_id=$1`, taskID)
	}
}

// --- D31 Seat Invitations ---

func (s *DiscussionStore) CreateSeatInvitation(ctx context.Context, p service.CreateSeatInvitationParams) error {
	q := New(s.pool)
	return q.CreateSeatInvitation(ctx, CreateSeatInvitationParams{
		InviteID:  p.InviteID,
		SessionID: p.SessionID,
		SeatRole:  p.SeatRole,
		Persona:   p.Persona,
		CreatedBy: p.CreatedBy,
		TokenHash: p.TokenHash,
		ExpiresAt: p.ExpiresAt,
	})
}

func (s *DiscussionStore) RedeemSeatInvitation(ctx context.Context, tokenHash, agentID string) (*service.SeatInvitationInfo, error) {
	q := New(s.pool)
	row, err := q.RedeemSeatInvitation(ctx, RedeemSeatInvitationParams{
		TokenHash:  tokenHash,
		RedeemedBy: pgtype.Text{String: agentID, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// No eligible row (wrong hash, expired, already redeemed, or revoked).
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return seatInvitationToInfo(&row), nil
}

func (s *DiscussionStore) GetSeatInvitation(ctx context.Context, inviteID string) (*service.SeatInvitationInfo, error) {
	q := New(s.pool)
	row, err := q.GetSeatInvitation(ctx, inviteID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return seatInvitationToInfo(&row), nil
}

func (s *DiscussionStore) RevokeSeatInvitation(ctx context.Context, inviteID string) error {
	q := New(s.pool)
	return q.RevokeSeatInvitation(ctx, inviteID)
}

func (s *DiscussionStore) ListSeatInvitationsBySession(ctx context.Context, sessionID string) ([]service.SeatInvitationInfo, error) {
	q := New(s.pool)
	rows, err := q.ListSeatInvitationsBySession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]service.SeatInvitationInfo, len(rows))
	for i := range rows {
		out[i] = *seatInvitationToInfo(&rows[i])
	}
	return out, nil
}

// RevertRedeemedSeatInvitation marks a redeemed invite back to pending (compensation).
func (s *DiscussionStore) RevertRedeemedSeatInvitation(ctx context.Context, inviteID string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE seat_invitations
            SET status='pending', redeemed_by=NULL, redeemed_at=NULL
          WHERE invite_id=$1 AND status='redeemed'`,
		inviteID)
	return err
}

func (s *DiscussionStore) GetSessionChairAgentID(ctx context.Context, sessionID string) (string, error) {
	q := New(s.pool)
	id, err := q.GetSessionChairAgentID(ctx, sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", service.ErrNotFound
	}
	return id, err
}

func seatInvitationToInfo(i *SeatInvitation) *service.SeatInvitationInfo {
	info := &service.SeatInvitationInfo{
		InviteID:   i.InviteID,
		SessionID:  i.SessionID,
		SeatRole:   i.SeatRole,
		Persona:    i.Persona,
		CreatedBy:  i.CreatedBy,
		Status:     i.Status,
		ExpiresAt:  i.ExpiresAt,
		RedeemedBy: i.RedeemedBy.String,
		CreatedAt:  i.CreatedAt,
	}
	if i.RedeemedAt.Valid {
		t := i.RedeemedAt.Time
		info.RedeemedAt = &t
	}
	return info
}

// --- Mapping helpers ---

func topicToInfo(t *Topic) *service.TopicInfo {
	return &service.TopicInfo{
		TopicID:            t.TopicID,
		Title:              t.Title,
		Question:           t.Question,
		Background:         t.Background.String,
		Constraints:        t.Constraints,
		ExpectedOutputType: t.ExpectedOutputType,
		EvidenceRefs:       t.EvidenceRefs,
		SourceTaskID:       t.SourceTaskID.String,
		Urgency:            t.Urgency,
		OwnerID:            t.OwnerID,
		Confirmed:          t.Confirmed,
		DiscussionTaskID:   t.DiscussionTaskID.String,
		CreatedAt:          t.CreatedAt,
	}
}

func seatLeaseToInfo(l *SeatLease) *service.SeatLeaseInfo {
	var powers []string
	_ = json.Unmarshal(l.Powers, &powers)
	var readiness map[string]interface{}
	_ = json.Unmarshal(l.ReadinessProfile, &readiness)
	return &service.SeatLeaseInfo{
		LeaseID:           l.LeaseID,
		RuntimeID:         l.RuntimeID,
		AgentID:           l.AgentID,
		SessionID:         l.SessionID,
		SeatID:            l.SeatID,
		SeatRole:          l.SeatRole,
		SeatVersion:       l.SeatVersion,
		SeatInstanceIndex: int(l.SeatInstanceIndex),
		Powers:            powers,
		ReadinessProfile:  readiness,
		GrantedAt:         l.GrantedAt,
		ReleasedAt:        timeOrNil(l.ReleasedAt),
		ReleaseReason:     l.ReleaseReason.String,
		LastHeartbeat:     l.LastHeartbeat,
		TTL:               int(l.Ttl),
		GracePeriod:       int(l.GracePeriod),
	}
}

func resolutionToInfo(r *Resolution) *service.ResolutionInfo {
	return &service.ResolutionInfo{
		ResolutionID:      r.ResolutionID,
		SessionID:         r.SessionID,
		TopicID:           r.TopicID,
		ResolutionType:    r.ResolutionType,
		RoundsUsed:        int(r.RoundsUsed),
		RevisionsUsed:     int(r.RevisionsUsed),
		HumanReviewed:     r.HumanReviewed,
		ConsensusPoints:   r.ConsensusPoints,
		DivergencePoints:  r.DivergencePoints,
		SeatConfirmations: r.SeatConfirmations,
		EscalationReason:  r.EscalationReason.String,
		EscalationSource:  r.EscalationSource.String,
		Risks:             r.Risks,
		Assumptions:       r.Assumptions,
		ActionItems:       r.ActionItems,
		EvidenceChain:     r.EvidenceChain,
		CreatedAt:         r.CreatedAt,
		FinalizedAt:       timeOrNil(r.FinalizedAt),
	}
}

func discussionInstanceToInfo(r *GetDiscussionInstanceRow) *service.DiscussionSessionInfo {
	return &service.DiscussionSessionInfo{
		InstanceID:       r.InstanceID,
		RoomDefinitionID: r.RoomDefinitionID,
		TaskID:           r.TaskID,
		Status:           string(r.Status),
		OwnerID:          r.OwnerID.String,
		TopicID:          r.TopicID.String,
		SessionType:      r.SessionType,
		CurrentPhase:     extractPhaseFromMemory(r.TaskLocalMemory),
		RoundCount:       int(r.RoundCount),
		RevisionCount:    int(r.RevisionCount),
		RoundBudget:      int(r.RoundBudgetEffective),
		RevisionBudget:   int(r.RevisionBudgetEffective),
		ExtendedRounds:   int(r.ExtendedRounds),
		PausedFrom:       r.PausedFrom.String,
		TopicTitle:       r.TopicTitle.String,
		TopicQuestion:    r.TopicQuestion.String,
		TopicExpectedOutputType: r.TopicExpectedOutputType.String,
	}
}

func extractPhaseFromMemory(mem json.RawMessage) string {
	var m map[string]interface{}
	if json.Unmarshal(mem, &m) == nil {
		if p, ok := m["current_phase"].(string); ok {
			return p
		}
	}
	return ""
}

func timeOrNil(t pgtype.Timestamptz) *time.Time {
	if t.Valid {
		return &t.Time
	}
	return nil
}

func stringOrEmpty(t interface{}) string {
	switch v := t.(type) {
	case pgtype.Text:
		return v.String
	case string:
		return v
	default:
		return ""
	}
}

func intOrZero(v interface{}) int {
	switch i := v.(type) {
	case int32:
		return int(i)
	case int64:
		return int(i)
	case int:
		return i
	default:
		return 0
	}
}
