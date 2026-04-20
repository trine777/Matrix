# 变律 F1 · 技术方案（带 mermaid 图）

Version: `v0.3`
Date: `2026-04-20`
Status: `Reviewed — D-A/D-B 两条 Critical 已 5-seat 共识，可进 T2 实施`
Owner: `trine`
Layer: `agent-mesh / evolution / routing / technical`
Related:
  - [bianlu-routing.md v0.4](./bianlu-routing.md)（主 ADR）
  - [bianlu-routing-phase-plan.md v0.5](./bianlu-routing-phase-plan.md)（Phase 拆解）

---

## 1. F1 整体架构

```mermaid
flowchart LR
    subgraph SRC[Flow City Manifest YAML]
      M1[room manifest.yaml]
      M2[evolution 块<br/>workflows[].binding 字段]
    end

    subgraph COMP[Matrix Compiler<br/>internal/compiler/]
      P1[parser.go]
      P2[validator.go]
      P3[emitter.go]
      P4[registrar.go]
    end

    subgraph DB[Matrix DB]
      D1[(room_definitions<br/>workflow_paths: binding 内联)]
      D2[(evolution_requests)]
      D3[(task_instances<br/>+pre_route_verdict_snapshot)]
    end

    subgraph KERNEL[Matrix Kernel Runtime]
      K1[EnterRoom 路由入口]
      K2[Pre-Route Hook<br/>internal/service/variance/]
      K3[Event Aggregator]
    end

    subgraph EXT[外部依赖]
      MW[Meta-worker HTTP<br/>独立进程]
      GEMMA[Gemma Elemental MCP]
      CLAUDE[Claude API]
    end

    M1 --> P1
    P1 --> P2
    P2 --> P3
    P3 --> P4
    P4 --> D1
    M2 -.binding 内联.-> P3

    K1 --> K2
    K2 -->|读| D1
    K2 -.低置信回退.-> MW
    MW --> GEMMA
    MW --> CLAUDE
    K2 -->|verdict=request_evolution| D2
    K2 -->|snapshot| D3

    K1 --> K3
    K3 -.auto_metrics 事件聚合.-> D1

    style D1 fill:#e1f5ff
    style D2 fill:#fff4e1
    style D3 fill:#e8ffe8
    style K2 fill:#ffe1e1
    style MW fill:#f0e1ff
```

**核心分层**：
- **上**：Flow City manifest（变律 binding 字段在此声明）
- **中**：Matrix compiler（manifest → DB 的固化管道，F1 改 4 个 Go 文件）
- **下**：Matrix kernel runtime（F1 新加 pre-route hook + event aggregator）
- **外挂**：meta-worker 作 LLM 推理后端

---

## 2. 数据模型变更

```mermaid
erDiagram
    room_definitions ||--o{ workflow_paths_entries : "JSONB 数组"
    workflow_paths_entries {
        string path_id PK "强制 mandatory"
        string workflow_template_id FK
        string label
        bool is_default
        int priority "F1 新增 default 10"
        stringArray tags "F1 新增"
        string maturity "F1 新增 stable/experimental/deprecated"
        string supersedes "F1 新增"
        string superseded_by "F1 新增"
        timestamp added_at "F1 新增 auto fill"
        json auto_metrics "F1 新增 运行时写"
        json feedback_metrics "F1 新增 API 写"
    }

    room_definitions ||--o| evolution_block : "room.evolution"
    evolution_block {
        bool pre_route_enabled "default false"
        string chooser_agent_tier "rule|gemma|claude|auto"
        string meta_worker_url
        string on_request_fallback "fail|marginal default marginal"
    }

    evolution_requests {
        string request_id PK
        string room_definition_id FK
        string gap_hash "sha1_hex(path+desc)[:16]"
        string gap_description
        string closest_path_id
        string recommended_kind "add_binding|modify_binding"
        string meta_worker_reasoning
        string status "open|resolved|rejected"
        stringArray source_task_ids "聚合命中 task · cap=50 滚动保留最新"
        int seen_count "命中次数 · 真计数不受 cap 影响"
        timestamp first_seen_at
        timestamp last_seen_at
        string resolved_by
        timestamp resolved_at
        string resolution_note
        string rejection_reason
        timestamp created_at
    }

    task_instances ||--o| pre_route_verdict_snapshot : "JSONB 字段"
    pre_route_verdict_snapshot {
        string verdict "route|marginal_route|request_evolution"
        string chosen_path_id
        string reasoning
        stringArray warnings
        json scored_bindings
        string evolution_request_id "仅 request_evolution"
        string fallback_applied "仅 F1 模式"
    }
```

