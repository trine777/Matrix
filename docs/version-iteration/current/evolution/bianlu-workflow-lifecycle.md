# 变律 · Workflow 生命周期主 ADR

Version: `v0.3`
Date: `2026-04-20`
Status: `Reviewed — v0.3 锁 F1/F5/MEDIUM/LOW + 引入自编译 + hibernation 模型`
Owner: `trine`
Layer: `agent-mesh / evolution / core`
Related:
  - [README.md v0.3](./README.md)
  - [bianlu-composition-deployment.md v0.2](./bianlu-composition-deployment.md)（deferred）
  - [bianlu-phase-plan.md v0.3](./bianlu-phase-plan.md)
  - [REVIEW-v0.1.md](./REVIEW-v0.1.md) / [REVIEW-v0.2-delta.md](./REVIEW-v0.2-delta.md)
  - [../code-forge/yunma-architecture.md v0.1](../code-forge/yunma-architecture.md)（自编译链路依赖云码）

---

## 0. 框架重定位（v0.3 前置）

**Matrix = Flow City 2.0 内核实现层**。Flow City 的 Room/Region/Operator/Artifact/Key/Skill 概念通过 Matrix compiler（`internal/compiler/`）落到 DB：

```
Flow City manifest (YAML)                         ← 唯一 source of truth
   ↓ parser + resolver + validator + emitter       internal/compiler/
build/<room>/room/<id>.yaml
   ↓ registrar                                     internal/compiler/registrar.go
Matrix DB: room_definitions + workflow_templates   物化视图
   ↓ 运行时 read                                   
task routing / execution
```

**核心 v0.3 新定位**：**进化 = manifest 自编译**。不是 Matrix kernel 侧的运行时 mutation，而是 manifest 文件的 PR → recompile → re-register 循环。

## 1. 问题陈述

Matrix room 把 `workflow_paths` 当写死的模板：无排序/无标签/无成功率/无反馈。迭代只能 insert 新版本导致堆积（test env `room-data-output-v1` v5/v1 并存）。不匹配的 task 只能盲猜。

根因：**Flow City manifest 缺 binding 元数据**。Matrix compiler emitter 产出的 workflow_paths entry 只有 `{path_id, workflow_template_id, label, is_default}`（见 `internal/compiler/emitter.go L253-L258`），治理必需信息全缺。

## 2. 双视角核心模型

### 2.1 视角 A — Room 侧（律库）：binding 内联 workflow_paths

**v0.3 LOCK 选项 A**：每个 `workflow_paths` entry 扩展**内联**字段，**不引入独立 `workflow_bindings` 表**。

理由：
- Matrix 现有 `workflow_paths` 是 JSONB RawMessage，扩展 entry shape 不需 DDL
- Compiler emitter `L253-L258` 多拼几个字段即可
- 治理粒度天然在 path 层（supersede / deprecate 都是 path 级）

扩展后 entry shape：

```yaml
workflow_paths:
  - path_id: cleansing                   # 强制 mandatory（v0.3 LOCK）
    workflow_template_id: wf-cleanse-v1
    label: 数据清洗路径
    is_default: true
    # ↓↓ 变律 binding 内联（全 optional，compiler 填默认）
    priority: 10                          # default 10
    tags: [cleansing, single-source]     # default []
    maturity: stable                      # default stable
    supersedes: null
    superseded_by: null
    added_at: 2026-04-20T00:00:00Z
    auto_metrics: {}                      # 运行时写，recompile 保留（见 §6.2）
    feedback_metrics: {}
```

### 2.2 视角 B — Task 侧（择律）：kernel pre-route hook

决策位置：**kernel pre-route hook**（非 first-node cell）。行械 v1 scope 是执行-only（见 `memory/project_xingxie_worker.md`），不做 LLM 推理。

### 2.3 双视角反馈环

```
task 执行 workflow_X 完毕
    │ kernel emit event workflow_run_ended(path_id, success, duration, failure_kind)
    ▼
aggregator 写 workflow_paths[i].auto_metrics
    │
    │ agent/人 POST /workflow/{room_id}/path/{path_id}/feedback
    ▼
workflow_paths[i].feedback_metrics 更新
    │
    │ 下个 task 进 room
    ▼
pre-route hook 读最新 binding → 更准决策
```

