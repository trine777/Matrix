# Execution Contract Gap: TaskContract 不足以让陌生 Agent 执行任务

Version: `v0.4.2`
Date: `2026-03-17`
Status: `Open`
Owner: `Matrix post-v1`

---

## 1. 问题定义

这是一个**系统设计缺陷**，不是测试缺口。

Matrix 的 agent-in-seat 执行链路代码已完整实现（`plugin.go`: enter-room → get-contract → submit-artifact → finish-node），但当前 `TaskContract` **不足以让一个不知道上下文、没有本地 skill 仓的 agent 执行任务**。

### 核心证据

`TaskContractCell` 当前结构（`plugin.go:396`）：

```go
type TaskContractCell struct {
    CellID         string          `json:"cell_id"`
    Goal           string          `json:"goal"`
    InputSchema    json.RawMessage `json:"input_schema"`
    OutputSchema   json.RawMessage `json:"output_schema"`
    SkillRefs      []string        `json:"skill_refs"`       // ← 只有 ID
    Plan           json.RawMessage `json:"plan"`
    RetryPolicy    json.RawMessage `json:"retry_policy"`
    ExitConditions json.RawMessage `json:"exit_conditions"`
    QualityChecks  json.RawMessage `json:"quality_checks,omitempty"`
}
```

Agent 收到的 contract 告诉它"用 `seo_article_writer.write_seo_body_v2`"，但不给：
- skill 的 `expression`（LLM prompt template、temperature、output_parser；或 python_func 的 module/function）
- skill 的 `skeleton.input/output`（每个 skill 的精确输入输出 schema）
- skill 的执行顺序（cell.plan 有 compile_mode 但无显式 step 序列）

**相当于给了工具清单但没给工具。**

## 2. 影响范围

| 场景 | 是否受影响 | 原因 |
|------|-----------|------|
| 任何 agent 通过 enter-room 执行任务 | 是 | contract 缺 skill 可执行内容 |
| v1 article_path（4 node） | 是 | 同上 |
| v2 article_path（5 node，via micro-release/evolve） | 是 | 同上 |
| smoke test 验证 release | 是 | smoke 调 enter-room → contract 不可执行 |

这不限于 v2 path，**所有 path 的 agent 执行都受影响**。

## 3. 修复方案

### 3.1 Contract 嵌入 skill 可执行定义

#### 实现前提

当前 `PluginStore` 接口（`plugin.go`）没有 skill 读取能力：

```
现有: GetWorkflowSteps / GetNodeTemplate / GetCellSpec / GetLatestArtifact / ...
缺失: GetSkillSpec(ctx, skillID) → SkillSpec
```

需要：
1. 扩展 `PluginStore` 接口，新增 `GetSkillSpec(ctx context.Context, skillSpecID string) (*SkillSpec, error)`
2. 扩展 Postgres adapter（`internal/store/postgres/`），实现对 `skill_specs` 表的查询
3. `SkillSpec` struct 需包含 `Skeleton`、`Expression`、`Constraints` 字段（均为 `json.RawMessage`）

这不是小改动——是 plugin contract 的显式接口扩展。

#### 方案

`buildContract()` 在加载 cell spec 后，遍历 `cell.SkillRefs`，逐个调用 `store.GetSkillSpec(ctx, skillID)` 拿到完整 skill 定义，嵌入 contract。

扩展 `TaskContractCell`：

```go
type TaskContractCell struct {
    // ... existing fields unchanged ...
    SkillRefs   []string               `json:"skill_refs"`
    Skills      []TaskContractSkill    `json:"skills"`        // ← 新增：skill 可执行定义
}

type TaskContractSkill struct {
    SkillID     string          `json:"skill_id"`
    Name        string          `json:"name"`
    Version     int             `json:"version"`
    Skeleton    json.RawMessage `json:"skeleton"`     // input/output schema + atom
    Expression  json.RawMessage `json:"expression"`   // prompt/temperature/output_parser 或 module/function
    Constraints json.RawMessage `json:"constraints"`
}
```

`buildContract()` 补充逻辑（伪码）：

