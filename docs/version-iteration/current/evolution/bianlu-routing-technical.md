# 变律 F1 · 技术方案（带 mermaid 图）

Version: `v0.1`
Date: `2026-04-20`
Status: `Draft — F1 实施细节图示版`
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
        stringArray source_task_ids "聚合命中 task"
        int seen_count "命中次数"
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
            Hook->>Hook: bypass, 选 PathHint 指定的 path_id
            Hook-->>Kernel: verdict=route (by hint)
        else
            Hook->>Hook: Step 3 Deterministic scoring<br/>score = priority*0.2 + tag_overlap*0.3<br/>+ bayesian_lcb*0.3 + feedback*0.2<br/>- maturity_penalty

            alt top.score >= 0.7
                Hook-->>Kernel: verdict=route (rule only)
            else top.score < 0.7 AND tier != rule
                Hook->>MW: POST /decide<br/>Bearer JWT, 3s timeout
                alt MW 超时/5xx
                    Hook-->>Kernel: verdict=marginal_route (baseline top rule score)
                else
                    MW-->>Hook: verdict + reasoning
                end
            else top.score < 0.7 AND tier = rule
                Hook-->>Kernel: verdict=marginal_route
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

## Version History

### v0.1 (2026-04-20)
- 初版 F1 技术方案，12 个 mermaid 图覆盖架构/数据/管线/时序/决策/状态/甘特
- 基于 bianlu-routing.md v0.4 + bianlu-routing-phase-plan.md v0.5
- 目的：视觉化技术方案，便于评审