**字段来源**：
- `workflow_paths_entries` 的 7 个新字段：Flow City manifest 声明 + compiler emitter 填默认
- `evolution_block` 4 字段：Flow City manifest `room.evolution` 块
- `evolution_requests` 完整新表：F1 migration
- `pre_route_verdict_snapshot`：task_instances 现有 `audit_meta` JSONB 扩展（不新加列）

---

## 3. A1 Compiler 管线改动

```mermaid
flowchart TD
    Start[开发者写 manifest.yaml] --> Parser{parser.go}
    Parser -->|yaml unmarshal| Manifest[Manifest IR]

    Manifest --> Validator{validator.go}
    Validator -->|A1 新校验| V1[path_id mandatory 检查]
    Validator -->|A1 新校验| V2[binding 字段类型校验]
    Validator -->|A1 新校验| V3[maturity ∈ stable/experimental/deprecated]
    Validator -->|A1 新校验| V4[evolution.tier ∈ rule/gemma/claude/auto]

    V1 --> Resolver[resolver.go 不变]
    V2 --> Resolver
    V3 --> Resolver
    V4 --> Resolver

    Resolver --> Emitter{emitter.go<br/>L253-L258 扩展}
    Emitter -->|A1 新增| E1[priority = coalesce ws.Priority, 10]
    Emitter -->|A1 新增| E2[tags = coalesce ws.Tags, emptyArr]
    Emitter -->|A1 新增| E3[maturity = coalesce ws.Maturity, stable]
    Emitter -->|A1 新增| E4[added_at = now.UTC.RFC3339]
    Emitter -->|A1 新增| E5[auto_metrics, feedback_metrics = emptyObj]

    E1 --> RoomYAML[build/room/xxx.yaml]
    E2 --> RoomYAML
    E3 --> RoomYAML
    E4 --> RoomYAML
    E5 --> RoomYAML

    RoomYAML --> Registrar{registrar.go<br/>A4 merge 逻辑}
    Registrar -->|POST /api/admin/register-room| Matrix[(Matrix DB<br/>room_definitions)]
    Registrar -.存量 metrics 保留.-> Matrix

    style Validator fill:#ffe1e1
    style Emitter fill:#ffe1e1
    style Registrar fill:#ffe1e1
```

**3 个 Go 文件改动范围（A1）**：

- `internal/compiler/ir.go`：WorkflowDecl 加 7 字段 + RoomDecl 加 EvolutionDecl
- `internal/compiler/validator.go`：4 条新校验规则
- `internal/compiler/emitter.go L253-L258`：wfPaths 构造多拼 5 类默认字段

**A4 registrar 变动**：detect existing room → merge auto_metrics/feedback_metrics 到新 spec（避免 recompile 时 metrics 被清零）

**存量 migration（A1 配套，不是自动）**：

```sql
-- 一次性脚本，DB migration 017
UPDATE room_definitions
SET workflow_paths = jsonb_agg(
  entry || jsonb_build_object(
    'priority', COALESCE(entry->>'priority', '10')::int,
    'tags', COALESCE(entry->'tags', '[]'::jsonb),
    'maturity', COALESCE(entry->>'maturity', 'stable'),
    'added_at', COALESCE(entry->>'added_at', NOW()::text),
    'auto_metrics', COALESCE(entry->'auto_metrics', '{}'::jsonb),
    'feedback_metrics', COALESCE(entry->'feedback_metrics', '{}'::jsonb)
  )
)
FROM jsonb_array_elements(workflow_paths) entry
WHERE workflow_paths IS NOT NULL;
```
- 存量 room 不需要重 compile 即可有默认 binding 字段
- migration 幂等（有字段则 COALESCE 保留）

---

