# 变律 · 律库 + 择律（F1 主 ADR）

Version: `v0.4`
Date: `2026-04-20`
Status: `Reviewed — Codex F1 delta PASS-WITH-MINOR 修订完成`
Owner: `trine`
Layer: `agent-mesh / evolution / routing`
Related:
  - [README.md v0.3](./README.md)
  - [huayu-evolution.md v0.1](./huayu-evolution.md)（F2，依赖本文档 ship）
  - [bianlu-routing-phase-plan.md v0.3](./bianlu-routing-phase-plan.md)
  - [REVIEW-v0.1.md](./REVIEW-v0.1.md) / [REVIEW-v0.2-delta.md](./REVIEW-v0.2-delta.md)
  - [../code-forge/yunma-architecture.md v0.1](../code-forge/yunma-architecture.md)

---

## 0. 本文档 scope（F1 切块）

F1 覆盖 **workflow 生命周期 + 路由决策**，不含自编译进化和 Task hibernation。

**入**：
- workflow_paths entry 内联 binding 字段（priority/tags/maturity/metrics）
- Matrix compiler 扩展（Manifest → emitter → registrar）
- kernel pre-route hook：rule 打分 + Meta-worker fallback
- 双源统计（auto_metrics 客观 + feedback_metrics 主观）
- Feedback API
- chooser 输出 3 verdict：route / marginal_route / **request_evolution 存表**
- evolution_requests 独立表（**无 scheduler 消费**，人工看板处理）

**不入（延到 F2 化律）**：
- ❌ Task hibernated 状态机
- ❌ Scheduler 监听 room_version_upgraded 唤醒
- ❌ room-evolution-v1 meta-room
- ❌ 自编译 manifest PR 自动化链
- ❌ Task E（evolution 任务）

## 1. 问题陈述

Matrix room 把 `workflow_paths` 当写死的模板：无排序/标签/成功率/反馈。迭代只能 insert 新版本导致堆积。不匹配的 task 盲猜。

根因：Flow City manifest 缺 binding 元数据。Matrix compiler emitter 产出的 entry 只有 `{path_id, workflow_template_id, label, is_default}`（`internal/compiler/emitter.go L253-L258`）。

## 2. Binding 内联 workflow_paths（F1 LOCK）

**v0.3 LOCK 选项 A**：每 `workflow_paths` entry 扩展内联字段，**不引入独立 workflow_bindings 表**。理由：
- Matrix 现有 JSONB 字段，零 DDL
- Compiler 最小改动（L253-L258 多拼字段）
- 治理粒度天然在 path 层

### 2.1 扩展后 entry shape

```yaml
workflow_paths:
  - path_id: cleansing                   # 强制 mandatory（v0.3）
    workflow_template_id: wf-cleanse-v1
    label: 数据清洗路径
    is_default: true
    # ↓↓ v0.3 binding 内联（optional，compiler 填默认）
    priority: 10                          # default 10
    tags: [cleansing, single-source]     # default []
    maturity: stable                      # default stable
    supersedes: null
    superseded_by: null
    added_at: 2026-04-20T00:00:00Z       # compiler auto fill
    auto_metrics: {}                      # 运行时写，recompile 保留（见 §6）
    feedback_metrics: {}
```

### 2.2 Compiler 扩展（ir.go / emitter.go）

```go
// internal/compiler/ir.go
type WorkflowDecl struct {
    ID       string
    PathID   string           // 已存在
    Nodes    []NodeDecl
    // v0.3 新增（optional）
    Priority   int
    Tags       []string
    Maturity   string
    IsDefault  bool
    Label      string
    Supersedes string
}

type RoomDecl struct {
    // 既有字段
    Evolution *EvolutionDecl   // v0.3 新增
}

type EvolutionDecl struct {
    PreRouteEnabled  bool    // default false
    ChooserAgentTier string  // "rule|gemma|claude|auto"
    MetaWorkerURL    string
}
```

```go
// emitter.go L253-L258 扩展
wfPaths[i] = map[string]interface{}{
    "path_id":              wf.PathID,
    "workflow_template_id": wf.WorkflowID,
    "label":                coalesce(wf.Label, slugToTitle(wf.PathID)),
    "is_default":           wf.IsDefault,
    "priority":             coalesce(wf.Priority, 10),
    "tags":                 coalesce(wf.Tags, []string{}),
    "maturity":             coalesce(wf.Maturity, "stable"),
    "supersedes":           wf.Supersedes,
    "added_at":             time.Now().UTC().Format(time.RFC3339),
    "auto_metrics":         map[string]interface{}{},
    "feedback_metrics":     map[string]interface{}{},
}
```

