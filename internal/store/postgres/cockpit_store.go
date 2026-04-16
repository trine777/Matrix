package pgstore

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/windborneos/matrix/internal/service"
)

// CockpitStore implements service.CockpitStore using PostgreSQL.
// All queries are read-only aggregations over existing tables.
type CockpitStore struct {
	pool Pool
}

func NewCockpitStore(pool Pool) *CockpitStore {
	return &CockpitStore{pool: pool}
}

// ============================================================
// 构界 (Construction)
// ============================================================

// [1,1] ConstructionKernel — 规则书健康
func (s *CockpitStore) ConstructionKernel(ctx context.Context, areaID string) (*service.CKernelCell, error) {
	cell := &service.CKernelCell{
		RoomsByStatus: map[string]int{},
	}

	// Rooms registered in this area + status breakdown.
	rows, err := s.pool.Query(ctx, `
		SELECT rd.status, COUNT(*)
		FROM area_rooms ar
		JOIN room_definitions rd ON rd.room_definition_id = ar.room_definition_id
		WHERE ar.area_id = $1
		GROUP BY rd.status`, areaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var cnt int
		if err := rows.Scan(&st, &cnt); err != nil {
			return nil, err
		}
		cell.RoomsByStatus[st] = cnt
		cell.RoomsRegistered += cnt
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Global counts (skills, workflows, areas).
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM skill_specs`).Scan(&cell.SkillsTotal)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM workflow_templates`).Scan(&cell.WorkflowsTotal)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM areas`).Scan(&cell.AreasTotal)

	// Flows for this area.
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE enabled = true),
			COUNT(*) FILTER (WHERE enabled = false)
		FROM area_flows WHERE area_id = $1`, areaID).
		Scan(&cell.FlowsDefined, &cell.FlowsEnabled, &cell.FlowsDisabled)

	// Agent tokens for this area.
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status = 'active'),
			COUNT(*) FILTER (WHERE status IN ('expired', 'revoked'))
		FROM agent_tokens WHERE area_id = $1`, areaID).
		Scan(&cell.AgentTokenActive, &cell.AgentTokenExpired)

	return cell, nil
}

// [2,1] ConstructionProduct — 能力图谱
func (s *CockpitStore) ConstructionProduct(ctx context.Context, areaID string) (*service.CProductCell, error) {
	cell := &service.CProductCell{
		TaskTypesSupported: []string{},
		RoomsCapacity:      []service.RoomCap{},
		FlowGraph:          []service.FlowEdge{},
		MCPsMounted:        []string{},
	}

	// Room capacity + task types.
	rows, err := s.pool.Query(ctx, `
		SELECT ar.room_key, rd.accepted_task_types, rd.review_policy
		FROM area_rooms ar
		JOIN room_definitions rd ON rd.room_definition_id = ar.room_definition_id
		WHERE ar.area_id = $1
		ORDER BY ar.room_key`, areaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	taskTypeSet := map[string]bool{}
	for rows.Next() {
		var roomKey string
		var taskTypesRaw []string
		var reviewPolicyRaw []byte
		if err := rows.Scan(&roomKey, &taskTypesRaw, &reviewPolicyRaw); err != nil {
			return nil, err
		}
		for _, tt := range taskTypesRaw {
			taskTypeSet[tt] = true
		}
		rp := "auto_approve"
		if reviewPolicyRaw != nil {
			var rpObj map[string]any
			if json.Unmarshal(reviewPolicyRaw, &rpObj) == nil {
				if mode, ok := rpObj["mode"].(string); ok {
					rp = mode
				}
			}
		}
		cell.RoomsCapacity = append(cell.RoomsCapacity, service.RoomCap{
			RoomKey:      roomKey,
			TaskTypes:    taskTypesRaw,
			ReviewPolicy: rp,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for tt := range taskTypeSet {
		cell.TaskTypesSupported = append(cell.TaskTypesSupported, tt)
	}

	// Flow graph edges (room-target only; box-target flows have nullable room columns).
	flowRows, err := s.pool.Query(ctx, `
		SELECT source_room_key,
		       COALESCE(target_room_key, 'box:'||COALESCE(target_box_id, '?')),
		       source_output_type,
		       COALESCE(target_task_type, target_type)
		FROM area_flows WHERE area_id = $1 AND enabled = true`, areaID)
	if err == nil {
		defer flowRows.Close()
		for flowRows.Next() {
			var src, tgt, outType, taskType string
			if err := flowRows.Scan(&src, &tgt, &outType, &taskType); err != nil {
				break
			}
			cell.FlowGraph = append(cell.FlowGraph, service.FlowEdge{
				From: src, To: tgt,
				Type: outType + "→" + taskType,
			})
		}
	}

	// Mounted MCPs.
	mcpRows, err := s.pool.Query(ctx,
		`SELECT mcp_key FROM area_mcps WHERE area_id = $1 AND status = 'active' ORDER BY mounted_at`, areaID)
	if err == nil {
		defer mcpRows.Close()
		for mcpRows.Next() {
			var key string
			if mcpRows.Scan(&key) == nil {
				cell.MCPsMounted = append(cell.MCPsMounted, key)
			}
		}
	}

	return cell, nil
}

// [3,1] ConstructionSurface — 变更日志
func (s *CockpitStore) ConstructionSurface(ctx context.Context, areaID string, since time.Time) ([]service.ChangeEntry, error) {
	entries := []service.ChangeEntry{}

	// Recent area-scoped audit events (admin/area operations).
	rows, err := s.pool.Query(ctx, `
		SELECT event_type, payload, created_at
		FROM audit_events
		WHERE area_id = $1 AND created_at >= $2
		  AND event_type NOT LIKE 'mcp.%%'
		  AND event_type NOT LIKE 'agent.%%'
		ORDER BY created_at DESC
		LIMIT 20`, areaID, since)
	if err != nil {
		return entries, nil
	}
	defer rows.Close()
	for rows.Next() {
		var evType string
		var payload []byte
		var at time.Time
		if err := rows.Scan(&evType, &payload, &at); err != nil {
			continue
		}
		detail := evType
		if payload != nil {
			var m map[string]any
			if json.Unmarshal(payload, &m) == nil {
				if d, ok := m["detail"].(string); ok {
					detail = d
				}
			}
		}
		entries = append(entries, service.ChangeEntry{At: at, Type: evType, Detail: detail})
	}

	return entries, nil
}

// ============================================================
// 铸形 (Engineering)
// ============================================================

// [1,2] EngineeringKernel — 引擎仪表
func (s *CockpitStore) EngineeringKernel(ctx context.Context, areaID string) (*service.EKernelCell, error) {
	cell := &service.EKernelCell{
		Instances: map[string]int{},
		Seats:     map[string]int{},
	}

	// Instance status breakdown (scoped to area via area_rooms).
	rows, err := s.pool.Query(ctx, `
		SELECT ri.status::text, COUNT(*)
		FROM room_instances ri
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE ri.status NOT IN ('archived')
		GROUP BY ri.status`, areaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var cnt int
		if err := rows.Scan(&st, &cnt); err != nil {
			return nil, err
		}
		cell.Instances[st] = cnt
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Seat status breakdown.
	seatRows, err := s.pool.Query(ctx, `
		SELECT se.status::text, COUNT(*)
		FROM seats se
		JOIN room_instances ri ON ri.instance_id = se.instance_id
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		GROUP BY se.status`, areaID)
	if err == nil {
		defer seatRows.Close()
		for seatRows.Next() {
			var st string
			var cnt int
			if seatRows.Scan(&st, &cnt) == nil {
				cell.Seats[st] = cnt
			}
		}
	}

	// State transitions last 24h.
	cutoff := time.Now().Add(-24 * time.Hour)
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM execution_event_logs el
		JOIN room_instances ri ON ri.instance_id = el.instance_id
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE el.created_at >= $2`, areaID, cutoff).Scan(&cell.StateTransitions24h)

	// Retries last 24h.
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM room_instances ri
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE ri.retry_count > 0 AND ri.updated_at >= $2`, areaID, cutoff).Scan(&cell.Retries24h)

	return cell, nil
}

// [2,2] EngineeringProduct — 吞吐看板
func (s *CockpitStore) EngineeringProduct(ctx context.Context, areaID string, since, until time.Time) (*service.EProductCell, error) {
	cell := &service.EProductCell{
		ByRoom: []service.RoomThroughput{},
	}

	// Task counts by status (scoped to area).
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE t.status IN ('approved', 'closed')),
			COUNT(*) FILTER (WHERE t.status = 'failed'),
			COUNT(*) FILTER (WHERE t.status IN ('accepted', 'assigned', 'in_progress'))
		FROM tasks t
		JOIN area_rooms ar ON ar.room_definition_id = t.matched_room_definition_id AND ar.area_id = $1
		WHERE t.created_at >= $2 AND t.created_at <= $3`,
		areaID, since, until).
		Scan(&cell.TasksCreated, &cell.TasksCompleted, &cell.TasksFailed, &cell.TasksInProgress)

	// Artifacts produced.
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM artifacts a
		JOIN room_instances ri ON ri.instance_id = a.instance_id
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE a.created_at >= $2 AND a.created_at <= $3`,
		areaID, since, until).Scan(&cell.ArtifactsProduced)

	// Average task duration (created → approved/closed event).
	var avgDurNullable *float64
	_ = s.pool.QueryRow(ctx, `
		SELECT AVG(EXTRACT(EPOCH FROM (el.created_at - t.created_at)))
		FROM tasks t
		JOIN area_rooms ar ON ar.room_definition_id = t.matched_room_definition_id AND ar.area_id = $1
		JOIN execution_event_logs el ON el.task_id = t.task_id
		WHERE t.created_at >= $2 AND t.created_at <= $3
		  AND el.entity = 'task'
		  AND el.transition_id IN ('T5b', 'T8', 'T9', 'T13')`,
		areaID, since, until).Scan(&avgDurNullable)
	if avgDurNullable != nil {
		cell.AvgTaskDurationS = *avgDurNullable
	}

	// By-room breakdown.
	roomRows, err := s.pool.Query(ctx, `
		SELECT
			ar.room_key,
			COUNT(*),
			COUNT(*) FILTER (WHERE t.status IN ('approved', 'closed')),
			COUNT(*) FILTER (WHERE t.status = 'failed'),
			COALESCE(AVG(EXTRACT(EPOCH FROM (el.created_at - t.created_at))) FILTER (WHERE el.event_id IS NOT NULL), 0)
		FROM tasks t
		JOIN area_rooms ar ON ar.room_definition_id = t.matched_room_definition_id AND ar.area_id = $1
		LEFT JOIN LATERAL (
			SELECT el2.event_id, el2.created_at
			FROM execution_event_logs el2
			WHERE el2.task_id = t.task_id AND el2.entity = 'task' AND el2.transition_id IN ('T5b', 'T7')
			ORDER BY el2.created_at DESC LIMIT 1
		) el ON true
		WHERE t.created_at >= $2 AND t.created_at <= $3
		GROUP BY ar.room_key
		ORDER BY COUNT(*) DESC`, areaID, since, until)
	if err == nil {
		defer roomRows.Close()
		for roomRows.Next() {
			var rt service.RoomThroughput
			if err := roomRows.Scan(&rt.RoomKey, &rt.Created, &rt.Completed, &rt.Failed, &rt.AvgDurS); err != nil {
				break
			}
			cell.ByRoom = append(cell.ByRoom, rt)
		}
	}

	// Flow triggers in period.
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM area_flow_events
		WHERE area_id = $1 AND created_at >= $2 AND created_at <= $3`,
		areaID, since, until).Scan(&cell.FlowTriggers)

	return cell, nil
}