## 3. 自编译进化（v0.3 核心新机制）

### 3.1 进化 = manifest diff + recompile

```
Agent/Operator 要改进化 room 的 binding（e.g. 调 priority / 标 deprecated / 加新 path）
    ↓ 生成 manifest.yaml diff
    ↓ PR to Gitea（走云码 API）
Matrix discussion room 审批（桥 PR status check）
    ↓ merge
云码 webhook → Matrix 自动 recompile-and-register
    ↓
Matrix DB workflow_paths 更新（merge metrics 保留，见 §6.2）
    ↓ emit event room_version_upgraded
Scheduler 唤醒 hibernated tasks（§4）
```

**核心性质**：
- **Manifest 是唯一真相**，DB 是物化视图
- **进化没有 Matrix kernel 侧的运行时 mutation 路径**
- 回滚 = `git revert` + recompile，零新代码
- 审计链 = Git commit history + Matrix task/discussion（复用）

### 3.2 v0.3 进化 scope 窄化（用户锁定）

**v0.3 只支持 binding 级进化**：
- ✅ 改 priority / tags / maturity
- ✅ 给 room 加/删一个 path，**该 path 的 workflow_template 已存在**
- ✅ supersede / deprecate path

**v0.3 明确不支持**（延后）：
- ❌ 新建 cell / skill / node_template
- ❌ 新建 workflow_template（会要求新 cell）
- ❌ Composition（agent 从现有 cells 组合新 workflow）

**原因**：新能力创建需要人工深度 review（prompt 设计、测试、授权），自动化不可靠。

### 3.3 Compile 失败保护

Manifest 有语法/语义错 → compile 失败 → 旧 version 保持生效。Matrix compile 结果作为**云码 PR 的 required status check**，失败不能 merge。

## 4. Hibernation 模型（v0.3 新增 · 进程切换语言）

### 4.1 Task 状态扩展

```
  accepted ─→ running ─→ completed
                 │
                 ├─→ failed
                 │
                 └─→ hibernated ─(事件唤醒)─→ woken ─→ running
                       │
                       └─(超时 or 取消)─→ failed(reason=evolution_timeout)
```

新字段：
```sql
ALTER TABLE tasks ADD COLUMN
  hibernated_reason        text,
  hibernated_at            timestamptz,
  blocked_by_room_id       text,                    -- 等哪个 room 的新 version
  blocked_by_evolution_request_id text,
  hibernation_deadline     timestamptz,              -- 超时保护（默认 2h）
  wake_count               int DEFAULT 0,            -- 回归防御（上限 2）
  woken_at                 timestamptz;
```

### 4.2 进化触发流程（Task A + Task E）

```
Task A (原任务) → pre-route hook → verdict: request_evolution
    │ 写 evolution_requests 表
    │ Task A 状态 → hibernated
    │   blocked_by_room_id = this_room
    │   blocked_by_evolution_request_id = req-xxx
    │   hibernation_deadline = now + 2h
    │
    ├── 如果同 gap_hash 已有 evolution_request → Task A 挂到现有 req（幂等聚合）
    │
    └── 否则触发 Task E:
          task_type: evolve_room
          room: room-evolution-v1（预定义 meta-room）
          input: evolution_request.id + source_task_id + gap + closest_path
          
Task E workflow:
    node 1: cell-draft-manifest-diff     → 生成 diff
    node 2: cell-submit-pr                → 云码 PR create
    node 3: cell-trigger-discussion       → 开 discussion
    node 4: cell-await-approval           → 轮询 discussion resolved
    node 5: cell-merge-pr                 → 云码 PR merge
    node 6: cell-verify-compile           → 等 compile + register
    finish: emit event room_version_upgraded
              { room_id, old_version, new_version }

Scheduler (Matrix kernel 新模块):
    listen on event room_version_upgraded
    for task in tasks WHERE status='hibernated' AND blocked_by_room_id = event.room_id:
        if task.wake_count >= 2:
            task.status = 'failed' reason='evolution_did_not_resolve_fit'
            continue
        task.status = 'woken'
        task.wake_count += 1
        重新路由 → pre-route hook
```

### 4.3 边界保护（4 项）

