# Discussion Room：铸形层·内核（成器）

Version: `v0.5`
Date: `2026-03-31`
Status: `Draft — 铸形层·内核（v0.5: 认证模型 + 独立 Session 创建 + Reaper 分支 + paused 修复动作 + auto_review）`
Owner: `Matrix post-v1`
Layer: `铸形层（成器·工程翻译层）`
Related: `../construction/KERNEL.md v0.9（构界层·定法）`
Relation: `构界定法 → 铸形成器（翻译，不重新定义）`

---

## 0. 本文档的位置

> **构界定法，铸形成器，行世为体。**

铸形层三份文档互相约束、互相促进、互相校正：

- **成器约束成路和成场**：API 和数据模型是另外两份文档的数据源，它们不能假设不存在的字段
- **成路校正成器**：如果用户路径需要的数据 API 没返回，成器必须补充
- **成场校正成器和成路**：如果组件无法在合理复杂度内实现某个交互设计，需要回校 API 或用户路径

本文档只回答：

- 数据怎么存？（schema）
- 接口怎么调？（API）
- 状态怎么转？（状态机实现）
- 质量怎么查？（门控实现）

不重新定义对象和法则——那是构界层的事。

---

## 1. 架构决策（先定再造）

### D1: Topic 与 Task 的关系

**Topic 是讨论车间的中心对象，不是 Task。** 但现有 `room_instances.task_id NOT NULL` 是执行车间的硬约束。

**方案：适配器模式 + 独立 Session 创建。** `confirm-topic` 不复用现有 `EnterRoom`（因为 EnterRoom 会立即建座+占座+推进到 running，而讨论车间需要停在 seating 等待配座）。

```
confirm-topic
  → 自动 create-task(task_type="discussion", input_payload=topic_snapshot)
  → 自动 accept-task(task_id)
  → 调用 CreateDiscussionSession（独立方法，不走 EnterRoom）
    → INSERT room_instances (status='seating', session_type='discussion', ...)
    → 不建座、不占座——seat_leases 由后续 join-seat 逐个创建
  → 返回 session_id, status: seating
```

**为什么不复用 EnterRoom**：现有 `EnterRoom` 原子地完成 instance 创建+seat 创建+seat 占用+task 推进到 in_progress+instance 置为 running。讨论车间的 seating 阶段需要逐个 join-seat，不能一步到位。因此 `CreateDiscussionSession` 是 DiscussionStore 的独立方法。

用户不感知 discussion task——它只是满足 `room_instances.task_id` 外键的内部桥接。

discussion task 走简化状态路径：`created → accepted → in_progress → closed`，不走 review。

### D2: 不复用 PersistFinishNode

**PersistFinishNode 与执行车间耦合太深**（联动 task.status、写 review 记录、释放 seat、触发 reaper）。讨论车间的状态转换逻辑完全不同。

**方案：新建 `PersistDiscussionTransition`。** 共享事务模式和 event log 写入，但 branch 逻辑完全独立。

- Phase 不映射为 Node——直接在 `room_instances.task_local_memory` 中跟踪 `current_phase`
- 不复用 `finish-node` 端点——讨论车间有独立的 `advance-phase` 端点
- Seat 心跳和 Reaper 仍复用现有机制

### D3: Seat 三层标识（对齐构界层 v0.9）

构界层 v0.9 引入 Agent 两层模型（AgentLineage / AgentRuntime）、SeatLease 和 Seat 版本治理。工程层对齐如下：

| 标识 | 含义 | 来源 | 示例 | 不可变性 |
|------|------|------|------|---------|
| `seat_id` | 宪制席位 ID | Room 定义层，一经分配不可变 | `"seat-chair-001"` | 不可变 |
| `seat_version` | 席位版本 | major 断代 / minor 兼容 / active_minor | `"1.2"` | minor 可升 |
| `lease_id` | SeatLease ID | `join-seat` 时生成 | `"lease-abc123"` | 绑定生命周期 |
| `seat_role` | 宪制角色名 | seat_policy 声明 | `"chair"` | 定义层不可变 |

- `join-seat` 请求传 `seat_role` + `agent_id`
- 系统匹配 `seat_id`（从 seat_policy 查）、创建 `lease_id`（绑定 AgentRuntime 到 seat）
- 所有后续 API（speak / advance-phase / submit-confirmation）携带 `lease_id` 而非 seat_id
- AgentLineage 级排他：同一 AgentLineage 在所有 Discussion Room Session 中只能有一个活跃 AgentRuntime

### D4: Schema 策略

**2 张新核心表（topics, resolutions）+ 扩展现有表。** 不是"纯扩展"，这是引入新实体。

---

## 2. 设计决策：开放问题回答

### Q1: Seat Plan 纳入 Room Compiler

**是。** Seat Plan 通过 YAML manifest 声明，在 Validate 阶段校验 cardinality/power 合法性，在 Freeze 阶段写入 `room_definitions.seat_policy`。不新增 Compiler 阶段。

### Q2: Session Memory 存储

