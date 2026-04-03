package pgstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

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

// NewQueriesFromTx creates a Queries handle from a transaction.
func NewQueriesFromTx(tx pgx.Tx) *Queries {
	return &Queries{db: tx}
}