## 4. Task 路由完整时序（happy path）

```mermaid
sequenceDiagram
    autonumber
    actor Agent as Agent/User
    participant API as Matrix API
    participant Kernel as Kernel route engine<br/>EnterRoom
    participant Hook as Pre-Route Hook<br/>chooser.go
    participant MW as Meta-worker
    participant DB as Matrix DB
    participant Inst as Task Instance

    Agent->>API: POST /api/task with PathHint? and room_key
    API->>Kernel: EnterRoom(task)

    Kernel->>DB: 拉 room.workflow_paths + evolution
    DB-->>Kernel: 带 binding 的 workflow_paths

    alt room.evolution.pre_route_enabled = false
        Kernel->>Inst: 按 is_default path 创建 instance（现行逻辑）
    else pre_route_enabled = true
        Kernel->>Hook: choose(task, bindings)

        alt task.input.PathHint 存在
            Hook->>Hook: 校验 PathHint 指向的 path_id
            alt PathHint 不存在
                Hook-->>Kernel: error hint_path_not_found<br/>Task failed
            else PathHint.maturity = deprecated
                Hook->>Hook: 降级到 rule scoring<br/>(warn: hint_deprecated)
            else
                Hook-->>Kernel: verdict=route (by hint)
            end
        else
            Hook->>Hook: Deterministic scoring<br/>score = priority*0.2 + tag_overlap*0.3<br/>+ bayesian_lcb*0.3 + feedback*0.2<br/>- maturity_penalty

            alt top.score >= 0.7
                Hook-->>Kernel: verdict=route (rule only)
            else 0.4 <= top.score < 0.7 AND tier != rule
                Hook->>MW: POST /decide<br/>Bearer JWT, configurable timeout
                alt MW 超时/5xx
                    Hook-->>Kernel: verdict=marginal_route (baseline top rule score)
                else
                    MW-->>Hook: verdict + reasoning
                end
            else 0.4 <= top.score < 0.7 AND tier = rule
                Hook-->>Kernel: verdict=marginal_route (no_strong_fit warn)
            else top.score < 0.4 AND tier = rule
                Hook-->>Kernel: verdict=request_evolution (rule only)
            else top.score < 0.4 AND tier != rule
                Hook->>MW: POST /decide (与 0.4-0.7 段共用路径)
                MW-->>Hook: verdict + reasoning / baseline
            end
        end

        alt verdict = route or marginal_route
            Kernel->>Inst: 创建 instance<br/>写 pre_route_verdict_snapshot
        else verdict = request_evolution
            Hook->>DB: 构造 gap_hash<br/>UPSERT evolution_requests<br/>(room_id, gap_hash) unique while open
            DB-->>Hook: request_id

            alt room.evolution.on_request_fallback = marginal (default)
                Kernel->>Inst: 按 top rule score 创建 instance<br/>snapshot.fallback_applied = marginal
            else on_request_fallback = fail
                Kernel-->>Agent: Task failed<br/>reason=request_evolution_pending
            end
        end
    end

    Inst-->>Agent: instance_id + contract
```

---

## 5. Pre-Route Hook 决策树

