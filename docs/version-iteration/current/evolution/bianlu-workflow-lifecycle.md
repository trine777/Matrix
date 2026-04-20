# 变律 · Workflow 生命周期主 ADR

Version: `v0.2`
Date: `2026-04-20`
Status: `Reviewed-Partial — 5-seat consensus F1/F2/F3; Codex delta flagged F1/F5 + 2 MEDIUM`
Owner: `trine`
Layer: `agent-mesh / evolution / core`
Related:
  - [README.md v0.2](./README.md)
  - [bianlu-composition-deployment.md v0.2](./bianlu-composition-deployment.md)
  - [bianlu-phase-plan.md v0.2](./bianlu-phase-plan.md)
  - [REVIEW-v0.1.md](./REVIEW-v0.1.md)
  - [REVIEW-v0.2-delta.md](./REVIEW-v0.2-delta.md)

## 1. 问题陈述

Matrix room 把 workflow_paths 当写死的模板：无排序、无标签、无成功率积累、无反馈；迭代只能 insert 新版本导致堆积；不匹配任务只能盲猜。

根因：Room 缺"workflow 作为可治理资产"的概念，但又不应重定义 workflow_template 本身（Matrix 核心资源）。

## 2. Binding 模型（v0.2 核心）

### 2.1 为什么不用 v0.1 的内联

v0.1 曾提议把元数据（priority/tags/maturity/metrics）内联进 `room.workflows`。Codex 指出与现有 `workflow_paths` ref 模型冲突（`internal/service/admin.go L160-L172`，`compiler/emitter.go L251-L258`，`plugin.go L1738-L1784`）。改造会碰翻 room 契约、编译器、运行时路由三层。

5-seat discussion（inst-d4cd1671ed...）**F1 ACCEPT**：workflow_template 保留 canonical，引入 binding 层。

### 2.2 Binding 结构

```yaml
room:
  room_definition_id: room-metric-factory-v1
  workflow_paths:                       # 既有字段不动
    - path_id: simple_count
      workflow_template_id: wf-simple-count-v1
      is_default: true
      label: 简单计数路径

  workflow_bindings:                    # 新增
    - path_id: simple_count             # 外键
      priority: 10
      tags: [simple, single-source, sql-only]
      maturity: stable                   # experimental | stable | deprecated
      supersedes: null
      superseded_by: null
      added_at: 2026-03-01
      auto_metrics: { ... }
      feedback_metrics: { ... }
```

### 2.3 Codex v0.2 delta 仍开放的问题（待 v0.3 锁死）

**F1 PARTIAL** — v0.2 仅说"新表 or `workflow_paths` 扩展"，未定。v0.3 必须二选一：
- **选项 A**：每个 `workflow_paths` entry 扩展内联 binding 字段
- **选项 B**：独立 `workflow_bindings` 表，按 `path_id` 外键

Codex 倾向 A（减少表数 + 与现有 compiler/emitter 最小改动）。`path_id` 在 A 模式下必须 mandatory。

### 2.4 双视角职责

| 视角 | 关注 | 实现位置 |
|---|---|---|
| Room 侧（律库） | workflow 治理、积累、演化 | `workflow_bindings` + lifecycle API |
| Task 侧（择律） | task 进 room 时选哪条 | kernel pre-route hook |

### 2.5 反馈回灌环

```
task 执行 → 行械 emit workflow_run_ended
  → 聚合管道写 auto_metrics
agent/用户 → POST /workflow/{path_id}/feedback
  → 写 feedback_metrics（caller 从 auth 上下文取）
下个 task → pre-route hook 看更新后的统计
```

## 3. 非目标（v0.2 scope 外）

- ❌ Composition / Ephemeral / Promotion → deferred 到 v2-minor
- ❌ 新建 cell（需人批，不在 v0.2）
- ❌ 跨 room 编排
- ❌ 非结构化 task 语义匹配

## 4. 双源统计

### 4.1 auto_metrics（客观）

```yaml
auto_metrics:
  runs_total: 128
  success_count: 121
  failure_count: 7
  success_rate: 0.945
  rolling_7day_success_rate: 0.92
  rolling_30day_success_rate: 0.945
  bayesian_lcb: 0.89                  # Wilson 置信下界
  avg_duration_ms: 8420
  p50_duration_ms: 7100
  p95_duration_ms: 14800
  last_run_at: 2026-04-20T03:12Z
  failure_attribution:                 # v0.2 新增
    design_failure: 3                  # workflow 设计不适用 → 扣分
    external_failure: 4                # LLM/grant/MCP 失联 → 不扣
    unknown: 0
```

滞后保护：`runs_total < 10` 时 chooser 读的是 bayesian_lcb 降权值。

### 4.2 feedback_metrics（主观）

```yaml
feedback_metrics:
  quality_score: 4.2
  usefulness_score: 3.8
  sample_count: 34
  time_decayed_quality: 4.1
  flagged_issues: [...]
  suggestions: [...]
  endorsed_by: [trine, claude]
```

防刷分（v0.2 明确）：
- caller 身份**不从 body 取**，从 Authorization + X-Caller-ID + X-Agent-ID（对齐 D21 identity 模式）
- 同 caller 对同 path_id 只保留最新