| 边界 | 风险 | 防御 |
|---|---|---|
| **递归进化** | evolution room 自己触发 evolution → 死锁 | room-evolution-v1 **硬拒 pre_route_enabled=true**；kernel 级硬编 |
| **饥饿** | PR 永不批 → Task A 永久 hibernated | `hibernation_deadline` 默认 2h；超时 → failed |
| **并发重复提案** | N 个 task 同 gap → N 个 PR | evolution_requests 幂等 key `(room_id, gap_hash)`；同 gap 聚合 |
| **回归不收敛** | Task A 唤醒后仍不 fit | `wake_count` 上限 2 次，超过 fail |

**用户锁定参数**：
- `hibernation_deadline` 默认 **2h**（后续可 per-task 覆盖）
- `wake_count` 上限 **2 次**

### 4.4 room-evolution-v1 预定义

Matrix kernel 自带的 meta-room（启动时自动注册，不走 manifest 编译）：

```yaml
room_definition_id: room-evolution-v1
room_key: room-evolution
accepted_task_types: [evolve_room]
workflow_paths:
  - path_id: binding_only_evolution
    workflow_template_id: wf-binding-evolution-v1
    is_default: true
evolution:
  pre_route_enabled: false    # 硬禁，防递归
seat_policy:
  authorized: matrix_system_agent, trine (human override)
```

6 个 cell（draft/submit-pr/trigger-discussion/await-approval/merge-pr/verify-compile）是 Matrix 自带的基础设施单元。

## 5. Kernel Pre-Route Hook（v0.3 完整流）

### 5.1 流程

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

Step 4 (top score < 0.7):
        调 meta-worker（非行械）
        verdict: route | marginal_route | request_evolution

Step 5 决策:
        route / marginal_route → 正常 instance 创建
        request_evolution → 写 evolution_requests + Task 进 hibernated
                          + 触发 Task E（§4.2）
```

### 5.2 Meta-worker 合同（v0.3 LOCK）

**HTTP 服务**（独立部署，不是 Matrix kernel 一部分）：

```
POST <room.evolution.meta_worker_url>/decide
Headers:
  Authorization: Bearer <matrix_issued_jwt>   # D27 三元组发的短 TTL token
  Content-Type: application/json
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
  gap_description: "..."                       # 仅 request_evolution 填
}
Timeout: 3s default（room config 可覆盖）
```

### 5.3 Provider 四档

Room 的 `evolution.chooser_agent_tier`：
- `rule` — 完全不调 meta-worker；Step 3 低分直接 marginal_route
- `gemma` — meta-worker 用 Gemma Elemental MCP 后端
- `claude` — meta-worker 用 Claude API 后端
- `auto` — Gemma 返回 low-confidence / timeout 时升 Claude

### 5.4 失败兜底

Meta-worker 超时 / 5xx / schema 违规 → 走 baseline（top rule-score as marginal_route），不 block 路由。

## 6. 双源统计

### 6.1 auto_metrics / feedback_metrics（保留 v0.2 设计）

- `auto_metrics`：系统 event 驱动，客观
- `feedback_metrics`：caller 显式评分（从 D27 auth 头取身份，不信 body）
- 加 bayesian_lcb / rolling 7/30day / time_decayed_quality / failure_attribution

### 6.2 Recompile 时的 metrics 保留（v0.3 关键）

自编译模式下 room 每次 recompile，新 workflow_paths 带空 metrics。registrar.go 负责 **merge 现有 metrics 到新 spec**：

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

## 7. 新 Room 自带变律（v0.3 答复用户）

通过 Flow City manifest → Matrix compiler 链，新 room 天然自带变律。

| 层 | 默认状态 | 启用方式 |
|---|---|---|
| **Schema 层**（binding 字段存在）| **自动 on**（compiler emitter 强制填默认值）| 无需声明 |
| **Behavior 层**（pre-route hook 真运行）| **默认 off**（pre_route_enabled: false）| Manifest 加 evolution 块 |
| **统计层**（auto_metrics 采集）| **自动 on**（kernel event listener）| 无需声明 |
| **Node / cell 层** | **零代码**（cell 作者不参与变律）| — |

Room 作者不开变律：什么都不写。

开启变律：
```yaml
# manifest.yaml
room:
  id: ...
  evolution:
    pre_route_enabled: true
    chooser_agent_tier: auto
