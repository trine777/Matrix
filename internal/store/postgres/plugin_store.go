package pgstore

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/service"
)

// PluginStore implements service.PluginStore backed by PostgreSQL.
type PluginStore struct {
	pool           Pool
	repo           *Repository
	verifiedAgents sync.Map // key: "agentID:roomDefID" → time.Time
}

func NewPluginStore(pool Pool, repo *Repository) *PluginStore {
	return &PluginStore{pool: pool, repo: repo}
}

// --- Auth ---

func (s *PluginStore) VerifyAgent(ctx context.Context, agentID, roomDefID, credentials string) error {
	q := New(s.pool)
	auth, err := q.CheckAgentAuth(ctx, CheckAgentAuthParams{
		AgentID:          agentID,
		RoomDefinitionID: roomDefID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	if err != nil {
		return err
	}
	// If credentials provided, verify them.
	if credentials != "" && auth.CredentialHash != credentials {
		return service.ErrUnauthorized
	}
	return nil
}

// --- Verified agents cache (two-stage auth closure) ---

const verifiedAgentTTL = 1 * time.Hour

func (s *PluginStore) RegisterVerifiedAgent(_ context.Context, agentID, roomDefID string) error {
	s.verifiedAgents.Store(agentID+":"+roomDefID, time.Now())
	return nil
}

func (s *PluginStore) IsAgentVerified(_ context.Context, agentID, roomDefID string) (bool, error) {
	v, ok := s.verifiedAgents.Load(agentID + ":" + roomDefID)
	if !ok {
		return false, nil
	}
	if time.Since(v.(time.Time)) > verifiedAgentTTL {
		s.verifiedAgents.Delete(agentID + ":" + roomDefID)
		return false, nil
	}
	return true, nil
}

// --- Context fetch (v1: always succeeds) ---

func (s *PluginStore) FetchNodeContext(_ context.Context, _, _ string) (*service.ContextFetchResult, error) {
	return &service.ContextFetchResult{Status: "success"}, nil
}

// --- Lookups ---

func (s *PluginStore) GetRoomDefinition(ctx context.Context, id string) (*service.RoomDefInfo, error) {
	q := New(s.pool)
	room, err := q.GetRoomDefinition(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.RoomDefInfo{
		RoomDefinitionID:  room.RoomDefinitionID,
		RoomKey:           room.RoomKey,
		Status:            string(room.Status),
		AcceptedTaskTypes: room.AcceptedTaskTypes,
		WorkflowPaths:     room.WorkflowPaths,
		SeatPolicy:        room.SeatPolicy,
		InstancePolicy:    room.InstancePolicy,
		ReviewPolicy:      room.ReviewPolicy,
		DispatchRules:     room.DispatchRules,
		InputSchema:       room.InputSchema,
		OutputSchema:      room.OutputSchema,
		QualityGates:      room.QualityGates,
	}, nil
}

func (s *PluginStore) GetTask(ctx context.Context, taskID string) (*service.TaskInfo, error) {
	q := New(s.pool)
	t, err := q.GetTask(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	matchedRoom := ""
	if t.MatchedRoomDefinitionID.Valid {
		matchedRoom = t.MatchedRoomDefinitionID.String
	}
	hint := ""
	if t.IntentHint.Valid {
		hint = t.IntentHint.String
	}
	return &service.TaskInfo{
		TaskID:                  t.TaskID,
		TaskType:                t.TaskType,
		RequesterID:             t.RequesterID,
		Status:                  string(t.Status),
		MatchedRoomDefinitionID: matchedRoom,
		InputPayload:            t.InputPayload,
		CurrentRevision:         int(t.CurrentRevision),
		IntentHint:              hint,
		Executor:                t.Executor.String,
		ExecutorMode:            t.ExecutorMode.String,
	}, nil
}

func (s *PluginStore) GetInstance(ctx context.Context, instanceID string) (*service.InstanceInfo, error) {
	q := New(s.pool)
	inst, err := q.GetRoomInstance(ctx, instanceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return instanceToInfo(inst), nil
}

func instanceToInfo(inst RoomInstance) *service.InstanceInfo {
	return &service.InstanceInfo{
		InstanceID:       inst.InstanceID,
		RoomDefinitionID: inst.RoomDefinitionID,
		TaskID:           inst.TaskID,
		Revision:         int(inst.Revision),
		WorkflowPath:     inst.WorkflowPath,
		CurrentNode:      inst.CurrentNode,
		CompletedNodes:   inst.CompletedNodes,
		RetryCount:       int(inst.RetryCount),
		Status:           string(inst.Status),
		Resumable:        inst.Resumable,
		GateStatus:       inst.GateStatus,
	}
}

func (s *PluginStore) GetActiveSeat(ctx context.Context, instanceID string) (*service.SeatInfo, error) {
	q := New(s.pool)
	seats, err := q.GetSeatByInstance(ctx, instanceID)
	if err != nil {
		return nil, err
	}
	// Find the first non-released, non-recycled seat.
	for _, seat := range seats {
		if seat.Status != SeatStatusReleased && seat.Status != SeatStatusRecycled {
			return seatToInfo(seat), nil
		}
	}
	return nil, service.ErrNotFound
}

func (s *PluginStore) GetSeat(ctx context.Context, seatID string) (*service.SeatInfo, error) {
	q := New(s.pool)
	seat, err := q.GetSeat(ctx, seatID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return seatToInfo(seat), nil
}

func seatToInfo(seat Seat) *service.SeatInfo {
	agentID := ""
	if seat.AgentID.Valid {
		agentID = seat.AgentID.String
	}
	return &service.SeatInfo{
		SeatID:          seat.SeatID,
		InstanceID:      seat.InstanceID,
		AgentID:         agentID,
		Status:          string(seat.Status),
		LeaseGeneration: int(seat.LeaseGeneration),
		TTL:             int(seat.Ttl),
		GracePeriod:     int(seat.GracePeriod),
	}
}

func (s *PluginStore) GetWorkflowSteps(ctx context.Context, workflowTemplateID string) ([]service.WorkflowStep, error) {
	q := New(s.pool)
	wf, err := q.GetWorkflowTemplate(ctx, workflowTemplateID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var steps []service.WorkflowStep
	if err := json.Unmarshal(wf.Steps, &steps); err != nil {
		return nil, fmt.Errorf("unmarshal workflow steps: %w", err)
	}
	return steps, nil
}

func (s *PluginStore) GetNodeTemplate(ctx context.Context, nodeTemplateID string) (*service.NodeInfo, error) {
	q := New(s.pool)
	n, err := q.GetNodeTemplate(ctx, nodeTemplateID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	fallback := ""
	if n.FallbackCellID.Valid {
		fallback = n.FallbackCellID.String
	}
	return &service.NodeInfo{
		NodeTemplateID:       n.NodeTemplateID,
		Name:                 n.Name,
		NodeType:             string(n.NodeType),
		MainCellID:           n.MainCellID,
		FallbackCellID:       fallback,
		OutputRequiredFields: n.OutputRequiredFields,
	}, nil
}

func (s *PluginStore) GetCellSpec(ctx context.Context, cellID string) (*service.CellInfo, error) {
	q := New(s.pool)
	c, err := q.GetCellSpec(ctx, cellID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.CellInfo{
		CellSpecID:     c.CellSpecID,
		Goal:           c.Goal,
		InputSchema:    c.InputSchema,
		OutputSchema:   c.OutputSchema,
		SkillRefs:      c.SkillRefs,
		Plan:           c.Plan,
		RetryPolicy:    c.RetryPolicy,
		ExitConditions: c.ExitConditions,
		QualityChecks:  c.QualityChecks,
	}, nil
}

func (s *PluginStore) GetSkillSpec(ctx context.Context, skillSpecID string) (*service.SkillInfo, error) {
	q := New(s.pool)
	sk, err := q.GetSkillSpec(ctx, skillSpecID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.SkillInfo{
		SkillSpecID: sk.SkillSpecID,
		Name:        sk.Name,
		Version:     int(sk.Version),
		Skeleton:    sk.Skeleton,
		Expression:  sk.Expression,
		Constraints: sk.Constraints,
	}, nil
}

func (s *PluginStore) GetLatestArtifact(ctx context.Context, instanceID, nodeID string) (*service.ArtifactInfo, error) {
	q := New(s.pool)
	a, err := q.GetLatestArtifact(ctx, GetLatestArtifactParams{
		InstanceID: instanceID,
		NodeID:     nodeID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.ArtifactInfo{
		ArtifactID:       a.ArtifactID,
		InstanceID:       a.InstanceID,
		NodeID:           a.NodeID,
		ArtifactType:     a.ArtifactType,
		ArtifactRevision: int(a.ArtifactRevision),
		Content:          a.Content,
		ContentHash:      a.ContentHash,
	}, nil
}

func (s *PluginStore) GetArtifactContent(ctx context.Context, artifactID string) (*service.ArtifactInfo, error) {
	q := New(s.pool)
	a, err := q.GetArtifact(ctx, artifactID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.ArtifactInfo{
		ArtifactID:       a.ArtifactID,
		InstanceID:       a.InstanceID,
		NodeID:           a.NodeID,
		ArtifactType:     a.ArtifactType,
		ArtifactRevision: int(a.ArtifactRevision),
		Content:          a.Content,
		ContentHash:      a.ContentHash,
	}, nil
}

func (s *PluginStore) UpdateFlowHints(ctx context.Context, instanceID string, flowHints json.RawMessage) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE room_instances SET flow_hints = $1 WHERE instance_id = $2`,
		flowHints, instanceID)
	return err
}

func (s *PluginStore) GetFlowHints(ctx context.Context, instanceID string) (json.RawMessage, error) {
	var hints json.RawMessage
	err := s.pool.QueryRow(ctx,
		`SELECT flow_hints FROM room_instances WHERE instance_id = $1`, instanceID).Scan(&hints)
	if err != nil {
		return nil, err
	}
	return hints, nil
}

func (s *PluginStore) HasArtifact(ctx context.Context, instanceID, nodeID string) (bool, error) {
	_, err := s.GetLatestArtifact(ctx, instanceID, nodeID)
	if errors.Is(err, service.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *PluginStore) MaxRevision(ctx context.Context, taskID string) (int, error) {
	q := New(s.pool)
	instances, err := q.ListRoomInstancesByTask(ctx, taskID)
	if err != nil {
		return 0, err
	}
	maxRev := 0
	for _, inst := range instances {
		if int(inst.Revision) > maxRev {
			maxRev = int(inst.Revision)
		}
	}
	return maxRev, nil
}

// --- Idempotency ---

func (s *PluginStore) CheckIdempotency(ctx context.Context, key, bodyHash string) (*service.IdempotencyHit, error) {
	rec, isRepeat, err := s.repo.CheckIdempotency(ctx, key, bodyHash)
	if err != nil {
		if errors.Is(err, ErrIdempotencyConflict) {
			return nil, service.ErrIdempotencyMiss
		}
		return nil, err
	}
	if isRepeat {
		return &service.IdempotencyHit{
			Response:   rec.Response,
			StatusCode: int(rec.StatusCode),
		}, nil
	}
	return nil, nil // new key
}

func (s *PluginStore) RecordIdempotency(ctx context.Context, key, endpoint, bodyHash string, response json.RawMessage, statusCode int) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if err := s.repo.RecordIdempotency(ctx, tx, key, endpoint, bodyHash, response, int32(statusCode)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// --- Transactional: EnterRoom ---

func (s *PluginStore) EnterRoom(ctx context.Context, p service.EnterRoomParams) (*service.EnterRoomResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// Create RoomInstance.
	_, err = q.CreateRoomInstance(ctx, CreateRoomInstanceParams{
		InstanceID:       p.InstanceID,
		RoomDefinitionID: p.RoomDefinitionID,
		TaskID:           p.TaskID,
		RequesterID:      p.RequesterID,
		Revision:         int32(p.Revision),
		WorkflowPath:     p.WorkflowPath,
		CurrentNode:      p.FirstNode,
		PathResolution:   p.PathResolution,
	})
	if err != nil {
		return nil, fmt.Errorf("create room instance: %w", err)
	}

	// Create Seat (idle → created with agent).
	_, err = q.CreateSeat(ctx, CreateSeatParams{
		SeatID:      p.SeatID,
		InstanceID:  p.InstanceID,
		Ttl:         int32(p.SeatTTL),
		GracePeriod: int32(p.SeatGracePeriod),
	})
	if err != nil {
		return nil, fmt.Errorf("create seat: %w", err)
	}

	// Reserve + Occupy seat.
	_, err = q.ReserveSeat(ctx, ReserveSeatParams{
		SeatID:  p.SeatID,
		AgentID: pgtype.Text{String: p.AgentID, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("reserve seat: %w", err)
	}
	_, err = q.OccupySeat(ctx, OccupySeatParams{
		SeatID:  p.SeatID,
		AgentID: pgtype.Text{String: p.AgentID, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("occupy seat: %w", err)
	}

	// Transition Task: accepted → assigned (T3), then assigned → in_progress (T4).
	task, err := q.GetTask(ctx, p.TaskID)
	if err != nil {
		return nil, fmt.Errorf("get task: %w", err)
	}

	if task.Status == TaskStatusAccepted {
		_, err = q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusAssigned,
		})
		if err != nil {
			return nil, fmt.Errorf("task T3: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "task", "T3", "accepted", "assigned"); err != nil {
			return nil, err
		}
	}

	_, err = q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
		TaskID: p.TaskID,
		Status: TaskStatusInProgress,
	})
	if err != nil {
		return nil, fmt.Errorf("task T4: %w", err)
	}
	if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "task", "T4", "assigned", "in_progress"); err != nil {
		return nil, err
	}

	// Transition Instance: created → running (R1).
	_, err = q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
		InstanceID: p.InstanceID,
		Status:     RoomInstanceStatusRunning,
	})
	if err != nil {
		return nil, fmt.Errorf("instance R1: %w", err)
	}
	if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R1", "created", "running"); err != nil {
		return nil, err
	}

	// Update task derived caches.
	instances, err := q.ListRoomInstancesByTask(ctx, p.TaskID)
	if err != nil {
		return nil, err
	}
	refs := make([]string, len(instances))
	maxRev := int32(0)
	for i, ri := range instances {
		refs[i] = ri.InstanceID
		if ri.Revision > maxRev {
			maxRev = ri.Revision
		}
	}
	if err := q.UpdateTaskDerivedCaches(ctx, UpdateTaskDerivedCachesParams{
		TaskID:          p.TaskID,
		InstanceRefs:    refs,
		CurrentRevision: maxRev,
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &service.EnterRoomResult{
		InstanceID:      p.InstanceID,
		SeatID:          p.SeatID,
		LeaseGeneration: 1, // freshly created seat starts at generation 1
	}, nil
}

// --- D21: Protocol v2 store methods ---

// GetRunningInstanceByTask returns the running instance + occupied/heartbeat_lost seat for a task.
// Returns ErrNotFound if no running instance exists.
func (s *PluginStore) GetRunningInstanceByTask(ctx context.Context, taskID string) (*service.RunningInstanceInfo, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT ri.instance_id, ri.agent_id, ri.current_node, ri.room_definition_id,
		       s.seat_id, s.lease_generation, s.status AS seat_status
		FROM room_instances ri
		JOIN seats s ON s.instance_id = ri.instance_id
		WHERE ri.task_id = $1
		  AND ri.status = 'running'
		  AND s.status IN ('occupied', 'heartbeat_lost')
		LIMIT 1`, taskID)

	var info service.RunningInstanceInfo
	var seatStatus string
	err := row.Scan(&info.InstanceID, &info.AgentID, &info.CurrentNode, &info.RoomDefinitionID,
		&info.SeatID, &info.LeaseGeneration, &seatStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}
	info.SeatStatus = seatStatus
	return &info, nil
}

// RenewSeatOnRecovery resets a seat to occupied and refreshes heartbeat on session recovery.
// This prevents the "recover then immediate 409" loop (Codex MH-2).
func (s *PluginStore) RenewSeatOnRecovery(ctx context.Context, seatID string, leaseGen int) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE seats SET
			status = 'occupied',
			last_heartbeat = now()
		WHERE seat_id = $1 AND lease_generation = $2`,
		seatID, leaseGen)
	return err
}

// BlockInstance transitions a running instance to blocked/resumable and releases its seat.
// Used for explicit needs_input / context_unavailable (D21 G4).
func (s *PluginStore) BlockInstance(ctx context.Context, p service.BlockInstanceParams) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// Block instance.
	_, err = tx.Exec(ctx, `
		UPDATE room_instances SET
			status = 'blocked',
			block_reason = $2
		WHERE instance_id = $1 AND status = 'running'`, p.InstanceID, p.BlockReason)
	if err != nil {
		return err
	}

	// Release seat.
	_, err = tx.Exec(ctx, `
		UPDATE seats SET status = 'released'
		WHERE seat_id = $1 AND lease_generation = $2`,
		p.SeatID, p.LeaseGeneration)
	if err != nil {
		return err
	}

	// Reset task to accepted so it can be re-picked after resume.
	_, err = tx.Exec(ctx, `
		UPDATE tasks SET status = 'accepted'
		WHERE task_id = $1 AND status = 'in_progress'`, p.TaskID)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// TouchHeartbeat refreshes the seat's last_heartbeat. Called after submit-artifact / finish-node.
// Reduces the reaper race window (D21 G7).
func (s *PluginStore) TouchHeartbeat(ctx context.Context, seatID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE seats SET last_heartbeat = now()
		WHERE seat_id = $1 AND status = 'occupied'`, seatID)
	return err
}

// --- Transactional: CreateArtifact ---

func (s *PluginStore) CreateArtifact(ctx context.Context, p service.CreateArtifactParams) (*service.ArtifactResult, error) {
	q := New(s.pool)
	auditMeta := p.AuditMeta
	if len(auditMeta) == 0 {
		auditMeta = json.RawMessage(`{}`)
	}
	a, err := q.CreateArtifact(ctx, CreateArtifactParams{
		ArtifactID:       p.ArtifactID,
		InstanceID:       p.InstanceID,
		NodeID:           p.NodeID,
		ArtifactType:     p.ArtifactType,
		ArtifactRevision: int32(p.ArtifactRevision),
		Content:          p.Content,
		ContentHash:      p.ContentHash,
		CreatedByAgentID: pgtype.Text{String: p.AgentID, Valid: p.AgentID != ""},
		AuditMeta:        auditMeta,
	})
	if err != nil {
		return nil, err
	}
	return &service.ArtifactResult{
		ArtifactID:       a.ArtifactID,
		ArtifactRevision: int(a.ArtifactRevision),
		ContentHash:      a.ContentHash,
	}, nil
}

// --- Integrity epoch warmup ---

func (s *PluginStore) HasPassedGateRecord(ctx context.Context) (bool, error) {
	// Check if any room_instance has a gate_status entry with "passed": true.
	// Uses jsonb_each to structurally inspect each node's gate result.
	// This is a startup-time query, not hot-path.
	row := s.pool.QueryRow(ctx,
		`SELECT EXISTS(
			SELECT 1 FROM room_instances ri,
			LATERAL jsonb_each(ri.gate_status) AS gs(node_key, gate_val)
			WHERE gate_val @> '{"passed": true}'::jsonb
			LIMIT 1
		)`)
	var exists bool
	if err := row.Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

// --- Transactional: PersistFinishNode ---

func (s *PluginStore) PersistFinishNode(ctx context.Context, p service.FinishNodePersist) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// D26 CAS: Lock the instance row and verify expected state to prevent concurrent mutations.
	// CurrentNode must always be set by callers — an empty value is a programming error, not a
	// reason to skip the check.
	if p.CurrentNode == "" {
		return fmt.Errorf("CAS error: CurrentNode must be set by caller (InstanceID=%s)", p.InstanceID)
	}
	var lockedNode string
	var lockedStatus RoomInstanceStatus
	casErr := tx.QueryRow(ctx,
		`SELECT current_node, status FROM room_instances WHERE instance_id = $1 FOR UPDATE`,
		p.InstanceID).Scan(&lockedNode, &lockedStatus)
	if casErr != nil {
		return fmt.Errorf("CAS lock: %w", casErr)
	}
	if lockedNode != p.CurrentNode || lockedStatus != RoomInstanceStatusRunning {
		return fmt.Errorf("CAS failed: expected node=%s status=running, got node=%s status=%s",
			p.CurrentNode, lockedNode, string(lockedStatus))
	}

	q := New(tx)

	switch p.Branch {
	case "advance":
		// R2: running → running (advance node).
		if err := q.UpdateRoomInstanceNode(ctx, UpdateRoomInstanceNodeParams{
			InstanceID:     p.InstanceID,
			CurrentNode:    p.NextNode,
			CompletedNodes: p.CompletedNodes,
			RetryCount:     0,
		}); err != nil {
			return fmt.Errorf("advance node: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R2", "running", "running"); err != nil {
			return err
		}

	case "complete_review":
		// R3: running → completed.
		_, err := q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.InstanceID,
			Status:     RoomInstanceStatusCompleted,
		})
		if err != nil {
			return fmt.Errorf("R3: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R3", "running", "completed"); err != nil {
			return err
		}
		// S9: release seat.
		if p.SeatID != "" {
			if _, err := q.ReleaseSeat(ctx, p.SeatID); err != nil {
				return fmt.Errorf("S9: %w", err)
			}
			if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "seat", "S9", "occupied", "released"); err != nil {
				return err
			}
		}
		// T5a: in_progress → pending_review.
		_, err = q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusPendingReview,
		})
		if err != nil {
			return fmt.Errorf("T5a: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "task", "T5a", "in_progress", "pending_review"); err != nil {
			return err
		}

	case "complete_auto":
		// R3: running → completed.
		_, err := q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.InstanceID,
			Status:     RoomInstanceStatusCompleted,
		})
		if err != nil {
			return fmt.Errorf("R3: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R3", "running", "completed"); err != nil {
			return err
		}
		// S9: release seat.
		if p.SeatID != "" {
			if _, err := q.ReleaseSeat(ctx, p.SeatID); err != nil {
				return fmt.Errorf("S9: %w", err)
			}
			if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "seat", "S9", "occupied", "released"); err != nil {
				return err
			}
		}
		// T5b: in_progress → approved.
		_, err = q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusApproved,
		})
		if err != nil {
			return fmt.Errorf("T5b: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "task", "T5b", "in_progress", "approved"); err != nil {
			return err
		}
		// Create auto-approve ReviewRecord.
		if p.ReviewRecordID != "" {
			_, err := q.CreateReviewRecord(ctx, CreateReviewRecordParams{
				ReviewID:   p.ReviewRecordID,
				TaskID:     p.TaskID,
				InstanceID: pgtype.Text{String: p.InstanceID, Valid: true},
				Round:      0,
				Decision:   ReviewDecisionAutoApproved,
				ReviewerID: "system",
			})
			if err != nil {
				return fmt.Errorf("auto-approve review: %w", err)
			}
		}

	case "retry":
		// R4: running → retrying.
		if err := q.UpdateRoomInstanceRetryCount(ctx, UpdateRoomInstanceRetryCountParams{
			InstanceID: p.InstanceID,
			RetryCount: int32(p.RetryCount),
		}); err != nil {
			return fmt.Errorf("R4 retry count: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R4", "running", "retrying"); err != nil {
			return err
		}
		// Context fetch succeeded → R10: retrying → running.
		_, err := q.UpdateRoomInstanceStatus(ctx, UpdateRoomInstanceStatusParams{
			InstanceID: p.InstanceID,
			Status:     RoomInstanceStatusRunning,
		})
		if err != nil {
			return fmt.Errorf("R10: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R10", "retrying", "running"); err != nil {
			return err
		}

	case "retry_blocked":
		// R4: running → retrying (retry count already set above via UpdateRoomInstanceRetryCount).
		if err := q.UpdateRoomInstanceRetryCount(ctx, UpdateRoomInstanceRetryCountParams{
			InstanceID: p.InstanceID,
			RetryCount: int32(p.RetryCount),
		}); err != nil {
			return fmt.Errorf("R4 retry count: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R4", "running", "retrying"); err != nil {
			return err
		}
		// Context fetch soft failure → R14: retrying → blocked (resumable).
		if err := q.SetRoomInstanceBlocked(ctx, SetRoomInstanceBlockedParams{
			InstanceID:    p.InstanceID,
			Resumable:     true,
			BlockedReason: pgtype.Text{String: p.BlockedReason, Valid: p.BlockedReason != ""},
		}); err != nil {
			return fmt.Errorf("R14: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R14", "retrying", "blocked"); err != nil {
			return err
		}

	case "retry_failed":
		// R4: running → retrying.
		if err := q.UpdateRoomInstanceRetryCount(ctx, UpdateRoomInstanceRetryCountParams{
			InstanceID: p.InstanceID,
			RetryCount: int32(p.RetryCount),
		}); err != nil {
			return fmt.Errorf("R4 retry count: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R4", "running", "retrying"); err != nil {
			return err
		}
		// Context fetch hard failure → R15: retrying → failed.
		if err := q.SetRoomInstanceFailed(ctx, SetRoomInstanceFailedParams{
			InstanceID:    p.InstanceID,
			FailureReason: pgtype.Text{String: fmt.Sprintf("%v", p.FailureReasons), Valid: true},
		}); err != nil {
			return fmt.Errorf("R15: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R15", "retrying", "failed"); err != nil {
			return err
		}
		// T6: in_progress → failed.
		_, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusFailed,
		})
		if err != nil {
			return fmt.Errorf("T6: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "task", "T6", "in_progress", "failed"); err != nil {
			return err
		}
		// S9: release seat.
		if p.SeatID != "" {
			if _, err := q.ReleaseSeat(ctx, p.SeatID); err != nil {
				return fmt.Errorf("S9: %w", err)
			}
			if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "seat", "S9", "occupied", "released"); err != nil {
				return err
			}
		}

	case "fail":
		// R5: running → failed.
		if err := q.SetRoomInstanceFailed(ctx, SetRoomInstanceFailedParams{
			InstanceID:    p.InstanceID,
			FailureReason: pgtype.Text{String: fmt.Sprintf("%v", p.FailureReasons), Valid: true},
		}); err != nil {
			return fmt.Errorf("R5: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R5", "running", "failed"); err != nil {
			return err
		}
		// T6: in_progress → failed.
		_, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusFailed,
		})
		if err != nil {
			return fmt.Errorf("T6: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "task", "T6", "in_progress", "failed"); err != nil {
			return err
		}
		// S9: release seat.
		if p.SeatID != "" {
			if _, err := q.ReleaseSeat(ctx, p.SeatID); err != nil {
				return fmt.Errorf("S9: %w", err)
			}
			if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "seat", "S9", "occupied", "released"); err != nil {
				return err
			}
		}

	default:
		return fmt.Errorf("unknown finish-node branch: %s", p.Branch)
	}

	// Write gate_result to gate_status as per-node map.
	// gate_status is a JSONB blob keyed by node_id, so each node's gate result
	// is preserved even as subsequent nodes finish.
	if len(p.GateResult) > 0 && p.CurrentNode != "" {
		// Read current gate_status.
		inst, err := q.GetRoomInstance(ctx, p.InstanceID)
		if err != nil {
			return fmt.Errorf("read gate_status: %w", err)
		}
		existing := make(map[string]json.RawMessage)
		if len(inst.GateStatus) > 0 {
			_ = json.Unmarshal(inst.GateStatus, &existing)
		}
		existing[p.CurrentNode] = p.GateResult
		merged, _ := json.Marshal(existing)
		if err := q.UpdateRoomInstanceGateStatus(ctx, UpdateRoomInstanceGateStatusParams{
			InstanceID: p.InstanceID,
			GateStatus: merged,
		}); err != nil {
			return fmt.Errorf("write gate_status: %w", err)
		}
	}

	return tx.Commit(ctx)
}

// --- Transactional: ResumeInstance ---

func (s *PluginStore) ResumeInstance(ctx context.Context, p service.ResumeParams) (*service.ResumeResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// Create new Seat (all branches need a seat for audit).
	_, err = q.CreateSeat(ctx, CreateSeatParams{
		SeatID:      p.SeatID,
		InstanceID:  p.InstanceID,
		Ttl:         int32(p.SeatTTL),
		GracePeriod: int32(p.GracePeriod),
	})
	if err != nil {
		return nil, fmt.Errorf("create seat: %w", err)
	}

	switch p.Branch {
	case "success":
		// Reserve + Occupy.
		_, err = q.ReserveSeat(ctx, ReserveSeatParams{
			SeatID:  p.SeatID,
			AgentID: pgtype.Text{String: p.AgentID, Valid: true},
		})
		if err != nil {
			return nil, fmt.Errorf("reserve seat: %w", err)
		}
		seat, err := q.OccupySeat(ctx, OccupySeatParams{
			SeatID:  p.SeatID,
			AgentID: pgtype.Text{String: p.AgentID, Valid: true},
		})
		if err != nil {
			return nil, fmt.Errorf("occupy seat: %w", err)
		}

		// R8: blocked → running.
		if err := q.ClearRoomInstanceBlocked(ctx, p.InstanceID); err != nil {
			return nil, fmt.Errorf("R8: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R8", "blocked", "running"); err != nil {
			return nil, err
		}

		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}

		return &service.ResumeResult{
			SeatID:          p.SeatID,
			LeaseGeneration: int(seat.LeaseGeneration),
		}, nil

	case "soft_failure":
		// S8: release the just-created seat. Instance stays blocked.
		if _, err := q.ReleaseSeat(ctx, p.SeatID); err != nil {
			return nil, fmt.Errorf("S8: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "seat", "S8", "idle", "released"); err != nil {
			return nil, err
		}

		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return nil, nil

	case "hard_failure":
		// S9: release the just-created seat.
		if _, err := q.ReleaseSeat(ctx, p.SeatID); err != nil {
			return nil, fmt.Errorf("S9: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "seat", "S9", "idle", "released"); err != nil {
			return nil, err
		}

		// R20: blocked → failed.
		if err := q.SetRoomInstanceFailed(ctx, SetRoomInstanceFailedParams{
			InstanceID:    p.InstanceID,
			FailureReason: pgtype.Text{String: p.FailureReason, Valid: p.FailureReason != ""},
		}); err != nil {
			return nil, fmt.Errorf("R20: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "room_instance", "R20", "blocked", "failed"); err != nil {
			return nil, err
		}

		// T6: in_progress → failed.
		_, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
			TaskID: p.TaskID,
			Status: TaskStatusFailed,
		})
		if err != nil {
			return nil, fmt.Errorf("T6: %w", err)
		}
		if err := s.writeEventLog(ctx, q, p.InstanceID, p.TaskID, "task", "T6", "in_progress", "failed"); err != nil {
			return nil, err
		}

		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return nil, nil

	default:
		return nil, fmt.Errorf("unknown resume branch: %s", p.Branch)
	}
}

// --- Transactional: ForceReleaseSeat ---

func (s *PluginStore) ForceReleaseSeat(ctx context.Context, p service.ForceReleaseParams) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	if _, err := q.ReleaseSeat(ctx, p.SeatID); err != nil {
		return fmt.Errorf("force release: %w", err)
	}

	// Get instance for event log.
	seat, err := q.GetSeat(ctx, p.SeatID)
	if err != nil {
		return err
	}
	inst, err := q.GetRoomInstance(ctx, seat.InstanceID)
	if err != nil {
		return err
	}

	if err := s.writeEventLog(ctx, q, inst.InstanceID, inst.TaskID, "seat", "S8", string(seat.Status), "released"); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// --- Heartbeat ---

func (s *PluginStore) RenewHeartbeat(ctx context.Context, seatID, agentID string, leaseGen int) (*service.HeartbeatResult, error) {
	q := New(s.pool)
	seat, err := q.UpdateHeartbeat(ctx, UpdateHeartbeatParams{
		SeatID:          seatID,
		AgentID:         pgtype.Text{String: agentID, Valid: true},
		LeaseGeneration: int32(leaseGen),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return &service.HeartbeatResult{
		TTLRemaining:    int(seat.Ttl),
		LeaseGeneration: int(seat.LeaseGeneration),
	}, nil
}

func (s *PluginStore) RecoverHeartbeat(ctx context.Context, seatID, agentID string, leaseGen int) (*service.HeartbeatResult, error) {
	// heartbeat_lost → occupied: use UpdateHeartbeat which checks agent_id + lease_generation.
	// But UpdateHeartbeat only matches status='occupied'. We need a different approach for heartbeat_lost.
	// Use UpdateSeatStatus to move to occupied, then update heartbeat.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)
	seat, err := q.UpdateSeatStatus(ctx, UpdateSeatStatusParams{
		SeatID: seatID,
		Status: SeatStatusOccupied,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrConflict
	}
	if err != nil {
		return nil, err
	}

	// Update heartbeat timestamp.
	seat, err = q.UpdateHeartbeat(ctx, UpdateHeartbeatParams{
		SeatID:          seatID,
		AgentID:         pgtype.Text{String: agentID, Valid: true},
		LeaseGeneration: int32(leaseGen),
	})
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &service.HeartbeatResult{
		TTLRemaining:    int(seat.Ttl),
		LeaseGeneration: int(seat.LeaseGeneration),
	}, nil
}

// --- D26: Discussion Gate store methods ---

func (s *PluginStore) GetActiveGateApproval(ctx context.Context, instanceID, nodeID, gateID string) (*service.GateApproval, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT approval_id, instance_id, node_id, gate_id, artifact_id, discussion_session_id,
		        confirmed_count, resolution_type, status
		 FROM discussion_gate_approvals
		 WHERE instance_id = $1 AND node_id = $2 AND gate_id = $3 AND superseded = false
		 LIMIT 1`, instanceID, nodeID, gateID)

	var a service.GateApproval
	err := row.Scan(&a.ApprovalID, &a.InstanceID, &a.NodeID, &a.GateID, &a.ArtifactID,
		&a.DiscussionSessionID, &a.ConfirmedCount, &a.ResolutionType, &a.Status)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}
	return &a, nil
}

func (s *PluginStore) SupersedeGateApproval(ctx context.Context, instanceID, nodeID, gateID string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE discussion_gate_approvals SET superseded = true
		 WHERE instance_id = $1 AND node_id = $2 AND gate_id = $3 AND superseded = false`,
		instanceID, nodeID, gateID)
	return err
}

func (s *PluginStore) CreateGateApproval(ctx context.Context, p service.CreateGateApprovalParams) (*service.GateApproval, error) {
	b := make([]byte, 12)
	_, _ = crand.Read(b)
	approvalID := "gappr-" + hex.EncodeToString(b)

	row := s.pool.QueryRow(ctx,
		`INSERT INTO discussion_gate_approvals
		 (approval_id, instance_id, node_id, gate_id, artifact_id, discussion_session_id,
		  confirmed_count, resolution_type, status)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'approved')
		 RETURNING approval_id, instance_id, node_id, gate_id, artifact_id, discussion_session_id,
		           confirmed_count, resolution_type, status`,
		approvalID, p.InstanceID, p.NodeID, p.GateID, p.ArtifactID,
		p.DiscussionSessionID, p.ConfirmedCount, p.ResolutionType)

	var a service.GateApproval
	err := row.Scan(&a.ApprovalID, &a.InstanceID, &a.NodeID, &a.GateID, &a.ArtifactID,
		&a.DiscussionSessionID, &a.ConfirmedCount, &a.ResolutionType, &a.Status)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *PluginStore) GetDiscussionSessionStatus(ctx context.Context, sessionID string) (string, string, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT status, session_type FROM room_instances WHERE instance_id = $1`, sessionID)
	var status RoomInstanceStatus
	var sessionType string
	err := row.Scan(&status, &sessionType)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", service.ErrNotFound
		}
		return "", "", err
	}
	return string(status), sessionType, nil
}

// GetDiscussionSessionSourceTaskID returns the source_task_id of the topic associated with the
// given discussion session (room instance). Returns empty string (no error) when the session has
// no topic or the topic has no source_task_id.
func (s *PluginStore) GetDiscussionSessionSourceTaskID(ctx context.Context, sessionID string) (string, error) {
	var sourceTaskID pgtype.Text
	err := s.pool.QueryRow(ctx,
		`SELECT t.source_task_id
		 FROM room_instances ri
		 JOIN topics t ON t.topic_id = ri.topic_id
		 WHERE ri.instance_id = $1`,
		sessionID).Scan(&sourceTaskID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Session has no associated topic (or session not found) — return empty, not an error.
			return "", nil
		}
		return "", err
	}
	return sourceTaskID.String, nil
}

// ReplaceGateApproval atomically supersedes any existing active gate approval and inserts the new
// one, ensuring no window where two active approvals coexist.
func (s *PluginStore) ReplaceGateApproval(ctx context.Context, instanceID, nodeID, gateID string, p service.CreateGateApprovalParams) (*service.GateApproval, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// Supersede existing active approvals: set both superseded flag AND status for consistency
	// with the CHECK constraint (status IN ('approved','rejected','superseded')).
	_, err = tx.Exec(ctx,
		`UPDATE discussion_gate_approvals
		 SET superseded = true, status = 'superseded'
		 WHERE instance_id = $1 AND node_id = $2 AND gate_id = $3 AND superseded = false`,
		instanceID, nodeID, gateID)
	if err != nil {
		return nil, fmt.Errorf("supersede old approval: %w", err)
	}

	// Insert new approval.
	b := make([]byte, 12)
	_, _ = crand.Read(b)
	approvalID := "gappr-" + hex.EncodeToString(b)

	var a service.GateApproval
	err = tx.QueryRow(ctx,
		`INSERT INTO discussion_gate_approvals
		 (approval_id, instance_id, node_id, gate_id, artifact_id, discussion_session_id,
		  confirmed_count, resolution_type, status)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'approved')
		 RETURNING approval_id, instance_id, node_id, gate_id, artifact_id, discussion_session_id,
		           confirmed_count, resolution_type, status`,
		approvalID, p.InstanceID, p.NodeID, p.GateID, p.ArtifactID,
		p.DiscussionSessionID, p.ConfirmedCount, p.ResolutionType,
	).Scan(&a.ApprovalID, &a.InstanceID, &a.NodeID, &a.GateID, &a.ArtifactID,
		&a.DiscussionSessionID, &a.ConfirmedCount, &a.ResolutionType, &a.Status)
	if err != nil {
		return nil, fmt.Errorf("create gate approval: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *PluginStore) CountAgreeConfirmations(ctx context.Context, sessionID string) (int, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM discussion_confirmations
		 WHERE session_id = $1 AND stance = 'agree'`, sessionID)
	var count int
	err := row.Scan(&count)
	return count, err
}

// --- Event log helper ---

func (s *PluginStore) writeEventLog(ctx context.Context, q *Queries, instanceID, taskID, entity, transitionID, fromState, toState string) error {
	b := make([]byte, 8)
	_, _ = crand.Read(b)
	eventID := "evt-" + hex.EncodeToString(b)
	_, err := q.CreateEventLog(ctx, CreateEventLogParams{
		EventID:      eventID,
		InstanceID:   instanceID,
		TaskID:       taskID,
		EventType:    "state_transition",
		Entity:       EventEntity(entity),
		FromState:    pgtype.Text{String: fromState, Valid: true},
		ToState:      pgtype.Text{String: toState, Valid: true},
		TransitionID: pgtype.Text{String: transitionID, Valid: true},
		EmittedBy:    EventEmitterStateMachine,
	})
	return err
}
