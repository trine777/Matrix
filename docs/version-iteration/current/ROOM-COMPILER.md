# Room Compiler：skill → room 声明式编译器

Version: `v0.3`
Date: `2026-03-24`
Status: `Draft (Go 技术栈)`
Owner: `Matrix post-v1`

---

## 1. 背景

见 v0.2。核心问题不变：每 room 一个 Python 脚本、无 IR、if-else 验证、compile/validate/register 分离。

### 技术栈决策：Go

| 考虑 | Python | Go |
|------|--------|-----|
| 与 Matrix 核心共享类型 | 跨语言转换 | **直接复用 `service.RegisterSkillReq` 等** |
| 未来集成为 API | 额外部署 | **嵌入 `POST /api/admin/compile-room`** |
| IR 不可变性 | dataclass(frozen) 运行时检查 | **struct 编译期检查** |
| 部署依赖 | 需要 Python + PyYAML | **零依赖（单 binary）** |
| YAML 处理 | PyYAML | `gopkg.in/yaml.v3`（项目已有） |

---

## 2. 五阶段管线

```
Parse → Validate → Resolve/Bind → Freeze/Emit → Register
  ↑                                                    ↑
  YAML manifest                                  service 层直接调用
```

### Stage 1: Parse — YAML → IR struct

读取 manifest + skill YAML，构建 Go struct 对象图。

**Room manifest 格式**（不变）：

```yaml
# manifests/seo-engine.yaml
compiler_version: "0.1"

room:
  id: room-seo-engine-v1
  room_key: seo_engine
  task_types: [seo_content]
  seat_policy:
    ttl: 300
    grace_period: 30
  instance_policy:
    max_blocked_duration: 300

skill_source: /Users/trine/风隐元枢/灵钉冶坊/成品库/seo_engine

workflows:
  - id: wf-seo-article-v1
    path_id: wf-seo-article-v1
    nodes:
      - id: node-keyword-research
        cell_id: cell-seo-keyword-researcher
        skill_family: seo_keyword_researcher
        goal: trunk_organ
        output_fields: [keyword_clusters, intent_map, writer_ready_input]
      - id: node-article-write
        cell_id: cell-seo-article-writer
        skill_family: seo_article_writer
        goal: trunk_organ
        output_fields: [article_draft, final_output]
        gate_policy: true
      - id: node-content-optimize
        cell_id: cell-seo-content-optimizer
        skill_family: seo_production_line
        goal: extension
        output_fields: [optimized_output]
      - id: node-deliver
        cell_id: cell-seo-delivery
        skill_family: seo_production_line
        goal: delivery
        output_fields: [primary_output]
        is_final: true

agents:
  - agent_id: agent-seo-writer
    credential_hash: seo-writer-hash

reviewers:
  - reviewer_id: reviewer-default
```

**IR types**（Go struct）：

```go
// internal/compiler/ir.go

type Manifest struct {
    CompilerVersion string         `yaml:"compiler_version"`
    Room            RoomDecl       `yaml:"room"`
    SkillSource     string         `yaml:"skill_source"`
    Workflows       []WorkflowDecl `yaml:"workflows"`
    Agents          []AgentDecl    `yaml:"agents"`
    Reviewers       []ReviewerDecl `yaml:"reviewers"`
}

type RoomDecl struct {
    ID             string          `yaml:"id"`
    RoomKey        string          `yaml:"room_key"`
    TaskTypes      []string        `yaml:"task_types"`
    SeatPolicy     json.RawMessage `yaml:"seat_policy"`
    InstancePolicy json.RawMessage `yaml:"instance_policy"`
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
    GatePolicy   bool     `yaml:"gate_policy"`
    IsFinal      bool     `yaml:"is_final"`
}

type AgentDecl struct {
    AgentID        string `yaml:"agent_id"`
    CredentialHash string `yaml:"credential_hash"`
}

type ReviewerDecl struct {
    ReviewerID string `yaml:"reviewer_id"`
}

// --- Resolved IR (after Stage 3) ---

type ResolvedRoom struct {
    Manifest  Manifest
    Workflows []ResolvedWorkflow
    Skills    []ResolvedSkill
    Cells     []ResolvedCell
}

type ResolvedWorkflow struct {
    ID     string
    PathID string
    Nodes  []ResolvedNode
}

type ResolvedNode struct {
    ID           string
    Cell         ResolvedCell
    OutputFields []string
    IsFinal      bool
    GatePolicy   bool
    Position     int
}

type ResolvedCell struct {
    CellID        string
    Goal          string
    SkillRefs     []string
    Skills        []ResolvedSkill
    QualityChecks []map[string]interface{}
}

type ResolvedSkill struct {
    SkillSpecID string
    SkillKey    string
    Version     int
    Name        string
    Skeleton    map[string]interface{}
    Expression  map[string]interface{}
    Constraints map[string]interface{}
}
```

