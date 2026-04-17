package pgstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/service"
)

func genID(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b)
}

// AreaStore implements service.AreaStore backed by PostgreSQL.
// Only manages Area's own 4 tables: areas, area_rooms, area_flows, area_flow_events.
type AreaStore struct {
	pool Pool
	repo *Repository
}

// NewAreaStore creates an AreaStore.
func NewAreaStore(pool Pool, repo *Repository) *AreaStore {
	return &AreaStore{pool: pool, repo: repo}
}

// --- Area CRUD ---

func (s *AreaStore) CreateArea(ctx context.Context, p service.CreateAreaParams) (*service.AreaInfo, error) {
	q := s.repo.Queries()
	row, err := q.CreateArea(ctx, CreateAreaParams{
		AreaID:  genID("area-"),
		AreaKey: p.AreaKey,
		OwnerID: p.OwnerID,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, fmt.Errorf("area_key %q already exists", p.AreaKey)
		}
		return nil, err
	}
	return &service.AreaInfo{
		AreaID:    row.AreaID,
		AreaKey:   row.AreaKey,
		OwnerID:   row.OwnerID,
		CreatedAt: row.CreatedAt,
	}, nil
}

func (s *AreaStore) GetArea(ctx context.Context, areaID string) (*service.AreaInfo, error) {
	q := s.repo.Queries()
	row, err := q.GetArea(ctx, areaID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	return &service.AreaInfo{
		AreaID:    row.AreaID,
		AreaKey:   row.AreaKey,
		OwnerID:   row.OwnerID,
		CreatedAt: row.CreatedAt,
	}, nil
}

// --- Room registration ---

func (s *AreaStore) RegisterRoom(ctx context.Context, p service.RegisterRoomParams) error {
	q := s.repo.Queries()
	err := q.RegisterAreaRoom(ctx, RegisterAreaRoomParams{
		AreaID:           p.AreaID,
		RoomDefinitionID: p.RoomDefinitionID,
		RoomKey:          p.RoomKey,
	})
	if isUniqueViolation(err) {
		return service.ErrAreaConflict
	}
	return err
}

func (s *AreaStore) DeregisterRoom(ctx context.Context, areaID, roomDefID string) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	q := NewQueriesFromTx(tx)

	// Look up room_key for this registration.
	rooms, err := q.GetAreaRooms(ctx, areaID)
	if err != nil {
		return 0, err
	}
	var roomKey string
	for _, r := range rooms {
		if r.RoomDefinitionID == roomDefID {
			roomKey = r.RoomKey
			break
		}
	}
	if roomKey == "" {
		return 0, service.ErrAreaNotFound
	}

	// Disable related flows.
	disabled, err := q.DisableFlowsByRoomKey(ctx, DisableFlowsByRoomKeyParams{
		AreaID:        areaID,
		SourceRoomKey: roomKey,
	})
	if err != nil {
		return 0, err
	}

	// Delete registration.
	err = q.DeregisterAreaRoom(ctx, DeregisterAreaRoomParams{
		AreaID:           areaID,
		RoomDefinitionID: roomDefID,
	})
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return int(disabled), nil
}

func (s *AreaStore) GetAreaRooms(ctx context.Context, areaID string) ([]service.AreaRoomInfo, error) {
	q := s.repo.Queries()
	rows, err := q.GetAreaRooms(ctx, areaID)
	if err != nil {
		return nil, err
	}
	out := make([]service.AreaRoomInfo, len(rows))
	for i, r := range rows {
		out[i] = areaRoomToInfo(r)
	}
	return out, nil
}

