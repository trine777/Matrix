# 变律 · Composition + Deployment + Execution (deferred-to-v2-minor)

Version: `v0.2`
Date: `2026-04-20`
Status: `Deferred — 内容保留作 v2-minor 参考`
Owner: `trine`
Layer: `agent-mesh / evolution / mechanism (future)`
Related:
  - [bianlu-workflow-lifecycle.md v0.2](./bianlu-workflow-lifecycle.md)
  - [bianlu-phase-plan.md v0.2](./bianlu-phase-plan.md)
  - [REVIEW-v0.1.md](./REVIEW-v0.1.md)（F4/F6/Q1-Q4/Q5）
  - [REVIEW-v0.2-delta.md](./REVIEW-v0.2-delta.md)

## 0. 为什么 v0.2 不做

5-seat discussion 集体共识整体延后，理由：

| 阻碍 | 说明 |
|---|---|
| 行械 v1 scope 只执行不推理 | Composition 推理需 LLM，不该放行械路径 |
| Gemma Fire 未建 | 没 LLM 判官做 proposal 校验 |
| Meta-worker 未建 | pre-route hook 的推理层首先要有 |
| Room asset 固化（#35）未完成 | Ephemeral 注册 + Promotion apply 都依赖 asset 更新 |
| Codex F6 HIGH | 上述缺失下 ship composition 是最大风险 |

v2-minor 重启条件：**行械 v1 ship + meta-worker 稳定 + #35 固化完成 + Fire 至少 `verify_claim` 可用**。

## 1. Layer 分解

"生产"三意：

| 层 | 问题 | 归属 |
|---|---|---|
| **Produce**（生成） | agent 如何从现有 cells 组合新 workflow？ | Evolution Proposer |
| **Production**（入生产） | 新路径如何注册+被 kernel 认可？ | kernel + asset 固化 |
| **Perform**（执行） | 行械如何跑它？ | 行械（对它透明） |

## 2. Layer 1 — Path Generation（Deferred）

### 约束

Agent 只能从已有 cell 库选（Room 自有 + Area 挂载），不造新 cell。

### 推演算法

```
available_cells = room.cells ∪ area.mountable_cells
task_output_spec = parse(task.expected_output)
plan = meta_worker.compose(task, available_cells, task_output_spec)

# 启发式搜索：
#   正向或反向链式，检查 cell.output_schema ⊆ 下一 cell.input_schema
#   终止：链 input 匹配 task.input，链 output 匹配 task.expected_output
#   返回 [cell_A, cell_B, cell_C] 或 None
```

### Composition 失败

```
compose(...) → None → identify missing_capability → Evolution L3（必须人批）
```

**造新 cell 永远需要人批，不在 v0.2 也不在 v2-minor 自批范围**。

### Reasoning 持久化

```json
{
  "proposed_workflow_spec": { "cells": [...], "data_flow": [...] },
  "reasoning": "...",
  "fitness_estimate": 0.85,
  "cost_estimate_ms": 12000
}
```

## 3. Layer 2 — Deployment（Deferred）

### Tier 1 — Ephemeral Single-Use

```yaml
workflow_id: wf-ephemeral-{task_id}
maturity: ephemeral
ttl: 24h
max_runs: 5
bound_to_task: <task_id>
composition_source: meta_worker
composition_reasoning: "..."
composition_hash: <sha>                  # 强化 Codex F4
parent_room: <room_id>
parent_room_version: <int>
cell_refs: [{cell_id, cell_version}, ...]
no_ephemeral_parent: true                # 禁止 ephemeral-on-ephemeral
```

**Codex F4 强化的 safeguards**：
- composition_hash 包含 room+cell 版本
- 禁 ephemeral 父
- 过期**不 hard delete**，先标 `non-routable` + `gc_pending`，等 bound instances 终态才 GC

### Tier 2 — Promotion **Proposal** Threshold

v0.1 含糊"N=5 自动升为 canonical"。v0.2 明确语义：
- N≥5 + success_rate > 0.8 **仅触发提案**（promotion_proposal）
- Canonical 化必须走 Approval Gate
- 加严：**callers diversity ≥ 2**，**input diversity ≥ 2**