```mermaid
flowchart TD
    Start[task 进 room] --> E0{pre_route_enabled?}
    E0 -->|false| Legacy[现行路由：is_default]
    E0 -->|true| S1[拉 workflow_paths bindings]

    S1 --> S2{PathHint 存在?}
    S2 -->|yes| Direct[直接 route 到 PathHint]
    S2 -->|no| S3[计算 rule score<br/>每个 binding]

    S3 --> T1{top.score >= 0.7?}
    T1 -->|yes| Route1[verdict=route]

    T1 -->|no| T2{0.4 <= top.score < 0.7?}
    T2 -->|yes + tier=rule| Marginal1[verdict=marginal_route<br/>no_strong_fit warn]
    T2 -->|yes + tier auto or gemma/claude| MW1[调 meta-worker]

    T2 -->|top.score < 0.4 AND tier=rule| Reqv1[verdict=request_evolution<br/>rule only]
    T2 -->|top.score < 0.4 AND tier != rule| MW1

    MW1 --> MWR{meta-worker 响应?}
    MWR -->|timeout or 5xx| Baseline[baseline: verdict=marginal_route<br/>top rule score]
    MWR -->|verdict=route| Route2[verdict=route]
    MWR -->|verdict=marginal_route| Marginal2[verdict=marginal_route]
    MWR -->|verdict=request_evolution| Reqv2[verdict=request_evolution<br/>with gap_description]

    Route1 --> Inst[创建 instance<br/>写 snapshot]
    Marginal1 --> Inst
    Route2 --> Inst
    Marginal2 --> Inst
    Baseline --> Inst
    Direct --> Inst

    Reqv1 --> Req[写 evolution_requests<br/>UPSERT by gap_hash]
    Reqv2 --> Req

    Req --> FB{on_request_fallback?}
    FB -->|marginal default| Inst2[创建 instance with top rule<br/>snapshot.fallback_applied=marginal]
    FB -->|fail| Fail[Task failed<br/>reason=request_evolution_pending]

    style E0 fill:#fff4cc
    style S2 fill:#fff4cc
    style T1 fill:#fff4cc
    style T2 fill:#fff4cc
    style MWR fill:#fff4cc
    style FB fill:#fff4cc
    style Reqv1 fill:#ffd6d6
    style Reqv2 fill:#ffd6d6
    style Fail fill:#ffd6d6
```

---

## 6. A2 Auto Metrics 采集管道

```mermaid
sequenceDiagram
    autonumber
    participant Worker as 行械 / seat
    participant Kernel as Matrix Kernel<br/>task lifecycle
    participant EventBus as Internal Event Bus
    participant Aggregator as Metrics Aggregator
    participant DB as Matrix DB

    Worker->>Kernel: submit_artifact + finish_node
    Kernel->>Kernel: 检测 workflow 整体完成
    Kernel->>EventBus: emit workflow_run_ended<br/>{room_id, path_id, success, duration_ms, failure_kind?}

    EventBus->>Aggregator: 订阅 workflow_run_ended

    Aggregator->>Aggregator: 1. runs_total++
    Aggregator->>Aggregator: 2. success_count++ or failure_count++<br/>by success flag
    Aggregator->>Aggregator: 3. failure_attribution 归因<br/>design_failure / external_failure / unknown

    Aggregator->>DB: UPDATE room_definitions<br/>workflow_paths[i].auto_metrics<br/>JSONB patch

    Note over Aggregator,DB: 每小时批处理计算:

    Aggregator->>Aggregator: 4. bayesian_lcb = Wilson LCB<br/>conf=95%
    Aggregator->>Aggregator: 5. rolling_7day_success_rate<br/>rolling_30day_success_rate
    Aggregator->>Aggregator: 6. p50 / p95 latency

    Aggregator->>DB: UPDATE auto_metrics<br/>(derived fields)
```

**Failure kind 归因规则**：

```mermaid
flowchart LR
    Fail[task 失败] --> Check{failure.origin?}
    Check -->|contract.output 不满足| D1[design_failure<br/>扣 workflow 分]
    Check -->|MCP grant missing| D2[external_failure<br/>不扣]
    Check -->|LLM outage / 5xx| D2
    Check -->|seat timeout| D2
    Check -->|无可识别标签| D3[unknown<br/>保守不扣]

    style D1 fill:#ffcccc
    style D2 fill:#cce5ff
    style D3 fill:#ffeecc
```

---

## 7. A3 Feedback API 流程

```mermaid
sequenceDiagram
    autonumber
    actor Agent as Agent / User
    participant API as POST /api/workflow/{room_id}/path/{path_id}/feedback
    participant Auth as Auth middleware
    participant DB as Matrix DB

    Agent->>API: POST body={quality_score, usefulness_score, issue?, suggestion?}
    Agent->>API: Headers: Authorization: Bearer + X-Caller-ID + X-Agent-ID

    API->>Auth: 校验 JWT + 提取 caller
    Auth->>Auth: caller = caller_id × framework × model<br/>(D27 三元组)
    Auth-->>API: caller identity

    API->>DB: SELECT existing feedback<br/>WHERE path_id = ... AND caller = ...

    alt 已有同 caller 记录
        API->>DB: UPDATE (same caller 只保最新)
    else 新 caller
        API->>DB: INSERT new feedback row
    end

    DB->>DB: 重算 quality_score average<br/>time_decayed_quality<br/>sample_count++<br/>endorsed_by 加入 caller

    API-->>Agent: 200 OK { updated: true }

    Note over API,DB: caller 从 auth 上下文取，<br/>不信 request body 里的字段
```

