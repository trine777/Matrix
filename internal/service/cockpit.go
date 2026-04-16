package service

import (
	"context"
	"log/slog"
	"time"
)

// CockpitStore abstracts persistence for cockpit dashboard queries.
// All methods are read-only aggregations over existing tables.
type CockpitStore interface {
	// 构界 (Construction)
	ConstructionKernel(ctx context.Context, areaID string) (*CKernelCell, error)
	ConstructionProduct(ctx context.Context, areaID string) (*CProductCell, error)
	ConstructionSurface(ctx context.Context, areaID string, since time.Time) ([]ChangeEntry, error)

	// 铸形 (Engineering)
	EngineeringKernel(ctx context.Context, areaID string) (*EKernelCell, error)
	EngineeringProduct(ctx context.Context, areaID string, since, until time.Time) (*EProductCell, error)
	EngineeringSurface(ctx context.Context, areaID string, limit int) (*ESurfaceCell, error)

	// 行世 (Runtime)
	RuntimeKernel(ctx context.Context, areaID string, since time.Time) (*RKernelCell, error)
	RuntimeProduct(ctx context.Context, areaID string, since, until time.Time) (*RProductCell, error)
	RuntimeSurface(ctx context.Context, areaID string) (*RSurfaceCell, error)

	// MCP
	MCPMount(ctx context.Context, areaID string) ([]MCPMountEntry, error)
	MCPUsage(ctx context.Context, areaID string, since time.Time) ([]MCPUsageEntry, error)
}

// --- Response DTOs ---

// Dashboard is the top-level cockpit response: Diagnosis + 3×3 + MCP.
type Dashboard struct {
	AreaID       string          `json:"area_id"`
	Period       DashboardPeriod `json:"period"`
	Diagnosis    *Diagnosis      `json:"diagnosis"`    // Z=1 — read this first
	Construction ConstructionCol `json:"construction"`  // Z=0 detail
	Engineering  EngineeringCol  `json:"engineering"`   // Z=0 detail
	Runtime      RuntimeCol      `json:"runtime"`       // Z=0 detail
	MCP          MCPPanel        `json:"mcp"`           // Z=0 detail
}

type DashboardPeriod struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
}

// --- 构界 Column ---

type ConstructionCol struct {
	Kernel  *CKernelCell  `json:"kernel"`
	Product *CProductCell `json:"product"`
	Surface []ChangeEntry `json:"surface"`
}

// [1,1] 规则书健康
type CKernelCell struct {
	RoomsRegistered  int            `json:"rooms_registered"`
	RoomsByStatus    map[string]int `json:"rooms_by_status"`
	SkillsTotal      int            `json:"skills_total"`
	WorkflowsTotal   int            `json:"workflows_total"`
	AreasTotal       int            `json:"areas_total"`
	FlowsDefined     int            `json:"flows_defined"`
	FlowsEnabled     int            `json:"flows_enabled"`
	FlowsDisabled    int            `json:"flows_disabled"`
	AgentTokenActive int            `json:"agent_tokens_active"`
	AgentTokenExpired int           `json:"agent_tokens_expired"`
}

// [2,1] 能力图谱
type CProductCell struct {
	TaskTypesSupported []string      `json:"task_types_supported"`
	RoomsCapacity      []RoomCap     `json:"rooms_capacity"`
	FlowGraph          []FlowEdge    `json:"flow_graph"`
	MCPsMounted        []string      `json:"mcps_mounted"`
}

type RoomCap struct {
	RoomKey      string `json:"room_key"`
	TaskTypes    []string `json:"task_types"`
	ReviewPolicy string `json:"review_policy"`
}

type FlowEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Type string `json:"type"`
}

// [3,1] 变更日志
type ChangeEntry struct {
	At     time.Time `json:"at"`
	Type   string    `json:"type"`
	Detail string    `json:"detail"`
}

// --- 铸形 Column ---

type EngineeringCol struct {
	Kernel  *EKernelCell  `json:"kernel"`
	Product *EProductCell `json:"product"`
	Surface *ESurfaceCell `json:"surface"`
}