**顺序语义**：`cell.skills[]` 顺序与 `cell.skill_refs` 顺序一致，且该顺序即 skill 执行顺序。`cell.plan` 描述编排策略（如 `compile_mode: skill_linked`），但具体执行序由 `skills[]` 数组序决定。

```go
// After loading cell spec...
var skills []TaskContractSkill
for _, skillID := range cell.SkillRefs {
    skill, err := s.store.GetSkillSpec(ctx, skillID)
    if err != nil {
        return nil, fmt.Errorf("get skill %s (from cell %s): %w", skillID, cell.CellSpecID, err)
    }
    skills = append(skills, TaskContractSkill{
        SkillID:     skill.SkillSpecID,
        Name:        skill.Name,
        Version:     skill.Version,
        Skeleton:    skill.Skeleton,
        Expression:  skill.Expression,
        Constraints: skill.Constraints,
    })
}
```

### 3.2 Agent 执行协议

Agent 收到 contract 后的执行协议：

```
1. 读 cell.skills[]，按数组顺序执行
2. 对每个 skill:
   a. 读 skill.expression.type → "llm_call" | "python_func"
   b. llm_call: 用 expression.prompt.system/user 模板 + input 数据渲染 prompt，
      按 expression.temperature / expression.max_tokens 调 LLM
   c. python_func: 执行 expression.module.function（当前 v1 标记为 null，实为确定性组装）
   d. 产出匹配 skill.skeleton.output 的结果
3. 所有 skill 完成后，组装为 node artifact
4. 调 submit-artifact 提交
5. 调 finish-node → 系统返回下一个 node 的 contract（含 upstream_artifacts）或完成信号
```

**最小执行运行时至少需要：LLM call runner + deterministic function runner。**

此外还隐含：prompt 模板渲染（将 input 变量注入 `{placeholder}`）、output parser 执行（text / json）、constraints 校验、skill 顺序编排。这些属于 agent runtime 实现范围，不在 Matrix 侧，但 contract 必须提供足够信息让 runtime 完成这些工作。

### 3.3 Release asset closure validation

当 release 通过 micro-release/evolve 生效后，应验证新 release 的资产闭包完整性。

这不是 smoke test 的职责（smoke 验证端到端可执行性），而是 **release 生效链的一环**：

```
evolve/publish → asset 注册 → closure validation → release 标记 active
```

#### 与现有发布链的关系

现有已冻结的发布链（staging/prod）：

```
publish → staged → smoke test → promote → active
```

Closure validation 挂载在 **publish → staged 之间**，作为 staged 的前置门槛：

```
publish → closure validation → staged → smoke test → promote → active
           (静态闭包检查)        (已有)    (已有)       (已有)
```

- **触发者**：`StagedPublish` 在资产注册完成后、标记 release 为 `staged` 之前执行
- **失败语义**：release 标记为 `failed`（现有枚举），附带缺失资产清单作为 failure_reason
- **成功语义**：正常进入 `staged`，后续 smoke → promote 不变
- **在发布链中的位置**：`dry_run_passed` → closure validation → `staged`
- **理由**：闭包不完整的 release 不应进入 smoke test（smoke 依赖 enter-room → buildContract，闭包缺失必然失败，浪费执行资源）

不改变 staged → smoke → promote 的既有语义。

#### Closure validation 内容（静态，不需要 instance）

对 release 涉及的每个 workflow path，验证 node → cell → skill 引用链完整：
- 每个 step 的 `node_template_id` 在 DB 中存在
- 每个 node 的 `main_cell_id` 在 DB 中存在
- 每个 cell 的 `skill_refs` 中每个 skill_id 在 DB 中存在
- 每个 skill 的 `expression` 非空（type + prompt/function 有值）

失败则 release 不允许进入下一阶段，报出缺失资产清单。

#### 与 full contract assembly 的区别

Closure validation 是静态检查，**不覆盖**：
- `upstream_artifacts` 传递（依赖运行时 artifact 存在，需要 synthetic artifact 或真实执行）
- `buildContract()` 的完整路径（含 instance 状态、seat 分配等运行时逻辑）

Full contract assembly 验证（含 upstream_artifacts 链路）属于 smoke test 范畴——前提是 closure validation 先通过。

## 4. 验收用例

