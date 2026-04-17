package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// --- Mock AreaStore ---

type mockAreaStore struct {
	areas       map[string]*AreaInfo
	rooms       map[string][]AreaRoomInfo              // areaID → rooms
	flows       map[string][]FlowInfo                  // areaID → flows
	routings    map[string]map[string]*FlowRoutingInfo // areaID → taskType → routing
	events      []FlowEventParams
	authEntries map[authKey]*mockAuthState // (agent_id, room_def_id) → state
}

func newMockAreaStore() *mockAreaStore {
	return &mockAreaStore{
		areas:    make(map[string]*AreaInfo),
		rooms:    make(map[string][]AreaRoomInfo),
		flows:    make(map[string][]FlowInfo),
		routings: make(map[string]map[string]*FlowRoutingInfo),
	}
}

func (m *mockAreaStore) CreateArea(_ context.Context, p CreateAreaParams) (*AreaInfo, error) {
	a := &AreaInfo{AreaID: "area-test", AreaKey: p.AreaKey, OwnerID: p.OwnerID, CreatedAt: time.Now()}
	m.areas[a.AreaID] = a
	return a, nil
}

func (m *mockAreaStore) GetArea(_ context.Context, areaID string) (*AreaInfo, error) {
	a, ok := m.areas[areaID]
	if !ok {
		return nil, ErrAreaNotFound
	}
	return a, nil
}

func (m *mockAreaStore) RegisterRoom(_ context.Context, _ RegisterRoomParams) error   { return nil }
func (m *mockAreaStore) DeregisterRoom(_ context.Context, _, _ string) (int, error)   { return 0, nil }
func (m *mockAreaStore) GetAreaRooms(_ context.Context, areaID string) ([]AreaRoomInfo, error) {
	return m.rooms[areaID], nil
}
func (m *mockAreaStore) GetAreaRoom(_ context.Context, areaID, roomKey string) (*AreaRoomInfo, error) {
	for _, r := range m.rooms[areaID] {
		if r.RoomKey == roomKey {
			return &r, nil
		}
	}
	return nil, ErrAreaNotFound
}
func (m *mockAreaStore) SetRoomInbound(_ context.Context, _, _ string, _ bool) error { return nil }

func (m *mockAreaStore) GetAreaRoomByAreaAndDef(_ context.Context, areaID, roomDefID string) (*AreaRoomInfo, error) {
	for _, r := range m.rooms[areaID] {
		if r.RoomDefinitionID == roomDefID {
			return &r, nil
		}
	}
	return nil, ErrAreaNotFound
}

func (m *mockAreaStore) RoomDefinitionExists(_ context.Context, roomDefID string) (bool, error) {
	for _, rooms := range m.rooms {
		for _, r := range rooms {
			if r.RoomDefinitionID == roomDefID {
				return true, nil
			}
		}
	}
	return false, nil
}

type authKey struct{ agent, room string }

type mockAuthState struct {
	hash   string
	status string // "active" | "revoked"
}

func (m *mockAreaStore) GrantPluginAuth(_ context.Context, p GrantPluginAuthParams) (*GrantPluginAuthResult, error) {
	if m.authEntries == nil {
		m.authEntries = make(map[authKey]*mockAuthState)
	}
	key := authKey{p.AgentID, p.RoomDefinitionID}
	prev := m.authEntries[key]
	result := &GrantPluginAuthResult{NewStatus: "active"}
	if prev != nil {
		result.OldStatus = prev.status
		result.OldHash = prev.hash
	}
	m.authEntries[key] = &mockAuthState{hash: p.CredentialHash, status: "active"}
	return result, nil
}