// [1,2] 引擎仪表
type EKernelCell struct {
	Instances            map[string]int `json:"instances"`
	Seats                map[string]int `json:"seats"`
	StateTransitions24h  int            `json:"state_transitions_24h"`
	Retries24h           int            `json:"retries_24h"`
}

// [2,2] 吞吐看板
type EProductCell struct {
	TasksCreated      int                `json:"tasks_created"`
	TasksCompleted    int                `json:"tasks_completed"`
	TasksFailed       int                `json:"tasks_failed"`
	TasksInProgress   int                `json:"tasks_in_progress"`
	ArtifactsProduced int                `json:"artifacts_produced"`
	AvgTaskDurationS  float64            `json:"avg_task_duration_s"`
	ByRoom            []RoomThroughput   `json:"by_room"`
	FlowTriggers      int                `json:"flow_triggers"`
}

type RoomThroughput struct {
	RoomKey   string  `json:"room_key"`
	Created   int     `json:"created"`
	Completed int     `json:"completed"`
	Failed    int     `json:"failed"`
	AvgDurS   float64 `json:"avg_duration_s"`
}

// [3,2] 活动流
type ESurfaceCell struct {
	LiveAgents   []LiveAgent   `json:"live_agents"`
	RecentEvents []RecentEvent `json:"recent_events"`
}

type LiveAgent struct {
	AgentID     string    `json:"agent_id"`
	RoomKey     string    `json:"room_key"`
	CurrentNode string    `json:"current_node"`
	TaskID      string    `json:"task_id"`
	Since       time.Time `json:"since"`
}

type RecentEvent struct {
	At      time.Time `json:"at"`
	Event   string    `json:"event"`
	TaskID  string    `json:"task_id,omitempty"`
	AgentID string    `json:"agent_id,omitempty"`
}

// --- 行世 Column ---

type RuntimeCol struct {
	Kernel  *RKernelCell  `json:"kernel"`
	Product *RProductCell `json:"product"`
	Surface *RSurfaceCell `json:"surface"`
}

// [1,3] 质量门禁
type RKernelCell struct {
	ContentIntegrityViolations int              `json:"content_integrity_violations"`
	FailureReasons             []FailureCount   `json:"failure_reasons"`
	IdempotencyReplays         int              `json:"idempotency_replays"`          // global (not area-scoped)
}

type FailureCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// [2,3] 交付记录
type RProductCell struct {
	DeliverablesApproved     int     `json:"deliverables_approved"`
	DeliverablesAutoApproved int     `json:"deliverables_auto_approved"`
	DeliverablesHumanApproved int    `json:"deliverables_human_approved"`
	AvgReviewRounds          float64 `json:"avg_review_rounds"`
	MaxReviewRounds          int     `json:"max_review_rounds"`
	AvgScore                 float64 `json:"avg_score"`
	BoxItemsStored           int     `json:"box_items_stored"`
	BoxItemsConsumed         int     `json:"box_items_consumed"`
}

// [3,3] 注意力板
type RSurfaceCell struct {
	AttentionItems []AttentionItem `json:"attention_items"`
	Summary        map[string]int  `json:"summary"`
}

type AttentionItem struct {
	Priority string `json:"priority"`
	Type     string `json:"type"`
	TaskID   string `json:"task_id,omitempty"`
	RoomKey  string `json:"room_key,omitempty"`
	MCPKey   string `json:"mcp_key,omitempty"`
	Message  string `json:"message"`
}

// --- MCP Panel ---

type MCPPanel struct {
	Mount []MCPMountEntry `json:"mount"`
	Usage []MCPUsageEntry `json:"usage"`
}

type MCPMountEntry struct {
	MCPKey            string    `json:"mcp_key"`
	MCPType           string    `json:"mcp_type"`
	Endpoint          string    `json:"endpoint"`
	Status            string    `json:"status"`
	MountedAt         time.Time `json:"mounted_at"`
	ContractsInjected int       `json:"contracts_injected"`
}

type MCPUsageEntry struct {
	MCPKey     string         `json:"mcp_key"`
	TotalCalls int            `json:"total_calls"`
	ErrorRate  float64        `json:"error_rate"`
	ByTool     []ToolUsage    `json:"by_tool"`
}

