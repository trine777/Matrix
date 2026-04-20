package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// --- Area-owned errors (independent of Matrix service.Err*) ---

var (
	ErrAreaNotFound        = errors.New("not found")
	ErrAreaConflict         = errors.New("conflict")
	ErrAreaForbidden        = errors.New("forbidden")
	ErrAreaTargetRoomClosed = errors.New("target room does not accept inbound flows")
)

func areaValidationErr(field, msg string) error {
	return fmt.Errorf("%s: %s", field, msg)
}

// AreaStore abstracts persistence for Area's own 4 tables only.
type AreaStore interface {
	CreateArea(ctx context.Context, p CreateAreaParams) (*AreaInfo, error)
	GetArea(ctx context.Context, areaID string) (*AreaInfo, error)

	RegisterRoom(ctx context.Context, p RegisterRoomParams) error
	DeregisterRoom(ctx context.Context, areaID, roomDefID string) (int, error)
	GetAreaRooms(ctx context.Context, areaID string) ([]AreaRoomInfo, error)
	GetAreaRoom(ctx context.Context, areaID, roomKey string) (*AreaRoomInfo, error)
	GetAreaRoomByAreaAndDef(ctx context.Context, areaID, roomDefID string) (*AreaRoomInfo, error)
	SetRoomInbound(ctx context.Context, areaID, roomDefID string, accept bool) error

	RoomDefinitionExists(ctx context.Context, roomDefID string) (bool, error)
	GrantPluginAuth(ctx context.Context, p GrantPluginAuthParams) (*GrantPluginAuthResult, error)

	DefineFlow(ctx context.Context, p DefineFlowParams) (*FlowInfo, error)
	ListFlows(ctx context.Context, areaID string) ([]FlowInfo, error)
	GetFlow(ctx context.Context, flowID string) (*FlowInfo, error)
	FindAreasByRoomDef(ctx context.Context, roomDefID string) ([]AreaRoomInfo, error)
	ListEnabledFlowsBySource(ctx context.Context, areaID, sourceRoomKey, sourceOutputType string) ([]FlowInfo, error)

	MountMCP(ctx context.Context, p MCPMountParams) (*MCPInfo, error)
	UnmountMCP(ctx context.Context, areaID, mcpKey string) error
	ListMCPs(ctx context.Context, areaID string) ([]MCPInfo, error)
	ListActiveMCPs(ctx context.Context, areaID string) ([]MCPInfo, error)

	WriteFlowEvent(ctx context.Context, p FlowEventParams) (string, error)

	// Flow routing (D19)
	DefineFlowRouting(ctx context.Context, p DefineFlowRoutingParams) (*FlowRoutingInfo, error)
	GetFlowRouting(ctx context.Context, areaID, taskType string) (*FlowRoutingInfo, error)
	ListFlowRoutings(ctx context.Context, areaID string) ([]FlowRoutingInfo, error)
	DeleteFlowRouting(ctx context.Context, areaID, taskType string) error
}

// MatrixClient abstracts all Area dependencies on Matrix.
// Embedded mode: LocalMatrixClient (direct DB). Standalone mode: RemoteMatrixClient (HTTP).
type MatrixClient interface {
	GetRoomDefinition(ctx context.Context, roomDefID string) (*RoomDefBrief, error)
	GetArtifact(ctx context.Context, artifactID string) (*AreaArtifactInfo, error)
	ResolveArtifactRoomKey(ctx context.Context, artifactID string) (string, error)
	CreateAndAcceptTask(ctx context.Context, p CreateFlowTaskParams) (string, error)
	GetRoomAcceptedTaskTypes(ctx context.Context, roomDefID string) ([]string, error)
	GetTaskTypeByInstance(ctx context.Context, instanceID string) (string, error)
}

// --- DTOs ---

type CreateAreaParams struct {
	AreaKey string
	OwnerID string
}

type AreaInfo struct {
	AreaID    string    `json:"area_id"`
	AreaKey   string    `json:"area_key"`
	OwnerID   string    `json:"owner_id"`
	CreatedAt time.Time `json:"created_at"`
}

type RegisterRoomParams struct {
	AreaID           string
	RoomDefinitionID string
	RoomKey          string
}

type AreaRoomInfo struct {
	AreaID             string    `json:"area_id"`
	RoomDefinitionID   string    `json:"room_definition_id"`
	RoomKey            string    `json:"room_key"`
	AcceptInboundFlows bool      `json:"accept_inbound_flows"`
	RegisteredAt       time.Time `json:"registered_at"`
}

type DefineFlowParams struct {
	AreaID             string
	SourceRoomKey      string
	SourceOutputType   string
	SourceSchemaFilter json.RawMessage
	TargetType         string // "room" (default) or "box"
	TargetRoomKey      string // required when target_type=room
	TargetTaskType     string // required when target_type=room
	TargetBoxID        string // required when target_type=box
}