### 2.3 存量 room：重跑 compile 即可

存量 room 手工 recompile + register，compiler 自动填默认 binding。无需独立 migration script。

## 3. 双源统计

### 3.1 auto_metrics（客观，系统写）

```yaml
auto_metrics:
  runs_total: 128
  success_count: 121
  failure_count: 7
  success_rate: 0.945
  rolling_7day_success_rate: 0.92
  rolling_30day_success_rate: 0.945
  bayesian_lcb: 0.89                   # Wilson 置信下界
  avg_duration_ms: 8420
  p50_duration_ms: 7100
  p95_duration_ms: 14800
  last_run_at: 2026-04-20T03:12Z
  failure_attribution:
    design_failure: 3                  # workflow 设计不适用 → 扣分
    external_failure: 4                # LLM/grant/MCP 失联 → 不扣
    unknown: 0
```

**写入**：kernel 监听 `workflow_run_ended` event → aggregator → 写 `workflow_paths[i].auto_metrics`。

**滞后保护**：`runs_total < 10` 时 chooser 读 bayesian_lcb 降权值。

### 3.2 feedback_metrics（主观，agent/人 写）

```yaml
feedback_metrics:
  quality_score: 4.2                  # 1-5 平均
  usefulness_score: 3.8
  sample_count: 34
  time_decayed_quality: 4.1
  flagged_issues: [...]
  suggestions: [...]
  endorsed_by: [trine, claude]
```

**防刷分 + auth（F5 inline 假设）**：
- D15 plugin auth: area × room × agent 三元组发 token
- D27 三元组身份: caller_id × framework × model 作 caller 标识
- caller **从 Authorization + X-Caller-ID + X-Agent-ID 头取**，不信 body
- 同 caller 对同 path_id 只保最新

## 4. Kernel Pre-Route Hook

### 4.1 流程

```
task 进 room
  ↓
Step 0: room.evolution.pre_route_enabled 检查
        false → 走现行 default 路由
        true → 进 Step 1

Step 1: 拉 workflow_paths（含 binding）

Step 2: PathHint 优先 bypass
        task.input.PathHint 存在 → 直接按 hint 路由
        （尊重 Flow City "人定宪法" 原则）

Step 3: Deterministic scoring
        score = priority*0.2 + tag_overlap*0.3
              + auto.bayesian_lcb*0.3 + feedback.time_decayed*0.2
              - maturity_penalty
        top.score >= 0.7 → ROUTE

Step 4（top score < 0.7）:
        调 meta-worker（非行械）
        verdict: route | marginal_route | request_evolution

Step 5 决策（F1 模式，F2 未 ship 时）:
        route          → 正常 instance 创建，pre_route_verdict_snapshot 写入 instance
        marginal_route → 正常 instance 创建 + warnings 入 snapshot
        request_evolution → 走 §4.2 on_request_fallback 分支
                            （F1 不进 hibernated；F2 ship 后切换为 hibernated，见 huayu-evolution）
```

### 4.2 F1 模式下 request_evolution 的归宿

**重要**：F1 单独 ship 时，Task 遇 request_evolution 并不 hibernate。逻辑序列（权威）：

```
1. Chooser 产出 verdict=request_evolution
2. 构造 gap_hash（见 §5.1）
3. 写 evolution_requests：若 (room_id, gap_hash) 已有 open 行则 append source_task_ids + seen_count++ + last_seen_at=now，否则 insert 新行
4. emit event workflow_request_evolution { request_id, task_id, room_id, verdict_snapshot }
5. 据 room config `evolution.on_request_fallback` 决定 task 归宿：
     marginal （default）→ route 到 top rule-score path，instance 创建，verdict_snapshot 写入
     fail   → Task failed, failure_reason=request_evolution_pending
```

**默认值：`marginal`**（唯一权威；不阻塞生产 task）。

这样即使 F1 单独 ship，agent 发 request_evolution **不是 dead-end**：evolution_requests 表累积 + 运维看板处理（手动改 manifest 走云码 PR）。F2 ship 后 `hibernate_on_request: true` 切换为 scheduler 自动化。

### 4.3 Meta-worker 合同（v0.3 LOCK）