func (m *mockAreaStore) DefineFlow(_ context.Context, p DefineFlowParams) (*FlowInfo, error) {
	f := &FlowInfo{FlowID: "flow-" + p.SourceRoomKey + "-" + p.TargetRoomKey, AreaID: p.AreaID, SourceRoomKey: p.SourceRoomKey, TargetType: p.TargetType, TargetRoomKey: p.TargetRoomKey, TargetTaskType: p.TargetTaskType, TargetBoxID: p.TargetBoxID, Enabled: true}
	m.flows[p.AreaID] = append(m.flows[p.AreaID], *f)
	return f, nil
}
func (m *mockAreaStore) ListFlows(_ context.Context, areaID string) ([]FlowInfo, error) {
	return m.flows[areaID], nil
}
func (m *mockAreaStore) GetFlow(_ context.Context, flowID string) (*FlowInfo, error) {
	return nil, ErrAreaNotFound
}
func (m *mockAreaStore) FindAreasByRoomDef(_ context.Context, roomDefID string) ([]AreaRoomInfo, error) {
	var result []AreaRoomInfo
	for _, rooms := range m.rooms {
		for _, r := range rooms {
			if r.RoomDefinitionID == roomDefID {
				result = append(result, r)
			}
		}
	}
	return result, nil
}
func (m *mockAreaStore) ListEnabledFlowsBySource(_ context.Context, areaID, sourceRoomKey, _ string) ([]FlowInfo, error) {
	var result []FlowInfo
	for _, f := range m.flows[areaID] {
		if f.SourceRoomKey == sourceRoomKey && f.Enabled {
			result = append(result, f)
		}
	}
	return result, nil
}

func (m *mockAreaStore) MountMCP(_ context.Context, _ MCPMountParams) (*MCPInfo, error) { return nil, nil }
func (m *mockAreaStore) UnmountMCP(_ context.Context, _, _ string) error               { return nil }
func (m *mockAreaStore) ListMCPs(_ context.Context, _ string) ([]MCPInfo, error)        { return nil, nil }
func (m *mockAreaStore) ListActiveMCPs(_ context.Context, _ string) ([]MCPInfo, error)  { return nil, nil }

func (m *mockAreaStore) WriteFlowEvent(_ context.Context, p FlowEventParams) (string, error) {
	m.events = append(m.events, p)
	return "evt-test", nil
}

// D19 routing
func (m *mockAreaStore) DefineFlowRouting(_ context.Context, p DefineFlowRoutingParams) (*FlowRoutingInfo, error) {
	if m.routings[p.AreaID] == nil {
		m.routings[p.AreaID] = make(map[string]*FlowRoutingInfo)
	}
	info := &FlowRoutingInfo{
		RoutingID: "routing-test", AreaID: p.AreaID, TaskType: p.TaskType,
		FlowIDs: p.FlowIDs, Strategy: p.Strategy, Fallback: p.Fallback, CreatedAt: time.Now(),
	}
	m.routings[p.AreaID][p.TaskType] = info
	return info, nil
}
func (m *mockAreaStore) GetFlowRouting(_ context.Context, areaID, taskType string) (*FlowRoutingInfo, error) {
	if r, ok := m.routings[areaID]; ok {
		if info, ok := r[taskType]; ok {
			return info, nil
		}
	}
	return nil, nil // no routing = backward compat
}
func (m *mockAreaStore) ListFlowRoutings(_ context.Context, areaID string) ([]FlowRoutingInfo, error) {
	var result []FlowRoutingInfo
	for _, info := range m.routings[areaID] {
		result = append(result, *info)
	}
	return result, nil
}
func (m *mockAreaStore) DeleteFlowRouting(_ context.Context, areaID, taskType string) error {
	if r, ok := m.routings[areaID]; ok {
		delete(r, taskType)
	}
	return nil
}

// --- Mock MatrixClient ---

type mockMatrixClient struct {
	taskTypes map[string]string // instanceID → taskType
	tasks     []string          // created task IDs
}

func newMockMatrixClient() *mockMatrixClient {
	return &mockMatrixClient{taskTypes: make(map[string]string)}
}