type FlowInfo struct {
	FlowID             string          `json:"flow_id"`
	AreaID             string          `json:"area_id"`
	SourceRoomKey      string          `json:"source_room_key"`
	SourceOutputType   string          `json:"source_output_type"`
	SourceSchemaFilter json.RawMessage `json:"source_schema_filter"`
	TargetType         string          `json:"target_type"`
	TargetRoomKey      string          `json:"target_room_key,omitempty"`
	TargetTaskType     string          `json:"target_task_type,omitempty"`
	TargetBoxID        string          `json:"target_box_id,omitempty"`
	Enabled            bool            `json:"enabled"`
	CreatedAt          time.Time       `json:"created_at"`
}

type AreaArtifactInfo struct {
	ArtifactID string
	InstanceID string
	OutputType string
	Content    json.RawMessage
	NodeID     string
	Revision   int
	TaskID     string
	TaskType   string
	// Source task's executor fields — used for executor inheritance on flow fan-out.
	TaskExecutor     string
	TaskExecutorMode string
}

type CreateFlowTaskParams struct {
	RoomDefinitionID string
	TaskType         string
	RequestedRoomKey string
	InputPayload     map[string]any
	FlowID           string // for deterministic idempotency_key
	SourceArtifactID string // for deterministic idempotency_key

	// Executor inheritance (Gemma review #5): when a flow creates a downstream
	// task from an upstream artifact, propagate the upstream task's executor so
	// the same agent framework continues the pipeline. Blank = NULL (any agent).
	Executor     string
	ExecutorMode string
}

type FlowEventParams struct {
	AreaID           string
	FlowID           string
	SourceArtifactID string
	TargetTaskID     string
}

// D19: Flow routing DTOs
type DefineFlowRoutingParams struct {
	AreaID   string
	TaskType string
	FlowIDs  []string
	Strategy string // "fixed" (v0.1)
	Fallback string // optional
}

