# Execution Contract Gap — 工程实现文档

Version: `v0.4.2`
Date: `2026-03-17`
Status: `Open`
Owner: `Matrix post-v1`
Depends on: `EXECUTION-CONTRACT-GAP.md`

---

## 0. 实现范围

两个交付件：

| 交付件 | 改动面 | 目标 |
|--------|--------|------|
| **A: Contract 嵌入 skill 定义** | service + store + pgstore | agent 拿到 contract 就能执行 |
| **B: Closure validation gate** | publish service | 闭包不完整的 release 不进 staged |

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

## 3. 执行顺序

```
Step 1: 交付件 A（contract 嵌入 skill）
  1a. 新增 SkillInfo + PluginStore.GetSkillSpec
  1b. 实现 pgstore adapter
  1c. 新增 TaskContractSkill + 扩展 TaskContractCell
  1d. 修改 buildContract()
  1e. 更新 mock + 补测试
  → 验证：单元测试 + 集成测试中 contract.cell.skills 非空

Step 2: 交付件 B（closure validation）
  2a. 新增 PublishLookup 接口
  2b. 实现 validateClosure()
  2c. 插入 StagedPublish 流程
  2d. 注入依赖到 main.go
  2e. 补测试
  → 验证：skill 缺失时 release 标记 failed

Step 3: 集成验证
  → 验证：deploy → enter-room → contract 含 skills → 各测试通过
```

Step 1 和 Step 2 无依赖（GetSkillSpec 是共用的，但 pgstore 层只写一次），可以串行快速推进。

## 4. 验证矩阵

| 用例 | 交付件 | 测试类型 | 断言 |
|------|--------|---------|------|
| contract.cell.skills 非空 | A | 单元测试 | len(skills) == len(skill_refs) |
| skills[i].expression 含 prompt | A | 单元测试 | expression.type 非空 |
| skill 缺失时 buildContract 报错 | A | 单元测试 | error 含 "get skill" |
| 集成：enter-room 返回含 skills 的 contract | A | 集成测试 | response.contract.cell.skills[0].skeleton 非空 |
| closure 完整时正常 staged | B | 单元测试 | release.status == "staged" |
| skill 缺失时 release 标记 failed | B | 单元测试 | release.status == "failed"，reason 含缺失资产 |
| expression 为空时 release 标记 failed | B | 单元测试 | release.status == "failed" |
| 集成：deploy → smoke → enter-room 全链路 | A+B | 集成测试 | smoke test 走完 4 node |

## 5. 不涉及的文件

- `db/migrations/` — 不需要 schema 变更（skill_specs 表已存在）
- `build/seo_engine/` — bundle 资产不变
- `internal/engine/` — gate 评估逻辑不变
- `internal/service/evolve.go` — evolve 流程不变（evolve 产出的 release 进入 publish 链路后自然经过 closure validation）