// [3,2] EngineeringSurface — 活动流
func (s *CockpitStore) EngineeringSurface(ctx context.Context, areaID string, limit int) (*service.ESurfaceCell, error) {
	cell := &service.ESurfaceCell{
		LiveAgents:   []service.LiveAgent{},
		RecentEvents: []service.RecentEvent{},
	}

	// Live agents: occupied seats.
	agentRows, err := s.pool.Query(ctx, `
		SELECT se.agent_id, ar.room_key, ri.current_node, ri.task_id, se.created_at
		FROM seats se
		JOIN room_instances ri ON ri.instance_id = se.instance_id
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE se.status = 'occupied'
		ORDER BY se.created_at`, areaID)
	if err == nil {
		defer agentRows.Close()
		for agentRows.Next() {
			var la service.LiveAgent
			var agentID *string
			if err := agentRows.Scan(&agentID, &la.RoomKey, &la.CurrentNode, &la.TaskID, &la.Since); err != nil {
				break
			}
			if agentID != nil {
				la.AgentID = *agentID
			}
			cell.LiveAgents = append(cell.LiveAgents, la)
		}
	}

	// Recent state transition events.
	evtRows, err := s.pool.Query(ctx, `
		SELECT el.transition_id, el.from_state, el.to_state, el.task_id, el.created_at
		FROM execution_event_logs el
		JOIN room_instances ri ON ri.instance_id = el.instance_id
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE el.transition_id IN ('T4','T5a','T5b','T6','T8','T9','T13','R2','R3','R5','S3','S9')
		ORDER BY el.created_at DESC
		LIMIT $2`, areaID, limit)
	if err == nil {
		defer evtRows.Close()
		for evtRows.Next() {
			var tid, from, to, taskID string
			var at time.Time
			if err := evtRows.Scan(&tid, &from, &to, &taskID, &at); err != nil {
				break
			}
			cell.RecentEvents = append(cell.RecentEvents, service.RecentEvent{
				At:     at,
				Event:  fmt.Sprintf("%s: %s→%s", tid, from, to),
				TaskID: taskID,
			})
		}
	}

	return cell, nil
}