type FlowRoutingInfo struct {
	RoutingID         string    `json:"routing_id"`
	AreaID            string    `json:"area_id"`
	TaskType          string    `json:"task_type"`
	FlowIDs           []string  `json:"flow_ids"`
	Strategy          string    `json:"strategy"`
	Fallback          string    `json:"fallback,omitempty"`
	QualityContractID string    `json:"quality_contract_id,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

type RoomDefBrief struct {
	RoomDefinitionID string
	RoomKey          string
	OwnerID          string
}

type ListFlowsResp struct {
	AreaID string         `json:"area_id"`
	Flows  []FlowInfo     `json:"flows"`
	Rooms  []AreaRoomInfo `json:"rooms"`
}

type MCPMountParams struct {
	AreaID   string
	MCPKey   string
	MCPType  string          // stdio | http | sse
	Endpoint string
	Config   json.RawMessage // env, auth, tool filter
}

type MCPInfo struct {
	AreaID    string          `json:"area_id"`
	MCPKey    string          `json:"mcp_key"`
	MCPType   string          `json:"mcp_type"`
	Endpoint  string          `json:"endpoint"`
	Config    json.RawMessage `json:"config,omitempty"`
	Status    string          `json:"status"`
	MountedAt time.Time       `json:"mounted_at"`
}

// MCPBrief is the minimal MCP info injected into task contracts.
type MCPBrief struct {
	MCPKey   string          `json:"mcp_key"`
	MCPType  string          `json:"mcp_type"`
	Endpoint string          `json:"endpoint"`
	Config   json.RawMessage `json:"config,omitempty"`
}

// MCPBriefInfo is the public-facing MCP view (no config/credentials).
type MCPBriefInfo struct {
	AreaID    string    `json:"area_id"`
	MCPKey    string    `json:"mcp_key"`
	MCPType   string    `json:"mcp_type"`
	Endpoint  string    `json:"endpoint"`
	Status    string    `json:"status"`
	MountedAt time.Time `json:"mounted_at"`
}

type AreaOverview struct {
	Area  AreaInfo         `json:"area"`
	Rooms []AreaRoomInfo   `json:"rooms"`
	Flows []FlowInfo       `json:"flows"`
	MCPs  []MCPBriefInfo   `json:"mcps"`
	Box   *BoxInfo         `json:"box,omitempty"`
}

type TriggerFlowResp struct {
	TaskID          string `json:"task_id"`
	FlowExecutionID string `json:"flow_execution_id"`
	TargetRoomKey   string `json:"target_room_key"`
}

type SubmitTaskReq struct {
	TaskType     string          `json:"task_type"`
	Input        json.RawMessage `json:"input"`
	IntentHint   string          `json:"intent_hint,omitempty"`
}

type SubmitTaskResp struct {
	TaskID   string `json:"task_id"`
	RoomKey  string `json:"room_key"`
	TaskType string `json:"task_type"`
}

// BoxStorer — optional dependency for box-target flows and area overview.
type BoxStorer interface {
	StoreItem(ctx context.Context, callerID, boxID string, req StoreItemReq) (*BoxItemInfo, error)
	GetBoxByOwner(ctx context.Context, ownerType, ownerID string) (*BoxInfo, error)
}

// Closed output_type vocabulary.
var validOutputTypes = map[string]bool{
	"artifact":   true,
	"resolution": true,
}

// FlowHintsReader reads flow hints from instance metadata.
type FlowHintsReader interface {
	GetFlowHints(ctx context.Context, instanceID string) (json.RawMessage, error)
}

// AreaService implements Area business logic.
type AreaService struct {
	store       AreaStore
	matrix      MatrixClient
	box         BoxStorer        // optional, nil = box flows unsupported
	pluginStore FlowHintsReader  // optional, nil = no flow hints (trigger all)
}

// NewAreaService creates an AreaService with separated dependencies.
func NewAreaService(store AreaStore, matrix MatrixClient) *AreaService {
	return &AreaService{store: store, matrix: matrix}
}

// SetBoxStorer injects optional box dependency (called after construction).
func (s *AreaService) SetBoxStorer(box BoxStorer) {
	s.box = box

}

// SetFlowHintsReader injects plugin store for reading flow hints from instance metadata.
func (s *AreaService) SetFlowHintsReader(reader FlowHintsReader) {
	s.pluginStore = reader
}

// --- Admin ---

func (s *AreaService) CreateArea(ctx context.Context, callerID, areaKey string) (*AreaInfo, error) {
	if callerID == "" {
		return nil, areaValidationErr("caller_id", "required")
	}
	if areaKey == "" {
		return nil, areaValidationErr("area_key", "required")
	}
	return s.store.CreateArea(ctx, CreateAreaParams{
		AreaKey: areaKey,
		OwnerID: callerID,
	})
}

func (s *AreaService) SetRoomInbound(ctx context.Context, callerID, areaID, roomDefID string, accept bool) error {
	if callerID == "" {
		return areaValidationErr("caller_id", "required")
	}

	// D6: only Room Owner can change accept_inbound_flows.
	roomDef, err := s.matrix.GetRoomDefinition(ctx, roomDefID)
	if err != nil {
		return err
	}
	if roomDef.OwnerID == "" {
		return fmt.Errorf("room_definition %s has no owner_id set", roomDefID)
	}
	if roomDef.OwnerID != callerID {
		return ErrAreaForbidden
	}

	return s.store.SetRoomInbound(ctx, areaID, roomDefID, accept)
}

// --- Area endpoints ---

func (s *AreaService) RegisterRoom(ctx context.Context, callerID, areaID, roomDefID string) (*AreaRoomInfo, error) {
	area, err := s.store.GetArea(ctx, areaID)
	if err != nil {
		return nil, err
	}
	if area.OwnerID != callerID {
		return nil, ErrAreaForbidden
	}

	roomDef, err := s.matrix.GetRoomDefinition(ctx, roomDefID)
	if err != nil {
		return nil, err
	}

	err = s.store.RegisterRoom(ctx, RegisterRoomParams{
		AreaID:           areaID,
		RoomDefinitionID: roomDefID,
		RoomKey:          roomDef.RoomKey,
	})
	if err != nil {
		return nil, err
	}

	return &AreaRoomInfo{
		AreaID:           areaID,
		RoomDefinitionID: roomDefID,
		RoomKey:          roomDef.RoomKey,
	}, nil
}

func (s *AreaService) DeregisterRoom(ctx context.Context, callerID, areaID, roomDefID string) (int, error) {
	area, err := s.store.GetArea(ctx, areaID)
	if err != nil {
		return 0, err
	}
	if area.OwnerID != callerID {
		return 0, ErrAreaForbidden
	}
	return s.store.DeregisterRoom(ctx, areaID, roomDefID)
}

func (s *AreaService) DefineFlow(ctx context.Context, callerID string, p DefineFlowParams) (*FlowInfo, error) {
	area, err := s.store.GetArea(ctx, p.AreaID)
	if err != nil {
		return nil, err
	}
	if area.OwnerID != callerID {
		return nil, ErrAreaForbidden
	}

	// Validate output_type.
	if !validOutputTypes[p.SourceOutputType] {
		return nil, areaValidationErr("source_output_type", fmt.Sprintf("must be one of: artifact, resolution; got %q", p.SourceOutputType))
	}

	// Validate source_room_key exists in area.
	if _, err := s.store.GetAreaRoom(ctx, p.AreaID, p.SourceRoomKey); err != nil {
		if errors.Is(err, ErrAreaNotFound) {
			return nil, areaValidationErr("source_room_key", fmt.Sprintf("%q not registered in area", p.SourceRoomKey))
		}
		return nil, err
	}

	// Default target_type.
	if p.TargetType == "" {
		p.TargetType = "room"
	}

	switch p.TargetType {
	case "room":
		// Validate target_room_key exists in area.
		if p.TargetRoomKey == "" {
			return nil, areaValidationErr("target_room_key", "required when target_type=room")
		}
		if _, err := s.store.GetAreaRoom(ctx, p.AreaID, p.TargetRoomKey); err != nil {
			if errors.Is(err, ErrAreaNotFound) {
				return nil, areaValidationErr("target_room_key", fmt.Sprintf("%q not registered in area", p.TargetRoomKey))
			}
			return nil, err
		}
	case "box":
		if p.TargetBoxID == "" {
			return nil, areaValidationErr("target_box_id", "required when target_type=box")
		}
		if s.box == nil {
			return nil, areaValidationErr("target_type", "box flows not supported (no box service)")
		}
	default:
		return nil, areaValidationErr("target_type", fmt.Sprintf("must be room or box, got %q", p.TargetType))
	}

	return s.store.DefineFlow(ctx, p)
}

// --- MCP ---

func (s *AreaService) MountMCP(ctx context.Context, callerID string, p MCPMountParams) (*MCPInfo, error) {
	area, err := s.store.GetArea(ctx, p.AreaID)
	if err != nil {
		return nil, err
	}
	if area.OwnerID != callerID {
		return nil, ErrAreaForbidden
	}
	if p.MCPKey == "" {
		return nil, areaValidationErr("mcp_key", "required")
	}
	validTypes := map[string]bool{"stdio": true, "http": true, "sse": true}
	if !validTypes[p.MCPType] {
		return nil, areaValidationErr("mcp_type", "must be stdio, http, or sse")
	}
	if p.Endpoint == "" {
		return nil, areaValidationErr("endpoint", "required")
	}
	return s.store.MountMCP(ctx, p)
}

func (s *AreaService) UnmountMCP(ctx context.Context, callerID, areaID, mcpKey string) error {
	area, err := s.store.GetArea(ctx, areaID)
	if err != nil {
		return err
	}
	if area.OwnerID != callerID {
		return ErrAreaForbidden
	}
	return s.store.UnmountMCP(ctx, areaID, mcpKey)
}

// GetAreaMCPBriefs returns active MCPs in contract-ready format.
func (s *AreaService) GetAreaMCPBriefs(ctx context.Context, areaID string) ([]MCPBrief, error) {
	mcps, err := s.store.ListActiveMCPs(ctx, areaID)
	if err != nil {
		return nil, err
	}
	out := make([]MCPBrief, len(mcps))
	for i, m := range mcps {
		out[i] = MCPBrief{
			MCPKey:   m.MCPKey,
			MCPType:  m.MCPType,
			Endpoint: m.Endpoint,
			Config:   m.Config,
		}
	}
	return out, nil
}

// SubmitTask is the user-facing entry point: submit intent to area, area routes to the right room.
func (s *AreaService) SubmitTask(ctx context.Context, callerID, areaID string, req SubmitTaskReq) (*SubmitTaskResp, error) {
	if callerID == "" {
		return nil, areaValidationErr("caller_id", "required")
	}
	if req.TaskType == "" {
		return nil, areaValidationErr("task_type", "required")
	}
	if len(req.Input) == 0 {
		return nil, areaValidationErr("input", "required")
	}

	// 1. Area exists.
	_, err := s.store.GetArea(ctx, areaID)
	if err != nil {
		return nil, err
	}

	// 2. Find matching room: iterate area rooms, check which accepts this task_type.
	rooms, err := s.store.GetAreaRooms(ctx, areaID)
	if err != nil {
		return nil, err
	}

	var matchedRoom *AreaRoomInfo
	for i := range rooms {
		taskTypes, err := s.matrix.GetRoomAcceptedTaskTypes(ctx, rooms[i].RoomDefinitionID)
		if err != nil {
			continue
		}
		for _, tt := range taskTypes {
			if tt == req.TaskType {
				matchedRoom = &rooms[i]
				break
			}
		}
		if matchedRoom != nil {
			break
		}
	}
	if matchedRoom == nil {
		return nil, areaValidationErr("task_type", fmt.Sprintf("no room in area accepts task_type %q", req.TaskType))
	}

	// 3. Create + accept task (idempotency key derived from FlowID + SourceArtifactID inside CreateAndAcceptTask).
	taskID, err := s.matrix.CreateAndAcceptTask(ctx, CreateFlowTaskParams{
		RoomDefinitionID: matchedRoom.RoomDefinitionID,
		TaskType:         req.TaskType,
		RequestedRoomKey: matchedRoom.RoomKey,
		InputPayload: map[string]any{
			"input":       json.RawMessage(req.Input),
			"intent_hint": req.IntentHint,
			"area_id":     areaID,
			"submitted_by": callerID,
		},
		FlowID:           "submit-" + areaID,
		SourceArtifactID: callerID + ":" + req.TaskType,
	})
	if err != nil {
		return nil, fmt.Errorf("create task: %w", err)
	}

	return &SubmitTaskResp{
		TaskID:   taskID,
		RoomKey:  matchedRoom.RoomKey,
		TaskType: req.TaskType,
	}, nil
}

func (s *AreaService) GetAreaOverview(ctx context.Context, areaID string) (*AreaOverview, error) {
	area, err := s.store.GetArea(ctx, areaID)
	if err != nil {
		return nil, err
	}
	rooms, err := s.store.GetAreaRooms(ctx, areaID)
	if err != nil {
		return nil, err
	}
	flows, err := s.store.ListFlows(ctx, areaID)
	if err != nil {
		return nil, err
	}

	rawMCPs, err := s.store.ListMCPs(ctx, areaID)
	if err != nil {
		rawMCPs = nil
	}
	// Strip config (may contain credentials) from public overview.
	mcpBriefs := make([]MCPBriefInfo, len(rawMCPs))
	for i, m := range rawMCPs {
		mcpBriefs[i] = MCPBriefInfo{
			AreaID: m.AreaID, MCPKey: m.MCPKey, MCPType: m.MCPType,
			Endpoint: m.Endpoint, Status: m.Status, MountedAt: m.MountedAt,
		}
	}

	overview := &AreaOverview{
		Area:  *area,
		Rooms: rooms,
		Flows: flows,
		MCPs:  mcpBriefs,
	}

	// Look up area's box (best-effort).
	if s.box != nil {
		box, err := s.box.GetBoxByOwner(ctx, "area", areaID)
		if err == nil {
			overview.Box = box
		}
	}

	return overview, nil
}

func (s *AreaService) ListFlows(ctx context.Context, areaID string) (*ListFlowsResp, error) {
	flows, err := s.store.ListFlows(ctx, areaID)
	if err != nil {
		return nil, err
	}
	rooms, err := s.store.GetAreaRooms(ctx, areaID)
	if err != nil {
		return nil, err
	}
	return &ListFlowsResp{
		AreaID: areaID,
		Flows:  flows,
		Rooms:  rooms,
	}, nil
}

// --- trigger-flow ---

func (s *AreaService) TriggerFlow(ctx context.Context, callerID, flowID, sourceArtifactID string) (*TriggerFlowResp, error) {
	// 1. Get flow + enabled check.
	flow, err := s.store.GetFlow(ctx, flowID)
	if err != nil {
		return nil, err
	}
	if !flow.Enabled {
		return nil, areaValidationErr("flow_id", "flow is disabled")
	}

	// 1.5. Verify caller owns the Area (D6).
	area, err := s.store.GetArea(ctx, flow.AreaID)
	if err != nil {
		return nil, err
	}
	if area.OwnerID != callerID {
		return nil, ErrAreaForbidden
	}

	// 2. Get artifact.
	artifact, err := s.matrix.GetArtifact(ctx, sourceArtifactID)
	if err != nil {
		return nil, err
	}

	// 3. Room provenance: artifact → room_key must match source_room_key.
	roomKey, err := s.matrix.ResolveArtifactRoomKey(ctx, sourceArtifactID)
	if err != nil {
		return nil, err
	}
	if roomKey != flow.SourceRoomKey {
		return nil, areaValidationErr("source_artifact_id", fmt.Sprintf("artifact comes from room %q, flow expects %q", roomKey, flow.SourceRoomKey))
	}

	// 4. output_type match.
	if artifact.OutputType != flow.SourceOutputType {
		return nil, areaValidationErr("source_artifact_id", fmt.Sprintf("artifact output_type %q != flow source_output_type %q", artifact.OutputType, flow.SourceOutputType))
	}

	// 5. schema_filter (if any) — JSONB @> containment.
	if len(flow.SourceSchemaFilter) > 0 && string(flow.SourceSchemaFilter) != "null" {
		if !jsonbContains(artifact.Content, flow.SourceSchemaFilter) {
			return nil, areaValidationErr("source_artifact_id", "artifact content does not match schema_filter")
		}
	}

	// 6+7: Execute based on target type.
	targetType := flow.TargetType
	if targetType == "" {
		targetType = "room"
	}

	var targetID string // task_id or item_id
	var targetKey string

	switch targetType {
	case "room":
		// 6a. Target room must accept inbound flows.
		targetRoom, err := s.store.GetAreaRoom(ctx, flow.AreaID, flow.TargetRoomKey)
		if err != nil {
			return nil, err
		}
		if !targetRoom.AcceptInboundFlows {
			return nil, ErrAreaTargetRoomClosed
		}

		// 7a. Create task (auto-accept) with deterministic idempotency key.
		// Executor inheritance: propagate upstream task's executor so the same
		// agent framework continues the pipeline (Gemma review #5).
		taskID, err := s.matrix.CreateAndAcceptTask(ctx, CreateFlowTaskParams{
			RoomDefinitionID: targetRoom.RoomDefinitionID,
			TaskType:         flow.TargetTaskType,
			RequestedRoomKey: flow.TargetRoomKey,
			InputPayload: map[string]any{
				"source_artifact_id": sourceArtifactID,
				"source_output_type": flow.SourceOutputType,
				"flow_id":            flowID,
				"area_id":            flow.AreaID,
			},
			FlowID:           flowID,
			SourceArtifactID: sourceArtifactID,
			Executor:         artifact.TaskExecutor,
			ExecutorMode:     artifact.TaskExecutorMode,
		})
		if err != nil {
			return nil, fmt.Errorf("create flow task: %w", err)
		}
		targetID = taskID
		targetKey = flow.TargetRoomKey

	case "box":
		// 6b. Store artifact in box.
		if s.box == nil {
			return nil, areaValidationErr("target_type", "box flows not supported")
		}
		item, err := s.box.StoreItem(ctx, area.AreaID, flow.TargetBoxID, StoreItemReq{
			ArtifactID: sourceArtifactID,
		})
		if err != nil {
			return nil, fmt.Errorf("store to box: %w", err)
		}
		targetID = item.ItemID
		targetKey = "box:" + flow.TargetBoxID
	}

	// 8. Write event log.
	eventID, err := s.store.WriteFlowEvent(ctx, FlowEventParams{
		AreaID:           flow.AreaID,
		FlowID:           flowID,
		SourceArtifactID: sourceArtifactID,
		TargetTaskID:     targetID,
	})
	if err != nil {
		return nil, fmt.Errorf("write flow event: %w", err)
	}

	return &TriggerFlowResp{
		TaskID:          targetID,
		FlowExecutionID: eventID,
		TargetRoomKey:   targetKey,
	}, nil
}

// GetMCPsForRoom implements AreaMCPProvider — resolves room → area → active MCPs.
func (s *AreaService) GetMCPsForRoom(ctx context.Context, roomDefID string) ([]MCPBrief, error) {
	areaRooms, err := s.store.FindAreasByRoomDef(ctx, roomDefID)
	if err != nil || len(areaRooms) == 0 {
		return nil, nil
	}
	// Use first area (a room could be in multiple areas, take the first).
	return s.GetAreaMCPBriefs(ctx, areaRooms[0].AreaID)
}

// --- D19: Flow Routing ---

func (s *AreaService) DefineFlowRouting(ctx context.Context, callerID string, p DefineFlowRoutingParams) (*FlowRoutingInfo, error) {
	area, err := s.store.GetArea(ctx, p.AreaID)
	if err != nil {
		return nil, err
	}
	if area.OwnerID != callerID {
		return nil, ErrAreaForbidden
	}
	if p.TaskType == "" {
		return nil, areaValidationErr("task_type", "required")
	}
	if len(p.FlowIDs) == 0 {
		return nil, areaValidationErr("flow_ids", "must contain at least one flow")
	}
	if p.Strategy == "" {
		p.Strategy = "fixed"
	}
	if p.Strategy != "fixed" {
		return nil, areaValidationErr("strategy", "only 'fixed' supported in v0.1")
	}
	// Warn if flow_ids reference nonexistent flows
	flows, err := s.store.ListFlows(ctx, p.AreaID)
	if err == nil {
		flowMap := make(map[string]bool)
		for _, f := range flows {
			flowMap[f.FlowID] = true
		}
		for _, fid := range p.FlowIDs {
			if !flowMap[fid] {
				slog.Warn("define-flow-routing: flow_id not found in area", "flow_id", fid, "area_id", p.AreaID)
			}
		}
	}
	return s.store.DefineFlowRouting(ctx, p)
}

func (s *AreaService) ListFlowRoutings(ctx context.Context, areaID string) ([]FlowRoutingInfo, error) {
	return s.store.ListFlowRoutings(ctx, areaID)
}

func (s *AreaService) DeleteFlowRouting(ctx context.Context, callerID, areaID, taskType string) error {
	area, err := s.store.GetArea(ctx, areaID)
	if err != nil {
		return err
	}
	if area.OwnerID != callerID {
		return ErrAreaForbidden
	}
	return s.store.DeleteFlowRouting(ctx, areaID, taskType)
}

// OnArtifactProduced implements AreaFlowTrigger — the conveyor belt.
// Called async after a room's final node completes. Finds matching flows and auto-triggers them.
func (s *AreaService) OnArtifactProduced(ctx context.Context, roomDefID, artifactID string) {
	slog.Info("area flow trigger: START", "room_def_id", roomDefID, "artifact_id", artifactID)

	// Timeout: prevent goroutine leak if DB/service hangs.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// 1. Find which areas this room belongs to.
	areaRooms, err := s.store.FindAreasByRoomDef(ctx, roomDefID)
	if err != nil {
		slog.Warn("area flow trigger: find areas failed", "room_def_id", roomDefID, "error", err)
		return
	}
	if len(areaRooms) == 0 {
		slog.Info("area flow trigger: no areas found for room", "room_def_id", roomDefID)
		return
	}
	slog.Info("area flow trigger: found areas", "room_def_id", roomDefID, "count", len(areaRooms))

	// 2. Get artifact metadata.
	artifact, err := s.matrix.GetArtifact(ctx, artifactID)
	if err != nil {
		slog.Warn("area flow trigger: get artifact failed", "artifact_id", artifactID, "error", err)
		return
	}
	slog.Info("area flow trigger: artifact loaded", "artifact_id", artifactID, "output_type", artifact.OutputType)

	// Parse agent's recommended_flows from artifact content (if present).
	// When set, only trigger flows whose target_task_type or target_type matches.
	// Box flows always trigger (archival should not be skippable).
	var recommendedFlows []string
	if len(artifact.Content) > 0 {
		var contentObj struct {
			RecommendedFlows []string `json:"recommended_flows"`
		}
		_ = json.Unmarshal(artifact.Content, &contentObj)
		recommendedFlows = contentObj.RecommendedFlows
	}
	if len(recommendedFlows) > 0 {
		slog.Info("area flow trigger: agent recommended flows", "recommended", recommendedFlows)
	}

	// D19: Get task_type for flow routing lookup.
	var taskType string
	if artifact.InstanceID != "" {
		if tt, err := s.matrix.GetTaskTypeByInstance(ctx, artifact.InstanceID); err == nil {
			taskType = tt
		}
	}

	for _, ar := range areaRooms {
		// 3. Find enabled flows where source matches.
		flows, err := s.store.ListEnabledFlowsBySource(ctx, ar.AreaID, ar.RoomKey, artifact.OutputType)
		if err != nil {
			slog.Warn("area flow trigger: list flows failed", "area_id", ar.AreaID, "error", err)
			continue
		}

		// D19: Flow routing — look up routing table for this task_type
		var routing *FlowRoutingInfo
		if taskType != "" {
			routing, _ = s.store.GetFlowRouting(ctx, ar.AreaID, taskType)
			if routing != nil {
				slog.Info("area flow trigger: routing active", "area_id", ar.AreaID, "task_type", taskType, "strategy", routing.Strategy, "allowed_flows", len(routing.FlowIDs))
			}
		}

		for _, flow := range flows {
			// D19: Apply routing filter — box flows always pass
			if routing != nil && routing.Strategy == "fixed" && flow.TargetType == "room" {
				allowed := false
				for _, fid := range routing.FlowIDs {
					if fid == flow.FlowID {
						allowed = true
						break
					}
				}
				if !allowed {
					slog.Info("area flow trigger: skipped by routing", "flow_id", flow.FlowID, "task_type", taskType, "target", flow.TargetTaskType)
					continue
				}
			}

			// 4. Schema filter check.
			if len(flow.SourceSchemaFilter) > 0 && string(flow.SourceSchemaFilter) != "null" {
				if !jsonbContains(artifact.Content, flow.SourceSchemaFilter) {
					continue
				}
			}

			// 5. Execute based on target type.
			slog.Info("area flow trigger: processing flow", "flow_id", flow.FlowID, "target_type", flow.TargetType, "target_room_key", flow.TargetRoomKey, "target_box_id", flow.TargetBoxID)
			switch flow.TargetType {
			case "room":
				targetRoom, err := s.store.GetAreaRoom(ctx, flow.AreaID, flow.TargetRoomKey)
				if err != nil {
					slog.Warn("area flow trigger: get target room failed", "flow_id", flow.FlowID, "room_key", flow.TargetRoomKey, "error", err)
					continue
				}
				if !targetRoom.AcceptInboundFlows {
					slog.Warn("area flow trigger: target room not accepting inbound", "flow_id", flow.FlowID, "room_key", flow.TargetRoomKey)
					continue
				}
				taskID, err := s.matrix.CreateAndAcceptTask(ctx, CreateFlowTaskParams{
					RoomDefinitionID: targetRoom.RoomDefinitionID,
					TaskType:         flow.TargetTaskType,
					RequestedRoomKey: flow.TargetRoomKey,
					InputPayload: map[string]any{
						"source_artifact_id": artifactID,
						"source_output_type": artifact.OutputType,
						"flow_id":            flow.FlowID,
						"area_id":            flow.AreaID,
					},
					FlowID:           flow.FlowID,
					SourceArtifactID: artifactID,
				})
				if err != nil {
					slog.Warn("area flow trigger: create task failed", "flow_id", flow.FlowID, "error", err)
					continue
				}
				slog.Info("area flow trigger: room flow task created", "flow_id", flow.FlowID, "task_id", taskID)
				_, _ = s.store.WriteFlowEvent(ctx, FlowEventParams{
					AreaID: flow.AreaID, FlowID: flow.FlowID,
					SourceArtifactID: artifactID, TargetTaskID: taskID,
				})

			case "box":
				if s.box == nil {
					slog.Warn("area flow trigger: box service not wired", "flow_id", flow.FlowID)
					continue
				}
				item, err := s.box.StoreItem(ctx, ar.AreaID, flow.TargetBoxID, StoreItemReq{
					ArtifactID: artifactID,
				})
				if err != nil {
					slog.Warn("area flow trigger: box store failed", "flow_id", flow.FlowID, "box_id", flow.TargetBoxID, "error", err)
					continue
				}
				slog.Info("area flow trigger: box item stored", "flow_id", flow.FlowID, "item_id", item.ItemID)
				_, _ = s.store.WriteFlowEvent(ctx, FlowEventParams{
					AreaID: flow.AreaID, FlowID: flow.FlowID,
					SourceArtifactID: artifactID, TargetTaskID: item.ItemID,
				})
			}
		}
	}
}

// DeterministicIdemKey generates a deterministic idempotency key from flow_id + artifact_id.
func DeterministicIdemKey(flowID, artifactID string) string {
	h := sha256.Sum256([]byte(flowID + ":" + artifactID))
	return "flow-" + hex.EncodeToString(h[:12])
}

// jsonbContains checks if `content` contains all key-value pairs from `filter`.
func jsonbContains(content, filter json.RawMessage) bool {
	var c, f interface{}
	if json.Unmarshal(content, &c) != nil || json.Unmarshal(filter, &f) != nil {
		return false
	}
	return containsRecursive(c, f)
}

func containsRecursive(content, filter interface{}) bool {
	switch fv := filter.(type) {
	case map[string]interface{}:
		cv, ok := content.(map[string]interface{})
		if !ok {
			return false
		}
		for k, v := range fv {
			cv2, exists := cv[k]
			if !exists || !containsRecursive(cv2, v) {
				return false
			}
		}
		return true
	case []interface{}:
		ca, ok := content.([]interface{})
		if !ok {
			return false
		}
		for _, fItem := range fv {
			found := false
			for _, cItem := range ca {
				if containsRecursive(cItem, fItem) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	default:
		return content == filter
	}
}

// --- Grant plugin auth (admin) ---

// GrantPluginAuthParams carries all inputs for a grant-plugin-auth call.
type GrantPluginAuthParams struct {
	AgentID          string
	RoomDefinitionID string
	CredentialHash   string
}

// GrantPluginAuthResult mirrors what the store returns after the upsert.
type GrantPluginAuthResult struct {
	OldStatus string // empty when row didn't exist
	OldHash   string // empty when row didn't exist
	NewStatus string
}

// GrantPluginAuthReq is the public request shape for the HTTP endpoint.
type GrantPluginAuthReq struct {
	AreaID           string `json:"area_id"`
	RoomDefinitionID string `json:"room_definition_id"`
	AgentID          string `json:"agent_id"`
	CredentialHash   string `json:"credential_hash"`
}

// GrantPluginAuthResp is returned to the HTTP caller.
type GrantPluginAuthResp struct {
	Status string `json:"status"` // granted | already_granted | updated | restored
}

// GrantPluginAuth adds (or rotates) an agent's plugin-auth row for a room
// that is already registered inside the caller's area.
//
// Semantics:
//   - caller must own the area (areas.owner_id == callerID)
//   - room must be registered in that area (area_rooms row must exist)
//   - upsert is atomic via a single SQL INSERT ... ON CONFLICT DO UPDATE
//   - status distinguishes first grant / idempotent repeat / rotation / restore-after-revoke
func (s *AreaService) GrantPluginAuth(ctx context.Context, callerID string, req GrantPluginAuthReq) (*GrantPluginAuthResp, error) {
	if callerID == "" {
		return nil, areaValidationErr("caller_id", "required")
	}
	if req.AreaID == "" {
		return nil, areaValidationErr("area_id", "required")
	}
	if req.RoomDefinitionID == "" {
		return nil, areaValidationErr("room_definition_id", "required")
	}
	if req.AgentID == "" {
		return nil, areaValidationErr("agent_id", "required")
	}
	if len(req.AgentID) > 128 {
		return nil, areaValidationErr("agent_id", "must be <= 128 chars")
	}
	if !isLowerHex(req.CredentialHash, 64) {
		return nil, areaValidationErr("credential_hash", "must be 64-char lowercase hex (sha256)")
	}

	area, err := s.store.GetArea(ctx, req.AreaID)
	if err != nil {
		return nil, err
	}
	if area.OwnerID != callerID {
		return nil, ErrAreaForbidden
	}

	if _, err := s.store.GetAreaRoomByAreaAndDef(ctx, req.AreaID, req.RoomDefinitionID); err != nil {
		if errors.Is(err, ErrAreaNotFound) {
			return nil, areaValidationErr("room_definition_id", "not registered in this area")
		}
		return nil, err
	}

	exists, err := s.store.RoomDefinitionExists(ctx, req.RoomDefinitionID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrAreaNotFound
	}

	result, err := s.store.GrantPluginAuth(ctx, GrantPluginAuthParams{
		AgentID:          req.AgentID,
		RoomDefinitionID: req.RoomDefinitionID,
		CredentialHash:   req.CredentialHash,
	})
	if err != nil {
		return nil, err
	}

	status := classifyGrantResult(result, req.CredentialHash)
	slog.Info("grant-plugin-auth",
		"area_id", req.AreaID,
		"room_definition_id", req.RoomDefinitionID,
		"agent_id", req.AgentID,
		"caller_id", callerID,
		"status", status,
	)
	return &GrantPluginAuthResp{Status: status}, nil
}

// classifyGrantResult converts the store's before/after snapshot into the public status string.
func classifyGrantResult(r *GrantPluginAuthResult, newHash string) string {
	if r.OldStatus == "" {
		return "granted"
	}
	if r.OldStatus == "revoked" {
		return "restored"
	}
	if r.OldHash == newHash {
		return "already_granted"
	}
	return "updated"
}

// isLowerHex reports whether s is exactly `length` characters of 0-9 / a-f.
func isLowerHex(s string, length int) bool {
	if len(s) != length {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
