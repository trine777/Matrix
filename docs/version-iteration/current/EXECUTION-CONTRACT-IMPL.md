# Execution Contract Gap — 工程实现文档

Version: `v0.4.3`
Date: `2026-03-17`
Status: `Open`
Owner: `Matrix post-v1`
Depends on: `EXECUTION-CONTRACT-GAP.md`
Retro: `../../retro/001-incomplete-requirement-scoping.md`

---

## 0. 实现范围

四个交付件：

| 交付件 | 改动面 | 目标 | 状态 |
|--------|--------|------|------|
| **A: Contract 嵌入 skill 定义** | service + store + pgstore | agent 拿到 contract 就能执行 | **已完成 (PR#6)** |
| **B: Closure validation gate** | publish + evolve service | 闭包不完整的 release 不进 staged | **已完成 (PR#6)** |
| **C: Evolve 路径对齐** | evolve service + pgstore | activationCheck 验证 expression 可执行性 | **已完成 (PR#6)** |
| **D: CreateTask + AcceptTask 端点** | admin service + store + HTTP | 管理员可创建任务、agent 可获取合法 task_id | **待实现** |

## 1. 交付件 A: Contract 嵌入 skill 定义

### 1.1 新增 SkillInfo DTO

文件：`internal/service/plugin.go`

现有 DTO 模式：`NodeInfo`、`CellInfo`、`ArtifactInfo` 均定义在 plugin.go 中作为 service 层 DTO。新增 `SkillInfo` 遵循同一模式。

```go
// 在 CellInfo 下方添加（约 L150）

type SkillInfo struct {
	SkillSpecID string          `json:"skill_spec_id"`
	Name        string          `json:"name"`
	Version     int             `json:"version"`
	Skeleton    json.RawMessage `json:"skeleton"`
	Expression  json.RawMessage `json:"expression"`
	Constraints json.RawMessage `json:"constraints"`
}
```

### 1.2 扩展 PluginStore 接口

文件：`internal/service/plugin.go`

在 `PluginStore` 接口的 `// Lookups` 区块添加一个方法：

```go
// 在 GetCellSpec 下方（L62 后）
GetSkillSpec(ctx context.Context, skillSpecID string) (*SkillInfo, error)
```

### 1.3 实现 pgstore adapter

文件：`internal/store/postgres/plugin_store.go`

sqlc 已生成 `GetSkillSpec` 查询方法（`definitions.sql.go:471`），直接包装：

```go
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
```

### 1.4 扩展 TaskContract 结构

文件：`internal/service/plugin.go`

```go
// TaskContractSkill 是嵌入 contract 的 skill 可执行定义。
type TaskContractSkill struct {
	SkillID     string          `json:"skill_id"`
	Name        string          `json:"name"`
	Version     int             `json:"version"`
	Skeleton    json.RawMessage `json:"skeleton"`
	Expression  json.RawMessage `json:"expression"`
	Constraints json.RawMessage `json:"constraints"`
}
```

在 `TaskContractCell` 中新增 `Skills` 字段：

```go
type TaskContractCell struct {
	CellID         string              `json:"cell_id"`
	Goal           string              `json:"goal"`
	InputSchema    json.RawMessage     `json:"input_schema"`
	OutputSchema   json.RawMessage     `json:"output_schema"`
	SkillRefs      []string            `json:"skill_refs"`
	Skills         []TaskContractSkill `json:"skills"`                // ← 新增
	Plan           json.RawMessage     `json:"plan"`
	RetryPolicy    json.RawMessage     `json:"retry_policy"`
	ExitConditions json.RawMessage     `json:"exit_conditions"`
	QualityChecks  json.RawMessage     `json:"quality_checks,omitempty"`
}
```

顺序语义：`Skills[]` 顺序与 `SkillRefs` 一致，即 skill 执行顺序。

### 1.5 修改 buildContract()

文件：`internal/service/plugin.go`，`buildContract()` 方法（L1367）

在加载 cell spec 之后、构造返回值之前，插入 skill 加载逻辑：

```go
// 在 L1397（maxRetries 之后）插入：

// Load skill definitions for the cell.
var skills []TaskContractSkill
for _, skillID := range cell.SkillRefs {
	sk, err := s.store.GetSkillSpec(ctx, skillID)
	if err != nil {
		return nil, fmt.Errorf("get skill %s (from cell %s): %w", skillID, cell.CellSpecID, err)
	}
	skills = append(skills, TaskContractSkill{
		SkillID:     sk.SkillSpecID,
		Name:        sk.Name,
		Version:     sk.Version,
		Skeleton:    sk.Skeleton,
		Expression:  sk.Expression,
		Constraints: sk.Constraints,
	})
}
```

在返回的 `TaskContract` 结构中，`Cell` 部分加入 `Skills: skills`：

```go
Cell: TaskContractCell{
	// ... existing fields ...
	Skills:         skills,        // ← 新增
},
```

### 1.6 更新 mock / test

涉及的 mock 和测试文件：

| 文件 | 改动 |
|------|------|
| `internal/service/deploy_test.go` | mock 的 PluginStore（如有）需实现 `GetSkillSpec` |
| `internal/api/http/routes_test.go` | plugin handler 测试的 mock 需实现 `GetSkillSpec` |
| `tests/integration_test.go` | 集成测试验证 contract.cell.skills 非空 |

mock 实现模板：

```go
func (m *mockPluginStore) GetSkillSpec(ctx context.Context, id string) (*service.SkillInfo, error) {
	sk, ok := m.skills[id]
	if !ok {
		return nil, service.ErrNotFound
	}
	return sk, nil
}
```

### 1.7 变更清单

| 文件 | 操作 | 行数估算 |
|------|------|---------|
| `internal/service/plugin.go` | 新增 SkillInfo, TaskContractSkill；扩展 PluginStore, TaskContractCell, buildContract | ~40 行 |
| `internal/store/postgres/plugin_store.go` | 新增 GetSkillSpec adapter | ~15 行 |
| `internal/service/deploy_test.go` | mock 补 GetSkillSpec | ~10 行 |
| `internal/api/http/routes_test.go` | mock 补 GetSkillSpec | ~10 行 |
| `tests/integration_test.go` | 新增 contract.skills 断言 | ~20 行 |

**总计约 95 行新增代码。**

---

## 2. 交付件 B: Closure Validation Gate

### 2.1 位置

在 `StagedPublish()` 中，资产注册完成（L186）之后、标记 `staged`（L192）之前插入。

当前流程：
```
资产注册 → 全部成功 → status = "staged"
```

新流程：
```
资产注册 → 全部成功 → closure validation → 通过 → status = "staged"
                                          → 失败 → status = "failed"
```

### 2.2 Closure validation 函数

文件：`internal/service/publish.go`

```go
// ClosureGap 描述一个闭包缺失。
type ClosureGap struct {
	WorkflowID string `json:"workflow_id"`
	StepPos    int    `json:"step_position"`
	NodeID     string `json:"node_id"`
	Missing    string `json:"missing"` // "node", "cell:{cell_id}", "skill:{skill_id}", "skill_expression:{skill_id}"
}

// validateClosure 检查 release 涉及的 workflow 的 node→cell→skill 引用链完整性。
func (s *PublishService) validateClosure(ctx context.Context, bundleDir string, manifest *bundleManifest) ([]ClosureGap, error) {
	var gaps []ClosureGap

	for _, wfPath := range manifest.Assets.Workflows {
		wf, err := loadYAML(filepath.Join(bundleDir, wfPath))
		if err != nil {
			return nil, fmt.Errorf("load workflow %s: %w", wfPath, err)
		}

		steps := parseWorkflowSteps(wf)
		wfID, _ := wf["workflow_template_id"].(string)

		for _, step := range steps {
			// Check node exists
			node, err := s.store.GetNodeTemplate(ctx, step.NodeTemplateID)
			if err != nil {
				gaps = append(gaps, ClosureGap{
					WorkflowID: wfID, StepPos: step.Position,
					NodeID: step.NodeTemplateID, Missing: "node",
				})
				continue
			}

			// Check cell exists
			cell, err := s.store.GetCellSpec(ctx, node.MainCellID)
			if err != nil {
				gaps = append(gaps, ClosureGap{
					WorkflowID: wfID, StepPos: step.Position,
					NodeID: step.NodeTemplateID, Missing: fmt.Sprintf("cell:%s", node.MainCellID),
				})
				continue
			}

			// Check each skill exists with expression
			for _, skillID := range cell.SkillRefs {
				sk, err := s.store.GetSkillSpec(ctx, skillID)
				if err != nil {
					gaps = append(gaps, ClosureGap{
						WorkflowID: wfID, StepPos: step.Position,
						NodeID: step.NodeTemplateID, Missing: fmt.Sprintf("skill:%s", skillID),
					})
					continue
				}
				if len(sk.Expression) == 0 || string(sk.Expression) == "null" {
					gaps = append(gaps, ClosureGap{
						WorkflowID: wfID, StepPos: step.Position,
						NodeID: step.NodeTemplateID, Missing: fmt.Sprintf("skill_expression:%s", skillID),
					})
				}
			}
		}
	}

	return gaps, nil
}
```

### 2.3 PublishStore 接口扩展

`validateClosure` 需要调用 `GetNodeTemplate`、`GetCellSpec`、`GetSkillSpec`。当前 `PublishStore` 接口没有这些方法。

两种选择：

**选项 1（推荐）**：`PublishService` 新增一个 `lookupStore` 依赖，复用 `PluginStore` 的只读查询子集。

```go
// PublishLookup 是 publish 阶段闭包检查需要的只读查询。
type PublishLookup interface {
	GetNodeTemplate(ctx context.Context, id string) (*NodeInfo, error)
	GetCellSpec(ctx context.Context, id string) (*CellInfo, error)
	GetSkillSpec(ctx context.Context, id string) (*SkillInfo, error)
}
```

pgstore 的 `PluginStore` 已实现这三个方法，直接传入即可：

```go
type PublishService struct {
	store  PublishStore
	lookup PublishLookup   // ← 新增
	admin  PublishAdmin
}
```

**选项 2**：在 `PublishStore` 接口中直接添加三个方法。侵入性更大。

### 2.4 插入 StagedPublish 流程

文件：`internal/service/publish.go`，`StagedPublish()` 方法（L188-194）

将：
```go
status := "staged"
if failed {
    status = "failed"
}
```

改为：
```go
status := "staged"
if failed {
    status = "failed"
}

// Closure validation: verify node→cell→skill chain is complete.
if status == "staged" {
    gaps, err := s.validateClosure(ctx, req.BundleDir, manifest)
    if err != nil {
        status = "failed"
        failReason = fmt.Sprintf("closure validation error: %v", err)
    } else if len(gaps) > 0 {
        status = "failed"
        gapJSON, _ := json.Marshal(gaps)
        failReason = fmt.Sprintf("closure validation failed: %s", gapJSON)
    }
}
```

### 2.5 变更清单

| 文件 | 操作 | 行数估算 |
|------|------|---------|
| `internal/service/publish.go` | 新增 ClosureGap, validateClosure, PublishLookup；修改 StagedPublish, PublishService | ~70 行 |
| `internal/service/publish_test.go` | 新增 closure validation 测试用例 | ~40 行 |
| `cmd/matrix-api/main.go` | PublishService 构造注入 lookup 依赖 | ~3 行 |

**总计约 113 行新增代码。**

---

## 3. 交付件 D: CreateTask + AcceptTask 端点

### 3.1 新增 AdminStore 接口方法

文件：`internal/service/admin.go`

```go
// 在 AdminStore 接口中添加：
CreateTask(ctx context.Context, req CreateTaskReq) (*CreateTaskResp, error)
AcceptTask(ctx context.Context, taskID, roomDefinitionID string) error
GetRoomDefinition(ctx context.Context, roomDefID string) (*RoomDefInfo, error) // 如果不存在则复用已有
```

### 3.2 新增请求/响应 DTO

文件：`internal/service/admin.go`

```go
type CreateTaskReq struct {
    TaskID           string          `json:"task_id"`
    TaskType         string          `json:"task_type"`
    RequesterID      string          `json:"requester_id"`
    IdempotencyKey   string          `json:"idempotency_key"`
    IntentHint       string          `json:"intent_hint,omitempty"`
    InputPayload     json.RawMessage `json:"input_payload"`
    RequestedRoomKey string          `json:"requested_room_key,omitempty"`
}

type CreateTaskResp struct {
    TaskID string `json:"task_id"`
    Status string `json:"status"`
}

type AcceptTaskReq struct {
    TaskID           string `json:"task_id"`
    RoomDefinitionID string `json:"room_definition_id"`
}

type AcceptTaskResp struct {
    TaskID string `json:"task_id"`
    Status string `json:"status"`
}
```

### 3.3 AdminService 方法

文件：`internal/service/admin.go`

**CreateTask**:
1. 校验必填：task_id, task_type, requester_id, idempotency_key, input_payload
2. 幂等检查
3. 调 `store.CreateTask`，初始状态 `created`
4. 返回 task_id + "created"

**AcceptTask**:
1. 加载 task，校验 `status == "created"`
2. 加载 room definition，校验 `task.task_type ∈ room.accepted_task_types`（T1 guard）
3. 状态转移：`created → accepted`
4. 设置 `matched_room_definition_id`
5. 返回 task_id + "accepted"

### 3.4 pgstore adapter

文件：`internal/store/postgres/admin_store.go`

`CreateTask`: 包装 sqlc `CreateTask` 查询。
`AcceptTask`: 事务中执行 `UpdateTaskStatus` + 设置 `matched_room_definition_id`。

### 3.5 HTTP 端点

文件：`internal/api/http/admin.go`

```go
mux.HandleFunc("POST /api/admin/create-task", h.createTask)
mux.HandleFunc("POST /api/admin/accept-task", h.acceptTask)
```

### 3.6 变更清单

| 文件 | 操作 | 行数估算 |
|------|------|---------|
| `internal/service/admin.go` | 新增 DTO + CreateTask + AcceptTask 方法 | ~60 行 |
| `internal/store/postgres/admin_store.go` | 新增 CreateTask + AcceptTask adapter | ~40 行 |
| `internal/api/http/admin.go` | 新增 createTask + acceptTask handler | ~30 行 |
| `internal/service/admin_test.go` | 新增测试 | ~50 行 |
| `internal/api/http/routes_test.go` | 新增路由测试 | ~10 行 |

**交付件 D 总计约 190 行新增代码。**

---

## 4. 执行顺序

```
Step 1: 交付件 A（contract 嵌入 skill）           ✅ 已完成 PR#6
Step 2: 交付件 B（closure validation）             ✅ 已完成 PR#6
Step 3: 交付件 C（evolve 路径对齐）                ✅ 已完成 PR#6

Step 4: 交付件 D（create-task + accept-task）      ⬜ 待实现
  4a. 新增 DTO (CreateTaskReq/Resp, AcceptTaskReq/Resp)
  4b. AdminService.CreateTask + AcceptTask 方法
  4c. pgstore adapter
  4d. HTTP handler + 路由注册
  4e. 单元测试 + 路由测试
  → 验证：create-task → accept-task → enter-room 全链路

Step 5: 端到端集成验证
  → 验证：create-task → accept-task → request-plugin → enter-room
    → contract 含 skills → submit-artifact → finish-node → complete
```

## 5. 验证矩阵

| 用例 | 交付件 | 测试类型 | 断言 | 状态 |
|------|--------|---------|------|------|
| contract.cell.skills 非空 | A | 单元测试 | len(skills) == len(skill_refs) | ✅ |
| skills[i].expression 含 type | A | 单元测试 | expression.type 非空 | ✅ |
| skill 缺失时 buildContract 报错 | A | 单元测试 | error 含 "get skill" | ✅ |
| closure 完整时正常 staged | B | 单元测试 | release.status == "staged" | ✅ |
| skill 缺失时 release 标记 failed | B | 单元测试 | release.status == "failed" | ✅ |
| expression 为 null 时 failed | B | 单元测试 | release.status == "failed" | ✅ |
| expression 为 {} 时 failed | B | 单元测试 | release.status == "failed" | ✅ |
| evolve activationCheck 验证 expression | C | 编译通过 | GetSkillSpec + isExecutableExpression | ✅ |
| create-task 返回 201 | D | 单元测试 | status == "created" | ⬜ |
| create-task 缺字段 → 422 | D | 单元测试 | validation error | ⬜ |
| create-task 幂等 | D | 单元测试 | 重复 key 返回相同结果 | ⬜ |
| accept-task 校验 task_type | D | 单元测试 | 不匹配 → 422 | ⬜ |
| accept-task 设置 matched_room | D | 单元测试 | room_definition_id 已设 | ⬜ |
| accept → enter-room 链路 | D | 集成测试 | enter-room 成功 | ⬜ |
| 端到端全链路 | A+B+C+D | 集成测试 | 从 create-task 到 finish-node | ⬜ |

## 6. 不涉及的文件

- `db/migrations/` — 不需要 schema 变更（tasks 表已存在）
- `build/seo_engine/` — bundle 资产不变
- `internal/engine/task.go` — 状态机已定义，不需修改
- `internal/service/plugin.go` — enter-room 已正确检查 accepted/assigned 状态