---

## 8. Evolution Request 生命周期

```mermaid
stateDiagram-v2
    [*] --> open: 新 chooser 产出<br/>request_evolution

    open --> open: 同 gap_hash 再命中<br/>append source_task_ids<br/>seen_count++<br/>last_seen_at=now
    note right of open: UNIQUE INDEX<br/>(room_id, gap_hash)<br/>WHERE status=open

    open --> resolved: POST /resolve<br/>{resolution_note}<br/>resolved_by=auth<br/>resolved_at=now
    open --> rejected: POST /reject<br/>{rejection_reason}<br/>resolved_by=auth<br/>resolved_at=now

    resolved --> [*]: 历史保留不删
    rejected --> [*]: 历史保留不删

    note left of [*]
      resolved/rejected 后
      相同 gap_hash 再出现
      → 建新 open 行
    end note
```

---

## 9. F1 → F2 切换（on_request_fallback vs hibernate_on_request）

```mermaid
flowchart TB
    subgraph F1["F1 ship 后的行为（当前目标）"]
        F1C[chooser 出 request_evolution]
        F1C --> F1R{room config<br/>on_request_fallback}
        F1R -->|marginal default| F1M[Task 按 top rule 创建 instance<br/>marginal 兜底]
        F1R -->|fail| F1F[Task failed]
        F1M --> F1E[evolution_request 存表]
        F1F --> F1E
        F1E --> F1H[运维看板查<br/>人工 resolve/reject<br/>手改 manifest PR]
    end

    subgraph F2["F2 ship 后的行为（未来）"]
        F2C[chooser 出 request_evolution]
        F2C --> F2R{room config<br/>hibernate_on_request}
        F2R -->|false 兼容 F1| F2Same[行为同 F1]
        F2R -->|true 灰度开| F2H[Task 进 hibernated<br/>blocked_by_evolution_request_id]
        F2H --> F2E[evolution_request 存表 + scheduler 消费]
        F2E --> F2Auto[Task E 自动跑<br/>room-evolution-v1]
        F2Auto --> F2Wake[完成 → emit room_version_upgraded<br/>Task A 唤醒]
    end

    F1 -.完整 ship + 1-2 周观察.-> F2

    style F1 fill:#e8f5ff
    style F2 fill:#fff0e8
    style F1H fill:#ffe8d6
    style F2Auto fill:#d6f5e8
```

**config 字段优先级（F1/F2 共存期）**：

| `hibernate_on_request` | `on_request_fallback` | 实际行为 |
|---|---|---|
| unset / false | marginal (default) | F1 marginal 兜底 |
| unset / false | fail | F1 fail |
| true | 任意值（忽略） | F2 hibernate（`on_request_fallback` 仅在 hibernate=false 时生效）|

- `hibernate_on_request` **优先级高**；置 true 时 `on_request_fallback` 字段被忽略，compiler validator 只 warn 不 error（兼容灰度）
- F1 ship 时 DB 只有 `on_request_fallback`，`hibernate_on_request` 字段由 F2 migration 新增

---

## 9a. Task 重试时的 hook 触发语义

```mermaid
flowchart TD
    Fail[task 执行中失败] --> R{重试策略}
    R -->|same instance retry<br/>保持 path_id| A[不重走 hook<br/>按原 snapshot.chosen_path_id 重跑]
    R -->|new task submit<br/>业务层触发| B[当作新 task<br/>重新走 EnterRoom + hook]

    A --> A1[运行时状态保留<br/>避免路由飘]
    B --> B1[能吃到新 auto_metrics<br/>可走到 evolution 已 resolve 的新 path]

    style A fill:#e8f5ff
    style B fill:#fff0e8
```

