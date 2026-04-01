# Discussion Room：行世层·内核（入世）

Version: `v0.1`
Date: `2026-03-31`
Status: `Draft — 行世层·内核（v0.1: Migration SQL + Go 实现规格）`
Owner: `Matrix post-v1`
Layer: `行世层（入世·运行实现层）`
Related: `../engineering/KERNEL.md v0.5（铸形层·成器）, ../construction/KERNEL.md v0.9（构界层·定法）`
Relation: `铸形成器 → 行世为体（实现，不重新设计）`

---

## 0. 本文档的位置

> **构界定法，铸形成器，行世为体。**

行世层把铸形层的工程结构翻译成可直接执行的代码规格。开发者拿到这份文档应该能直接写代码。

三份行世文档互相约束：
- **入世约束成式和成相**：后端 API 合约是前端的数据源，不能假设不存在的字段
- **成式校正入世**：如果前端路径需要的数据 API 没返回，入世必须补充
- **成相校正入世和成式**：如果组件实现遇到性能或复杂度问题，需要回校 API 或页面规格

不重新做设计决策——那是铸形层的事。

---

## 1. Migration 003: Discussion Room

### 1.1 文件路径

```
db/migrations/003_discussion_room.up.sql
db/migrations/003_discussion_room.down.sql
```

### 1.2 Up Migration（完整 SQL）