复用 `room_instances.task_local_memory`（JSONB），按 key 分区：

```jsonc
{
  "current_phase": "exploring",     // 当前 Phase
  "round_count": 2,                 // 当前循环 A 轮次（冗余缓存，主数据在 room_instances.round_count）
  "revision_count": 1,              // 当前循环 B 修订（同上）
  "round_summaries": [
    {"round": 1, "consensus": [...], "divergence": [...], "speaker_summary": {...}}
  ],
  "evidence_chain": [
    {"ref_id": "ev-001", "source": "topic_input", "cited_by": ["expert"], "round": 1}
  ],
  "phase_log": [
    {"from": "exploring", "to": "narrowing", "round": 1, "triggered_by": "chair"}
  ],
  "revision_drafts": [
    {"revision": 1, "draft": {...}, "confirmations": {...}}
  ],
  "speaker_queue": []               // 当前发言队列
}
```

### Q3: Phase 转换

**不通过 finish-node，通过独立端点 `advance-phase`。** 主持席调用，传入目标 Phase 和判断依据。系统校验转换合法性（循环 A/B 规则、预算检查）后执行。

### Q4: Agent 绑定 Seat

v1：`seat_policy` 声明 `preferred_agent_type`，`join-seat` 按类型匹配。人通过 `seat_role` 参数主动选择。必需席位超时未匹配 → `seat_failed`。

### Q5: Paused 超时

不自动超时。Owner 手动处理。提醒走通知系统（产品层管辖）。

### Q6: Reaper

**不直接复用现有 Reaper。** 现有 Reaper 会把 instance 置为 `blocked`，但讨论车间的语义是 `paused`（Owner 介入），不是 `blocked`（可 resume 的执行阻塞）。

**方案：Reaper 中加 session_type 分支。**

```go
// internal/worker/reaper.go — 在 heartbeat 超时处理中：
if instance.SessionType == "discussion" {
    // 讨论车间：释放 seat_lease，触发 paused（不是 blocked）
    store.ReleaseLease(ctx, lease.LeaseID, "timeout")
    if lease.SeatRole == "chair" {
        store.PersistDiscussionTransition(ctx, DiscussionTransition{
            Branch: "integrity_pause", SessionID: instance.InstanceID, ...
        })
        // 通知 Owner
    }
} else {
    // 执行车间：现有逻辑不变（→ blocked）
}
```

Reaper 扫描改为查 `seat_leases.last_heartbeat`（讨论车间）和 `seats.last_heartbeat`（执行车间）。

### Q7: 多实例收敛

v1 主实例代表制。`seat_instance_index = 0` 的为主实例，负责提交收敛后的 Confirmation。内部不一致 → `reserve`。

### Q8: Owner 豁免审计

复用 `execution_event_logs`，`event_type = 'owner_override'`，payload 含 action/owner_id/reason。

### Q9: Schema

见 §3。

---

## 3. 数据库 Schema（Migration 003）

### 3.1 Enum 映射表

现有 `room_instance_status` 7 个值，Discussion Room 需要 11 个（Session 从 seating 开始，无 created 状态）。显式映射：

| 构界层 session_status | DB enum 值 | 来源 | 说明 |
|---------------------|-----------|------|------|
| `seating` | `seating` | **新增** | Session 起始状态，配座中 |
| `deliberating` | `running` | 已有 | 复用（执行=running，讨论=deliberating，DB 统一为 running） |
| `concluding` | `concluding` | **新增** | 结论确认中 |
| `paused` | `paused` | **新增** | Owner 暂停 |
| `seat_failed` | `seat_failed` | **新增** | 配座失败（→ cancelled） |
| `stalled` | `stalled` | **新增** | 轮次耗尽 |
| `extended` | `extended` | **新增** | 追加后恢复 |
| `no_consensus` | `no_consensus` | **新增** | 无共识 |
| `resolved` | `completed` | 已有 | 复用（执行=completed，讨论=resolved，DB 统一为 completed） |
| `escalated` | `escalated` | **新增** | 上升处理 |
| `cancelled` | `cancelled` | **新增** | 取消 |

**复用 2 个（running/completed），新增 9 个。** 服务层做语义翻译：讨论车间 API 返回 `deliberating`/`resolved`，内部存储为 `running`/`completed`。Session 没有 `created` 状态——从 `seating` 开始。

```sql
-- Migration 003: Discussion Room support

ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'seating';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'concluding';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'paused';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'seat_failed';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'stalled';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'extended';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'no_consensus';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'escalated';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'cancelled';
```

### 3.2 room_definitions 扩展

现有字段足够。存入方式：

| 构界概念 | 存储位置 | 格式 |
|---------|---------|------|
| Room type | `dispatch_rules` | `{"room_type": "discussion"}` |
| Seat Plan | `seat_policy` | `{"seats": [{"role": "chair", ...}]}` |
| round_budget / revision_budget | `instance_policy` | `{"round_budget": 5, "revision_budget": 3}` |
| decision_split_policy | `quality_gates` | `{"decision_split_policy": "escalate_by_default"}` |