```

Cell 作者零侵入。

## 8. 依赖假设 inline（F5 LOCK）

原本引用但 repo 里不存在的 D15/D27/D32，v0.3 **inline** 到本文：

- **D15 Plugin 认证**（假设）：Matrix 有 `plugin_auth_registry`，对 area × room × agent 三元组发 token 控制调用权限。所有代码写路径（含变律 feedback）走此机制
- **D27 三元组身份**（已有实现）：`caller_id × framework × model` 作为 agent 识别单位。feedback_metrics.caller 字段存此三元组 concat
- **D32 Gemma 解耦**（假设）：Gemma Elemental MCP 独立 repo 发展；meta-worker `gemma` tier 调它
- **行械 scope**（inline）：行械 v1 只执行已确定的 workflow，不做 LLM 推理。meta-worker 不是行械

## 9. 自编译 × 云码联动

变律依赖云码（yunma）提供的底座：
- Gitea 存 manifest
- 云码 API create PR / merge PR
- 云码 webhook → Matrix recompile

**变律 + 云码 合并为同一工作链**：
- 云码 P0-P2（repo / workspace / PR / audit / review bridge）是变律 Phase A/B 的前置
- 变律 Phase C（自编译进化闭环）直接复用云码 infrastructure

工作量因此合并不独立计算（见 bianlu-phase-plan v0.3）。

## 10. 关键设计判断（v0.3 LOCK 汇总）

| 判断 | 决策 | 来源 |
|---|---|---|
| 决策位置 | kernel pre-route hook | F3 |
| Binding 持久化 | **内联 workflow_paths entry**（选项 A） | F1 v0.3 LOCK |
| path_id | 强制 mandatory | MEDIUM |
| 统计 | 双源 + recency + failure_attribution | MEDIUM |
| Chooser 职责 | 3 verdict only | F2 |
| Composition | 不入 v0.3，deferred v2-minor | Q1 |
| **能力新增** | **不入 v0.3**（新 cell/skill/workflow_template 需人工）| **用户 v0.3 锁** |
| 进化机制 | **manifest 自编译**（PR → recompile）| **v0.3 新** |
| Task 挂起 | **hibernated 状态 + scheduler 唤醒** | **v0.3 新** |
| hibernation_deadline | 默认 2h | 用户锁 |
| wake_count 上限 | 2 次 | 用户锁 |
| room-evolution-v1 | kernel 自带 meta-room，硬禁 pre_route_enabled | 防递归 |
| evolution_request 存储 | 独立 evolution_requests 表（不走 artifacts） | MEDIUM |
| PathHint 优先 | 绕过 hook 所有步骤 | LOW |
| Meta-worker 合同 | HTTP /decide + JWT + 3s timeout + 4-tier provider | LOW |
| 默认规则 or LLM | 规则优先，LLM 仅 fallback | adversary |
| 缺失 ADR | inline 假设 | F5 |
| 与云码关系 | **合并为同一工作链** | v0.3 新 |

## Version History

### v0.3 (2026-04-20)
- **框架重定位 §0**：Matrix = Flow City 2.0 实现层，变律走 compiler 管线
- **自编译 §3**：进化 = manifest diff + recompile（不是 kernel 运行时 mutation）
- **Hibernation 模型 §4**：Task A 挂起 + Task E 进化任务 + 事件唤醒（类 OS 进程切换）
- **用户 v0.3 锁**：能力新增（新 cell/skill/workflow_template）**不入 v0.3**
- **Scope 窄化 §3.2**：v0.3 仅支持 binding 级进化
- **room-evolution-v1 §4.4**：kernel 自带 meta-room 防递归
- **F1 LOCK**：binding 内联 workflow_paths
- **F5 LOCK**：D15/D27/D32/行械 scope 假设 inline
- **MEDIUM LOCK**：request_evolution → evolution_requests 独立表
- **LOW LOCK**：path_id mandatory / PathHint bypass / meta-worker 合同
- **Recompile metrics 保留 §6.2**：registrar.go 侧 merge 逻辑
- **云码联动 §9**：变律 + 云码 合并工作链

### v0.2 (2026-04-20)
- F2/F3/F4/F6/F7 ACCEPT；Composition deferred；双源统计加 recency

### v0.1 (2026-04-20)
- 初版 Draft，BLOCK verdict
