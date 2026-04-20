package pgstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/service"
)

// AdminStore implements service.AdminStore backed by PostgreSQL.
type AdminStore struct {
	pool Pool
	repo *Repository
}

// NewAdminStore creates an AdminStore backed by the given pool and repository.
func NewAdminStore(pool Pool, repo *Repository) *AdminStore {
	return &AdminStore{pool: pool, repo: repo}
}

func optText(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func nullableJSON(data json.RawMessage) []byte {
	if len(data) == 0 {
		return nil
	}
	return []byte(data)
}

// --- Existence checks ---

func (s *AdminStore) SkillExists(ctx context.Context, id string) error {
	_, err := New(s.pool).GetSkillSpec(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	return err
}

func (s *AdminStore) CellExists(ctx context.Context, id string) error {
	_, err := New(s.pool).GetCellSpec(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	return err
}

func (s *AdminStore) NodeTemplateExists(ctx context.Context, id string) error {
	_, err := New(s.pool).GetNodeTemplate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	return err
}

func (s *AdminStore) WorkflowExists(ctx context.Context, id string) error {
	_, err := New(s.pool).GetWorkflowTemplate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	return err
}

func (s *AdminStore) RoomExists(ctx context.Context, id string) error {
	_, err := New(s.pool).GetRoomDefinition(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	return err
}

// --- Create operations ---

func (s *AdminStore) CreateSkill(ctx context.Context, req service.RegisterSkillReq) error {
	_, err := New(s.pool).CreateSkillSpec(ctx, CreateSkillSpecParams{
		SkillSpecID:  req.SkillSpecID,
		SkillKey:     req.SkillKey,
		Version:      int32(req.Version),
		Status:       AssetStatusStable,
		SupersedesID: optText(req.SupersedesID),
		Name:         req.Name,
		Skeleton:     req.Skeleton,
		Expression:   req.Expression,
		Constraints:  req.Constraints,
	})
	if isUniqueViolation(err) {
		return service.ErrAlreadyExists
	}
	return err
}

func (s *AdminStore) CreateCell(ctx context.Context, req service.RegisterCellReq) error {
	_, err := New(s.pool).CreateCellSpec(ctx, CreateCellSpecParams{
		CellSpecID:     req.CellSpecID,
		CellKey:        req.CellKey,
		Version:        int32(req.Version),
		Status:         AssetStatusStable,
		SupersedesID:   optText(req.SupersedesID),
		Goal:           req.Goal,
		InputSchema:    req.InputSchema,
		OutputSchema:   req.OutputSchema,
		SkillRefs:      req.SkillRefs,
		Plan:           req.Plan,
		RetryPolicy:    req.RetryPolicy,
		ExitConditions: req.ExitConditions,
		QualityChecks:  nullableJSON(req.QualityChecks),
		FallbackPolicy: nullableJSON(req.FallbackPolicy),
	})
	if isUniqueViolation(err) {
		return service.ErrAlreadyExists
	}
	return err
}

func (s *AdminStore) CreateNodeTemplate(ctx context.Context, req service.RegisterNodeTemplateReq) error {
	_, err := New(s.pool).CreateNodeTemplate(ctx, CreateNodeTemplateParams{
		NodeTemplateID:       req.NodeTemplateID,
		NodeKey:              req.NodeKey,
		Version:              int32(req.Version),
		Status:               AssetStatusStable,
		SupersedesID:         optText(req.SupersedesID),
		Name:                 req.Name,
		NodeType:             NodeType(req.NodeType),
		MainCellID:           req.MainCellID,
		FallbackCellID:       optText(req.FallbackCellID),
		OutputRequiredFields: req.OutputRequiredFields,
	})
	if isUniqueViolation(err) {
		return service.ErrAlreadyExists
	}
	return err
}

func (s *AdminStore) CreateWorkflow(ctx context.Context, req service.RegisterWorkflowReq) error {
	stepsJSON, err := json.Marshal(req.Steps)
	if err != nil {
		return err
	}
	_, err = New(s.pool).CreateWorkflowTemplate(ctx, CreateWorkflowTemplateParams{
		WorkflowTemplateID: req.WorkflowTemplateID,
		WorkflowKey:        req.WorkflowKey,
		Version:            int32(req.Version),
		Status:             AssetStatusStable,
		SupersedesID:       optText(req.SupersedesID),
		Name:               req.Name,
		Steps:              stepsJSON,
	})
	if isUniqueViolation(err) {
		return service.ErrAlreadyExists
	}
	return err
}

func (s *AdminStore) RegisterRoom(ctx context.Context, req service.RegisterRoomReq, auth []service.AuthEntry, acl []service.ReviewACLEntry) error {
	roomParams := CreateRoomDefinitionParams{
		RoomDefinitionID:   req.RoomDefinitionID,
		RoomKey:            req.RoomKey,
		Version:            int32(req.Version),
		Status:             AssetStatusStable,
		SupersedesID:       optText(req.SupersedesID),
		AcceptedTaskTypes:  req.AcceptedTaskTypes,
		InputSchema:        req.InputSchema,
		WorkflowPaths:      req.WorkflowPaths,
		CapabilityBindings: req.CapabilityBindings,
		MemorySlots:        req.MemorySlots,
		QualityGates:       req.QualityGates,
		OutputSchema:       req.OutputSchema,
		SeatPolicy:         req.SeatPolicy,
		InstancePolicy:     req.InstancePolicy,
		ReviewPolicy:       nullableJSON(req.ReviewPolicy),
		DispatchRules:      req.DispatchRules,
		XingjiSpecs:        req.XingjiSpecs,
		OwnerID:            optText(req.OwnerID),
	}

	authParams := make([]CreateAuthEntryParams, len(auth))
	for i, a := range auth {
		authParams[i] = CreateAuthEntryParams{
			AgentID:        a.AgentID,
			CredentialHash: a.CredentialHash,
		}
	}

	aclParams := make([]CreateReviewACLParams, len(acl))
	for i, r := range acl {
		aclParams[i] = CreateReviewACLParams{
			ReviewerID: r.ReviewerID,
		}
	}

	_, err := s.repo.RegisterRoomTx(ctx, roomParams, authParams, aclParams)
	if isUniqueViolation(err) {
		return service.ErrAlreadyExists
	}
	return err
}

// UpdateRoom updates mutable fields of an existing room definition (workflow_paths, quality_gates, etc.).
//
// F1 变律 A4.1 metrics preservation (rollback: unset env var → legacy behavior):
//   MATRIX_VARIANCE_PRESERVE_METRICS_ON_UPDATE=true (or p.PreserveMetrics=true)
//   → before overwriting workflow_paths, merge auto_metrics + feedback_metrics
//     from the existing row into any new entry whose path_id matches.
//     New path_ids keep their empty defaults; deleted path_ids are dropped.
//
// The merge is best-effort: malformed existing JSONB is logged and silently
// skipped rather than blocking the update — preserves the "dumb overwrite"
// fallback when something is off.
func (s *AdminStore) UpdateRoom(ctx context.Context, p service.UpdateRoomParams) error {
	newPaths := p.WorkflowPaths
	preserve := p.PreserveMetrics || os.Getenv("MATRIX_VARIANCE_PRESERVE_METRICS_ON_UPDATE") == "true"
	if preserve && len(newPaths) > 0 {
		merged, err := mergeWorkflowPathMetrics(ctx, s.pool, p.RoomDefinitionID, newPaths)
		if err == nil && len(merged) > 0 {
			newPaths = merged
		}
		// Silent fallthrough: on merge failure, fall back to plain replace.
		// The alternative (hard-fail) blocks deploys on a metrics quirk;
		// worst-case outcome is metrics reset, which is what legacy did anyway.
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE room_definitions SET
			workflow_paths      = COALESCE($2, workflow_paths),
			quality_gates       = COALESCE($3, quality_gates),
			capability_bindings = COALESCE($4, capability_bindings),
			accepted_task_types = COALESCE($5, accepted_task_types),
			version             = version + 1
		WHERE room_definition_id = $1`,
		p.RoomDefinitionID, newPaths, p.QualityGates, p.CapabilityBindings, p.AcceptedTaskTypes,
	)
	return err
}

// mergeWorkflowPathMetrics copies auto_metrics + feedback_metrics from the
// live row into the new workflow_paths JSONB, keyed by path_id. Returns the
// serialized merged JSONB. Errors mean "fall back to plain overwrite", never
// block the update.
func mergeWorkflowPathMetrics(
	ctx context.Context,
	pool interface {
		QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	},
	roomDefID string,
	incoming json.RawMessage,
) (json.RawMessage, error) {
	var existingRaw []byte
	err := pool.QueryRow(ctx, `
		SELECT workflow_paths::text::bytea FROM room_definitions WHERE room_definition_id = $1
	`, roomDefID).Scan(&existingRaw)
	if err != nil {
		return nil, err
	}

	var existing []map[string]interface{}
	if len(existingRaw) > 0 {
		if err := json.Unmarshal(existingRaw, &existing); err != nil {
			return nil, err
		}
	}
	var next []map[string]interface{}
	if err := json.Unmarshal(incoming, &next); err != nil {
		return nil, err
	}

	index := make(map[string]map[string]interface{}, len(existing))
	for _, e := range existing {
		if pid, ok := e["path_id"].(string); ok {
			index[pid] = e
		}
	}
	for _, e := range next {
		pid, _ := e["path_id"].(string)
		src, ok := index[pid]
		if !ok {
			continue
		}
		if auto, ok := src["auto_metrics"].(map[string]interface{}); ok && len(auto) > 0 {
			e["auto_metrics"] = auto
		}
		if fb, ok := src["feedback_metrics"].(map[string]interface{}); ok && len(fb) > 0 {
			e["feedback_metrics"] = fb
		}
	}
	return json.Marshal(next)
}

// --- Task lifecycle ---

func (s *AdminStore) CreateTask(ctx context.Context, req service.CreateTaskReq) error {
	_, err := New(s.pool).CreateTask(ctx, CreateTaskParams{
		TaskID:           req.TaskID,
		TaskType:         req.TaskType,
		RequesterID:      req.RequesterID,
		IdempotencyKey:   req.IdempotencyKey,
		IntentHint:       optText(req.IntentHint),
		InputPayload:     req.InputPayload,
		RequestedRoomKey: optText(req.RequestedRoomKey),
		Executor:         optText(req.Executor),
		ExecutorMode:     optText(req.ExecutorMode),
		Dispatch:         optText(req.Dispatch),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// ON CONFLICT (idempotency_key) DO NOTHING — idempotent replay.
		return service.ErrAlreadyExists
	}
	if isUniqueViolation(err) {
		// task_id PK conflict — distinct from idempotency_key replay.
		return service.ErrTaskIDConflict
	}
	return err
}

func (s *AdminStore) GetTask(ctx context.Context, taskID string) (*service.TaskSummary, error) {
	t, err := New(s.pool).GetTask(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.TaskSummary{
		TaskID:                  t.TaskID,
		TaskType:                t.TaskType,
		Status:                  string(t.Status),
		IdempotencyKey:          t.IdempotencyKey,
		MatchedRoomDefinitionID: t.MatchedRoomDefinitionID.String,
	}, nil
}

func (s *AdminStore) GetTaskByIdempotencyKey(ctx context.Context, key string) (*service.TaskSummary, error) {
	t, err := New(s.pool).GetTaskByIdempotencyKey(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &service.TaskSummary{
		TaskID:                  t.TaskID,
		TaskType:                t.TaskType,
		Status:                  string(t.Status),
		IdempotencyKey:          t.IdempotencyKey,
		RequesterID:             t.RequesterID,
		IntentHint:              t.IntentHint.String,
		RequestedRoomKey:        t.RequestedRoomKey.String,
		InputPayload:            t.InputPayload,
		MatchedRoomDefinitionID: t.MatchedRoomDefinitionID.String,
	}, nil
}

func (s *AdminStore) GetRoomAcceptedTaskTypes(ctx context.Context, roomDefinitionID string) ([]string, error) {
	r, err := New(s.pool).GetRoomDefinition(ctx, roomDefinitionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return r.AcceptedTaskTypes, nil
}

func (s *AdminStore) AcceptTask(ctx context.Context, taskID, roomDefinitionID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// Lock the row and check status atomically to prevent concurrent double-accept.
	task, err := q.GetTaskForUpdate(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	if err != nil {
		return err
	}
	if task.Status != TaskStatusCreated {
		return service.ErrConflict
	}

	if _, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
		TaskID: taskID,
		Status: TaskStatusAccepted,
	}); err != nil {
		return err
	}
	if _, err := q.SetMatchedRoomDefinition(ctx, SetMatchedRoomDefinitionParams{
		TaskID:                  taskID,
		MatchedRoomDefinitionID: pgtype.Text{String: roomDefinitionID, Valid: true},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ResetTask atomically resets a failed/in_progress task to accepted,
// cleans up related instances and seats, and logs an audit event.
func (s *AdminStore) ResetTask(ctx context.Context, params service.ResetTaskParams) (*service.ResetTaskResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	q := New(tx)

	// 1. Lock task row and check status.
	task, err := q.GetTaskForUpdate(ctx, params.TaskID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, service.ErrNotFound
		}
		return nil, err
	}

	prevStatus := string(task.Status)
	if prevStatus != "failed" && prevStatus != "in_progress" {
		return nil, service.ErrConflict
	}

	// 2. Reset task status to accepted.
	if _, err := q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
		TaskID: params.TaskID,
		Status: TaskStatusAccepted,
	}); err != nil {
		return nil, err
	}

	// 3. Clean up related instances.
	instances, err := q.ListRoomInstancesByTask(ctx, params.TaskID)
	if err != nil {
		return nil, err
	}

	instancesCleaned := 0
	seatsReleased := 0

	for _, inst := range instances {
		if string(inst.Status) == "completed" || string(inst.Status) == "failed" {
			continue
		}
		// Mark instance as failed.
		if err := q.SetRoomInstanceFailed(ctx, SetRoomInstanceFailedParams{
			InstanceID:    inst.InstanceID,
			FailureReason: pgtype.Text{String: "admin_reset", Valid: true},
		}); err != nil {
			return nil, err
		}
		instancesCleaned++

		// 4. Release related seats.
		seats, err := q.GetSeatByInstance(ctx, inst.InstanceID)
		if err != nil {
			return nil, err
		}
		for _, seat := range seats {
			if seat.Status != SeatStatusReleased && seat.Status != SeatStatusRecycled {
				if _, err := q.ReleaseSeat(ctx, seat.SeatID); err != nil {
					return nil, err
				}
				seatsReleased++
			}
		}
	}

	// 5. Audit event log.
	// instance_id is NOT NULL + FK — use the last instance from this task.
	auditInstanceID := ""
	if len(instances) > 0 {
		auditInstanceID = instances[len(instances)-1].InstanceID
	}
	if auditInstanceID == "" {
		// No instances at all — should not happen for in_progress/failed tasks,
		// but guard against it by skipping the event log rather than crashing.
		// The task reset itself still succeeds.
	} else {
		// Build payload with reason for audit completeness.
		var payload []byte
		if params.Reason != "" {
			payload, _ = json.Marshal(map[string]string{
				"operator_id": params.OperatorID,
				"reason":      params.Reason,
			})
		}

		evtID := resetEventID()
		if _, err := q.CreateEventLog(ctx, CreateEventLogParams{
			EventID:      evtID,
			InstanceID:   auditInstanceID,
			TaskID:       params.TaskID,
			EventType:    "admin_reset",
			Entity:       EventEntityTask,
			FromState:    pgtype.Text{String: prevStatus, Valid: true},
			ToState:      pgtype.Text{String: "accepted", Valid: true},
			TransitionID: pgtype.Text{String: "T_RESET", Valid: true},
			EmittedBy:    EventEmitterSystem,
			Payload:      payload,
		}); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &service.ResetTaskResult{
		PreviousStatus:   prevStatus,
		InstancesCleaned: instancesCleaned,
		SeatsReleased:    seatsReleased,
	}, nil
}

func resetEventID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "evt-" + hex.EncodeToString(b)
}

// --- Query methods ---

func (s *AdminStore) ListRooms(ctx context.Context, limit, offset int) ([]service.RoomSummary, error) {
	rows, err := New(s.pool).ListRoomDefinitions(ctx, ListRoomDefinitionsParams{
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		return nil, err
	}
	out := make([]service.RoomSummary, len(rows))
	for i, r := range rows {
		out[i] = service.RoomSummary{
			RoomDefinitionID:  r.RoomDefinitionID,
			RoomKey:           r.RoomKey,
			Version:           int(r.Version),
			Status:            string(r.Status),
			AcceptedTaskTypes: r.AcceptedTaskTypes,
			RegisteredAt:      r.RegisteredAt.UTC().Format(time.RFC3339),
		}
	}
	return out, nil
}

func (s *AdminStore) ListTasks(ctx context.Context, status string, limit, offset int) ([]service.TaskListItem, error) {
	// D21: Support comma-separated multi-status (e.g. "accepted,in_progress")
	if status != "" && strings.Contains(status, ",") {
		parts := strings.Split(status, ",")
		statuses := make([]string, len(parts))
		for i, p := range parts {
			statuses[i] = strings.TrimSpace(p)
		}
		rows, err := s.pool.Query(ctx, `
			SELECT task_id, task_type, status, requested_room_key, matched_room_definition_id, created_at, updated_at
			FROM tasks WHERE status = ANY($1)
			ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
			statuses, limit, offset)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []service.TaskListItem
		for rows.Next() {
			var t service.TaskListItem
			var reqKey, matchRoom pgtype.Text
			var createdAt, updatedAt time.Time
			if err := rows.Scan(&t.TaskID, &t.TaskType, &t.Status, &reqKey, &matchRoom, &createdAt, &updatedAt); err != nil {
				return nil, err
			}
			t.RequestedRoomKey = reqKey.String
			t.MatchedRoomDefinitionID = matchRoom.String
			t.CreatedAt = createdAt.UTC().Format(time.RFC3339)
			t.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
			out = append(out, t)
		}
		return out, nil
	}
	if status != "" {
		rows, err := New(s.pool).ListTasksByStatus(ctx, ListTasksByStatusParams{
			Status: TaskStatus(status),
			Limit:  int32(limit),
			Offset: int32(offset),
		})
		if err != nil {
			return nil, err
		}
		return taskRowsToItems(rows), nil
	}
	rows, err := New(s.pool).ListTasks(ctx, ListTasksParams{
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		return nil, err
	}
	return taskRowsToItems(rows), nil
}

func taskRowsToItems(rows []Task) []service.TaskListItem {
	out := make([]service.TaskListItem, len(rows))
	for i, t := range rows {
		out[i] = service.TaskListItem{
			TaskID:                  t.TaskID,
			TaskType:                t.TaskType,
			Status:                  string(t.Status),
			RequestedRoomKey:        t.RequestedRoomKey.String,
			MatchedRoomDefinitionID: t.MatchedRoomDefinitionID.String,
			Executor:                t.Executor.String,
			ExecutorMode:            t.ExecutorMode.String,
			CreatedAt:               t.CreatedAt.UTC().Format(time.RFC3339),
			UpdatedAt:               t.UpdatedAt.UTC().Format(time.RFC3339),
		}
	}
	return out
}

func (s *AdminStore) ListTasksByExecutor(ctx context.Context, executor, status string, limit, offset int) ([]service.TaskListItem, error) {
	rows, err := New(s.pool).ListTasksByExecutor(ctx, ListTasksByExecutorParams{
		Executor: optText(executor),
		Column2:  status,
		Limit:    int32(limit),
		Offset:   int32(offset),
	})
	if err != nil {
		return nil, err
	}
	return taskRowsToItems(rows), nil
}

func (s *AdminStore) GetTaskDetail(ctx context.Context, taskID string) (*service.TaskDetail, error) {
	t, err := New(s.pool).GetTask(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	instances, err := New(s.pool).ListRoomInstancesByTask(ctx, taskID)
	if err != nil {
		return nil, err
	}

	instItems := make([]service.TaskInstanceItem, len(instances))
	for i, inst := range instances {
		instItems[i] = service.TaskInstanceItem{
			InstanceID:  inst.InstanceID,
			Status:      string(inst.Status),
			CurrentNode: inst.CurrentNode,
			RetryCount:  int(inst.RetryCount),
			CreatedAt:   inst.CreatedAt.UTC().Format(time.RFC3339),
		}
	}

	// D29 P4 read side: full artifact history with audit_meta.
	arts, err := New(s.pool).ListArtifactsByTaskID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	artItems := make([]service.TaskArtifactItem, len(arts))
	for i, a := range arts {
		artItems[i] = service.TaskArtifactItem{
			ArtifactID:       a.ArtifactID,
			InstanceID:       a.InstanceID,
			NodeID:           a.NodeID,
			ArtifactType:     a.ArtifactType,
			Revision:         int(a.ArtifactRevision),
			ContentHash:      a.ContentHash,
			CreatedByAgentID: a.CreatedByAgentID.String,
			AuditMeta:        a.AuditMeta,
			CreatedAt:        a.CreatedAt.UTC().Format(time.RFC3339),
		}
	}

	// Generate warnings for abnormal states.
	var warnings []string
	for _, inst := range instances {
		switch string(inst.Status) {
		case "blocked":
			warnings = append(warnings, fmt.Sprintf("instance %s is blocked — agent lost heartbeat, waiting for reaper recovery or manual reset", inst.InstanceID))
		case "failed":
			warnings = append(warnings, fmt.Sprintf("instance %s failed", inst.InstanceID))
		}
	}
	if string(t.Status) == "in_progress" && len(instances) > 0 {
		latest := instances[len(instances)-1]
		if time.Since(latest.CreatedAt) > 10*time.Minute && string(latest.Status) == "running" {
			warnings = append(warnings, fmt.Sprintf("instance %s has been running for over 10 minutes — agent may have disconnected", latest.InstanceID))
		}
	}

	return &service.TaskDetail{
		TaskID:                  t.TaskID,
		TaskType:                t.TaskType,
		Status:                  string(t.Status),
		RequesterID:             t.RequesterID,
		RequestedRoomKey:        t.RequestedRoomKey.String,
		MatchedRoomDefinitionID: t.MatchedRoomDefinitionID.String,
		Executor:                t.Executor.String,
		ExecutorMode:            t.ExecutorMode.String,
		CreatedAt:               t.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:               t.UpdatedAt.UTC().Format(time.RFC3339),
		Instances:               instItems,
		Artifacts:               artItems,
		Warnings:                warnings,
	}, nil
}