```
POST <room.evolution.meta_worker_url>/decide
Headers:
  Authorization: Bearer <matrix_issued_jwt>      # D27 三元组发
Body: {
  task: {...},
  scored_bindings: [...],
  room_context: { room_id, version, ... }
}
Response: {
  verdict: "route" | "marginal_route" | "request_evolution",
  chosen_path_id: "...",
  reasoning: "...",
  warnings: [...],
  gap_description: "..."              # 仅 request_evolution 填
}
Timeout: 3s default
```

### 4.4 Provider 四档

- `rule` — 完全不调 meta-worker，Step 4 跳过
- `gemma` — meta-worker 用 Gemma Elemental MCP 后端
- `claude` — meta-worker 用 Claude API 后端
- `auto` — Gemma 低置信/超时升 Claude

### 4.5 Chooser 的 3 verdict（严格）

```yaml
decision: route
  chosen_path_id: cleansing
  reasoning: "top rule score 0.82"

decision: marginal_route
  chosen_path_id: cleansing
  warnings: [no_strong_fit]

decision: request_evolution
  gap_description: "task 要求跨 region 聚合，现有 workflows 都只支持单源"
  closest_path_id: cleansing
  recommended_evolution_kind: add_binding | modify_binding
```

**不允许**：chooser 直接生成新 workflow。

## 5. evolution_requests 表（F1 就引入）

### 5.1 gap_hash 构造（唯一权威定义）

```
gap_hash = sha1_hex(
  closest_path_id + "\n" +
  normalize(gap_description)[:200]
)[:16]

normalize(s) = lowercase(s.strip()) 折叠连续空白为单空格
```

**Dedupe 语义**：**unique-while-open**（不用 10 分钟时窗）。
- 同 `(room_id, gap_hash)` 存在 open 行 → append `source_task_ids` + `seen_count++` + `last_seen_at=now`
- 状态变 resolved/rejected 后，相同 gap 再出现 → 新 open 行（允许"同 gap 再起"）

### 5.2 Schema

```sql
CREATE TABLE evolution_requests (
  request_id       text PRIMARY KEY,
  room_definition_id text NOT NULL,
  gap_hash         text NOT NULL,              -- §5.1 定义
  gap_description  text,
  closest_path_id  text,
  recommended_kind text,                        -- add_binding | modify_binding
  meta_worker_reasoning text,
  status           text DEFAULT 'open',         -- open | resolved | rejected
  source_task_ids  text[] DEFAULT '{}',         -- 所有触发 task 聚合
  seen_count       int DEFAULT 1,               -- 命中次数
  first_seen_at    timestamptz DEFAULT now(),
  last_seen_at     timestamptz DEFAULT now(),
  resolved_by      text,                        -- F1 人工 / F2 scheduler
  resolved_at      timestamptz,
  resolution_note  text,                        -- resolve 时填写
  rejection_reason text,                        -- reject 时填写
  created_at       timestamptz DEFAULT now()
);
CREATE UNIQUE INDEX ON evolution_requests(room_definition_id, gap_hash)
  WHERE status = 'open';
```

### 5.3 F1 侧端点

- `GET /api/admin/evolution-requests?status=open` — 运维看板
- `POST /api/admin/evolution-requests/{id}/resolve` body: `{ resolution_note: string }` — 人工标记已处理
- `POST /api/admin/evolution-requests/{id}/reject` body: `{ rejection_reason: string }` — 拒绝并记录

**语义**：resolve / reject 将 status 改为 resolved/rejected 并设置 resolved_by（从 auth 取）+ resolved_at。行保留作历史，不删。

### 5.4 Task instance 侧 verdict snapshot

Chooser verdict 在 instance 创建时写入 task instance 的一个 JSONB 字段（复用现有 `audit_meta` 或新加 `pre_route_verdict_snapshot`）：

```json
{
  "pre_route_verdict_snapshot": {
    "verdict": "marginal_route",      // route | marginal_route | request_evolution
    "chosen_path_id": "cleansing",
    "reasoning": "...",
    "warnings": ["no_strong_fit"],
    "scored_bindings": [{path_id, score}, ...],
    "evolution_request_id": "req-xxx",  // 仅 verdict=request_evolution 时填
    "fallback_applied": "marginal"       // 仅 F1 模式 + verdict=request_evolution 时填
  }
}
```

这样 audit trail 完整：task → instance → pre_route_verdict_snapshot → evolution_request（如有）。