## 5. Kernel Pre-Route Hook（v0.2 最重要改动）

### 5.1 为什么不是 first-node cell

v0.1 曾提议 first-node cell。Codex 指出：
- Matrix 路由先选 `workflow_template_id` 再载入 node（`plugin.go L1738-L1780`）
- 行械 v1 scope 是执行-only（`project_xingxie_worker.md L30-L34`）

**5-seat F3 PARTIAL ACCEPT**：改为 kernel pre-route hook。

### 5.2 Hook 执行分层

```
task 进 room
  ↓
kernel route engine:
  Step 1: 拉 room.workflow_bindings
  Step 2: deterministic scoring（规则打分）
          score = priority*w1 + tag_overlap*w2
                + auto.bayesian_lcb*w3 + feedback.time_decayed*w4
                - maturity_penalty
    → top score ≥ 0.7 → ROUTE（不调 LLM）

  Step 3（仅 Step 2 score < 0.7 时）:
    调 meta-worker（非行械）— Claude/Gemma，room config 切换
    verdict: route | marginal_route | request_evolution

  Step 4: 构造 route，或 emit evolution_request（v0.3 需改：instance 创建前不能 emit artifact）
```

**关键**：
- 默认纯规则（Matrix "纯 orchestration" 原则）
- LLM 仅 fallback
- Hook 实现配置化（`meta_worker_tier: rule | gemma | claude | auto`）
- **adversary 建议**：Step 2 一定跑规则先，不能默认上 LLM

### 5.3 Meta-worker ≠ 行械

| 维度 | 行械 | Meta-worker |
|---|---|---|
| Scope | 执行已确定的 workflow | pre-route 单次推理 |
| LLM 后端 | 工具调用 | Claude/Gemma/任一 reasoning tier |
| 触发 | kernel 下发 task | kernel pre-route Step 3 |
| 返回 | artifact + finish-node | 3 类 verdict |

Meta-worker 是 v0.2 新引入的**轻量推理角色**，仅服务 pre-route 决策。

### 5.4 PathHint 优先级（v0.3 需明确）

Codex 指出 `PathHint` 在现有 routing 已第一优先（`plugin.go L1766-L1774`）。v0.2 未说 PathHint 是否绕 hook。v0.3 规则：**PathHint 绕过 rule scoring + meta-worker，直通路由**（人工显式指定优先）。

### 5.5 Chooser 的 3 类 verdict（严格）

```yaml
decision: route
  chosen_workflow_path_id: <id>
  reasoning: <text>

decision: marginal_route
  chosen_workflow_path_id: <id>
  warnings: [no_strong_fit, ...]

decision: request_evolution
  gap_description: <text>
  closest_path_id: <id>
  recommended_evolution_kind: add_binding | modify_binding | add_workflow_template
```

**不允许**：chooser 直接生成新 workflow 或 ephemeral。那是 evolution_proposer 职责（组件分离）。

## 6. Chooser / Proposer 分离（v0.2 F2 改动）

```
pre-route hook (kernel 调):
  Chooser → {route | marginal_route | request_evolution}
              │                          │
              │ route/marginal           │ request_evolution
              ▼                          ▼
          正常执行                   Evolution Proposer (独立)
                                          │ 共享 chooser agent 上下文
                                          │ (prompt 复用, 物理同进程)
                                          ▼
                                      结构化 proposal (v0.2 stub only)
                                          │
                                          ▼
                                      Approval Gate（deferred）
```

## 7. 开放问题在 v0.3 需解决

| 问题 | v0.2 状态 | v0.3 要做 |
|---|---|---|
| F1 binding 持久化 | 选项 A/B 未定 | 锁选项 A（扩展 workflow_paths entry）|
| F5 missing ADR refs | D15/D27/D32 在本 repo 不存在 | inline 假设到 ADR 文本 |
| `request_evolution` 作为 artifact | 不可行（pre-route 在 instance 创建前）| 改为独立 event/table 或 task_level metadata |
| PathHint 优先级 | 未说 | 明确"绕过 hook 直通" |
| Meta-worker 集成契约 | 隐式 | 定 auth / provider 抽象 / room-config 存储 |

## 8. 关键设计判断（v0.2 已定）

| 判断 | v0.2 决策 |
|---|---|
| 决策位置 | **kernel pre-route hook**，room 提供 binding config |
| 统计 | **双源**（auto + feedback）+ recency/confidence |
| Workflow 结构 | **binding 挂 workflow_template**（持久化形态 v0.3 锁）|
| Chooser 职责 | **3 verdict only** |
| Composition | **不入 v0.2**，deferred v2-minor |
| 默认规则 or LLM | **规则优先**，LLM 仅 fallback |
| Meta-worker 选型 | **room config**，`meta_worker_tier: rule | gemma | claude | auto` |

## Version History

### v0.2 (2026-04-20)
- F1 PARTIAL，F2/F3/F4/F6/F7 ACCEPT（详见 REVIEW-v0.2-delta.md）
- 引入 Meta-worker 新角色（非行械）
- 引入 failure_attribution（design vs external）
- 双源统计加 recency/confidence
- v0.3 需锁 F1 binding 持久化 + F5 inline refs + 4 个子合同

### v0.1 (2026-04-20)
- 初版 Draft，BLOCK verdict