```sql
-- 003_discussion_room.up.sql
-- Discussion Room support: enums, table extensions, new tables.

-- === 1. Enum extensions ===

ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'seating';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'concluding';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'paused';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'seat_failed';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'stalled';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'extended';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'no_consensus';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'escalated';
ALTER TYPE room_instance_status ADD VALUE IF NOT EXISTS 'cancelled';

-- === 2. Table extensions ===

ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS owner_id TEXT;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS paused_from TEXT;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS round_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS revision_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS round_budget_effective INTEGER NOT NULL DEFAULT 5;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS revision_budget_effective INTEGER NOT NULL DEFAULT 3;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS extended_rounds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS session_type TEXT NOT NULL DEFAULT 'execution';
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS topic_id TEXT;

ALTER TABLE room_definitions ADD COLUMN IF NOT EXISTS seat_version_major INTEGER NOT NULL DEFAULT 1;
ALTER TABLE room_definitions ADD COLUMN IF NOT EXISTS seat_active_minor TEXT NOT NULL DEFAULT '1.0';

-- === 3. New tables ===

CREATE TABLE IF NOT EXISTS topics (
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
    discussion_task_id    TEXT        REFERENCES tasks(task_id),
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_topics_owner ON topics (owner_id);
CREATE INDEX IF NOT EXISTS idx_topics_source_task ON topics (source_task_id) WHERE source_task_id IS NOT NULL;

-- Add FK after topics table exists
ALTER TABLE room_instances
    ADD CONSTRAINT fk_room_instances_topic
    FOREIGN KEY (topic_id) REFERENCES topics(topic_id);

CREATE TABLE IF NOT EXISTS resolutions (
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

CREATE INDEX IF NOT EXISTS idx_resolutions_session ON resolutions (session_id);
CREATE INDEX IF NOT EXISTS idx_resolutions_topic ON resolutions (topic_id);

CREATE TABLE IF NOT EXISTS agent_lineages (
    agent_id            TEXT        PRIMARY KEY,
    capabilities        JSONB       NOT NULL DEFAULT '[]',
    seat_qualifications JSONB       NOT NULL DEFAULT '[]',
    capacity            INTEGER     NOT NULL DEFAULT 3,   -- Production Room 默认 3，Discussion Room 不使用此字段
    history_summary     JSONB       NOT NULL DEFAULT '{}',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS agent_runtimes (
    runtime_id        TEXT        PRIMARY KEY,
    agent_id          TEXT        NOT NULL REFERENCES agent_lineages(agent_id),
    active_room       TEXT,
    active_session    TEXT        REFERENCES room_instances(instance_id),
    active_lease_id   TEXT,
    status            TEXT        NOT NULL DEFAULT 'idle',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    released_at       TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_agent_runtimes_agent ON agent_runtimes (agent_id);
CREATE INDEX IF NOT EXISTS idx_agent_runtimes_session ON agent_runtimes (active_session) WHERE active_session IS NOT NULL;

CREATE TABLE IF NOT EXISTS seat_leases (
    lease_id            TEXT        PRIMARY KEY,
    runtime_id          TEXT        NOT NULL REFERENCES agent_runtimes(runtime_id),
    session_id          TEXT        NOT NULL REFERENCES room_instances(instance_id),
    seat_id             TEXT        NOT NULL,
    seat_role           TEXT        NOT NULL,
    seat_version        TEXT        NOT NULL,
    seat_instance_index INTEGER     NOT NULL DEFAULT 0,
    powers              JSONB       NOT NULL DEFAULT '[]',
    readiness_profile   JSONB       NOT NULL DEFAULT '{}',
    granted_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    released_at         TIMESTAMPTZ,
    release_reason      TEXT,
    last_heartbeat      TIMESTAMPTZ NOT NULL DEFAULT now(),
    ttl                 INTEGER     NOT NULL DEFAULT 300,
    grace_period        INTEGER     NOT NULL DEFAULT 30
);

CREATE INDEX IF NOT EXISTS idx_seat_leases_session ON seat_leases (session_id);
CREATE INDEX IF NOT EXISTS idx_seat_leases_runtime ON seat_leases (runtime_id);
CREATE INDEX IF NOT EXISTS idx_seat_leases_seat ON seat_leases (seat_id, session_id);

-- === 4. Discussion speeches (发言记录) ===

CREATE TABLE IF NOT EXISTS discussion_speeches (
    speech_id         TEXT        PRIMARY KEY,
    session_id        TEXT        NOT NULL REFERENCES room_instances(instance_id),
    lease_id          TEXT        NOT NULL REFERENCES seat_leases(lease_id),
    seat_role         TEXT        NOT NULL,
    phase             TEXT        NOT NULL,
    round             INTEGER     NOT NULL DEFAULT 0,
    content           TEXT        NOT NULL,
    evidence_ref      TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_speeches_session ON discussion_speeches (session_id, created_at);

-- === 5. Discussion confirmations (表态记录) ===

CREATE TABLE IF NOT EXISTS discussion_confirmations (
    confirmation_id     TEXT        PRIMARY KEY,
    session_id          TEXT        NOT NULL REFERENCES room_instances(instance_id),
    lease_id            TEXT        NOT NULL REFERENCES seat_leases(lease_id),
    seat_role           TEXT        NOT NULL,
    seat_instance_index INTEGER     NOT NULL DEFAULT 0,
    revision            INTEGER     NOT NULL DEFAULT 1,
    stance              TEXT        NOT NULL,
    reason              TEXT        NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    seat_id             TEXT        NOT NULL,  -- 宪制 seat_id（one seat = one confirmation）
    UNIQUE (session_id, seat_id, revision)    -- 每个宪制席位每个 revision 只能一份 confirmation
);

CREATE INDEX IF NOT EXISTS idx_confirmations_session ON discussion_confirmations (session_id);
```

### 1.3 Down Migration

```sql
-- 003_discussion_room.down.sql

DROP TABLE IF EXISTS discussion_confirmations;
DROP TABLE IF EXISTS discussion_speeches;
DROP TABLE IF EXISTS seat_leases;
DROP TABLE IF EXISTS agent_runtimes;
DROP TABLE IF EXISTS agent_lineages;
DROP TABLE IF EXISTS resolutions;

ALTER TABLE room_instances DROP CONSTRAINT IF EXISTS fk_room_instances_topic;
DROP TABLE IF EXISTS topics;

ALTER TABLE room_instances DROP COLUMN IF EXISTS topic_id;
ALTER TABLE room_instances DROP COLUMN IF EXISTS session_type;
ALTER TABLE room_instances DROP COLUMN IF EXISTS extended_rounds;
ALTER TABLE room_instances DROP COLUMN IF EXISTS revision_budget_effective;
ALTER TABLE room_instances DROP COLUMN IF EXISTS round_budget_effective;
ALTER TABLE room_instances DROP COLUMN IF EXISTS revision_count;
ALTER TABLE room_instances DROP COLUMN IF EXISTS round_count;
ALTER TABLE room_instances DROP COLUMN IF EXISTS paused_from;
ALTER TABLE room_instances DROP COLUMN IF EXISTS owner_id;

ALTER TABLE room_definitions DROP COLUMN IF EXISTS seat_active_minor;
ALTER TABLE room_definitions DROP COLUMN IF EXISTS seat_version_major;

-- Note: Cannot remove enum values in PostgreSQL. Leave them.
```