// ============================================================
// 行世 (Runtime)
// ============================================================

// [1,3] RuntimeKernel — 质量门禁
func (s *CockpitStore) RuntimeKernel(ctx context.Context, areaID string, since time.Time) (*service.RKernelCell, error) {
	cell := &service.RKernelCell{
		FailureReasons: []service.FailureCount{},
	}

	// Content integrity violations (instances failed with this reason).
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM room_instances ri
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE ri.failure_reason LIKE '%%integrity%%' AND ri.updated_at >= $2`,
		areaID, since).Scan(&cell.ContentIntegrityViolations)

	// Failure reasons breakdown.
	frRows, err := s.pool.Query(ctx, `
		SELECT COALESCE(ri.failure_reason, 'unknown'), COUNT(*)
		FROM room_instances ri
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE ri.status = 'failed' AND ri.updated_at >= $2
		GROUP BY ri.failure_reason
		ORDER BY COUNT(*) DESC
		LIMIT 10`, areaID, since)
	if err == nil {
		defer frRows.Close()
		for frRows.Next() {
			var fc service.FailureCount
			if frRows.Scan(&fc.Reason, &fc.Count) == nil {
				cell.FailureReasons = append(cell.FailureReasons, fc)
			}
		}
	}

	// Idempotency replays (global — table has no area_id, cannot scope per-area).
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM idempotency_records
		WHERE created_at >= $1`, since).Scan(&cell.IdempotencyReplays)

	return cell, nil
}