### Tier 3 — Direct Proposal

触发：
- need_new_cell
- 跨 room evolution
- Chooser 判定"ephemeral 扛不住"

v0.2 chooser 的 `request_evolution` verdict 是入口（v0.2 stub 仅落 artifact，proposer 深推理 deferred）。

## 4. Layer 3 — Execution（Deferred）

### 行械 contract 扩展（v2-minor）

```yaml
contract:
  workflow_id: wf-ephemeral-xxx
  ephemeral: true
  ttl_remaining: 86300
  room_version: 17
  cell_versions: {cell-data-profiler: 3, ...}
```

### Kernel 处理（v2-minor）

- 执行正常化
- Reaper 每小时扫过期
- **Codex F4 修正**：过期先 mark `non-routable/gc_pending`，所有 bound instances 终态后才 GC

## 5. Safeguards 清单（v2-minor 实施）

| # | Safeguard | 来源 |
|---|---|---|
| 1 | Ephemeral 只用已有 cells | 原 |
| 2 | 组合长度 ≤ 2× longest existing | 原 |
| 3 | TTL + max_runs + two-phase expiry（non-routable → gc_pending → GC） | Codex F4 |
| 4 | Composition reasoning 持久化 | 原 |
| 5 | emit 详细 event（design_failure 分 external_failure） | v0.2 加 |
| 6 | Area 外挂 cell 需 grant（D15） | 原 |
| 7 | 同 task_id 幂等（composition_hash 作 key） | 原 |
| 8 | composition_hash 含 room+cell 版本 | Codex F4 |
| 9 | 禁 ephemeral-on-ephemeral | Codex F4 |

## 6. Approval Gate（Deferred）

### Tier（Codex F7 澄清）

| 变更类型 | 最低批准级 |
|---|---|
| Ephemeral 单次路由（不改 canonical） | 无需批准（TTL + safeguards 兜底） |
| Workflow binding change（priority/tags/maturity） | LLM 批（Gemma + Fire verify_claim） |
| Workflow binding add/deprecate/supersede | Room owner 批 |
| **New cell** | **必须人批**，绝无自批 |
| **New workflow_template** | **必须人批** + LLM preview |
| Cross-room | Room owner 批 + 影响范围 review |

Fire 未建前用 Gemma `enforce_schema` + prompt hack 兜底（v2-minor）。

## 7. 决策树（v0.2 仅 Step 1+2 + 部分 Step 3 落地）

```python
def pre_route_hook(task, room, area):
    # v0.2 IMPLEMENTED
    # Step 1: rule-based scoring
    bindings = room.workflow_bindings.filter(active)
    scored = score_by_rules(bindings, task)
    top = scored[0]
    if top.score >= 0.7:
        return Route(top.path_id)
    if top.score >= 0.4:
        return MarginalRoute(top.path_id, warnings=[no_strong_fit])

    # v0.2 IMPLEMENTED (partial): meta-worker fallback
    verdict = meta_worker.decide(task, scored)
    if verdict.kind == "route":
        return Route(verdict.path_id)
    if verdict.kind == "marginal":
        return MarginalRoute(verdict.path_id, warnings=...)

    # v2-minor DEFERRED: composition + ephemeral + proposer 深推理
    if verdict.kind == "request_evolution":
        return EmitEvolutionRequest(...)  # v0.2 stub

    return Fail(reason="no viable route")
```

## Version History

### v0.2 (2026-04-20)
- 整体 deferred 到 v2-minor（5-seat discussion 全票）
- 保留 Layer 分解作未来参考
- Codex F4 安全强化（composition_hash 带版本、禁 ephemeral 父、two-phase expiry）
- Codex F7 approval tier 矛盾澄清
- Promotion 阈值术语澄清（proposal trigger + diversity）
- "新 workflow 执行者"从"行械"改为"meta-worker"，与行械 scope 解耦

### v0.1 (2026-04-20)
- 初版 draft，v0.1 core path 含 composition；被 Codex REVIEW-v0.1 标 F4/F6/F7 HIGH