---

## 2. Go 实现规格

### 2.1 新增文件清单

| 文件 | 职责 |
|------|------|
| `internal/service/discussion.go` | DiscussionService — 业务逻辑 |
| `internal/store/postgres/discussion_store.go` | DiscussionStore — 持久化 |
| `internal/api/http/discussion.go` | HTTP handler — 9 端点路由 |
| `db/migrations/003_discussion_room.up.sql` | Migration up |
| `db/migrations/003_discussion_room.down.sql` | Migration down |
| `db/query/discussion.sql` | sqlc 查询定义 |

### 2.2 DiscussionStore 接口

```go
// internal/service/discussion.go

type DiscussionStore interface {
    // Topic
    CreateTopic(ctx context.Context, p CreateTopicParams) (*TopicInfo, error)
    GetTopic(ctx context.Context, topicID string) (*TopicInfo, error)
    ConfirmTopic(ctx context.Context, topicID string, overrides TopicOverrides) error

    // Session lifecycle (wraps enter-room internals)
    // CreateDiscussionSession 独立于 EnterRoom——只创建 instance(status=seating)，不建座不占座
    CreateDiscussionSession(ctx context.Context, p CreateDiscussionSessionParams) (*SessionResult, error)
    GetDiscussionSession(ctx context.Context, sessionID string) (*DiscussionSessionInfo, error)

    // SeatLease
    CreateSeatLease(ctx context.Context, p CreateSeatLeaseParams) (*SeatLeaseInfo, error)
    GetActiveLeasesForSession(ctx context.Context, sessionID string) ([]SeatLeaseInfo, error)
    CheckLineageExclusivity(ctx context.Context, agentID string) (bool, error) // true = available
    ReleaseLease(ctx context.Context, leaseID, reason string) error

    // Speeches
    CreateSpeech(ctx context.Context, p CreateSpeechParams) (*SpeechInfo, error)
    GetSpeeches(ctx context.Context, sessionID string) ([]SpeechInfo, error)

    // Confirmations
    CreateConfirmation(ctx context.Context, p CreateConfirmationParams) (*ConfirmationInfo, error)
    GetConfirmations(ctx context.Context, sessionID string, revision int) ([]ConfirmationInfo, error)

    // State machine
    PersistDiscussionTransition(ctx context.Context, p DiscussionTransition) error

    // Resolution
    CreateResolution(ctx context.Context, p CreateResolutionParams) (*ResolutionInfo, error)
    GetResolution(ctx context.Context, sessionID string) (*ResolutionInfo, error)
    SetHumanReviewed(ctx context.Context, resolutionID string) error

    // Idempotency (reuse existing)
    CheckIdempotency(ctx context.Context, key, bodyHash string) (*IdempotencyHit, error)
    RecordIdempotency(ctx context.Context, key, endpoint, bodyHash string, response json.RawMessage, statusCode int) error
}
```

### 2.3 HTTP Handler 注册

```go
// internal/api/http/discussion.go

func RegisterDiscussionRoutes(mux *http.ServeMux, svc *service.DiscussionService) {
    h := &discussionHandler{svc: svc}
    mux.HandleFunc("POST /api/discussion/create-topic", h.createTopic)
    mux.HandleFunc("POST /api/discussion/confirm-topic", h.confirmTopic)
    mux.HandleFunc("POST /api/discussion/join-seat", h.joinSeat)
    mux.HandleFunc("POST /api/discussion/speak", h.speak)
    mux.HandleFunc("POST /api/discussion/advance-phase", h.advancePhase)
    mux.HandleFunc("POST /api/discussion/submit-confirmation", h.submitConfirmation)
    mux.HandleFunc("POST /api/discussion/owner-action", h.ownerAction)
    mux.HandleFunc("GET /api/discussion/get-session", h.getSession)
    mux.HandleFunc("GET /api/discussion/list-topics", h.listTopics)
}

// 注意：Seat 版本治理端点 POST /api/evolve/set-active-minor 在现有 evolve handler 中注册，
// 不在 discussion handler 中。见铸形层 engineering/KERNEL.md Q12。
```

