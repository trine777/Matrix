# Room Compiler：skill → room 声明式编译器

Version: `v0.4`
Date: `2026-03-24`
Status: `Draft (补厚版 — 鲁棒性 + 边界 + 错误处理)`
Owner: `Matrix post-v1`

---

## 1. 背景

见 v0.2/v0.3。核心问题不变。技术栈：Go。

---

## 2. 五阶段管线

```
Parse → Validate → Resolve/Bind → Freeze/Emit → Register
```

每个阶段有明确的输入类型、输出类型、错误模型和不变量。阶段间不跳跃——Stage 3 永远不消费未经 Stage 2 校验的数据。

---

### Stage 1: Parse — YAML → Manifest IR

**输入**：manifest YAML 文件路径
**输出**：`Manifest` struct（未校验的声明）
**错误模型**：只报 parse 错误，不做业务校验

```go
// internal/compiler/ir.go

// Manifest 是 parse 阶段的产物。直接从 YAML 反序列化。
// 此结构只保证语法正确，不保证语义正确。
type Manifest struct {
    CompilerVersion string         `yaml:"compiler_version"`
    Room            RoomDecl       `yaml:"room"`
    SkillSource     string         `yaml:"skill_source"`
    Workflows       []WorkflowDecl `yaml:"workflows"`
    Agents          []AgentDecl    `yaml:"agents"`
    Reviewers       []ReviewerDecl `yaml:"reviewers,omitempty"`
}

type RoomDecl struct {
    ID             string            `yaml:"id"`
    RoomKey        string            `yaml:"room_key"`
    TaskTypes      []string          `yaml:"task_types"`
    SeatPolicy     map[string]int    `yaml:"seat_policy,omitempty"`
    InstancePolicy map[string]int    `yaml:"instance_policy,omitempty"`
}

type WorkflowDecl struct {
    ID     string     `yaml:"id"`
    PathID string     `yaml:"path_id"`
    Nodes  []NodeDecl `yaml:"nodes"`
}

type NodeDecl struct {
    ID           string   `yaml:"id"`
    CellID       string   `yaml:"cell_id"`
    SkillFamily  string   `yaml:"skill_family"`
    Goal         string   `yaml:"goal"`
    OutputFields []string `yaml:"output_fields"`
    GatePolicy   bool     `yaml:"gate_policy,omitempty"`
    IsFinal      bool     `yaml:"is_final,omitempty"`
}

type AgentDecl struct {
    AgentID        string `yaml:"agent_id"`
    CredentialHash string `yaml:"credential_hash"`
}

type ReviewerDecl struct {
    ReviewerID string `yaml:"reviewer_id"`
}
```

**Parse 阶段的错误**：

| 错误 | 原因 | 处理 |
|------|------|------|
| `ErrFileNotFound` | manifest 路径不存在 | 上抛，终止 |
| `ErrYAMLSyntax` | YAML 格式错误（缩进/编码） | 上抛，报行号 |
| `ErrMissingRequiredField` | `room.id` 或 `room.room_key` 为空 | 上抛 |
| `ErrUnsupportedCompilerVersion` | manifest 声明的 compiler_version > 当前版本 | 上抛，防止旧编译器处理新格式 |