**F1 锁定**：重试 = 保持原 `chosen_path_id`，**不**因为 auto_metrics 飘了就换路由。若用户希望吃到新路径，业务层 submit 新 task。snapshot 里的 `chosen_path_id` 即是 instance 的身份绑定。

---

## 10. F1 实施任务分解（T2-T7）

```mermaid
gantt
    title F1 变律 Phase A+B 实施（10-11.5d）
    dateFormat YYYY-MM-DD
    section Phase A
    T2 A1 Compiler binding 扩展 (1-1.5d)    :t2, 2026-04-21, 2d
    T3 A2 auto_metrics pipeline (2-3d)       :t3, after t2, 3d
    T4 A3+A4 feedback + merge (1.5d)         :t4, after t2, 2d
    section Phase B
    T5 B1 pre-route hook rule (1.5d)         :t5, after t3, 2d
    T6 B2 meta-worker 合同 (2d)              :t6, after t5, 2d
    T7 B3+B4+B5 wiring + requests + fallback (1d)  :t7, after t6, 1d
```

---

## 11. Meta-worker 外部服务最简实现

```mermaid
sequenceDiagram
    autonumber
    participant Matrix as Matrix pre-route hook
    participant MWHTTP as Meta-worker HTTP /decide
    participant Router as Provider Router
    participant Gemma as Gemma Elemental MCP<br/>http://localhost:8766
    participant Claude as Claude API

    Matrix->>MWHTTP: POST /decide<br/>Auth: Bearer matrix_jwt<br/>{task, scored_bindings, room_context}

    MWHTTP->>Router: 按 room.evolution.chooser_agent_tier 分派

    alt tier=gemma
        Router->>Gemma: mcp call structure_intent<br/>格式化 task → verdict
        Gemma-->>Router: parsed verdict
    else tier=claude
        Router->>Claude: POST /v1/messages<br/>Claude-Opus
        Claude-->>Router: reasoning + verdict
    else tier=auto
        Router->>Gemma: mcp call
        alt Gemma low confidence or timeout
            Router->>Claude: fallback
            Claude-->>Router: verdict
        else
            Gemma-->>Router: verdict
        end
    end

    Router-->>MWHTTP: verdict + reasoning + warnings

    MWHTTP-->>Matrix: 200 OK<br/>{verdict, chosen_path_id, reasoning, gap_description?}

    Note over Matrix,MWHTTP: 3s timeout<br/>超时 → baseline fallback
```

**Meta-worker 的最简形态**：可以就是 Matrix 源码里一个小 HTTP 服务（不必独立进程），但逻辑隔离。

---

## 12. 关键文件路径一览

| 修改 / 新增 | 文件 | 变更类型 |
|---|---|---|
| 修 | `internal/compiler/ir.go` | 加 EvolutionDecl + WorkflowDecl 7 字段 |
| 修 | `internal/compiler/validator.go` | 加 4 条 binding 校验 |
| 修 | `internal/compiler/emitter.go` L253-L258 | wfPaths 多拼 binding 默认 |
| 修 | `internal/compiler/registrar.go` | metrics merge 逻辑 |
| 新 | `internal/service/variance/chooser.go` | rule 层 scoring + PathHint bypass |
| 新 | `internal/service/variance/metaworker.go` | HTTP client + 4-tier provider |
| 新 | `internal/service/variance/aggregator.go` | auto_metrics 聚合 |
| 修 | `internal/service/plugin.go` L1738-L1799 EnterRoom | 接入 pre-route hook |
| 新 | `internal/api/http/feedback.go` | feedback API 端点 |
| 新 | `internal/api/http/evolution_requests.go` | 看板 CRUD 端点 |
| 新 | DB migration | evolution_requests 表 + task_instances 扩展 |
| 新 | `internal/service/variance/` 单测 | chooser / scoring / metaworker |

---

## 13. Gemma v0.1 review 后的修订 + 仍待讨论

### v0.2 已修订（6 条）