### 用例 1: Contract 含 skill 可执行定义

```
deploy bundle → create task → enter-room
→ 检查返回的 contract
```

Hard Checks:
- [ ] `contract.cell.skills` 数组非空，长度 == `len(contract.cell.skill_refs)`
- [ ] 每个 skill 的 `skill_id` 与 `skill_refs` 中对应 ID 一致
- [ ] 每个 skill 含 `skeleton`（input + output schema 非空）
- [ ] 每个 skill 含 `expression`（type 字段存在）
- [ ] 对 `expression.type == "llm_call"` 的 skill：`expression.prompt.system` 和 `expression.prompt.user` 非空字符串
- [ ] Agent 无需额外读取业务定义资产或 skill 源文件即可执行（可依赖通用 runtime 配置与执行环境，如模型调用配置、secrets 注入）

### 用例 2: Article Path v2 全链路

**主题**: "2025年独立站Shopify SEO完整教程：从建站到首页排名"

前提：v2 path 已通过 micro-release/evolve 生效（含 `wf-seo-article-v2`、v2 node/cell 资产）。

```
create task(topic, locale, path_hint="article_path_v2")
→ enter-room → contract for node-keyword-research
   验证: contract.cell.skills 含完整 keyword researcher skill 定义
→ agent executes → submit-artifact → finish-node
→ contract for node-data-evidence
   验证: contract.input.upstream_artifacts["node-keyword-research"] 含 content
   验证: contract.cell.skills 含 4 个 evidence skill（extract_claims → research_evidence → build_citation_map → compose_evidence_pack）
→ agent executes → submit-artifact → finish-node
→ contract for node-article-write-v2
   验证: contract.input.upstream_artifacts 含 "node-keyword-research" + "node-data-evidence"
   验证: contract.cell.skills 含 write_seo_body_v2，其 expression.prompt 含 "citation_map.sources 里有每个来源的 url"
→ agent executes → submit-artifact → finish-node
→ contract for node-content-optimize → ... → node-deliver → finish
```

Hard Checks（最终产出）:
- [ ] node-data-evidence artifact: `citation_map.sources[].url` 全部匹配 `^https://`
- [ ] node-article-write-v2 artifact: body 含 ≥5 处 `[来源名](https://...)` 行内引用
- [ ] node-article-write-v2 artifact: `references` 数组长度 ≥ 8
- [ ] node-deliver artifact: `primary_output` 非空

Manual Review:
- [ ] 文章语气专业且易读
- [ ] 证据融入自然
- [ ] 章节结构与 outline_with_claims 一致

### 用例 3: Release asset closure validation

```
evolve 注册 v2 资产 → 触发 closure validation
```

Hard Checks（静态闭包）:
- [ ] v2 workflow 的每个 step 的 node → cell → skills 引用链在 DB 中完整
- [ ] 每个 skill 的 expression 非空
- [ ] 任何 skill_ref 缺失时，validation 返回失败 + 缺失资产清单
- [ ] validation 失败的 release 不允许标记 active

不覆盖（属 smoke test 范畴）:
- upstream_artifacts 跨节点传递
- buildContract() 完整运行时路径

## 5. 不在范围内

- Agent 动态注册与发现协议（v1 决策：caller specifies room，凭证通过 admin API 注册）
- Skill 执行运行时的具体实现（agent 侧，不是 Matrix 侧）
- v2 workflow/room 资产的创建（属于 micro-release/evolve 范畴，参见 `../archive/v0.3/SEO-ARTICLE-PATH-V2.md`）

## 6. 引用

- `internal/service/plugin.go:396` — `TaskContractCell` 当前结构（缺 skills）
- `internal/service/plugin.go:1367` — `buildContract()` 实现
- `internal/service/plugin.go:1407-1424` — upstream_artifacts 自动收集
- `build/seo_engine/skills/seo_article_writer.write_seo_body_v2.yaml` — skill 定义样例（含 skeleton + expression）
- `../archive/v0.3/SEO-ARTICLE-PATH-V2.md` — v2 path 通过 micro-release/evolve 生效
- `../archive/v0.3/DECISION-ROOM-EVOLUTION-PATH.md` — D1: patch = micro-release 路径决策