### 2.4 main.go 接线

```go
// cmd/matrix-api/main.go — 在现有路由注册后添加：

discussionStore := pgstore.NewDiscussionStore(pool, repo)
discussionSvc := service.NewDiscussionService(discussionStore, pluginSvc)
handler.RegisterDiscussionRoutes(mux, discussionSvc)
```

### 2.5 状态翻译层

```go
// internal/service/discussion.go

// dbStatusToPublic 翻译内部 DB 状态为 API 公开名
func dbStatusToPublic(dbStatus string, sessionType string) string {
    if sessionType != "discussion" {
        return dbStatus
    }
    switch dbStatus {
    case "running":
        return "deliberating"
    case "completed":
        return "resolved"
    default:
        return dbStatus // seating, concluding, paused, etc. 名称一致
    }
}
```

### 2.6 Phase 转换校验

```go
// internal/service/discussion.go

var validPhaseTransitions = map[string][]string{
    "framing":    {"exploring"},
    "exploring":  {"narrowing"},
    "narrowing":  {"exploring", "proposing"},  // 循环 A 或进入循环 B
    "proposing":  {"confirming"},
    "confirming": {"proposing", "resolving"},  // 循环 B 或终结
    // resolving 无出口——终结
}

func validatePhaseTransition(from, to string, roundCount, roundBudget, extendedRounds, revisionCount, revisionBudget int) error {
    targets, ok := validPhaseTransitions[from]
    if !ok {
        return fmt.Errorf("phase %q has no valid transitions", from)
    }
    valid := false
    for _, t := range targets {
        if t == to { valid = true; break }
    }
    if !valid {
        return fmt.Errorf("cannot transition from %q to %q", from, to)
    }
    // Budget checks
    if from == "narrowing" && to == "exploring" {
        if roundCount >= roundBudget+extendedRounds {
            return fmt.Errorf("round_budget exhausted")
        }
    }
    if from == "confirming" && to == "proposing" {
        if revisionCount >= revisionBudget {
            return fmt.Errorf("revision_budget exhausted")
        }
    }
    return nil
}
```

### 2.7 confirmationsComplete 函数

```go
// confirmationsComplete checks all required constitutional seats have confirmed.
// Uses seat_id (immutable constitutional ID), not seat_role (role name can repeat).
func confirmationsComplete(confirmations []SeatConfirmation, requiredSeatIDs []string) bool {
    confirmed := make(map[string]bool)
    for _, c := range confirmations {
        confirmed[c.SeatID] = true
    }
    for _, seatID := range requiredSeatIDs {
        if !confirmed[seatID] {
            return false
        }
    }
    return true
}
```

---

## 3. 实现顺序

建议按以下顺序开发，每步可独立测试：

| 阶段 | 交付物 | 依赖 |
|------|--------|------|
| 1 | Migration 003 + sqlc regenerate | 无 |
| 2 | DiscussionStore（CRUD 层） | 阶段 1 |
| 3 | DiscussionService — create-topic + confirm-topic | 阶段 2 |
| 4 | DiscussionService — join-seat（含三重门 + AgentLineage 排他） | 阶段 2 |
| 5 | DiscussionService — speak + advance-phase（含 Phase 校验 + 预算检查） | 阶段 3, 4 |
| 6 | DiscussionService — submit-confirmation + resolve（含质量门） | 阶段 5 |
| 7 | DiscussionService — owner-action（全部治理动作 + escalation follow-up） | 阶段 3-6 |
| 8 | DiscussionService — get-session（聚合查询 + 状态翻译） | 阶段 2-7 |
| 9 | HTTP handlers + 路由注册 + main.go 接线 | 阶段 3-8 |
| 10 | 集成测试 | 阶段 9 |

---

## 4. 不在本文档范围

- 前端页面实现（行世·成式 `PRODUCT.md`）
- 组件 CSS/动效实现（行世·成相 `APPEARANCE.md`）
- CI/CD 部署配置（现有 ci.yml 可复用）
- 性能优化（v2）