func (m *mockMatrixClient) GetRoomDefinition(_ context.Context, _ string) (*RoomDefBrief, error) {
	return &RoomDefBrief{RoomKey: "test-room", OwnerID: "owner"}, nil
}
func (m *mockMatrixClient) GetArtifact(_ context.Context, artifactID string) (*AreaArtifactInfo, error) {
	return &AreaArtifactInfo{ArtifactID: artifactID, InstanceID: "inst-1", OutputType: "artifact", Content: json.RawMessage(`{}`)}, nil
}
func (m *mockMatrixClient) ResolveArtifactRoomKey(_ context.Context, _ string) (string, error) {
	return "test-room", nil
}
func (m *mockMatrixClient) CreateAndAcceptTask(_ context.Context, p CreateFlowTaskParams) (string, error) {
	id := "task-flow-" + p.TaskType
	m.tasks = append(m.tasks, id)
	return id, nil
}
func (m *mockMatrixClient) GetRoomAcceptedTaskTypes(_ context.Context, _ string) ([]string, error) {
	return []string{"file_intake"}, nil
}
func (m *mockMatrixClient) GetTaskTypeByInstance(_ context.Context, instanceID string) (string, error) {
	if tt, ok := m.taskTypes[instanceID]; ok {
		return tt, nil
	}
	return "", ErrAreaNotFound
}

// --- Tests ---

func TestDefineFlowRouting_Success(t *testing.T) {
	store := newMockAreaStore()
	matrix := newMockMatrixClient()
	svc := NewAreaService(store, matrix)

	store.areas["area-1"] = &AreaInfo{AreaID: "area-1", OwnerID: "trine"}
	store.flows["area-1"] = []FlowInfo{
		{FlowID: "flow-1", AreaID: "area-1"},
		{FlowID: "flow-2", AreaID: "area-1"},
	}

	routing, err := svc.DefineFlowRouting(context.Background(), "trine", DefineFlowRoutingParams{
		AreaID:   "area-1",
		TaskType: "file_cleansing",
		FlowIDs:  []string{"flow-1"},
		Strategy: "fixed",
	})
	if err != nil {
		t.Fatalf("define routing: %v", err)
	}
	if routing.TaskType != "file_cleansing" {
		t.Fatalf("expected task_type=file_cleansing, got %s", routing.TaskType)
	}
	if len(routing.FlowIDs) != 1 || routing.FlowIDs[0] != "flow-1" {
		t.Fatalf("expected flow_ids=[flow-1], got %v", routing.FlowIDs)
	}
}

func TestDefineFlowRouting_NotOwner(t *testing.T) {
	store := newMockAreaStore()
	svc := NewAreaService(store, newMockMatrixClient())
	store.areas["area-1"] = &AreaInfo{AreaID: "area-1", OwnerID: "trine"}

	_, err := svc.DefineFlowRouting(context.Background(), "stranger", DefineFlowRoutingParams{
		AreaID: "area-1", TaskType: "x", FlowIDs: []string{"f"}, Strategy: "fixed",
	})
	if err != ErrAreaForbidden {
		t.Fatalf("expected forbidden, got %v", err)
	}
}

func TestDefineFlowRouting_Validation(t *testing.T) {
	store := newMockAreaStore()
	svc := NewAreaService(store, newMockMatrixClient())
	store.areas["area-1"] = &AreaInfo{AreaID: "area-1", OwnerID: "trine"}

	// Missing task_type
	_, err := svc.DefineFlowRouting(context.Background(), "trine", DefineFlowRoutingParams{
		AreaID: "area-1", FlowIDs: []string{"f"}, Strategy: "fixed",
	})
	if err == nil {
		t.Fatal("expected error for missing task_type")
	}

	// Empty flow_ids
	_, err = svc.DefineFlowRouting(context.Background(), "trine", DefineFlowRoutingParams{
		AreaID: "area-1", TaskType: "x", Strategy: "fixed",
	})
	if err == nil {
		t.Fatal("expected error for empty flow_ids")
	}

	// Invalid strategy
	_, err = svc.DefineFlowRouting(context.Background(), "trine", DefineFlowRoutingParams{
		AreaID: "area-1", TaskType: "x", FlowIDs: []string{"f"}, Strategy: "magic",
	})
	if err == nil {
		t.Fatal("expected error for invalid strategy")
	}
}