// [2,3] RuntimeProduct — 交付记录
func (s *CockpitStore) RuntimeProduct(ctx context.Context, areaID string, since, until time.Time) (*service.RProductCell, error) {
	cell := &service.RProductCell{}

	// Review records scoped to area tasks.
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE rr.decision IN ('approved', 'auto_approved')),
			COUNT(*) FILTER (WHERE rr.decision = 'auto_approved'),
			COUNT(*) FILTER (WHERE rr.decision = 'approved'),
			COALESCE(AVG(rr.round), 0),
			COALESCE(MAX(rr.round), 0),
			COALESCE(AVG(rr.score) FILTER (WHERE rr.score IS NOT NULL), 0)
		FROM review_records rr
		JOIN tasks t ON t.task_id = rr.task_id
		JOIN area_rooms ar ON ar.room_definition_id = t.matched_room_definition_id AND ar.area_id = $1
		WHERE rr.created_at >= $2 AND rr.created_at <= $3`,
		areaID, since, until).
		Scan(&cell.DeliverablesApproved, &cell.DeliverablesAutoApproved,
			&cell.DeliverablesHumanApproved, &cell.AvgReviewRounds,
			&cell.MaxReviewRounds, &cell.AvgScore)

	// Box items stored (boxes owned by this area).
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM box_items bi
		JOIN boxes b ON b.box_id = bi.box_id
		WHERE b.owner_type = 'area' AND b.owner_id = $1
		  AND bi.stored_at >= $2 AND bi.stored_at <= $3`,
		areaID, since, until).Scan(&cell.BoxItemsStored)

	// Box items consumed.
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM box_consumers bc
		JOIN box_items bi ON bi.item_id = bc.item_id
		JOIN boxes b ON b.box_id = bi.box_id
		WHERE b.owner_type = 'area' AND b.owner_id = $1
		  AND bc.consumed_at >= $2 AND bc.consumed_at <= $3`,
		areaID, since, until).Scan(&cell.BoxItemsConsumed)

	return cell, nil
}

// [3,3] RuntimeSurface — 注意力板
func (s *CockpitStore) RuntimeSurface(ctx context.Context, areaID string) (*service.RSurfaceCell, error) {
	cell := &service.RSurfaceCell{
		AttentionItems: []service.AttentionItem{},
		Summary:        map[string]int{"high": 0, "medium": 0, "low": 0},
	}

	// Pending reviews (high priority if waiting > 24h).
	prRows, err := s.pool.Query(ctx, `
		SELECT t.task_id, ar.room_key, t.updated_at
		FROM tasks t
		JOIN area_rooms ar ON ar.room_definition_id = t.matched_room_definition_id AND ar.area_id = $1
		WHERE t.status = 'pending_review'
		ORDER BY t.updated_at ASC`, areaID)
	if err == nil {
		defer prRows.Close()
		now := time.Now()
		for prRows.Next() {
			var taskID, roomKey string
			var updatedAt time.Time
			if prRows.Scan(&taskID, &roomKey, &updatedAt) != nil {
				continue
			}
			hours := now.Sub(updatedAt).Hours()
			priority := "medium"
			if hours > 24 {
				priority = "high"
			}
			cell.AttentionItems = append(cell.AttentionItems, service.AttentionItem{
				Priority: priority,
				Type:     "pending_review",
				TaskID:   taskID,
				RoomKey:  roomKey,
				Message:  fmt.Sprintf("%s pending review for %.0fh", roomKey, hours),
			})
			cell.Summary[priority]++
		}
	}

	// Blocked tasks.
	blRows, err := s.pool.Query(ctx, `
		SELECT ri.task_id, ar.room_key, ri.blocked_reason
		FROM room_instances ri
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE ri.status = 'blocked'`, areaID)
	if err == nil {
		defer blRows.Close()
		for blRows.Next() {
			var taskID, roomKey string
			var reason *string
			if blRows.Scan(&taskID, &roomKey, &reason) != nil {
				continue
			}
			msg := roomKey + " task blocked"
			if reason != nil {
				msg += ": " + *reason
			}
			cell.AttentionItems = append(cell.AttentionItems, service.AttentionItem{
				Priority: "medium",
				Type:     "task_blocked",
				TaskID:   taskID,
				RoomKey:  roomKey,
				Message:  msg,
			})
			cell.Summary["medium"]++
		}
	}

	// Heartbeat lost seats.
	var hbLost int
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM seats se
		JOIN room_instances ri ON ri.instance_id = se.instance_id
		JOIN area_rooms ar ON ar.room_definition_id = ri.room_definition_id AND ar.area_id = $1
		WHERE se.status = 'heartbeat_lost'`, areaID).Scan(&hbLost)
	if hbLost > 0 {
		cell.AttentionItems = append(cell.AttentionItems, service.AttentionItem{
			Priority: "medium",
			Type:     "heartbeat_lost",
			Message:  fmt.Sprintf("%d seat(s) lost heartbeat", hbLost),
		})
		cell.Summary["medium"] += hbLost
	}

	// Expiring agent tokens (within 7 days).
	tokenRows, err := s.pool.Query(ctx, `
		SELECT token_id, display_name, expires_at
		FROM agent_tokens
		WHERE area_id = $1 AND status = 'active'
		  AND expires_at IS NOT NULL
		  AND expires_at <= now() + interval '7 days'`, areaID)
	if err == nil {
		defer tokenRows.Close()
		for tokenRows.Next() {
			var tokenID, name string
			var expiresAt time.Time
			if tokenRows.Scan(&tokenID, &name, &expiresAt) != nil {
				continue
			}
			days := time.Until(expiresAt).Hours() / 24
			cell.AttentionItems = append(cell.AttentionItems, service.AttentionItem{
				Priority: "low",
				Type:     "token_expiring",
				Message:  fmt.Sprintf("Agent token '%s' expires in %.0f days", name, days),
			})
			cell.Summary["low"]++
		}
	}

	// Unreachable MCPs (check status = disabled recently).
	mcpRows, err := s.pool.Query(ctx, `
		SELECT mcp_key FROM area_mcps
		WHERE area_id = $1 AND status = 'disabled'`, areaID)
	if err == nil {
		defer mcpRows.Close()
		for mcpRows.Next() {
			var key string
			if mcpRows.Scan(&key) == nil {
				cell.AttentionItems = append(cell.AttentionItems, service.AttentionItem{
					Priority: "medium",
					Type:     "mcp_disabled",
					MCPKey:   key,
					Message:  fmt.Sprintf("MCP '%s' is disabled", key),
				})
				cell.Summary["medium"]++
			}
		}
	}

	return cell, nil
}