**两层 IR**：
- `Manifest` / `*Decl`：Stage 1 产出，直接从 YAML 反序列化，未经校验
- `Resolved*`：Stage 3 产出，skill 已解析、cell 已生成、依赖已绑定

### Stage 2: Validate — 规则表

```go
// internal/compiler/validator.go

type Rule struct {
    Name  string
    Level string // "error" | "warning"
    Check func(m *Manifest, skillSource string) error
}

var Rules = []Rule{
    {"skill_family_exists", "error", checkSkillFamilyExists},
    {"skill_yaml_parseable", "error", checkSkillYAMLParseable},
    {"output_fields_nonempty", "error", checkOutputFieldsNonempty},
    {"node_id_unique", "error", checkNodeIDUnique},
    {"workflow_id_unique", "error", checkWorkflowIDUnique},
    {"node_output_covers_downstream", "error", checkNodeOutputCoversDownstream},
    {"gate_policy_node_configured", "warning", checkGatePolicyNode},
    {"agent_has_credential", "warning", checkAgentCredential},
    {"no_circular_dependency", "error", checkNoCycles},
}

func Validate(m *Manifest, skillSource string) []ValidationResult {
    var results []ValidationResult
    for _, rule := range Rules {
        err := rule.Check(m, skillSource)
        results = append(results, ValidationResult{
            Rule:   rule.Name,
            Level:  rule.Level,
            Passed: err == nil,
            Detail: errorString(err),
        })
    }
    return results
}
```

error 级别规则任何一个失败 → 返回错误，不进入 Stage 3。

### Stage 3: Resolve/Bind

```go
// internal/compiler/resolver.go

func Resolve(m *Manifest, skillSource string) (*ResolvedRoom, error) {
    // 1. 读 skill YAML → ResolvedSkill
    // 2. 构建 ResolvedCell（skill_refs + skills + quality_checks）
    // 3. 绑定 ResolvedNode（cell + position + output_fields）
    // 4. 组装 ResolvedWorkflow
    // 5. 返回 ResolvedRoom
}
```

逻辑与现有 `compile_seo_engine.py` 的 `compile_skills_for_family()` / `build_cell()` / `build_node()` 对齐。

### Stage 4: Freeze/Emit — 输出 build/ bundle

```go
// internal/compiler/emitter.go

func Emit(room *ResolvedRoom, outDir string) error {
    // 输出结构与现有 build/ 兼容：
    //   {outDir}/manifest.yaml
    //   {outDir}/skills/*.yaml
    //   {outDir}/cells/*.yaml
    //   {outDir}/nodes/*.yaml
    //   {outDir}/workflows/*.yaml
    //   {outDir}/room/*.yaml
    //   {outDir}/validation/bundle-validation.yaml
}
```

### Stage 5: Register — 直接调 service 层

**CLI 模式**：POST 到 Matrix API（与现有 register 脚本兼容）。
**嵌入模式**：直接调用 `service.AdminService` 的 `RegisterSkill/RegisterCell/...` 方法。