func (s *AreaStore) GetAreaRoom(ctx context.Context, areaID, roomKey string) (*service.AreaRoomInfo, error) {
	q := s.repo.Queries()
	row, err := q.GetAreaRoomByKey(ctx, GetAreaRoomByKeyParams{
		AreaID:  areaID,
		RoomKey: roomKey,
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	info := areaRoomToInfo(row)
	return &info, nil
}

func (s *AreaStore) SetRoomInbound(ctx context.Context, areaID, roomDefID string, accept bool) error {
	q := s.repo.Queries()
	return q.SetRoomInbound(ctx, SetRoomInboundParams{
		AreaID:             areaID,
		RoomDefinitionID:   roomDefID,
		AcceptInboundFlows: accept,
	})
}

func (s *AreaStore) GetAreaRoomByAreaAndDef(ctx context.Context, areaID, roomDefID string) (*service.AreaRoomInfo, error) {
	q := s.repo.Queries()
	row, err := q.GetAreaRoomByAreaAndDef(ctx, GetAreaRoomByAreaAndDefParams{
		AreaID:           areaID,
		RoomDefinitionID: roomDefID,
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	info := areaRoomToInfo(row)
	return &info, nil
}

func (s *AreaStore) RoomDefinitionExists(ctx context.Context, roomDefID string) (bool, error) {
	q := s.repo.Queries()
	if _, err := q.GetRoomDefinition(ctx, roomDefID); err != nil {
		if err == pgx.ErrNoRows {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *AreaStore) GrantPluginAuth(ctx context.Context, p service.GrantPluginAuthParams) (*service.GrantPluginAuthResult, error) {
	q := s.repo.Queries()
	row, err := q.GrantAuthEntry(ctx, GrantAuthEntryParams{
		AgentID:          p.AgentID,
		RoomDefinitionID: p.RoomDefinitionID,
		CredentialHash:   p.CredentialHash,
	})
	if err != nil {
		return nil, err
	}
	r := &service.GrantPluginAuthResult{NewStatus: string(row.Status)}
	if row.OldStatus.Valid {
		r.OldStatus = string(row.OldStatus.AuthStatus)
	}
	if row.OldHash.Valid {
		r.OldHash = row.OldHash.String
	}
	return r, nil
}

func (s *AreaStore) FindAreasByRoomDef(ctx context.Context, roomDefID string) ([]service.AreaRoomInfo, error) {
	q := s.repo.Queries()
	rows, err := q.GetAreaRoomByDefID(ctx, roomDefID)
	if err != nil {
		return nil, err
	}
	out := make([]service.AreaRoomInfo, len(rows))
	for i, r := range rows {
		out[i] = areaRoomToInfo(r)
	}
	return out, nil
}

func (s *AreaStore) ListEnabledFlowsBySource(ctx context.Context, areaID, sourceRoomKey, sourceOutputType string) ([]service.FlowInfo, error) {
	q := s.repo.Queries()
	rows, err := q.ListEnabledFlowsBySource(ctx, ListEnabledFlowsBySourceParams{
		AreaID:           areaID,
		SourceRoomKey:    sourceRoomKey,
		SourceOutputType: sourceOutputType,
	})
	if err != nil {
		return nil, err
	}
	out := make([]service.FlowInfo, len(rows))
	for i, r := range rows {
		out[i] = *flowToInfo(r)
	}
	return out, nil
}

// --- Flow rules ---

func (s *AreaStore) DefineFlow(ctx context.Context, p service.DefineFlowParams) (*service.FlowInfo, error) {
	q := s.repo.Queries()

	targetType := p.TargetType
	if targetType == "" {
		targetType = "room"
	}

	if targetType == "box" {
		// Try revive disabled box flow.
		existing, err := q.FindDisabledBoxFlow(ctx, FindDisabledBoxFlowParams{
			AreaID:           p.AreaID,
			SourceRoomKey:    p.SourceRoomKey,
			SourceOutputType: p.SourceOutputType,
			Column4:          json.RawMessage(p.SourceSchemaFilter),
			TargetBoxID:      optText(p.TargetBoxID),
		})
		if err == nil {
			revived, err := q.ReviveFlow(ctx, existing.FlowID)
			if err != nil {
				return nil, err
			}
			return flowToInfo(revived), nil
		}
		if err != pgx.ErrNoRows {
			return nil, err
		}
	} else {
		// Try revive disabled room flow.
		existing, err := q.FindDisabledFlow(ctx, FindDisabledFlowParams{
			AreaID:           p.AreaID,
			SourceRoomKey:    p.SourceRoomKey,
			SourceOutputType: p.SourceOutputType,
			Column4:          json.RawMessage(p.SourceSchemaFilter),
			TargetRoomKey:    optText(p.TargetRoomKey),
			TargetTaskType:   optText(p.TargetTaskType),
		})
		if err == nil {
			revived, err := q.ReviveFlow(ctx, existing.FlowID)
			if err != nil {
				return nil, err
			}
			return flowToInfo(revived), nil
		}
		if err != pgx.ErrNoRows {
			return nil, err
		}
	}

	// No disabled match — create new.
	row, err := q.CreateAreaFlow(ctx, CreateAreaFlowParams{
		FlowID:             genID("flow-"),
		AreaID:             p.AreaID,
		SourceRoomKey:      p.SourceRoomKey,
		SourceOutputType:   p.SourceOutputType,
		SourceSchemaFilter: nullableJSON(json.RawMessage(p.SourceSchemaFilter)),
		TargetType:         targetType,
		TargetRoomKey:      optText(p.TargetRoomKey),
		TargetTaskType:     optText(p.TargetTaskType),
		TargetBoxID:        optText(p.TargetBoxID),
	})
	if err != nil {
		return nil, err
	}
	return flowToInfo(row), nil
}

func (s *AreaStore) ListFlows(ctx context.Context, areaID string) ([]service.FlowInfo, error) {
	q := s.repo.Queries()
	rows, err := q.ListAreaFlows(ctx, areaID)
	if err != nil {
		return nil, err
	}
	out := make([]service.FlowInfo, len(rows))
	for i, r := range rows {
		out[i] = *flowToInfo(r)
	}
	return out, nil
}

func (s *AreaStore) GetFlow(ctx context.Context, flowID string) (*service.FlowInfo, error) {
	q := s.repo.Queries()
	row, err := q.GetAreaFlow(ctx, flowID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	return flowToInfo(row), nil
}

// --- Flow events ---

func (s *AreaStore) WriteFlowEvent(ctx context.Context, p service.FlowEventParams) (string, error) {
	q := s.repo.Queries()
	row, err := q.CreateAreaFlowEvent(ctx, CreateAreaFlowEventParams{
		EventID:          genID("evt-"),
		AreaID:           p.AreaID,
		FlowID:           p.FlowID,
		SourceArtifactID: p.SourceArtifactID,
		TargetTaskID:     p.TargetTaskID,
	})
	if err != nil {
		return "", err
	}
	return row.EventID, nil
}

// --- MCP ---

func (s *AreaStore) MountMCP(ctx context.Context, p service.MCPMountParams) (*service.MCPInfo, error) {
	q := s.repo.Queries()
	row, err := q.MountMCP(ctx, MountMCPParams{
		AreaID:   p.AreaID,
		McpKey:   p.MCPKey,
		McpType:  p.MCPType,
		Endpoint: p.Endpoint,
		Config:   nullableJSON(p.Config),
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, service.ErrAreaConflict
		}
		return nil, err
	}
	return mcpToInfo(row), nil
}

func (s *AreaStore) UnmountMCP(ctx context.Context, areaID, mcpKey string) error {
	q := s.repo.Queries()
	return q.UnmountMCP(ctx, UnmountMCPParams{AreaID: areaID, McpKey: mcpKey})
}

func (s *AreaStore) ListMCPs(ctx context.Context, areaID string) ([]service.MCPInfo, error) {
	q := s.repo.Queries()
	rows, err := q.ListAreaMCPs(ctx, areaID)
	if err != nil {
		return nil, err
	}
	out := make([]service.MCPInfo, len(rows))
	for i, r := range rows {
		out[i] = *mcpToInfo(r)
	}
	return out, nil
}

func (s *AreaStore) ListActiveMCPs(ctx context.Context, areaID string) ([]service.MCPInfo, error) {
	q := s.repo.Queries()
	rows, err := q.ListActiveAreaMCPs(ctx, areaID)
	if err != nil {
		return nil, err
	}
	out := make([]service.MCPInfo, len(rows))
	for i, r := range rows {
		out[i] = *mcpToInfo(r)
	}
	return out, nil
}

func mcpToInfo(r AreaMcp) *service.MCPInfo {
	return &service.MCPInfo{
		AreaID:    r.AreaID,
		MCPKey:    r.McpKey,
		MCPType:   r.McpType,
		Endpoint:  r.Endpoint,
		Config:    json.RawMessage(r.Config),
		Status:    r.Status,
		MountedAt: r.MountedAt,
	}
}

// --- helpers ---

func areaRoomToInfo(r AreaRoom) service.AreaRoomInfo {
	return service.AreaRoomInfo{
		AreaID:             r.AreaID,
		RoomDefinitionID:   r.RoomDefinitionID,
		RoomKey:            r.RoomKey,
		AcceptInboundFlows: r.AcceptInboundFlows,
		RegisteredAt:       r.RegisteredAt,
	}
}

func flowToInfo(r AreaFlow) *service.FlowInfo {
	var targetRoomKey, targetTaskType, targetBoxID string
	if r.TargetRoomKey.Valid {
		targetRoomKey = r.TargetRoomKey.String
	}
	if r.TargetTaskType.Valid {
		targetTaskType = r.TargetTaskType.String
	}
	if r.TargetBoxID.Valid {
		targetBoxID = r.TargetBoxID.String
	}
	return &service.FlowInfo{
		FlowID:             r.FlowID,
		AreaID:             r.AreaID,
		SourceRoomKey:      r.SourceRoomKey,
		SourceOutputType:   r.SourceOutputType,
		SourceSchemaFilter: json.RawMessage(r.SourceSchemaFilter),
		TargetType:         r.TargetType,
		TargetRoomKey:      targetRoomKey,
		TargetTaskType:     targetTaskType,
		TargetBoxID:        targetBoxID,
		Enabled:            r.Enabled,
		CreatedAt:          r.CreatedAt,
	}
}

// --- D19: Flow Routing ---

func (s *AreaStore) DefineFlowRouting(ctx context.Context, p service.DefineFlowRoutingParams) (*service.FlowRoutingInfo, error) {
	id := genID("routing-")
	fallback := pgtype.Text{}
	if p.Fallback != "" {
		fallback = pgtype.Text{String: p.Fallback, Valid: true}
	}
	var createdAt, updatedAt pgtype.Timestamptz
	err := s.pool.QueryRow(ctx,
		`INSERT INTO area_flow_routing (routing_id, area_id, task_type, flow_ids, strategy, fallback)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (area_id, task_type) DO UPDATE SET
		   flow_ids = EXCLUDED.flow_ids, strategy = EXCLUDED.strategy,
		   fallback = EXCLUDED.fallback, updated_at = now()
		 RETURNING routing_id, created_at, updated_at`,
		id, p.AreaID, p.TaskType, p.FlowIDs, p.Strategy, fallback,
	).Scan(&id, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	return &service.FlowRoutingInfo{
		RoutingID: id,
		AreaID:    p.AreaID,
		TaskType:  p.TaskType,
		FlowIDs:   p.FlowIDs,
		Strategy:  p.Strategy,
		Fallback:  p.Fallback,
		CreatedAt: createdAt.Time,
	}, nil
}

func (s *AreaStore) GetFlowRouting(ctx context.Context, areaID, taskType string) (*service.FlowRoutingInfo, error) {
	var info service.FlowRoutingInfo
	var fallback, qualityContract pgtype.Text
	err := s.pool.QueryRow(ctx,
		`SELECT routing_id, area_id, task_type, flow_ids, strategy, fallback, quality_contract_id, created_at
		 FROM area_flow_routing WHERE area_id = $1 AND task_type = $2`,
		areaID, taskType,
	).Scan(&info.RoutingID, &info.AreaID, &info.TaskType, &info.FlowIDs, &info.Strategy, &fallback, &qualityContract, &info.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil // No routing = backward compat (trigger all)
		}
		return nil, err
	}
	if fallback.Valid {
		info.Fallback = fallback.String
	}
	if qualityContract.Valid {
		info.QualityContractID = qualityContract.String
	}
	return &info, nil
}

func (s *AreaStore) ListFlowRoutings(ctx context.Context, areaID string) ([]service.FlowRoutingInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT routing_id, area_id, task_type, flow_ids, strategy, fallback, quality_contract_id, created_at
		 FROM area_flow_routing WHERE area_id = $1 ORDER BY created_at`, areaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []service.FlowRoutingInfo
	for rows.Next() {
		var info service.FlowRoutingInfo
		var fallback, qualityContract pgtype.Text
		if err := rows.Scan(&info.RoutingID, &info.AreaID, &info.TaskType, &info.FlowIDs, &info.Strategy, &fallback, &qualityContract, &info.CreatedAt); err != nil {
			return nil, err
		}
		if fallback.Valid {
			info.Fallback = fallback.String
		}
		if qualityContract.Valid {
			info.QualityContractID = qualityContract.String
		}
		result = append(result, info)
	}
	return result, nil
}

func (s *AreaStore) DeleteFlowRouting(ctx context.Context, areaID, taskType string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM area_flow_routing WHERE area_id = $1 AND task_type = $2`,
		areaID, taskType)
	return err
}

// NewQueriesFromTx creates a Queries handle from a transaction.
func NewQueriesFromTx(tx pgx.Tx) *Queries {
	return &Queries{db: tx}
}