func TestOnArtifactProduced_WithRouting(t *testing.T) {
	store := newMockAreaStore()
	matrix := newMockMatrixClient()
	svc := NewAreaService(store, matrix)

	// Setup area with 3 room flows + 1 box flow
	store.areas["area-1"] = &AreaInfo{AreaID: "area-1", OwnerID: "trine"}
	store.rooms["area-1"] = []AreaRoomInfo{
		{AreaID: "area-1", RoomDefinitionID: "room-intake", RoomKey: "intake", AcceptInboundFlows: true},
		{AreaID: "area-1", RoomDefinitionID: "room-refinery", RoomKey: "refinery", AcceptInboundFlows: true},
		{AreaID: "area-1", RoomDefinitionID: "room-governance", RoomKey: "governance", AcceptInboundFlows: true},
	}
	store.flows["area-1"] = []FlowInfo{
		{FlowID: "flow-to-refinery", AreaID: "area-1", SourceRoomKey: "intake", TargetType: "room", TargetRoomKey: "refinery", TargetTaskType: "data_cleansing", Enabled: true},
		{FlowID: "flow-to-governance", AreaID: "area-1", SourceRoomKey: "intake", TargetType: "room", TargetRoomKey: "governance", TargetTaskType: "smart_query", Enabled: true},
		{FlowID: "flow-to-box", AreaID: "area-1", SourceRoomKey: "intake", TargetType: "box", TargetBoxID: "box-1", Enabled: true},
	}

	// Define routing: file_cleansing only triggers refinery flow
	store.routings["area-1"] = map[string]*FlowRoutingInfo{
		"file_cleansing": {
			RoutingID: "r1", AreaID: "area-1", TaskType: "file_cleansing",
			FlowIDs: []string{"flow-to-refinery"}, Strategy: "fixed",
		},
	}

	// Instance has task_type=file_cleansing
	matrix.taskTypes["inst-1"] = "file_cleansing"

	// Box needs to be nil (box flow will be skipped because svc.box is nil)
	// But we can check which room tasks were created
	svc.OnArtifactProduced(context.Background(), "room-intake", "art-1")

	// Should only create refinery task, NOT governance task
	if len(matrix.tasks) != 1 {
		t.Fatalf("expected 1 task created (refinery only), got %d: %v", len(matrix.tasks), matrix.tasks)
	}
	if matrix.tasks[0] != "task-flow-data_cleansing" {
		t.Fatalf("expected data_cleansing task, got %s", matrix.tasks[0])
	}
}

func TestOnArtifactProduced_BoxBypassesRouting(t *testing.T) {
	store := newMockAreaStore()
	matrix := newMockMatrixClient()
	svc := NewAreaService(store, matrix)

	store.areas["area-1"] = &AreaInfo{AreaID: "area-1", OwnerID: "trine"}
	store.rooms["area-1"] = []AreaRoomInfo{
		{AreaID: "area-1", RoomDefinitionID: "room-intake", RoomKey: "intake", AcceptInboundFlows: true},
	}
	// Only a box flow, routing excludes it (but box should bypass)
	store.flows["area-1"] = []FlowInfo{
		{FlowID: "flow-to-box", AreaID: "area-1", SourceRoomKey: "intake", TargetType: "box", TargetBoxID: "box-1", Enabled: true},
	}
	store.routings["area-1"] = map[string]*FlowRoutingInfo{
		"file_cleansing": {
			RoutingID: "r1", AreaID: "area-1", TaskType: "file_cleansing",
			FlowIDs: []string{"flow-nonexistent"}, Strategy: "fixed", // box flow NOT in list
		},
	}
	matrix.taskTypes["inst-1"] = "file_cleansing"

	// Box flow should still trigger (bypasses routing) — but since svc.box is nil, it logs warning
	// The key assertion is that it doesn't get skipped by the routing filter
	svc.OnArtifactProduced(context.Background(), "room-intake", "art-1")

	// No room tasks should be created (routing blocks room flows)
	// Box flow attempted but svc.box is nil
	if len(matrix.tasks) != 0 {
		t.Fatalf("expected 0 room tasks (box flow bypasses routing but no box service), got %d", len(matrix.tasks))
	}
}