```go
// internal/compiler/registrar.go

// CLI: POST to Matrix API
func RegisterViaAPI(room *ResolvedRoom, baseURL string) error { ... }

// Embedded: direct service call (future: compile-room API endpoint)
func RegisterViaService(room *ResolvedRoom, svc *service.AdminService) error { ... }
```

注册顺序（FK 依赖）：skills → cells → nodes → workflows → room。

---

## 3. 实现结构

```
internal/compiler/
├── ir.go              # Manifest + Resolved* 类型定义
├── parser.go          # Stage 1: YAML → Manifest
├── validator.go       # Stage 2: 规则表校验
├── resolver.go        # Stage 3: skill 解析 + cell/node/workflow 绑定
├── emitter.go         # Stage 4: ResolvedRoom → build/ YAML
├── registrar.go       # Stage 5: → Matrix API 或 service 层
└── compiler_test.go   # 测试

cmd/compile-room/
└── main.go            # CLI 入口

manifests/
├── seo-engine.yaml
└── deliverable-package.yaml
```

### CLI

```bash
# 编译（输出到 build/）
go run cmd/compile-room/main.go manifests/seo-engine.yaml

# 编译 + 注册到远程 Matrix
go run cmd/compile-room/main.go manifests/seo-engine.yaml --register https://matrix-os.fly.dev

# 仅验证
go run cmd/compile-room/main.go manifests/seo-engine.yaml --validate-only

# 指定输出目录
go run cmd/compile-room/main.go manifests/seo-engine.yaml --out build/seo_engine_v2
```

### 未来：API 端点

```go
// Phase 2: POST /api/admin/compile-room
// 接收 manifest YAML body → parse → validate → resolve → register → 返回结果
```

---

## 4. 迁移计划

| Phase | 内容 | 验证 |
|-------|------|------|
| 1 | `ir.go` + `parser.go` + `validator.go` | manifest 解析 + 规则全通过 |
| 2 | `resolver.go` + `emitter.go` | 输出与现有 `build/seo_engine/` diff ≈ 0 |
| 3 | `registrar.go` + `cmd/compile-room/main.go` | CLI 编译+注册成功 |
| 4 | 写 `deliverable-package.yaml` manifest | 第二个 room 验证通用性 |
| 5 | 标记旧 Python 脚本 deprecated | 新 room 只用 Go 编译器 |
| 6 | `POST /api/admin/compile-room` API 端点 | Minecraft 模式入口 |

### 不做的事

- 不发明新语法（YAML manifest）
- 不改 Matrix API 现有端点
- 不改 DB schema
- 不做 CUE 集成（后续考虑）
- 不做 LSP/IDE 插件（后续考虑）

---

## 5. 与 Minecraft 模式的关系

```
Phase 1-3：开发者用 CLI 编译 manifest → build/ → register
Phase 6：  用户通过 API 提交 manifest → 编译器内嵌在 Matrix 中 → 直接注册
未来：     用户通过 UI 拖拽组装 → 前端生成 manifest → API compile
```

---

## 6. 测试计划

| # | 用例 | 阶段 |
|---|------|------|
| 1 | SEO manifest → Manifest struct 完整 | Stage 1 |
| 2 | skill_family 不存在 → error | Stage 2 |
| 3 | output_fields 为空 → error | Stage 2 |
| 4 | 重复 node_id → error | Stage 2 |
| 5 | skill YAML 格式错误 → error | Stage 2 |
| 6 | node 输出不覆盖下游 → error | Stage 2 |
| 7 | SEO room 编译输出 ≈ 现有 build/ | Stage 4 |
| 8 | deliverable room 编译输出 ≈ 现有 build/ | Stage 4 |
| 9 | --register 成功注册到 Matrix | Stage 5 |
| 10 | --validate-only 不输出文件 | 全流程 |