## 6. Recompile 时 metrics 保留

自编译模式（F2）每次 recompile，新 workflow_paths 带空 metrics。registrar.go 负责 merge：

```go
// internal/compiler/registrar.go 扩展
func mergeMetrics(newRoom, existingRoom *RoomDefinition) {
    for i, newPath in newRoom.workflow_paths:
        existing := find_by_path_id(existingRoom.workflow_paths, newPath.path_id)
        if existing != nil {
            newPath.auto_metrics = existing.auto_metrics
            newPath.feedback_metrics = existing.feedback_metrics
        }
    // 新 path 的 metrics 保持空（正常冷启动）
}
```

F1 就实现此逻辑（虽然 F1 无自编译自动化，人工 recompile 时也需要）。

## 7. 新 Room 自带变律（F1 就位）

通过 Flow City manifest → Matrix compiler 链，新 room 天然自带 binding。

| 层 | 默认 | 启用方式 |
|---|---|---|
| **Schema**（binding 字段存在）| 自动 on（compiler 强制填默认）| 无需声明 |
| **Behavior**（hook 真运行）| 默认 off（pre_route_enabled: false）| manifest 加 evolution 块 |
| **统计**（auto_metrics 采集）| 自动 on（kernel event listener）| 无需声明 |
| **Cell/Node** | 零代码 | — |

## 8. 依赖假设 inline（F5 LOCK）

- **D15 Plugin 认证**（假设）：Matrix plugin_auth_registry，area×room×agent 发 token
- **D27 三元组身份**（已实现）：caller_id × framework × model
- **D32 Gemma 解耦**（假设）：Gemma Elemental MCP 独立 repo；meta-worker `gemma` tier 调它
- **行械 scope**（inline）：行械 v1 只执行已确定的 workflow，不做 LLM 推理；meta-worker 不是行械

## 9. 关键设计判断（F1 LOCK 表）

| 判断 | 决策 |
|---|---|
| 决策位置 | kernel pre-route hook |
| Binding 持久化 | 内联 workflow_paths entry（选项 A） |
| path_id | 强制 mandatory |
| 统计 | 双源 + recency/confidence + failure_attribution |
| Chooser 职责 | 3 verdict only |
| 默认规则 or LLM | 规则优先，LLM 仅 fallback |
| Meta-worker tier | room config `rule/gemma/claude/auto` |
| Meta-worker 合同 | HTTP /decide + JWT + 3s timeout |
| PathHint 优先 | 绕过整个 hook |
| request_evolution 存储 | evolution_requests 表 |
| request_evolution F1 归宿 | 人工看板 resolve（F2 前）/ scheduler 自动化（F2 后） |
| 缺失 ADR | inline 假设 |

## Version History

### v0.4 (2026-04-20) — Codex F1 delta MINOR fix

应用 Codex review（PASS-WITH-MINOR）的 5 项修订：

- **M1**：§4.1 Step 5 明确走 §4.2 on_request_fallback 分支；§4.2 改为唯一权威序列 + 默认值锁定 `marginal`（去除"Task 状态不变"与双重默认值冲突）
- **M2**：§5.1 新增 gap_hash 唯一权威构造公式（sha1 + normalize）；§5.1 锁定 dedupe 语义为 unique-while-open，删除"10 分钟"说法
- **M3**：§5.2 schema 扩展 `seen_count` / `first_seen_at` / `last_seen_at` / `resolution_note` / `rejection_reason`（与端点契约对齐）
- **L1**：§5.4 新增 Task instance `pre_route_verdict_snapshot` 字段；完成 audit 链 task → instance → snapshot → evolution_request
- **L2**：phase-plan v0.4 对应补验收 case（见 huayu-phase-plan-v0.4）

### v0.3 (2026-04-20) — F1 切块
- 从原 bianlu-workflow-lifecycle.md v0.3 拆出 F1 部分
- 移除 §3 自编译 §4 Hibernation（已迁到 huayu-evolution.md v0.1）
- §4.2 F1 模式下 request_evolution 的归宿（fail | marginal + 人工 resolve）
- §5 evolution_requests 表 F1 就引入（避免 dead-end）
- 5-seat discussion consensus: 拆分合理，F1 单独 ship 真有价值

### v0.2 → v0.3 的所有 LOCK 保留（F1/F5/MEDIUM/LOW）
见原 bianlu-workflow-lifecycle.md v0.3 Version History