| # | Gemma finding | 修订 |
|---|---|---|
| 1 | §4 sequence 与 §5 决策树低分段不对齐 | §4 sequence 改为与 §5 一致：`< 0.4` 走 request_evolution（rule tier）或 MW（非 rule）|
| 2 | PathHint 校验回退未定义 | §4 sequence 加 3 分支：path 不存在→fail / deprecated→降级 rule / ok→直 route |
| 3 | Task 重试时机未定义 | 新增 §9a：重试保持原 path_id 不重走 hook；业务层 submit 新 task 才重走 |
| 4 | source_task_ids 无截断 | §2 ER 加 cap=50 滚动保留最新（seen_count 不受 cap 影响）|
| 5 | 存量 migration 缺 | §3 加 migration 017 SQL 示例（jsonb_set 批量填默认字段）|
| 6 | F1/F2 config 字段优先级冲突 | §9 加优先级表：`hibernate_on_request` 高于 `on_request_fallback` |

### 已讨论（5-seat R1+R2 · session inst-6f197febffeb5f0d3aee2a04）

**D-A 决议：A3-simplified + feature-flag**

- 新建 `metrics_events (event_id, room_id, path_id, event_type, payload jsonb, ts)`，INSERT-only
- finish_node / feedback / hourly_batch 3 写入点改写 metrics_events
- 新 cron `cmd/metrics_materializer`：hourly + admin 触发 refresh，FOR UPDATE SKIP LOCKED 聚合后一次 patch 回 `room_definitions.workflow_paths[i].auto_metrics`
- `auto_metrics` 降级为**缓存字段**（非真源），新增 `materialized_at`；pre-route hook 读到 stale (>=2h) 时不做系数降级（F1 初期相信缓存，等 1 月数据再调）
- **feature-flag `metrics.events_backed`**：默认 false（走旧 JSONB UPDATE + pg_advisory_xact_lock MVP），灰度开为 true
- 工作量：1d

**D-B 决议：B2 + B3-lite（复用 evolution_requests）**

- B2 pre-route hook score 0.4-0.7 时 enqueue `pre_route_decide_requested` event，现有 scheduler 加 handler 调 MW → 回写 `pre_route_decide_completed`（复用 task_lifecycle_events + scheduler 模式，不建新异步框架）
- Instance 已按 baseline 建并跑；MW verdict **只写 snapshot + 对下一个同 input_hash task 生效**（走缓存），不 retroactively 改当前 instance
- B3-lite 缓存表 `pre_route_decisions (input_hash char(16) PK, verdict jsonb, created_at, ttl_expires_at)`；hit 未过期则跳过 MW
- F1 ship 后观察 2 周，cache_hit_rate < 20% → v0.2 废弃 B3；> 40% 才保留
- tier 分级（B4）延到 v0.2，F1 只开 gemma tier
- 工作量：1d

**合计增 2d**，F1 Phase A+B 从 10-11.5d → 12-13.5d，< 20% 预算加成。

### R2 共识条件（4/4 seat 同意）

1. metrics_materializer 必须 feature-flag（critic 要求）
2. pre_route_decisions 缓存 mandatory 挂监控（hit_rate / MW_call_count / p95_latency）；观察期 metric 作 v0.2 决策依据
3. stale 降级系数不拍脑袋，F1 初期不用

---

## Version History

### v0.3 (2026-04-20) — 5-seat 讨论决议 D-A/D-B
- inst-6f197febffeb5f0d3aee2a04 · 4/4 seat R1+R2 共识
- D-A: A3-simplified + feature-flag `metrics.events_backed`
- D-B: B2 异步 decide + B3-lite pre_route_decisions 缓存（复用 evolution_requests 语义）
- 3 条约束条件（feature-flag / cache 监控 / stale 不降级 F1 初期）
- 增 2d，F1 总 12-13.5d

### v0.2 (2026-04-20) — Gemma review 修订
- Gemma PARTIAL verdict，5 维度审评
- 修订 6 条明确 bug（§2/§3/§4/§9 + 新增 §9a）
- 标记 2 条 Critical 进讨论（JSONB 并发 / meta-worker timeout）

### v0.1 (2026-04-20)
- 初版 F1 技术方案，12 个 mermaid 图覆盖架构/数据/管线/时序/决策/状态/甘特
- 基于 bianlu-routing.md v0.4 + bianlu-routing-phase-plan.md v0.5
- 目的：视觉化技术方案，便于评审