### 3.3 room_instances 扩展

```sql
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS owner_id TEXT;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS paused_from TEXT;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS round_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS revision_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS round_budget_effective INTEGER NOT NULL DEFAULT 5;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS revision_budget_effective INTEGER NOT NULL DEFAULT 3;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS extended_rounds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS session_type TEXT NOT NULL DEFAULT 'execution';
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS topic_id TEXT REFERENCES topics(topic_id);
```

### 3.4 seats 表说明

现有 `seats` 表保留为执行车间的静态席位记录，Discussion Room 不扩展此表。

Discussion Room 的运行时占位信息全部存在 `seat_leases` 表（§3.9）中——包括 `seat_role`、`seat_instance_index`、`powers`、`readiness_profile`。

**source of truth 规则**（对齐构界 §10.2）：
- SeatLease 是占位的唯一凭证
- 所有权力激活、发言记录、表态记录均挂在 `lease_id` 上
- `seats` 表对 Discussion Room 只读（定义层参考），不写入运行时状态

### 3.5 topics 表（新增）

```sql
CREATE TABLE topics (
    topic_id              TEXT        PRIMARY KEY,
    title                 TEXT        NOT NULL,
    question              TEXT        NOT NULL,
    background            TEXT,
    constraints           JSONB       NOT NULL DEFAULT '[]',
    expected_output_type  TEXT        NOT NULL,
    evidence_refs         JSONB       NOT NULL DEFAULT '[]',
    source_task_id        TEXT        REFERENCES tasks(task_id),
    urgency               TEXT        NOT NULL DEFAULT 'normal',
    owner_id              TEXT        NOT NULL,
    confirmed             BOOLEAN     NOT NULL DEFAULT false,
    discussion_task_id    TEXT        REFERENCES tasks(task_id),  -- 适配器 task
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_topics_owner ON topics (owner_id);
CREATE INDEX idx_topics_source_task ON topics (source_task_id) WHERE source_task_id IS NOT NULL;
```

### 3.6 resolutions 表（新增）

```sql
CREATE TABLE resolutions (
    resolution_id        TEXT        PRIMARY KEY,
    session_id           TEXT        NOT NULL REFERENCES room_instances(instance_id),
    topic_id             TEXT        NOT NULL REFERENCES topics(topic_id),
    resolution_type      TEXT        NOT NULL,
    rounds_used          INTEGER     NOT NULL DEFAULT 0,
    revisions_used       INTEGER     NOT NULL DEFAULT 0,
    human_reviewed       BOOLEAN     NOT NULL DEFAULT false,
    consensus_points     JSONB,
    divergence_points    JSONB,
    seat_confirmations   JSONB,
    escalation_reason    TEXT,
    escalation_source    TEXT,
    risks                JSONB,
    assumptions          JSONB,
    action_items         JSONB,
    evidence_chain       JSONB,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    finalized_at         TIMESTAMPTZ
);

CREATE INDEX idx_resolutions_session ON resolutions (session_id);
CREATE INDEX idx_resolutions_topic ON resolutions (topic_id);
```

### 3.7 agent_lineages 表（新增，对齐构界 §10.1）

```sql
CREATE TABLE agent_lineages (
    agent_id          TEXT        PRIMARY KEY,
    capabilities      JSONB       NOT NULL DEFAULT '[]',
    seat_qualifications JSONB     NOT NULL DEFAULT '[]',
    -- seat_qualifications: [{"room_key": "...", "seat_id": "seat-chair-001", "version_range": "2.x"}]
    -- 注意：用不可变 seat_id（宪制标识），不用 seat_role（角色名可能重复）
    capacity          INTEGER     NOT NULL DEFAULT 3,   -- 生产 Room 并发 Runtime 上限，Discussion Room 不使用
    history_summary   JSONB       NOT NULL DEFAULT '{}',  -- 构界层称 history，DB 列名加 _summary 后缀避免保留字
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### 3.8 agent_runtimes 表（新增，对齐构界 §10.1）

```sql
CREATE TABLE agent_runtimes (
    runtime_id        TEXT        PRIMARY KEY,
    agent_id          TEXT        NOT NULL REFERENCES agent_lineages(agent_id),
    active_room       TEXT,       -- 当前所在 Room definition ID
    active_session    TEXT        REFERENCES room_instances(instance_id),
    active_lease_id   TEXT,       -- 构界层称 active_seat_lease，DB 列名简化为 active_lease_id
    status            TEXT        NOT NULL DEFAULT 'idle',  -- idle | active | released
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    released_at       TIMESTAMPTZ
);

CREATE INDEX idx_agent_runtimes_agent ON agent_runtimes (agent_id);
CREATE INDEX idx_agent_runtimes_session ON agent_runtimes (active_session) WHERE active_session IS NOT NULL;
```

**AgentLineage 排他查询**（Discussion Room join-seat 时）：
```sql
SELECT COUNT(*) FROM agent_runtimes
WHERE agent_id = $1 AND status = 'active'
  AND active_room IN (SELECT room_definition_id FROM room_definitions WHERE dispatch_rules->>'room_type' = 'discussion')