**compiler_version 兼容性规则**（参考 [Airbyte manifest 版本验证](https://github.com/airbytehq/airbyte/issues/45398)）：
- manifest `compiler_version` 的 major 版本必须 ≤ 编译器 major 版本
- major 不匹配 → `ErrUnsupportedCompilerVersion`
- minor 不匹配 → warning（manifest 可能用了新功能但不阻断）

**不变量**：Parse 完成后 `Manifest` struct 非 nil，所有 string 字段已 trim。

---

### Stage 2: Validate — 约束检查

**输入**：`*Manifest` + `skillSource` 路径
**输出**：`[]ValidationResult`
**错误模型**：收集所有错误，一次性报告。不 fail-fast（用户需要看到全部问题）。但任何 error 级别结果 → 编译终止。

```go
// internal/compiler/validator.go

type ValidationResult struct {
    Rule    string `json:"rule"`
    Level   string `json:"level"`    // "error" | "warning"
    Passed  bool   `json:"passed"`
    Detail  string `json:"detail"`   // 人类可读的错误描述
    Path    string `json:"path"`     // 定位：如 "workflows[0].nodes[1].skill_family"
}

type Rule struct {
    Name  string
    Level string
    Check func(m *Manifest, skillSource string) *ValidationResult
}
```

**完整规则表**（9 类 + 边界扩展）：

| # | 规则名 | 级别 | 检查内容 | 边界 case |
|---|--------|------|---------|-----------|
| 1 | `room_id_format` | error | `room.id` 非空，匹配 `^[a-z0-9-]+$` | 中文/特殊字符 → reject |
| 2 | `room_key_format` | error | `room.room_key` 非空，匹配 `^[a-z_]+$` | 含 `-` → reject（key 只用下划线）|
| 3 | `task_types_nonempty` | error | `room.task_types` 至少一个 | 空数组 → reject |
| 4 | `skill_family_exists` | error | 每个 node 的 `skill_family` 在 `skillSource/` 下有对应目录 | 路径有空格/Unicode → normalize |
| 5 | `skill_yaml_parseable` | error | family 目录下 `versions/*.yaml` 可解析 | 0 个 yaml 文件 → reject |
| 6 | `output_fields_nonempty` | error | 每个 node 至少声明一个 output field | 空数组 → reject |
| 7 | `node_id_unique` | error | 同一 workflow 内 node_id 不重复 | 跨 workflow 可重复 |
| 8 | `workflow_id_unique` | error | 同一 room 内 workflow_id 不重复 | |
| 9 | `no_circular_dependency` | error | 拓扑排序无环（参考 [Kahn's algorithm](https://pkg.go.dev/github.com/gammazero/toposort)）| 当前都是线性链，但 DAG 支持提前准备 |
| 10 | `is_final_exists` | error | 每个 workflow 至少有一个 `is_final: true` node | 没有 → reject |
| 11 | `is_final_is_last` | error | `is_final` node 必须在 nodes 数组最后一位 | 中间的 node 标记 is_final → reject |
| 12 | `gate_policy_on_nonfinal` | warning | `gate_policy: true` 不应标在 `is_final` node 上 | final node 有 gate → warn |
| 13 | `agent_has_credential` | warning | 每个 agent 声明了非空 credential_hash | 空 → warn |
| 14 | `seat_policy_ttl_range` | warning | seat_policy.ttl 在 60-3600 秒之间 | < 60 → warn（太短）> 3600 → warn（太长）|
| 15 | `cell_id_matches_convention` | warning | cell_id 以 `cell-` 开头 | 不匹配 → warn |

**错误报告格式**（参考 [CUE error 函数](https://cuelang.org/docs/howto/use-the-built-in-function-error/)的思路：带路径定位）：

```
[ERROR] skill_family_exists: family "seo_keyword_researcher" not found at skillSource
  → path: workflows[0].nodes[0].skill_family
  → expected: directory exists at /Users/trine/.../seo_keyword_researcher/

[WARNING] seat_policy_ttl_range: ttl=30 is below minimum 60
  → path: room.seat_policy.ttl
  → suggestion: increase to at least 60 seconds
```

---

### Stage 3: Resolve/Bind — 依赖解析 + 绑定

**输入**：校验通过的 `*Manifest` + `skillSource` 路径
**输出**：`*ResolvedRoom`（不可变，所有引用已解析）
**错误模型**：上抛，不降级

```go
// internal/compiler/resolved.go

type ResolvedRoom struct {
    Manifest   Manifest
    Workflows  []ResolvedWorkflow
    Skills     []ResolvedSkill
    Cells      []ResolvedCell
    Nodes      []ResolvedNode
    BuildID    string    // 编译唯一标识
    CompiledAt time.Time
}

type ResolvedSkill struct {
    SkillSpecID string
    SkillKey    string
    Version     int
    Name        string
    Skeleton    map[string]interface{} // input/output/atom
    Expression  map[string]interface{} // prompt/implementation
    Constraints map[string]interface{}
    SourceFile  string // 来源文件路径（审计用）
}

type ResolvedCell struct {
    CellID        string
    Goal          string
    SkillRefs     []string
    Skills        []ResolvedSkill
    RetryPolicy   map[string]interface{}
    ExitConditions map[string]interface{}
    QualityChecks []map[string]interface{}
    Plan          map[string]interface{} // family plan metadata
}

type ResolvedNode struct {
    NodeID       string
    NodeType     string // "production" | "validation"
    CellID       string
    Cell         ResolvedCell
    OutputFields []string
    IsFinal      bool
    GatePolicy   bool
    Position     int  // 在 workflow 中的位置（0-indexed）
}

type ResolvedWorkflow struct {
    WorkflowID string
    PathID     string
    Nodes      []ResolvedNode
    NodeCount  int
}
```

**解析步骤**：

1. **Skill 解析**
   - 读 `{skillSource}/{family}/family_map.yaml` 获取 member_nails 列表
   - 读 `{skillSource}/{family}/versions/{nail_id}.{version}.yaml`
   - 版本选取：`primary_version` from family_map → 如果不存在，取 `versions/` 下最新
   - 构建 `ResolvedSkill`（含 `SourceFile` 追溯来源）

2. **Cell 生成**
   - 从 skill 列表构建 `skill_refs` 和 `skills` 数组
   - 检测 `quality_check.py` 是否存在 → 加入 `QualityChecks`
   - 从 `family_map.yaml` 读 `plan` 元数据（role, compile_mode 等）
   - 设置 `RetryPolicy`（默认 max_retries: 3）和 `ExitConditions`（默认 artifact_emitted）

3. **Node 绑定**
   - NodeType：`is_final=true` → "validation"，否则 "production"
   - Position：按声明顺序从 0 开始
   - `OutputFields` → `output_required_fields` in node constraints

4. **Workflow 组装**
   - Nodes 按 position 排序
   - 设置 `NodeCount`

5. **Room 组装**
   - 合并所有 workflows
   - 生成 `BuildID`（`compile-{timestamp}-{hash}`）
   - 记录 `CompiledAt`

**边界 case 和错误处理**：

| 场景 | 处理 |
|------|------|
| family_map.yaml 不存在 | error 上抛 "family {name} has no family_map.yaml" |
| versions/ 目录为空 | error 上抛 "family {name} has no skill versions" |
| skill YAML 中 `nail` 字段缺失 | error 上抛，报文件路径 |
| skill 的 signature.input/output 缺失 | 默认 `{"type":"object"}`，warn |
| quality_check.py 不存在 | 正常，`QualityChecks` 为空 |
| 同一 family 被多个 node 引用 | 正常，skill 只解析一次，cell 各自独立 |

---

### Stage 4: Freeze/Emit — 输出 build/ bundle

**输入**：`*ResolvedRoom`
**输出**：`build/{room_key}/` 目录
**错误模型**：IO 错误上抛

```
build/{room_key}/
├── manifest.yaml
├── room/{room_id}.yaml
├── skills/{family}.{skill_id}.yaml
├── cells/{cell_id}.yaml
├── nodes/{node_id}.yaml
├── workflows/{workflow_id}.yaml
└── validation/
    └── bundle-validation.yaml    # Stage 2 结果快照
```

**输出格式约束**：
- 每个 YAML 文件开头加注释标记来源和编译时间
- `manifest.yaml` 包含 `provenance`（compiler_version、build_id、compiled_at、source_manifest）
- YAML 使用 `gopkg.in/yaml.v3` 输出，`flow` style 对小结构，`block` style 对大结构
- 文件名全小写，dot 分隔（skill）或 dash 分隔（其他）

**与现有 bundle 的兼容性**：
- 输出结构与 `build/seo_engine/` 一致
- 可用 `scripts/validate_room_bundle.py` 验证（直到该脚本被吸收进 Stage 2）
- Phase 2 验收标准：`diff -r build/seo_engine/ build/seo_engine_compiled/` 差异仅限注释和字段顺序

**幂等性**：同一 manifest + 同一 skill source → 输出字节级一致（除 compiled_at 时间戳）。

---

### Stage 5: Register — 推送到 Matrix

**两种模式**：

| 模式 | 适用场景 | 实现 |
|------|---------|------|
| **CLI/API** | 开发者手动注册 | POST 到 Matrix REST API |
| **Embedded** | 未来 API 端点 | 直接调用 `service.AdminService` |

**注册顺序**（FK 依赖链，参考 [Workflow Core DefinitionLoader](https://github.com/danielgerlag/workflow-core) 的加载顺序）：

```
skills → cells → nodes → workflows → room
```

**幂等性**：
- Matrix API 的 `register-*` 端点已有幂等处理（同 ID 重复注册返回已存在）
- 注册失败不回滚（部分注册是安全的——后续可重新运行）

**错误处理**：

| 错误 | 处理 |
|------|------|
| Matrix API 不可达 | 上抛 "cannot connect to {url}" |
| 单个 asset 注册失败（409） | 跳过（已存在），继续下一个 |
| 单个 asset 注册失败（400/500） | 上抛，报 asset 类型和 ID |
| 全部注册成功 | 打印 summary（N skills, M cells, ...） |

---

## 3. 实现结构

```
internal/compiler/
├── ir.go              # Manifest 声明类型（Stage 1 产物）
├── resolved.go        # Resolved* 类型（Stage 3 产物）
├── parser.go          # Stage 1: YAML → Manifest
├── validator.go       # Stage 2: 规则表 + ValidationResult
├── resolver.go        # Stage 3: skill 解析 + cell/node 绑定
├── emitter.go         # Stage 4: ResolvedRoom → build/ YAML
├── registrar.go       # Stage 5: → Matrix API / service 层
├── compiler.go        # 顶层编排：parse → validate → resolve → emit → register
└── compiler_test.go   # 测试

cmd/compile-room/
└── main.go            # CLI 入口（flag 解析 + 调 compiler.Compile()）

manifests/
├── seo-engine.yaml
└── deliverable-package.yaml
```

**顶层 API**：

```go
// internal/compiler/compiler.go

type CompileOptions struct {
    ManifestPath string
    OutputDir    string   // 默认 build/{room_key}
    RegisterURL  string   // 空 = 不注册
    ValidateOnly bool
}

type CompileResult struct {
    Room        *ResolvedRoom
    Validation  []ValidationResult
    OutputDir   string
    Registered  bool
    Duration    time.Duration
}

func Compile(opts CompileOptions) (*CompileResult, error) {
    // 1. Parse
    manifest, err := Parse(opts.ManifestPath)
    if err != nil { return nil, fmt.Errorf("parse: %w", err) }

    // 2. Validate
    results := Validate(manifest, manifest.SkillSource)
    if hasErrors(results) {
        return &CompileResult{Validation: results}, fmt.Errorf("validation failed: %d errors", countErrors(results))
    }
    if opts.ValidateOnly { return &CompileResult{Validation: results}, nil }

    // 3. Resolve
    room, err := Resolve(manifest, manifest.SkillSource)
    if err != nil { return nil, fmt.Errorf("resolve: %w", err) }

    // 4. Emit
    if err := Emit(room, opts.OutputDir); err != nil {
        return nil, fmt.Errorf("emit: %w", err)
    }

    // 5. Register (optional)
    if opts.RegisterURL != "" {
        if err := RegisterViaAPI(room, opts.RegisterURL); err != nil {
            return nil, fmt.Errorf("register: %w", err)
        }
    }

    return &CompileResult{Room: room, Validation: results, OutputDir: opts.OutputDir, Registered: opts.RegisterURL != ""}, nil
}
```

---

## 4. CLI

```bash
# 编译
go run cmd/compile-room/main.go -manifest manifests/seo-engine.yaml

# 编译 + 注册
go run cmd/compile-room/main.go -manifest manifests/seo-engine.yaml -register https://matrix-os.fly.dev

# 仅验证
go run cmd/compile-room/main.go -manifest manifests/seo-engine.yaml -validate-only

# 指定输出
go run cmd/compile-room/main.go -manifest manifests/seo-engine.yaml -out build/seo_engine_v2

# 安静模式（只输出 JSON 结果）
go run cmd/compile-room/main.go -manifest manifests/seo-engine.yaml -json
```

---

## 5. 迁移计划

| Phase | 内容 | 验证 | 估时 |
|-------|------|------|------|
| 1 | `ir.go` + `resolved.go` + `parser.go` + `validator.go` | manifest 解析 + 15 条规则全通过 | 3h |
| 2 | `resolver.go` + `emitter.go` | 输出与 `build/seo_engine/` diff ≈ 0 | 4h |
| 3 | `registrar.go` + `compiler.go` + `cmd/compile-room/main.go` | CLI 全流程：编译+注册 | 2h |
| 4 | `compiler_test.go` | 10 个测试用例 | 2h |
| 5 | `manifests/seo-engine.yaml` + `manifests/deliverable-package.yaml` | 两个 room 验证通用性 | 1h |
| 6 | 标记旧脚本 deprecated | CI 切换到 Go 编译器 | 0.5h |

### 不做的事

- 不发明新语法（YAML manifest）
- 不改 Matrix API 现有端点
- 不改 DB schema
- 不做 CUE 集成（后续考虑 Stage 2 升级为 CUE 约束）
- 不做 API 端点 `POST /api/admin/compile-room`（Phase 7）
- 不做 LSP/IDE 插件

---

## 6. 测试计划

| # | 用例 | 阶段 | 边界 |
|---|------|------|------|
| 1 | SEO manifest → Manifest struct | S1 | 正常 |
| 2 | 不存在的 manifest 路径 → ErrFileNotFound | S1 | 边界 |
| 3 | 语法错误的 YAML → ErrYAMLSyntax | S1 | 边界 |
| 4 | compiler_version 不兼容 → error | S1 | 版本 |
| 5 | skill_family 不存在 → error | S2 | 正常 |
| 6 | output_fields 为空 → error | S2 | 边界 |
| 7 | 重复 node_id → error | S2 | 正常 |
| 8 | 无 is_final node → error | S2 | 边界 |
| 9 | is_final 不在最后 → error | S2 | 边界 |
| 10 | ttl=10 → warning | S2 | 边界 |
| 11 | SEO room resolve → skill 数量正确 | S3 | 正常 |
| 12 | family_map.yaml 缺失 → error | S3 | 边界 |
| 13 | versions/ 为空 → error | S3 | 边界 |
| 14 | SEO room emit → diff ≈ 0 vs existing build/ | S4 | 兼容性 |
| 15 | deliverable room emit → diff ≈ 0 | S4 | 通用性 |
| 16 | --register → API 调用成功 | S5 | 正常 |
| 17 | --validate-only → 不输出文件 | 全流程 | 标志 |
| 18 | 幂等：同一输入两次编译 → 输出一致 | 全流程 | 幂等 |

---

## 7. 与 Minecraft 模式的关系

```
Phase 1-6：CLI 编译器（开发者用）
Phase 7：  API 端点 POST /api/admin/compile-room（服务端嵌入）
Phase 8：  用户 UI 拖拽组装 → 前端生成 manifest → API compile
```

manifest 是蓝图。编译器是物理引擎。Stage 2 的规则表是"方块兼容性规则"——不兼容的方块搭不起来。

---

## 8. 参考项目

| 项目 | 借鉴点 | 在本编译器中的映射 |
|------|--------|-----------------|
| [CUE](https://cuelang.org/) | 约束声明式、error 函数带路径 | Stage 2 ValidationResult.Path |
| [Workflow Core](https://github.com/danielgerlag/workflow-core) | DefinitionLoader 模式 | Stage 1-3 整体管线 |
| [Serverless Workflow](https://github.com/serverlessworkflow/specification) | spec-first + 多语言 SDK | manifest 作为 spec，编译器作为 SDK |
| [Dagster](https://docs.dagster.io/) | Definitions lazy loading + factory | Stage 3 resolver（未来 factory 扩展） |
| [Airbyte](https://docs.airbyte.com/) | manifest 版本与 CDK 版本锁定 | compiler_version 兼容性检查 |
| [gammazero/toposort](https://pkg.go.dev/github.com/gammazero/toposort) | Go 拓扑排序 + 环检测 | Stage 2 no_circular_dependency |