type ToolUsage struct {
	Tool      string  `json:"tool"`
	Calls     int     `json:"calls"`
	AvgLatMs  float64 `json:"avg_latency_ms"`
	Errors    int     `json:"errors"`
}

// --- Service ---

type CockpitService struct {
	store    CockpitStore
	tokenSvc *TokenService // for area-role auth
}

func NewCockpitService(store CockpitStore) *CockpitService {
	return &CockpitService{store: store}
}

func (s *CockpitService) SetTokenService(t *TokenService) {
	s.tokenSvc = t
}

// GetDashboard assembles the full 3×3 + MCP cockpit for an area.
func (s *CockpitService) GetDashboard(ctx context.Context, userID, areaID string, since, until time.Time) (*Dashboard, error) {
	if areaID == "" {
		return nil, validationErr("area_id", "required")
	}

	// Authorize: admin role required.
	if s.tokenSvc != nil {
		role, err := s.tokenSvc.GetUserAreaRole(ctx, userID, areaID)
		if err != nil || role == nil || role.Role != "admin" {
			return nil, ErrForbidden
		}
	}

	dash := &Dashboard{
		AreaID: areaID,
		Period: DashboardPeriod{Since: since, Until: until},
	}

	// Best-effort cell assembly: each cell query is independent.
	// Failures are logged but do not fail the overall request.
	logCellErr := func(cell string, err error) {
		slog.Warn("cockpit cell query failed", "cell", cell, "area_id", areaID, "error", err)
	}

	// 构界
	if ck, err := s.store.ConstructionKernel(ctx, areaID); err == nil {
		dash.Construction.Kernel = ck
	} else {
		logCellErr("construction.kernel", err)
	}
	if cp, err := s.store.ConstructionProduct(ctx, areaID); err == nil {
		dash.Construction.Product = cp
	} else {
		logCellErr("construction.product", err)
	}
	if cs, err := s.store.ConstructionSurface(ctx, areaID, since); err == nil {
		dash.Construction.Surface = cs
	} else {
		logCellErr("construction.surface", err)
	}

	// 铸形
	if ek, err := s.store.EngineeringKernel(ctx, areaID); err == nil {
		dash.Engineering.Kernel = ek
	} else {
		logCellErr("engineering.kernel", err)
	}
	if ep, err := s.store.EngineeringProduct(ctx, areaID, since, until); err == nil {
		dash.Engineering.Product = ep
	} else {
		logCellErr("engineering.product", err)
	}
	if es, err := s.store.EngineeringSurface(ctx, areaID, 20); err == nil {
		dash.Engineering.Surface = es
	} else {
		logCellErr("engineering.surface", err)
	}

	// 行世
	if rk, err := s.store.RuntimeKernel(ctx, areaID, since); err == nil {
		dash.Runtime.Kernel = rk
	} else {
		logCellErr("runtime.kernel", err)
	}
	if rp, err := s.store.RuntimeProduct(ctx, areaID, since, until); err == nil {
		dash.Runtime.Product = rp
	} else {
		logCellErr("runtime.product", err)
	}
	if rs, err := s.store.RuntimeSurface(ctx, areaID); err == nil {
		dash.Runtime.Surface = rs
	} else {
		logCellErr("runtime.surface", err)
	}

	// MCP
	if mm, err := s.store.MCPMount(ctx, areaID); err == nil {
		dash.MCP.Mount = mm
	} else {
		logCellErr("mcp.mount", err)
	}
	if mu, err := s.store.MCPUsage(ctx, areaID, since); err == nil {
		dash.MCP.Usage = mu
	} else {
		logCellErr("mcp.usage", err)
	}

	// Ensure non-nil slices for clean JSON.
	if dash.Construction.Surface == nil {
		dash.Construction.Surface = []ChangeEntry{}
	}
	if dash.MCP.Mount == nil {
		dash.MCP.Mount = []MCPMountEntry{}
	}
	if dash.MCP.Usage == nil {
		dash.MCP.Usage = []MCPUsageEntry{}
	}

	// Z=1: Diagnose — run rules against assembled cells.
	dash.Diagnosis = diagnose(dash)

	return dash, nil
}