-- 结果 > 0 → 拒绝绑定（同一 Lineage 已有活跃 Discussion Runtime）
```

### 3.9 seat_leases 表（新增，对齐构界 §10.2）

```sql
CREATE TABLE seat_leases (
    lease_id          TEXT        PRIMARY KEY,
    runtime_id        TEXT        NOT NULL REFERENCES agent_runtimes(runtime_id),
    session_id        TEXT        NOT NULL REFERENCES room_instances(instance_id),
    seat_id           TEXT        NOT NULL,  -- 宪制 seat_id（不可变）
    seat_role         TEXT        NOT NULL,
    seat_version      TEXT        NOT NULL,  -- major.minor 快照
    seat_instance_index INTEGER   NOT NULL DEFAULT 0,
    granted_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    released_at       TIMESTAMPTZ,
    release_reason    TEXT,       -- session_ended | replaced | timeout | cancelled
    powers            JSONB       NOT NULL DEFAULT '[]',   -- 当前可激活权力集（程序门运行时填充）
    readiness_profile JSONB       NOT NULL DEFAULT '{}',  -- 软阈门评估结果
    last_heartbeat    TIMESTAMPTZ NOT NULL DEFAULT now(),
    ttl               INTEGER     NOT NULL DEFAULT 300,
    grace_period      INTEGER     NOT NULL DEFAULT 30
);

CREATE INDEX idx_seat_leases_session ON seat_leases (session_id);
CREATE INDEX idx_seat_leases_runtime ON seat_leases (runtime_id);
CREATE INDEX idx_seat_leases_seat ON seat_leases (seat_id, session_id);
```

### 3.10 Seat 版本治理（对齐构界 §11）

Seat 版本信息存储在 `room_definitions.seat_policy` JSONB 中：

```jsonc
{
  "seats": [
    {
      "seat_id": "seat-chair-001",
      "role": "chair",
      "version": "2.1",             // major.minor
      "powers": [...],
      "cardinality": [1, 1],
      "context_requirements": [...]
    }
  ],
  "active_minor": "2.1",            // 新绑定默认走此 minor
  "version_policy": {
    "major": 2,
    "deprecated_majors": [1]         // v1 对新绑定关闭
  }
}
```

**Room 演化时的版本规则**（对齐 evolve.go）：

```sql
-- room_definitions 扩展
ALTER TABLE room_definitions ADD COLUMN IF NOT EXISTS seat_version_major INTEGER NOT NULL DEFAULT 1;
ALTER TABLE room_definitions ADD COLUMN IF NOT EXISTS seat_active_minor TEXT NOT NULL DEFAULT '1.0';
```

- `seat_version_major` 变更时：旧 major 的 seat_id 对新绑定关闭，在途 Session 不受影响
- `seat_active_minor` 变更时：新 Session 用新 minor，在途不受影响
- `seat_leases.seat_version` 记录绑定时快照，不随后续变更更新

---

## Q10-Q13 回答（构界 v0.9 新增问题）

### Q10: AgentLineage / AgentRuntime schema

见 §3.7 / §3.8。两张新表，`agent_lineages` 存身份层，`agent_runtimes` 存运行层。

### Q11: SeatLease 与现有 heartbeat 统一

SeatLease（§3.9）替代现有 `seats` 表中的占位语义。心跳仍走 `POST /api/plugin/heartbeat`，但改为按 `lease_id` 续约而非 `seat_id`。

统一方案：
- 现有 `seats` 表保留为 Room 定义层的静态席位记录
- `seat_leases` 承载运行时占位 + 心跳 + TTL
- `seat_leases` 新增 `last_heartbeat TIMESTAMPTZ`、`ttl INTEGER`、`grace_period INTEGER`
- Reaper 从 `seat_leases` 扫描超时租约，而非 `seats`

### Q12: active_minor 管理端点

新增管理端点：

```
POST /api/evolve/set-active-minor
  body: { room_key, new_active_minor: "2.3", owner_id: "..." }
  → 校验 owner_id 是 Room owner（治理权，对齐构界 §11.4）
  → 更新 room_definitions.seat_active_minor
  → 只影响新 Session