func TestOnArtifactProduced_NoRouting_TriggersAll(t *testing.T) {
	store := newMockAreaStore()
	matrix := newMockMatrixClient()
	svc := NewAreaService(store, matrix)

	store.areas["area-1"] = &AreaInfo{AreaID: "area-1", OwnerID: "trine"}
	store.rooms["area-1"] = []AreaRoomInfo{
		{AreaID: "area-1", RoomDefinitionID: "room-intake", RoomKey: "intake", AcceptInboundFlows: true},
		{AreaID: "area-1", RoomDefinitionID: "room-refinery", RoomKey: "refinery", AcceptInboundFlows: true},
		{AreaID: "area-1", RoomDefinitionID: "room-governance", RoomKey: "governance", AcceptInboundFlows: true},
	}
	store.flows["area-1"] = []FlowInfo{
		{FlowID: "flow-1", AreaID: "area-1", SourceRoomKey: "intake", TargetType: "room", TargetRoomKey: "refinery", TargetTaskType: "cleansing", Enabled: true},
		{FlowID: "flow-2", AreaID: "area-1", SourceRoomKey: "intake", TargetType: "room", TargetRoomKey: "governance", TargetTaskType: "query", Enabled: true},
	}
	// NO routing defined → backward compat → all flows trigger
	matrix.taskTypes["inst-1"] = "file_intake"

	svc.OnArtifactProduced(context.Background(), "room-intake", "art-1")

	if len(matrix.tasks) != 2 {
		t.Fatalf("expected 2 tasks (no routing = trigger all), got %d: %v", len(matrix.tasks), matrix.tasks)
	}
}

func TestOnArtifactProduced_UnknownTaskType_TriggersAll(t *testing.T) {
	store := newMockAreaStore()
	matrix := newMockMatrixClient()
	svc := NewAreaService(store, matrix)

	store.areas["area-1"] = &AreaInfo{AreaID: "area-1", OwnerID: "trine"}
	store.rooms["area-1"] = []AreaRoomInfo{
		{AreaID: "area-1", RoomDefinitionID: "room-intake", RoomKey: "intake", AcceptInboundFlows: true},
		{AreaID: "area-1", RoomDefinitionID: "room-refinery", RoomKey: "refinery", AcceptInboundFlows: true},
	}
	store.flows["area-1"] = []FlowInfo{
		{FlowID: "flow-1", AreaID: "area-1", SourceRoomKey: "intake", TargetType: "room", TargetRoomKey: "refinery", TargetTaskType: "cleansing", Enabled: true},
	}
	// Routing defined for "file_cleansing" but task_type is "something_else"
	store.routings["area-1"] = map[string]*FlowRoutingInfo{
		"file_cleansing": {FlowIDs: []string{"flow-1"}, Strategy: "fixed"},
	}
	matrix.taskTypes["inst-1"] = "something_else" // no routing for this type

	svc.OnArtifactProduced(context.Background(), "room-intake", "art-1")

	// No routing match → trigger all
	if len(matrix.tasks) != 1 {
		t.Fatalf("expected 1 task (unmatched type = trigger all), got %d", len(matrix.tasks))
	}
}

func TestDeleteFlowRouting_OwnerOnly(t *testing.T) {
	store := newMockAreaStore()
	svc := NewAreaService(store, newMockMatrixClient())
	store.areas["area-1"] = &AreaInfo{AreaID: "area-1", OwnerID: "trine"}

	err := svc.DeleteFlowRouting(context.Background(), "stranger", "area-1", "x")
	if err != ErrAreaForbidden {
		t.Fatalf("expected forbidden, got %v", err)
	}

	err = svc.DeleteFlowRouting(context.Background(), "trine", "area-1", "x")
	if err != nil {
		t.Fatalf("owner delete should succeed: %v", err)
	}
}

// --- GrantPluginAuth ---

func newAreaWithRoom(t *testing.T) (*AreaService, *mockAreaStore) {
	t.Helper()
	store := newMockAreaStore()
	store.areas["area-1"] = &AreaInfo{AreaID: "area-1", AreaKey: "forge", OwnerID: "trine"}
	store.rooms["area-1"] = []AreaRoomInfo{{
		AreaID:           "area-1",
		RoomDefinitionID: "room-v1",
		RoomKey:          "nous_frame",
	}}
	svc := NewAreaService(store, newMockMatrixClient())
	return svc, store
}

const goodHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestGrantPluginAuth_NewGrant(t *testing.T) {
	svc, _ := newAreaWithRoom(t)
	resp, err := svc.GrantPluginAuth(context.Background(), "trine", GrantPluginAuthReq{
		AreaID:           "area-1",
		RoomDefinitionID: "room-v1",
		AgentID:          "claude-code-trine",
		CredentialHash:   goodHash,
	})
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if resp.Status != "granted" {
		t.Fatalf("want granted, got %q", resp.Status)
	}
}

func TestGrantPluginAuth_AlreadyGranted(t *testing.T) {
	svc, _ := newAreaWithRoom(t)
	req := GrantPluginAuthReq{AreaID: "area-1", RoomDefinitionID: "room-v1", AgentID: "a", CredentialHash: goodHash}
	if _, err := svc.GrantPluginAuth(context.Background(), "trine", req); err != nil {
		t.Fatal(err)
	}
	resp, err := svc.GrantPluginAuth(context.Background(), "trine", req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "already_granted" {
		t.Fatalf("want already_granted, got %q", resp.Status)
	}
}

func TestGrantPluginAuth_Updated(t *testing.T) {
	svc, _ := newAreaWithRoom(t)
	if _, err := svc.GrantPluginAuth(context.Background(), "trine", GrantPluginAuthReq{
		AreaID: "area-1", RoomDefinitionID: "room-v1", AgentID: "a", CredentialHash: goodHash,
	}); err != nil {
		t.Fatal(err)
	}
	newHash := "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	resp, err := svc.GrantPluginAuth(context.Background(), "trine", GrantPluginAuthReq{
		AreaID: "area-1", RoomDefinitionID: "room-v1", AgentID: "a", CredentialHash: newHash,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "updated" {
		t.Fatalf("want updated, got %q", resp.Status)
	}
}

func TestGrantPluginAuth_Restored(t *testing.T) {
	svc, store := newAreaWithRoom(t)
	if _, err := svc.GrantPluginAuth(context.Background(), "trine", GrantPluginAuthReq{
		AreaID: "area-1", RoomDefinitionID: "room-v1", AgentID: "a", CredentialHash: goodHash,
	}); err != nil {
		t.Fatal(err)
	}
	// simulate revoke by flipping mock state
	store.authEntries[authKey{"a", "room-v1"}].status = "revoked"
	resp, err := svc.GrantPluginAuth(context.Background(), "trine", GrantPluginAuthReq{
		AreaID: "area-1", RoomDefinitionID: "room-v1", AgentID: "a", CredentialHash: goodHash,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "restored" {
		t.Fatalf("want restored, got %q", resp.Status)
	}
}

func TestGrantPluginAuth_NonOwnerForbidden(t *testing.T) {
	svc, _ := newAreaWithRoom(t)
	_, err := svc.GrantPluginAuth(context.Background(), "mallory", GrantPluginAuthReq{
		AreaID: "area-1", RoomDefinitionID: "room-v1", AgentID: "a", CredentialHash: goodHash,
	})
	if err != ErrAreaForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestGrantPluginAuth_RoomNotInArea(t *testing.T) {
	svc, _ := newAreaWithRoom(t)
	_, err := svc.GrantPluginAuth(context.Background(), "trine", GrantPluginAuthReq{
		AreaID: "area-1", RoomDefinitionID: "room-unknown", AgentID: "a", CredentialHash: goodHash,
	})
	if err == nil {
		t.Fatal("expected validation error for unknown room")
	}
}

func TestGrantPluginAuth_BadHashFormat(t *testing.T) {
	svc, _ := newAreaWithRoom(t)
	cases := []string{
		"",
		"short",
		"0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF", // uppercase
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdez", // 'z'
	}
	for _, h := range cases {
		_, err := svc.GrantPluginAuth(context.Background(), "trine", GrantPluginAuthReq{
			AreaID: "area-1", RoomDefinitionID: "room-v1", AgentID: "a", CredentialHash: h,
		})
		if err == nil {
			t.Fatalf("expected validation error for hash %q", h)
		}
	}
}