// ============================================================
// MCP Panel
// ============================================================

// MCPMount — 挂载列
func (s *CockpitStore) MCPMount(ctx context.Context, areaID string) ([]service.MCPMountEntry, error) {
	entries := []service.MCPMountEntry{}

	rows, err := s.pool.Query(ctx, `
		SELECT mcp_key, mcp_type, endpoint, status, mounted_at
		FROM area_mcps
		WHERE area_id = $1
		ORDER BY mounted_at`, areaID)
	if err != nil {
		return entries, nil
	}
	defer rows.Close()

	for rows.Next() {
		var e service.MCPMountEntry
		if err := rows.Scan(&e.MCPKey, &e.MCPType, &e.Endpoint, &e.Status, &e.MountedAt); err != nil {
			continue
		}

		// Count contracts that included this MCP (approximate: count audit events).
		_ = s.pool.QueryRow(ctx, `
			SELECT COUNT(*) FROM audit_events
			WHERE area_id = $1 AND event_type = 'agent.enter_room'
			  AND created_at >= $2`, areaID, e.MountedAt).Scan(&e.ContractsInjected)

		entries = append(entries, e)
	}

	return entries, nil
}

// MCPUsage — 使用列 (from agent-reported audit_events)
func (s *CockpitStore) MCPUsage(ctx context.Context, areaID string, since time.Time) ([]service.MCPUsageEntry, error) {
	entries := []service.MCPUsageEntry{}

	// Aggregate mcp.tool_call events by mcp_key.
	rows, err := s.pool.Query(ctx, `
		SELECT payload->>'mcp_key' AS mcp_key,
		       COUNT(*) AS total,
		       COUNT(*) FILTER (WHERE payload->>'status' != 'ok') AS errors
		FROM audit_events
		WHERE area_id = $1 AND event_type = 'mcp.tool_call' AND created_at >= $2
		  AND payload->>'mcp_key' IS NOT NULL
		GROUP BY payload->>'mcp_key'`, areaID, since)
	if err != nil {
		return entries, nil
	}
	defer rows.Close()

	for rows.Next() {
		var e service.MCPUsageEntry
		var total, errCount int
		if err := rows.Scan(&e.MCPKey, &total, &errCount); err != nil {
			continue
		}
		e.TotalCalls = total
		if total > 0 {
			e.ErrorRate = float64(errCount) / float64(total)
		}

		// Per-tool breakdown.
		e.ByTool = []service.ToolUsage{}
		toolRows, err := s.pool.Query(ctx, `
			SELECT payload->>'tool' AS tool,
			       COUNT(*) AS calls,
			       COALESCE(AVG((payload->>'latency_ms')::numeric), 0) AS avg_lat,
			       COUNT(*) FILTER (WHERE payload->>'status' != 'ok') AS errs
			FROM audit_events
			WHERE area_id = $1 AND event_type = 'mcp.tool_call'
			  AND payload->>'mcp_key' = $2 AND created_at >= $3
			  AND payload->>'tool' IS NOT NULL
			GROUP BY payload->>'tool'
			ORDER BY COUNT(*) DESC`, areaID, e.MCPKey, since)
		if err == nil {
			for toolRows.Next() {
				var tu service.ToolUsage
				if toolRows.Scan(&tu.Tool, &tu.Calls, &tu.AvgLatMs, &tu.Errors) == nil {
					e.ByTool = append(e.ByTool, tu)
				}
			}
			toolRows.Close()
		}

		entries = append(entries, e)
	}

	return entries, nil
}

// Compile-time check.
var _ service.CockpitStore = (*CockpitStore)(nil)

// suppress unused import
var _ = pgx.ErrNoRows