```

v1 不做灰度/回滚——直接切换 active_minor。v2 再加灰度（部分 Session 走新 minor）。

### Q13: AgentLineage.capacity 默认值

- Discussion Room：不适用（天然 0 或 1）
- Production Room：默认 `capacity = 3`（可通过 admin API 调整）

### 3.11 discussion_speeches 表（新增，发言记录）

发言记录独立存储（不复用 artifacts 表——发言不是产出物）：

- `speech_id` PK, `session_id` FK, `lease_id` FK, `seat_role`, `phase`, `round`, `content`, `evidence_ref`, `created_at`

### 3.12 discussion_confirmations 表（新增，表态记录）

表态记录独立存储，强制 one constitutional seat = one confirmation per revision：

- `confirmation_id` PK, `session_id` FK, `lease_id` FK, `seat_role`, `seat_id`（宪制 ID）, `seat_instance_index`, `revision`, `stance`, `reason`, `created_at`
- `UNIQUE (session_id, seat_id, revision)` — 每个宪制席位每个 revision 只能一份 confirmation

---

## 4. API 设计

### 4.1 新增端点

9 个端点，归入 `/api/discussion/` 路由组：

| 端点 | 方法 | 调用者 | 构界层对应 |
|------|------|--------|-----------|
| `/api/discussion/create-topic` | POST | Owner | §5.1 提起议题 |
| `/api/discussion/confirm-topic` | POST | Owner | §5.1 确认 → 创建 Session |
| `/api/discussion/join-seat` | POST | Agent/Human | §5.2 绑定 Seat |
| `/api/discussion/speak` | POST | Seated participant | §5.3 发言 |
| `/api/discussion/advance-phase` | POST | Chair seat | §5.3 Phase 转换 |
| `/api/discussion/submit-confirmation` | POST | Seated participant | §5.4 表态 |
| `/api/discussion/owner-action` | POST | Owner | §5.5 治理动作 |
| `/api/discussion/get-session` | GET | Authenticated | 查询 Session 状态 + 当前 Phase |
| `/api/discussion/list-topics` | GET | Owner | 列出 Owner 的 Topic（含 pending_confirmation） |

### 4.2 认证模型

**v1 认证方案**：

**信任边界**：v1 部署模型为单租户（Owner = 系统操作者），浏览器不直连 API——前端通过 Landing 后端代理请求，Landing 后端可信地注入 `X-Caller-ID`。Agent 走现有 `request-plugin` 认证（credential hash）。v2 引入 JWT/OAuth 后，`X-Caller-ID` 由 API Gateway 从 token 中提取，不再由客户端传入。

所有 `/api/discussion/*` 端点要求请求头 `X-Caller-ID`（人类用户）或 `X-Agent-ID`（Agent）。服务端从此头部确定调用者身份，不信任请求体中的 `owner_id` / `agent_id`。

| 调用者类型 | 认证头 | 权限校验 |
|-----------|-------|---------|
| 人类用户（Owner） | `X-Caller-ID: user-xxx` | 校验 caller == session.owner_id（治理动作）或 caller 在 seat_leases 中（发言/表态） |
| Agent | `X-Agent-ID: agent-xxx` + `X-Agent-Credential: ...` | 复用现有 request-plugin 认证流程 |
| 匿名 | 无 | 拒绝（401） |

**get-session 权限**：已认证即可读取（不限于 owner），但 `available_actions` 按调用者身份动态计算——非 owner 看不到治理动作，非入座者看不到发言按钮。

**list-topics 权限**：只返回 caller 作为 owner 的 Topic。

v2 再引入 JWT / OAuth。

### 4.3 端点详细设计

#### POST /api/discussion/create-topic

```jsonc
// Request
{
  "topic_id": "top-xxx",
  "title": "...",
  "question": "...",
  "background": "...",
  "constraints": ["..."],
  "expected_output_type": "decision",
  "evidence_refs": [],
  "source_task_id": null,
  "urgency": "normal"
  // owner_id 由服务端从 X-Caller-ID 确定，不在请求体中传
}
// Response 200
{ "topic_id": "top-xxx", "status": "pending_confirmation" }
```

#### POST /api/discussion/confirm-topic

内部流程：`create discussion task → accept task → CreateDiscussionSession(status=seating) → return session`

```jsonc
// Request
{
  "topic_id": "top-xxx",
  // owner_id 由服务端从 X-Caller-ID 确定
  "room_definition_id": "discussion-room-v1",  // 可选
  "round_budget_override": null,     // 可选，覆盖 room 默认
  "revision_budget_override": null,
  // 以下字段可选，用于在确认时覆盖 Topic 内容（回流场景下 Owner 修改系统草拟的议题）
  "title_override": null,
  "question_override": null,
  "background_override": null,
  "expected_output_type_override": null
}
// Response 200
{
  "topic_id": "top-xxx",
  "session_id": "inst-xxx",
  "discussion_task_id": "task-xxx",  // 适配器 task，用户通常不需要关注
  "status": "seating"
}
```

#### POST /api/discussion/join-seat

```jsonc
// Request
{
  "session_id": "inst-xxx",
  "seat_role": "expert",             // 宪制角色，不是 seat_id
  "agent_id": "agent-xxx",           // 或 human_id
  "credentials": "..."
}
// Response 200
{
  "lease_id": "lease-xxx",           // SeatLease ID
  "seat_role": "expert",
  "seat_instance_index": 0,
  "initial_powers": ["speak", "present_evidence", "challenge"],
  "readiness": {"level": "full", "gaps": []}
}
```

#### POST /api/discussion/advance-phase

```jsonc
// Request
{
  "session_id": "inst-xxx",
  "lease_id": "lease-xxx",   // 必须是 chair 的活跃 SeatLease
  "target_phase": "narrowing",       // 目标 Phase
  "reason": "讨论已充分展开，开始收敛"
}
// Response 200
{
  "session_id": "inst-xxx",
  "previous_phase": "exploring",
  "current_phase": "narrowing",
  "round_count": 2,
  "revision_count": 0
}
// Response 409 — 转换不合法（如循环 B 试图退回循环 A）
```

#### POST /api/discussion/speak

```jsonc
// Request
{
  "session_id": "inst-xxx",
  "lease_id": "seat-xxx",
  "content": "我认为……",
  "evidence_ref": null               // 可选，引用 topic.evidence_refs 中的 ref_id
}
// Response 200
{
  "speech_id": "sp-xxx",
  "seat_role": "expert",
  "timestamp": "2026-03-31T12:00:00Z"
}
// Response 403 — 非当前发言队列中的席位
// Response 409 — Session 不在 deliberating/concluding 状态
```

**验证规则**：
- `lease_id` 必须属于本 Session 且 status=occupied
- 当前 Phase 必须是 exploring/narrowing/confirming（framing/proposing/resolving 由主持席操控，不开放 speak）
- 如果发言队列模式（非开放队列），`lease_id` 必须在队列中

#### POST /api/discussion/submit-confirmation

```jsonc
// Request
{
  "session_id": "inst-xxx",
  "lease_id": "seat-xxx",
  "stance": "agree",                  // agree | reserve | disagree
  "reason": "同意此结论，因为……"       // 所有 stance 必须附理由
}
// Response 200
{
  "confirmation_id": "conf-xxx",
  "seat_role": "expert",
  "seat_instance_index": 0,
  "timestamp": "2026-03-31T12:00:00Z"
}
// Response 403 — 非有发言权的宪制席位
// Response 409 — Session 不在 confirming 阶段
// Response 422 — stance 不在合法枚举中，或 reason 为空
```

**验证规则**：
- `stance` 必须是 `agree` / `reserve` / `disagree`
- `reason` 不能为空（显义层质量标准 §7.3：表态必须附理由）
- 同一宪制 `seat_id` 在同一 revision 中只能有一份 confirmation（handler 从 `lease_id` 解析出 `seat_id` 后做去重检查）
- 观察席不可提交 confirmation

#### POST /api/discussion/owner-action

```jsonc
// Request
{
  "session_id": "inst-xxx",
  // owner_id 由服务端从 X-Caller-ID 确定
  "action": "pause | resume | cancel | escalate | extend_rounds | accept_split | review_resolution | inject_evidence | replace_agent | escalation_adjudicate | escalation_reopen | escalation_shelve",
  "extend_amount": 3,                // extend_rounds 专用
  "override_reason": "...",           // accept_split 专用（decision 型必填）
  "review_confirmed": true,           // review_resolution 专用
  "evidence_payload": {...},          // inject_evidence 专用：新证据内容（paused 时可用）
  "replace_lease_id": "...",          // replace_agent 专用：要替换的 lease_id（paused 时可用）
  "replacement_agent_id": "...",      // replace_agent 专用：替换上去的 Agent
  "adjudication_decision": "...",     // escalation_adjudicate 专用
  "reopen_room_definition_id": "...", // escalation_reopen 专用
  "shelve_reason": "..."              // escalation_shelve 专用
}
// Response 200
{
  "session_id": "inst-xxx",
  "new_status": "paused",
  "action_recorded": true,
  "event_id": "evt-xxx"              // 审计记录 ID
}
```

#### GET /api/discussion/get-session

```jsonc
// Request: query param session_id=inst-xxx
// Response 200
{
  "session_id": "inst-xxx",
  "status": "deliberating",           // 公开名（API 层翻译，不暴露内部 running/completed）
  "user_status": "in_progress",       // 6 种用户可见状态之一（成路 §4.1）
  "user_status_detail": "第 2 轮讨论，收敛阶段",
  "topic": {
    "topic_id": "top-xxx",
    "title": "...",
    "question": "...",
    "expected_output_type": "decision",
    "constraints": ["..."],
    "evidence_refs": []
  },
  "current_phase": "narrowing",
  "round_count": 2,
  "revision_count": 0,
  "seats": [
    {
      "lease_id": "seat-xxx",
      "seat_role": "chair",
      "display_name": "主持人",
      "status": "occupied",
      "readiness": {"level": "full", "gaps": []},
      "is_speaking": false
    }
  ],
  "speeches": [                       // 全部发言历史（按时间排序，含 phase 标记）
    {
      "speech_id": "sp-xxx",
      "seat_role": "expert",
      "display_name": "专家",
      "content": "...",
      "evidence_ref": null,
      "phase": "exploring",
      "round": 1,
      "timestamp": "..."
    }
  ],
  "convergence": {                    // 按阶段不同，内容不同
    "consensus_points": ["..."],
    "divergence_points": [{"point": "...", "positions": [...]}],
    "draft": null,                    // proposing 阶段填充
    "confirmations": null             // confirming 阶段填充
  },
  "available_actions": [              // 当前用户可执行的操作
    {"id": "speak", "label": "发言", "style": "primary"},
    {"id": "pause", "label": "暂停会议", "style": "secondary"}
  ],
  "resolution": null,                 // resolved 后填充，schema 见成路 PRODUCT.md §3.1
                                     // 含 resolution_type, resolution_type_display, intent_alignment,
                                     // consensus_points, divergence_points, seat_confirmations(含 stance_display),
                                     // risks, assumptions, action_items, rounds_used, revisions_used,
                                     // human_reviewed, evidence_chain, finalized_at
                                     // 服务端负责生成 _display 后缀的翻译字段
  "terminal_record": null,           // cancelled/seat_failed 时填充：
                                     // { "kind": "cancelled|seat_failed",
                                     //   "reason": "...",
                                     //   "closed_at": "..." }
                                     // resolved/escalated 时为 null（用 resolution 代替）
  "owner_id": "user-xxx",              // 响应字段：Session 所有者（非请求参数）
  "discussion_task_id": "task-xxx"
}
```

### 4.3 复用现有端点

| 现有端点 | Discussion Room 用途 |
|---------|---------------------|
| `POST /api/plugin/heartbeat` | Seat 心跳（直接复用） |
| `POST /api/plugin/force-release-seat` | 强制释放席位（直接复用） |
| `GET /api/admin/rooms` | 列出讨论车间定义（直接复用） |

**不复用** `POST /api/plugin/enter-room`——讨论车间使用独立的 `CreateDiscussionSession` 方法（见 D1），因为 EnterRoom 会立即完成建座+占座+running，不支持 seating 阶段。

---

## 5. 状态机实现

### 5.1 独立状态机：PersistDiscussionTransition

新建 `internal/store/postgres/discussion_store.go`，实现 `PersistDiscussionTransition`：

```go
type DiscussionTransition struct {
    Branch     string  // 见下方 branch 表
    SessionID  string
    TaskID     string  // discussion task（适配器）
    LeaseID    string  // 触发者的 SeatLease ID（owner-action 可为空）

    // Phase 转换
    FromPhase  string
    ToPhase    string

    // Owner 治理
    OwnerID        string
    OverrideReason string
    ExtendAmount   int

    // 终结
    ResolutionID    string
    FailureReasons  []string

    // 通用
    GateResult json.RawMessage
}
```

### 5.2 Branch 转换表

| Branch | From → To (DB enum) | 触发 | 联动 |
|--------|---------------------|------|------|
| `seat_ready` | seating → running | 所有必需 Seat 就绪 | 写 event log |
| `seat_timeout` | seating → seat_failed → cancelled | 超时 | 关闭 discussion task |
| `phase_advance` | running → running | Phase 前进（循环内或跨循环） | 更新 task_local_memory.current_phase |
| `round_loop` | running → running | Phase narrowing → exploring | round_count++，检查预算 |
| `enter_concluding` | running → concluding | Phase narrowing → proposing（循环 A 收敛） | — |
| `revision_loop` | concluding → concluding | Phase confirming → proposing | revision_count++，检查预算 |
| `resolve` | concluding → completed | Phase resolving finalize | 写 Resolution，关闭 discussion task |
| `round_exhausted` | running → stalled | round_budget 用完 | — |
| `revision_exhausted` | concluding → no_consensus | revision_budget 用完 | — |
| `disagree_deadlock` | concluding → no_consensus | disagree 不可调和 | — |
| `owner_pause` | {active} → paused | Owner 暂停 | 记录 paused_from |
| `owner_resume` | paused → {paused_from} | Owner 恢复 | 清除 paused_from |
| `owner_extend` | stalled → extended → running | Owner 追加 | room_instances.extended_rounds += extend_amount（运行时字段，不改 instance_policy） |
| `owner_accept_split` | no_consensus → concluding → completed | Owner 接受 split | 主持席生成 Resolution(type=split) → 走正常 finalize 路径（Phase 6 + 完整三门）。如果 decision 型 → 先写 owner_override event，再 finalize |
| `owner_escalate` | no_consensus/paused → escalated | Owner 升级 | 写 Resolution(type=escalated) |
| `owner_review` | completed → completed | Owner 审阅结论（仅纯 AI 会议需要） | 设 resolutions.human_reviewed=true，写 event log(owner_review)，解锁 action_items 流转 |
| `auto_review` | （resolve 分支内联） | Owner 入座参与的会议，finalize 时自动置 human_reviewed=true | 不需要单独 owner-action |
| `owner_cancel` | {non-terminal} → cancelled | Owner 取消（不可从 completed/escalated/cancelled 取消） | 关闭 discussion task |
| `integrity_pause` | {active} → paused | 程序门不可恢复阻断 | 记录 paused_from，通知 Owner |

### 5.3 与执行车间的状态机隔离

| 维度 | 执行车间 | 讨论车间 |
|------|---------|---------|
| 持久化函数 | `PersistFinishNode` | `PersistDiscussionTransition` |
| Task 联动 | 直接改 task.status | 只在终态时关闭 discussion task |
| Review 联动 | 写 review_records | 不写 |
| Seat 释放 | finish-node 联动释放 | resolve/cancel/escalate 时批量释放 |
| Phase 跟踪 | current_node（字段） | task_local_memory.current_phase（JSONB） |

---

## 6. Seat 三重门实现

在 `join-seat` 端点中执行：

```
join-seat(session_id, seat_role, agent_id)
  │
  ├─ 解析 AgentLineage（从 agent_lineages 查）
  │   └─ 创建 AgentRuntime（写入 agent_runtimes）
  │
  ├─ 结构门
  │   ├─ seat_role ∈ seat_plan.seats[].role ?
  │   ├─ 该 role 的活跃 lease 数 < cardinality max ?（查 seat_leases）
  │   ├─ AgentLineage 排他：同一 Lineage 无其他活跃 Discussion Runtime ?（查 agent_runtimes）
  │   ├─ seat_version 兼容：seat_plan.version_policy.deprecated_majors 不含当前 major ?
  │   └─ 失败 → 403
  │
  ├─ 软阈门
  │   ├─ 检查 Agent context profile vs seat.context_requirements
  │   ├─ 计算准备度等级：full / partial / minimal
  │   └─ 不拦截
  │
  ├─ 程序门
  │   ├─ 根据 current_phase + seat_role 计算初始 powers
  │   ├─ 如果准备度 < full → 降级部分 powers
  │   └─ 返回可用 powers
  │
  └─ 创建 SeatLease
      ├─ 写入 seat_leases（lease_id, runtime_id, session_id, seat_id, seat_role, seat_version=Session 冻结的 Seat Plan 快照中的版本，非实时 active_minor）
      ├─ readiness + powers 存入 seat_leases 扩展字段
      └─ 返回 lease_id + initial_powers
```

**就绪判定**（对齐构界层 minimum operational readiness）：`join-seat` 成功后，系统检查所有必需 seat_role 是否都有至少一个实例满足 Phase 1（Framing）入口所需的最小权力集。例如 chair 必须能 `open_topic + call_speaker`。由程序门在 join-seat 时计算——如果初始 powers 不包含 Phase 1 必需权力，该实例不计为 ready。

---

## 7. 质量门实现

### 7.1 触发时机

讨论车间质量门在 `advance-phase(target_phase=resolving)` 时触发，即主持席请求进入 Phase 6 时。

### 7.2 检查逻辑

```go
func runDiscussionStructureGate(res *Resolution) (passed bool, reasons []string) {
    switch res.ResolutionType {
    case "consensus", "majority":
        if len(res.ConsensusPoints) == 0 { reasons = append(reasons, "consensus_points empty") }
        if len(res.SeatConfirmations) == 0 { reasons = append(reasons, "seat_confirmations empty") }
        if !confirmationsComplete(res.SeatConfirmations, session.RequiredSeatIDs) {
            reasons = append(reasons, "seat_confirmations incomplete: not all required seats confirmed")
        }
    case "split":
        if len(res.DivergencePoints) == 0 { reasons = append(reasons, "divergence_points empty") }
        if len(res.SeatConfirmations) == 0 { reasons = append(reasons, "seat_confirmations empty") }
        if !confirmationsComplete(res.SeatConfirmations, session.RequiredSeatIDs) {
            reasons = append(reasons, "seat_confirmations incomplete: not all required seats confirmed")
        }
    case "escalated":
        if res.EscalationReason == "" { reasons = append(reasons, "escalation_reason empty") }
        if res.EscalationSource == "" { reasons = append(reasons, "escalation_source empty") }
        // seat_confirmations 和 divergence_points 有则检查，无则跳过
    }
    return len(reasons) == 0, reasons
}
```

过程门和质量门 v1 先用 shadow 模式——记录但不阻断。

### 7.3 escalated 简化

escalated Resolution（系统自动生成）只过结构门。

---

## 8. 与执行车间的串联

### 8.1 执行 → 讨论（回流）

`finish-node` 检测 Node 的 `discussion_required` flag：
1. 生成 Topic 草稿（question = 阻塞原因，source_task_id = 当前 task）
2. 通知 Owner 确认（不自动创建 Session）
3. Owner confirm-topic → 走正常讨论流程

### 8.2 讨论 → 执行（流转）

`owner-action(review_resolution)` 确认后：
1. 如果 Resolution.action_items 非空
2. 对每个 action_item：`POST /api/admin/create-task` → `POST /api/admin/accept-task`
3. Resolution 作为新 Task 的 input_payload 的一部分注入

### 8.3 不变量

- 讨论车间不写 artifacts 表（只写 resolutions）
- 执行车间不写 resolutions 表（只写 artifacts）
- 串联通过 topics.source_task_id 和 Resolution.action_items → new Task 实现

---

## 9. 不在本文档范围

- 产品路径工程化（产品·成路 `PRODUCT.md`）
- 组件与布局设计（外观·成场 `APPEARANCE.md`）
- 部署与运维（行世列）
- Room Compiler 对 Discussion Room 的具体 YAML 格式（ROOM-COMPILER.md 扩展）
