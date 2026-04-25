---
aliases: [DIAGRAMS, "图全集", "架构图汇总"]
tags: [moc, diagrams, architecture]
date: 2026-04-25
---

# Matrix · 架构图全集（Diagrams Catalog）

> 仓库内所有 mermaid 图集中本文件。**镜像视图**——源仍在各原文件，此处复制可视，方便浏览与维护对照。
>
> **用法**：找图先来此；改图回到源文件改（single source of truth）；本文件靠人工或脚本周期回灌（参见尾部维护说明）。

## 目录

**一、器官钉自身**（NailForge harness_engineering，7 张）
1. [系统上下文](#1-系统上下文-钉子在哪给谁用)
2. [8 原子组件 + 4 维并设](#2-8-原子组件--4-维并设)
3. [内容面流转 L→K→D→M](#3-内容面流转-l-k-d-m)
4. [一次锻造序列](#4-一次锻造序列)
5. [失败 → 演化回路](#5-失败--演化回路)
6. [三层架构（ContextHarness）](#6-三层架构-contextharness)
7. [4 项原料关系](#7-4-项原料关系)

**二、Claude Code Plugin Harness**（S0.3 run，14 张）
8. [Plugin 系统上下文](#8-plugin-系统上下文)
9. [Component 视图](#9-component-视图)
10. [Data Flow（submit-artifact）](#10-data-flowsubmit-artifact)
11. [Sequence（Pull Daemon 全链路）](#11-sequencepull-daemon-全链路)
12. [Phase Gantt](#12-phase-gantt)
13. [ADMISSION 接入序列](#13-admission-接入序列)
14. [Trace 流图](#14-trace-流图)
15. [9 原则关系图](#15-9-原则关系图)
16. [Quality Score 公式可视化](#16-quality-score-公式可视化)
17. [TD 流图](#17-td-流图)
18. [Hook · admission_check](#18-hook--admission_check)
19. [Hook · pre_action](#19-hook--pre_action)
20. [Hook · pre_commit](#20-hook--pre_commit)
21. [Hook · pre_release](#21-hook--pre_release)
22. [Hook · on_violation](#22-hook--on_violation)

---

# 一、器官钉自身（harness_engineering S0.3）

> Source: `/Users/trine/windborneos/NailForge/warehouse/backend_forge/harness_engineering/architecture.md`

## 1. 系统上下文（钉子在哪给谁用）

`flowchart LR` · 钉冶坊 / 外部产物 / Matrix 三 subgraph

```mermaid
flowchart LR
    user[👤 仓库主人/Agent]
    repo[(目标仓库<br/>需要被装上 harness)]

    subgraph 钉冶坊[钉冶坊 NailForge]
        manifest[manifests/<br/>backend_forge.yaml]
        organ[harness_engineering<br/>器官钉 S0.3]
        materials[materials/fulltext/<br/>4 份原料]
        warehouse[warehouse/<br/>backend_forge/]
        organ -.读取.-> materials
        organ -.归属.-> warehouse
        manifest -.编译入口.-> organ
    end

    subgraph 外部产物[harness 产物]
        agents[AGENTS.md]
        arch[ARCHITECTURE.md]
        plans[PLANS.md]
        mk[Makefile.harness]
        scripts[scripts/harness/*.sh]
        ci[.github/workflows/<br/>harness.yml]
        obs[OBSERVABILITY.md]
        gp[golden-principles.md]
    end

    subgraph Matrix[Matrix 执行层]
        room[backend_forge_room]
        agent_worker[Agent Worker<br/>跑 9 原子]
        compile[Room Compiler<br/>读 warehouse/]
    end

    user -- "锻一套 harness 给我这个 repo" --> Matrix
    Matrix --> compile
    compile --> warehouse
    warehouse --> room
    room --> agent_worker
    agent_worker -. 调用 organ_nail .-> organ
    agent_worker --> 外部产物
    外部产物 -- 落到目标仓库 --> repo

    style organ fill:#445A7A,color:#fff
    style 外部产物 fill:#fff8e1
```

**Source**: `architecture.md` § 1 (L13)

---

## 2. 8 原子组件 + 4 维并设

`flowchart TD` · 修正 yaml `formula` 字符串看不出并设结构的视觉缺失

```mermaid
flowchart TD
    Start([输入: 仓库 brief])
    a1[a1 accept_repo_brief<br/>生·接需求]
    a2[a2 baseline_scan<br/>构·盘点 9 实践覆盖]

    subgraph Parallel[a3-a6 · 4 维并设设计]
        direction LR
        a3[a3 design_knowledge_base<br/>构·AGENTS/ARCH/PLANS]
        a4[a4 design_command_surface<br/>构·Makefile/scripts/CI]
        a5[a5 design_observability<br/>构·trace_id/log/checkpoints]
        a6[a6 design_discipline<br/>构·principles/score/debt/lint]
    end

    a7{a7 self_audit_9_practices<br/>判·9 实践 + 三层 + 渐进披露}
    a8[a8 assemble_harness_artifacts<br/>変·组装 10+ 文件包]
    End([输出: harness_bundle + rollout_plan])

    Start --> a1 --> a2
    a2 --> a3 & a4 & a5 & a6
    a3 & a4 & a5 & a6 --> a7
    a7 -- pass --> a8 --> End
    a7 -. fail .-> Parallel

    style Parallel fill:#f5f5f5,stroke:#888,stroke-dasharray: 5 5
    style a7 fill:#fff8e1
    style a8 fill:#445A7A,color:#fff
```

**Source**: `architecture.md` § 2 (L72)

---

## 3. 内容面流转 L K D M

`flowchart LR` · 4 泳道分别对应 L/K/D/M 域，标 3 处桥接

```mermaid
flowchart LR
    subgraph L[L 域 · 语言层]
        a1L[a1 brief]
    end
    subgraph K[K 域 · 知识层]
        a2K[a2 baseline_inventory<br/>+ 9 实践覆盖矩阵]
    end
    subgraph D[D 域 · 数据规格层]
        a3D[a3 kb_spec]
        a4D[a4 cmd_spec]
        a5D[a5 obs_spec]
        a6D[a6 discipline_spec]
        a7D[a7 audit_verdict]
    end
    subgraph M[M 域 · 媒介产物层]
        a8M[a8 harness_bundle<br/>10+ 文件]
    end

    a1L ==L→K 桥接==> a2K
    a2K ==K→D 桥接==> a3D & a4D & a5D & a6D
    a3D & a4D & a5D & a6D --> a7D
    a7D ==D→M 桥接==> a8M

    style L fill:#e3f2fd
    style K fill:#fff3e0
    style D fill:#e8f5e9
    style M fill:#fce4ec
```

**Source**: `architecture.md` § 3 (L109)

---

## 4. 一次锻造序列

`sequenceDiagram` · runner / Gemma / family_map / output 四方

```mermaid
sequenceDiagram
    actor User as 用户/Agent
    participant Runner as run_harness_engineering.py
    participant Gemma as Gemma (mlx)
    participant Family as harness_engineering<br/>family_map.yaml
    participant Output as docs/harness_<br/>engineering_for_<br/>nailforge.md

    User->>Runner: 给 brief（仓库现状+痛点）
    Runner->>Family: 读 8 颗 action_nail 顺序

    loop 每颗 atom（a1..a8）
        Runner->>Family: 加载 atom yaml + prompt
        Runner->>Gemma: POST /v1/chat/completions
        Gemma-->>Runner: JSON output
        Runner->>Runner: parse_json_lenient
        alt 解析失败（如 a8 ``` 嵌套）
            Runner->>Output: 落 debug 文件
            Note over Runner,Gemma: FM-01 触发：<br/>修 prompt 加禁词后重跑
            Runner->>Gemma: 重发请求
        end
    end

    Runner->>Output: 写 architecture/AGENTS/Makefile/...<br/>15 文件 + 三阶 rollout
    Output-->>User: 交付（人 review 后落到目标仓库）
```

**Source**: `architecture.md` § 4 (L148)

---

## 5. 失败 → 演化回路

`flowchart LR` · failure_modes 的反哺路径

```mermaid
flowchart LR
    forge[执行验证<br/>dogfood 跑 organ_nail]
    fail[(失败发生)]
    fm[failure_modes<br/>字段 FM-NN]
    patch_atom[原子级 patch<br/>改 atom prompt]
    patch_runner[runner 级 patch<br/>scripts/run_*.py]
    patch_schema[schema 级 patch<br/>下个 S 版本]
    audit[a7 self_audit<br/>下次 forge 阻挡]
    review[reviewer 翻 yaml<br/>看 FM 历史]

    forge --> fail
    fail -- 沉淀 --> fm
    fm -- 立即 --> patch_atom
    fm -- 立即 --> patch_runner
    fm -- 累积 --> patch_schema
    patch_atom --> audit
    fm -.可读.-> review
    audit -. 防同类再发 .-> forge

    style fm fill:#445A7A,color:#fff
    style fail fill:#ffcdd2
```

**Source**: `architecture.md` § 5 (L184)

---

## 6. 三层架构 ContextHarness

`flowchart TB` · Interfaces / Services / Primitives 三层（PR-03 范式）

```mermaid
flowchart TB
    subgraph Interfaces[Interfaces · 高层接口]
        cli[CLI 命令]
        sdk[SDK API]
        web[Web/HTTP]
    end

    subgraph Services[Services · 业务逻辑]
        s1[业务服务 1]
        s2[业务服务 2]
        s3[...]
    end

    subgraph Primitives[Primitives · 原子数据]
        p1[Pure Dataclass]
        p2[Result Type]
        p3[Protocol DI]
    end

    Interfaces --> Services --> Primitives

    style Interfaces fill:#e3f2fd
    style Services fill:#fff3e0
    style Primitives fill:#e8f5e9
```

**Source**: `architecture.md` § 6 (L224)

---

## 7. 4 项原料关系

`mindmap` · 9 实践 / 三层 / progressive disclosure / abstraction

```mermaid
mindmap
  root((harness_engineering))
    OpenAI 9 实践
      broomva playbook
      9 原则映射
      baseline/control/full profile
    ContextHarness 三层
      Primitives→Services→Interfaces
      Result type
      Protocol DI
    Lattice progressive disclosure
      AGENTS.md 是目录非百科
      bootstrap 脚本
    抽象边界
      Storage abstraction
      边界处校验
```

**Source**: `architecture.md` § 7 (L257)

---

# 二、Claude Code Plugin Harness（S0.3 run）

> Source 前缀: `tests/organ_nail/harness_engineering/runs/2026-04-25-S0.3-E0-A0-L1-claude-opus-4.7/outputs/`
> 设计来源: [[D33-plugin-claude-code-v1]]

## 8. Plugin 系统上下文

`flowchart LR` · User / MCP / Daemon / SDK / Matrix / Provider / Anthropic

```mermaid
flowchart LR
  User[Claude Code 用户] -->|stdio| MCP[mcp/server.ts]
  Daemon[daemon/index.ts] -->|poll| Matrix[(Matrix HTTP API)]
  MCP -->|enterRoom/submit| Matrix
  Daemon -->|dispatch| Provider[provider: cli / sdk / agent-sdk]
  MCP -->|return| Claude[Claude Code 本体执行]
  Matrix -->|attestation gate| Audit[(plugin_artifact_attestation)]
  Provider --> Anthropic[Anthropic API]
  subgraph SDK["sdk/js/ (Services)"]
    MatrixClient
    SessionActor
    AttestationBuilder
  end
  MCP --> SDK
  Daemon --> SDK
  SDK --> Matrix
```

**Source**: `outputs/AGENTS.md` § 系统上下文 (L9)

---

## 9. Component 视图

`flowchart TD` · 三层 Interfaces / Services / Primitives

```mermaid
flowchart TD
  subgraph Interfaces
    Daemon[daemon/index.ts<br/>主循环 / 主动 poll]
    MCP[mcp/server.ts<br/>stdio MCP server]
  end
  subgraph Services["Services (@matrix/plugin-sdk)"]
    MatrixClient[matrix-client.ts]
    SessionActor[session-actor.ts]
    SessionRegistry[session-registry.ts]
    DispatchLimiter[dispatch-limiter.ts]
    TaskTracker[task-tracker.ts]
    ContractTranslator[contract-translator.ts]
    AttestationBuilder[attestation-builder.ts]
    subgraph Provider["provider/*"]
      CLI[cli.ts]
      SDK[anthropic-sdk.ts]
      AgentSDK[agent-sdk.ts]
    end
    Trace[observability/trace.ts]
  end
  subgraph Primitives
    ContractSchema[contract.schema.ts]
    ArtifactSchema[artifact.schema.ts]
    AttestationSchema[attestation.schema.ts<br/>对齐 internal/service/attestation.go L74-94]
  end
  Daemon --> MatrixClient
  Daemon --> SessionRegistry
  Daemon --> DispatchLimiter
  Daemon --> TaskTracker
  Daemon --> Provider
  MCP --> MatrixClient
  MCP --> SessionRegistry
  MCP --> ContractTranslator
  MatrixClient --> AttestationBuilder
  AttestationBuilder --> AttestationSchema
  ContractTranslator --> ContractSchema
  SessionActor --> ArtifactSchema
  Services --> Trace
```

**Source**: `outputs/ARCHITECTURE.md` § 1 (L10)

---

## 10. Data Flow（submit-artifact）

`flowchart LR` · provider → parser → builder → client → API → gate → persist/retry

```mermaid
flowchart LR
  Provider[provider.dispatch] -->|text| Parser[ContractTranslator.parseAgentResponse]
  Parser -->|artifact_payload| Builder[AttestationBuilder.build]
  Builder -->|Attestation 对象| Client[MatrixClient.submitArtifact]
  Client -->|HTTP POST| API[/api/plugin/submit-artifact/]
  API --> Gate[attestation.go L134 RunAttestationGate]
  Gate -->|pass| Persist[(plugin_artifact_attestation 表)]
  Gate -->|fail 422| Retry[SessionActor.retryWithFeedback]
  Retry --> Provider
  Client -.->|X-Trace-ID / X-Caller-ID / X-Framework / X-Model| API
```

**Source**: `outputs/ARCHITECTURE.md` § 2 (L55)

---

## 11. Sequence（Pull Daemon 全链路）

`sequenceDiagram` · Daemon / SDK / Matrix / Provider 四方协作

```mermaid
sequenceDiagram
  participant D as Daemon
  participant SDK as sdk/js
  participant M as Matrix
  participant P as Provider
  D->>SDK: introspect()
  SDK->>M: GET /api/agent/token-info
  M-->>SDK: { area_id, scope_rooms, token_id }
  loop pollTasks
    D->>M: GET /api/admin/tasks?status=accepted
    M-->>D: [task]
    D->>SDK: tracker.isProcessable(task)?
    D->>M: POST /api/plugin/enter-room
    M-->>D: { instance_id, seat_id, contract }
    D->>SDK: new SessionActor + startHeartbeat
    loop heartbeat (setTimeout 递归)
      SDK->>M: POST /api/plugin/heartbeat
      M-->>SDK: 200 / 409 → terminate
    end
    D->>P: provider.dispatch(message)
    P-->>D: text
    D->>SDK: parseAgentResponse → AttestationBuilder.build
    D->>M: POST /api/plugin/submit-artifact (+ headers)
    M->>M: attestation.go RunAttestationGate
    M-->>D: 200 { artifact_id } / 422 { failed_checks }
    D->>M: POST /api/plugin/finish-node
    M-->>D: { result: next_node|approved|... }
  end
```

**Source**: `outputs/ARCHITECTURE.md` § 3 (L72)

---

## 12. Phase Gantt

`gantt` · 4 阶段时间线

```mermaid
gantt
  title Claude Code Plugin Phases
  dateFormat YYYY-MM-DD
  section Phase 1
  MVP Pull Daemon + CLI provider :p1, 2026-04-26, 7d
  section Phase 2
  SDK provider + Interactive MCP 对齐 :p2, after p1, 7d
  section Phase 3
  Agent SDK provider + OpenClaw 回归 :p3, after p2, 14d
  section Phase 4
  生产化 + baseline 反哺 :p4, after p3, 30d
```

**Source**: `outputs/PLANS.md` § 阶段总览 (L8)

---

## 13. ADMISSION 接入序列

`sequenceDiagram` · Agent / hooks / Matrix / Registry — 4 步签约 + 3 hooks 循环

```mermaid
sequenceDiagram
  participant A as Agent
  participant H as .harness/hooks
  participant M as Matrix /api/agent
  participant R as Registry (.agent_session)
  A->>H: 1. read AGENTS.md
  H->>R: mark agents_md_read=true
  A->>A: 2. inspect AGENT_CONTRACT.yaml
  A->>H: 3. sign contract (caller_id × framework × model)
  H->>M: introspect token (D27)
  M-->>H: { token_id, area_id, scope_rooms }
  H->>H: schema validate AGENT_CONTRACT.yaml
  H-->>A: signed=true / denied
  Note over A,H: 此后每次 action 必经 hook
  loop 每个 action
    A->>H: pre_action hook (PR-01/02/03/05/07)
    H-->>A: ok / block / warn
    A->>A: 执行 action
    A->>H: pre_commit hook (PR-04/08/03)
    H-->>A: ok / block
    A->>M: submit_artifact (含 attestation)
    A->>H: pre_release hook (PR-06/09)
    H-->>A: ok / block
    M-->>A: 200 / 422 (attestation gate)
  end
  Note over A,H: 任一 hook 失败 → on_violation 回调
```

**Source**: `outputs/ADMISSION.md` § 接入序列图 (L8)

---

## 14. Trace 流图

`sequenceDiagram` · Plugin / SDK trace / Provider / Matrix — trace_id 全程透传

```mermaid
sequenceDiagram
  participant Plugin
  participant SDK as sdk/js Trace
  participant Provider
  participant Matrix
  Plugin->>SDK: trace.start(task_id, instance_id) → trace_id
  Plugin->>Provider: dispatch(message, {trace_id})
  Provider-->>Plugin: text [logged START/COMPLETE]
  Plugin->>Matrix: POST /submit-artifact<br/>X-Trace-ID: nf_...
  Matrix-->>Plugin: 200 / 422 [logged]
  Plugin->>Matrix: POST /finish-node<br/>X-Trace-ID: same
  Matrix-->>Plugin: { result } [logged]
  Plugin->>SDK: trace.end(trace_id) [duration_ms]
```

**Source**: `outputs/docs/OBSERVABILITY.md` § 5 Trace 流图 (L29)

---

## 15. 9 原则关系图

`flowchart TD` · 9 PR 之间的依赖与协同

```mermaid
flowchart TD
  PR1[PR-01 AGENTS.md 是目录]
  PR2[PR-02 一行命令]
  PR3[PR-03 三层架构]
  PR4[PR-04 trace_id 全程]
  PR5[PR-05 Pin 工具版本]
  PR6[PR-06 周期审计]
  PR7[PR-07 NL-First]
  PR8[PR-08 .md 必含图]
  PR9[PR-09 AGENT_CONTRACT 必签]
  PR1 -.PD.-> PR3
  PR2 -.discipline.-> PR5
  PR4 -.observability.-> PR6
  PR8 -.docs quality.-> PR1
  PR9 -.governance.-> PR4
  PR9 -.governance.-> PR3
```

**Source**: `outputs/docs/golden-principles.md` § 原则全览图 (L8)

---

## 16. Quality Score 公式可视化

`flowchart LR` · Practices / Architecture / PD 三维加权

```mermaid
flowchart LR
  Practices[Practices<br/>9 PR + 11 conformance + attestation rate]
  Architecture[Architecture<br/>三层边界 + provider 互不 import]
  PD[PD<br/>AGENTS.md ≤ 80 行]
  QS[Quality Score]
  Practices -->|x 0.6| QS
  Architecture -->|x 0.25| QS
  PD -->|x 0.15| QS
```

**Source**: `outputs/docs/quality-score.md` § 公式可视化 (L7)

---

## 17. TD 流图

`flowchart LR` · Open / In Progress / Closed / Overdue 状态机

```mermaid
flowchart LR
  Open[Open] -->|引入修复| InProgress[In Progress]
  InProgress -->|merged| Closed[Closed]
  Open -->|超期 30d| Overdue[Overdue]
  Overdue -->|audit alert| Open
```

**Source**: `outputs/docs/tech-debt-tracker.md` § TD 流图 (L7)

---

## 18. Hook · admission_check

`flowchart LR` · contract signed → 三元组 → 未过期 → admit

```mermaid
flowchart LR
  Start[agent enter_room 请求] --> Check{contract signed?}
  Check -->|no| Block[exit 1 block]
  Check -->|yes| Triple{三元组校验}
  Triple -->|mismatch| Block
  Triple -->|ok| Expire{未过期?}
  Expire -->|过期| Esc[exit 3 escalate]
  Expire -->|valid| OK[exit 0 admit]
```

**Source**: `outputs/.harness/hooks/admission_check.md` (L7)

---

## 19. Hook · pre_action

`flowchart TD` · 5 个 sub-check 串行（PR-01/02/03/05/07）

```mermaid
flowchart TD
  Action[agent action 提交] --> A[check_agents_md_read PR-01]
  A --> B[check_makefile_target PR-02]
  B --> C[check_layer_boundary PR-03]
  C --> D[check_pinned_versions PR-05]
  D --> E[check_specs_present PR-07 warn]
  E --> Verdict{verdict}
  Verdict -->|all ok| OK[exit 0]
  Verdict -->|hard fail| Block[exit 1]
  Verdict -->|advisory fail| Warn[exit 2]
```

**Source**: `outputs/.harness/hooks/pre_action.md` (L6)

---

## 20. Hook · pre_commit

`flowchart LR` · 改 .md 必含图 + log 必带 trace_id + 跨层校验

```mermaid
flowchart LR
  Diff[git diff --cached] --> MD{改 .md?}
  MD -->|yes| Img[check_md_has_diagram PR-08]
  MD -->|no| Log
  Img --> Log[check_trace_id_in_logs PR-04]
  Log --> Layer[check_layer_boundary PR-03]
  Layer --> V{verdict}
  V -->|ok| OK[exit 0]
  V -->|fail| Block[exit 1]
```

**Source**: `outputs/.harness/hooks/pre_commit.md` (L6)

---

## 21. Hook · pre_release

`flowchart LR` · audit harness + attestation schema 双闸

```mermaid
flowchart LR
  Submit[agent submit_artifact] --> Audit[run_audit_harness PR-06 soft]
  Audit --> Att[check_attestation_schema PR-09 hard]
  Att --> V{verdict}
  V -->|ok| Forward[转给 Matrix /api/plugin/submit-artifact]
  V -->|hard fail| Block[exit 1 block_and_revert]
  V -->|soft fail| Warn[exit 2 warn 仍放行]
```

**Source**: `outputs/.harness/hooks/pre_release.md` (L6)

---

## 22. Hook · on_violation

`flowchart TD` · severity 分类 + 累计触发 contract revoke

```mermaid
flowchart TD
  Trig[hook exit != 0] --> Log[写 audit log .harness/audit/]
  Log --> Sev{severity}
  Sev -->|hard| Revert[block_and_revert + block-instance]
  Sev -->|soft| Warn[warn_and_log]
  Sev -->|advisory| Note[record only]
  Revert --> Cnt[hard_count++]
  Warn --> Cnt2[soft_count++]
  Cnt -->|>=1| Revoke[contract revoke]
  Cnt2 -->|>=3| Revoke
```

**Source**: `outputs/.harness/hooks/on_violation.md` (L6)

---

# 维护说明

## 何时回灌

- 新 run 出来（如 S0.4），跑一次回灌
- 上游器官钉 `architecture.md` 更新（NailForge 侧）
- D33 v2 引入新图

## 怎么回灌

最便宜：手工——读 source 文件，把新图复制到本表对应位置（保持 § N 编号顺序）。
中等成本：写一个 `scripts/regen_diagrams.sh` 脚本，扫描所有 `.md` 中的 ` ```mermaid ` 块，按 source path 自动生成本表。

## 与 source 关系

本表是**视图镜像**。**source 才是真相**。冲突时以 source 为准。本表过期由读者自检（看到 source 文件 mtime 比本表晚 → 该回灌了）。

## 不在本表里

- `internal/` 下任何代码层 mermaid（暂无）
- 其他 NailForge 器官钉的图（仅收 harness_engineering）
- D21 / D22 / D19 等老 D 系列设计文档的图（这几份目前无 mermaid）
- 其他 `evolution/` 下的图（如 `bianlu-routing-technical.md`）—— 不属于 plugin harness 域，独立展开

如果你想加入更多源，改 § 一/二 之外加 § 三 即可。
