# Area：房间集群容器

Version: `0.4`
Date: `2026-03-31`
Status: `⚠️ SUPERSEDED — 被讨论会决策 D1-D8 取代。新需求在 area/ 目录。本文件保留作历史参考。`
Owner: `Matrix v0.9`
Depends: `概念来源 — 大记忆系统 "区域理论" + "港口隐喻"`

---

## 1. 问题

当前 Room 是孤立的：
- 单 Room 内可以有多条 Workflow，但 Room 之间没有关联
- Agent 在一个 Room 完成任务后，产物无法自然流向另一个 Room
- 外部系统（知识库、数据源、工具集）没有标准化的接入点
- 高复杂度任务（如"SEO 区域"包含研究/生产/审计/刷新）被强行塞进单 Room，导致 Room 定义膨胀

大记忆系统已确认的结论：
> "高复杂度任务不应全部塞进单 Room，而应形成'区域'，由多个 Room 组成。"
> "Room 的真正作用是缩路——压缩达到目标所需的路径长度、分叉复杂度和返工概率。"

## 2. Area 是什么

```
Area = 港口

港口里有：
  - 工厂（Room Definition）—— 生产能力的定义
  - 仓库（Box）—— 产物存储与多下游交付（见 box/ 需求目录）
  - 码头（Dock）—— 外部知识/工具/数据接入（Phase 2，v0.1 不实现）
  - 港务局（Governor）—— 路由查询 + 准入校验
```

一句话：**Area 是 Room Definition 的上层容器，提供跨 Room 路由和外部接入声明。**

核心身份约束：
- Area 是定义层对象，不是运行时对象（与 Room Definition 同层）
- Area 治理，不编排 —— 不监听事件、不自动触发、不创建 Task
- Area 不侵入 Room —— Room 不感知自己属于哪个 Area

## 3. 持久化 Schema

### 3.1 area_definitions 表

```sql
CREATE TABLE area_definitions (
    area_id         TEXT        PRIMARY KEY,
    area_key        TEXT        NOT NULL,
    version         INTEGER     NOT NULL,
    status          asset_status NOT NULL DEFAULT 'candidate',
    supersedes_id   TEXT        REFERENCES area_definitions(area_id),

    -- 挂载的 Room Definition 引用
    -- 数组元素: {"room_key":"seo_engine_room","version":1,"role":"producer"}
    rooms           JSONB       NOT NULL,

    -- 路由规则（Governor 的核心数据）
    -- 数组元素见 §3.3 routing_rule schema
    routing_rules   JSONB       NOT NULL,

    -- Dock 定义（Phase 2，v0.1 接受但不启用）
    docks           JSONB       DEFAULT '[]',

    -- Dock→Room 映射（Phase 2）
    dock_bindings   JSONB       DEFAULT '[]',

    -- 准入策略
    max_concurrent_tasks INTEGER NOT NULL DEFAULT 10,
    allowed_task_types   TEXT[]  NOT NULL,

    registered_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at     TIMESTAMPTZ,

    UNIQUE (area_key, version)
);
```

### 3.2 rooms 字段 schema

```json
[
  {
    "room_key": "seo_engine_room",
    "version": 1,
    "role": "producer"
  }
]
```

注册时校验：每个 `room_key + version` 必须对应已存在的 `room_definitions` 行（通过 `GetStableRoomByKey` 或精确版本查找）。

`target_room` 在 routing_rules 中使用 `room_key`（不是 room_definition_id），查询时通过 `rooms` 数组解析出对应的 `room_definition_id`：

```
routing_rule.target_room = "seo_engine_room"
  → 在 area.rooms 中找到 room_key="seo_engine_room", version=1
  → 查 DB: room_definitions WHERE room_key='seo_engine_room' AND version=1
  → 返回 room_definition_id
```

### 3.3 routing_rule schema

两种规则共用同一结构，通过 `from_room` 是否为空区分：

```json
{
  "task_type": "seo_audit",
  "from_room": "seo_engine_room",
  "from_artifact_type": "seo_article",
  "target_room": "seo_audit_room"
}
```

| 字段 | 必须 | 说明 |
|------|------|------|
| `task_type` | 是 | 匹配 Task 的 task_type |
| `from_room` | 否 | 为空 = 外部进入规则；非空 = 跨 Room 后续规则 |
| `from_artifact_type` | 否 | 仅 from_room 非空时有效 |
| `target_room` | 是 | 目标 room_key（必须在 area.rooms 中存在） |

**唯一性约束**：同一 Area 内，`(task_type, from_room, from_artifact_type)` 三元组唯一。注册时校验，有重复则拒绝注册。

**匹配优先级**（route 查询时）：

| 优先级 | 匹配条件 | match_type 值 |
|--------|---------|---------------|
| 1 | `task_type + from_room + from_artifact_type` 全匹配 | `from_room_exact` |
| 2 | `task_type + from_room` 匹配（忽略 artifact_type） | `from_room` |
| 3 | `task_type` 匹配（from_room 为空的规则） | `direct` |
| 4 | 无匹配 | → 返回 404 |

`route` 端点返回单条最高优先级匹配。`next` 端点返回全部匹配（因为不传 task_type，可能命中多条不同 task_type 的规则）。

### 3.4 area_event_logs 表（Phase 3，v0.1 不实现）

```sql
CREATE TABLE area_event_logs (
    event_id    TEXT        PRIMARY KEY,
    area_id     TEXT        NOT NULL REFERENCES area_definitions(area_id),
    event_type  TEXT        NOT NULL,  -- 'route_query' | 'next_query'
    task_type   TEXT,
    from_room   TEXT,
    target_room TEXT,
    payload     JSONB,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

## 4. API 合约

### 4.1 register-area（Phase 0）

```
POST /api/admin/register-area
```

Request:
```json
{
  "area_id": "area-seo-production",
  "area_key": "seo_production",
  "version": 1,
  "supersedes_id": "",
  "rooms": [
    {"room_key": "seo_engine_room", "version": 1, "role": "producer"},
    {"room_key": "seo_audit_room", "version": 1, "role": "inspector"}
  ],
  "routing_rules": [
    {"task_type": "seo_content", "target_room": "seo_engine_room"},
    {"task_type": "seo_audit", "target_room": "seo_audit_room"},
    {"task_type": "seo_audit", "from_room": "seo_engine_room", "from_artifact_type": "seo_article", "target_room": "seo_audit_room"}
  ],
  "allowed_task_types": ["seo_content", "seo_audit"],
  "max_concurrent_tasks": 10,
  "docks": [],
  "dock_bindings": []
}
```

校验规则：
- `area_id`, `area_key`, `version` 必填
- `rooms` 非空，每个 `room_key + version` 必须对应已注册的 Room Definition
- `routing_rules` 非空，每条 `target_room` 必须在 `rooms` 中存在
- `routing_rules` 三元组 `(task_type, from_room, from_artifact_type)` 唯一
- `allowed_task_types` 非空
- `docks` 和 `dock_bindings` 在 v0.1 接受并存储，但不校验内容、不启用代理

Response (201):
```json
{
  "area_id": "area-seo-production",
  "status": "registered"
}
```

### 4.2 list-areas（Phase 0）

```
GET /api/admin/areas?limit=50&offset=0&area_key=&status=
```

可选过滤参数：`area_key`（精确匹配）、`status`（枚举：candidate/stable/archived）。

Response:
```json
{
  "areas": [
    {
      "area_id": "area-seo-production",
      "area_key": "seo_production",
      "version": 1,
      "status": "stable",
      "allowed_task_types": ["seo_content", "seo_audit"],
      "room_count": 2,
      "registered_at": "2026-03-31T10:00:00Z"
    }
  ],
  "count": 1
}
```

### 4.3 get-area（Phase 0）

```
GET /api/admin/areas/{area_id}
```

Response: 完整 Area Definition（含 rooms、routing_rules、docks、dock_bindings）。

### 4.4 route（Phase 1）

```
GET /api/area/{area_id}/route?task_type=seo_content
```

Response:
```json
{
  "target_room": "seo_engine_room",
  "room_definition_id": "room-seo-engine-v1",
  "task_type": "seo_content",
  "match_type": "direct"
}
```

错误：
- `task_type` 不在 `allowed_task_types` → 422
- 无匹配规则 → 404
- `area_id` 不存在 → 404

### 4.5 next（Phase 1）

```
GET /api/area/{area_id}/next?from_room=seo_engine_room&artifact_type=seo_article
```

Response（有后续，可能多条）：
```json
{
  "routes": [
    {
      "target_room": "seo_audit_room",
      "room_definition_id": "room-seo-audit-v1",
      "task_type": "seo_audit",
      "match_type": "from_room_exact"
    }
  ],
  "count": 1
}
```

Response（无后续）：
```json
{
  "routes": [],
  "count": 0
}
```

注意：同一 `(from_room, from_artifact_type)` 可能匹配多条不同 `task_type` 的规则（如文章完成后既可送审计也可送刷新）。`next` 返回全部匹配，调用方自行选择。`task_type` 来源于匹配到的 routing_rule 的 `task_type` 字段。

### 4.6 dock proxy（Phase 2，v0.1 不实现）

```
POST /api/plugin/dock/{dock_id}
```

v0.1 返回 501 Not Implemented。

## 5. 版本管理与活跃版本发现

Area 遵循与 Room 相同的版本策略（key + version + supersedes + status）。

**活跃版本查找规则**：所有 `area_id` 级别的 API（route、next）直接按 `area_id` 精确查找。调用方需要知道具体的 `area_id`。

如需按 `area_key` 查找最新稳定版：
```
GET /api/admin/areas?area_key=seo_production
→ 返回该 key 下所有版本，调用方取 status=stable 的最新版
```

v0.1 不提供自动 latest-stable 解析，和 Room 的行为一致（Room 也是 caller 指定 room_definition_id）。

## 6. 向后兼容

| 场景 | 行为 |
|------|------|
| 旧 Task → Room 直入（不经 Area） | **继续支持**。create-task + accept-task 不改 |
| 新 Task → Area 路由 | 调用方先 `GET /api/area/{id}/route`，拿到 room_definition_id，再走现有链路 |
| Room 不在任何 Area 里 | 完全正常工作 |
| Room 同时在多个 Area 里 | 允许。Area 引用 Room Definition，不独占 |

**Area 是可选的上层容器，不是必须。**

## 7. 与现有系统的关系

```
Area Definition（新增，定义层）
├── Governor（routing_rules + allowed_task_types + max_concurrent_tasks）
├── Dock（Phase 2，v0.1 存储但不启用）
├── dock_bindings（Phase 2）
│
├── Room Definition（已有，不改，不感知 Area）
│   ├── Workflow Template（已有）
│   ├── Node Template（已有）
│   └── Cell / Skill（已有）
│
└── area_event_logs（Phase 3）
```

## 8. 解决的问题 vs 不解决的问题

### v0.1 解决

| 问题 | 解法 |
|------|------|
| Task 路由靠 Agent 猜 | `GET /route` 返回目标 Room |
| 单 Room 膨胀 | 拆成多 Room Definition 挂在同一 Area |
| 跨 Room 后续无标准查询 | `GET /next` 返回下一站 |

### Phase 2+ 解决

| 问题 | 解法 |
|------|------|
| 外部系统无标准接入 | Dock 注册 + dock_bindings + 代理转发 |
| Dock credential 泄漏 | Agent 只拿到 dock_id，走 proxy |
| 跨 Room 审计缺失 | area_event_logs |

### 不解决（显式排除）

| 排除项 | 原因 |
|--------|------|
| 自动跨 Room 触发 | Area 不编排，调用方自行驱动 |
| Room 内部 Workflow 调度 | 已有 dispatch_rules（待激活） |
| Agent 能力匹配 | 属于 Agent Capability Model |
| 收费/计量 | 属于 Control Plane |
| 跨 Area 协调 | 过早 |
| max_concurrent_tasks 强制执行 | v0.1 只存储，不 enforce（无 runtime 计数器） |

## 9. 隐喻映射

| 港口概念 | Matrix 概念 | 说明 |
|---------|------------|------|
| 港口 | Area Definition | 定义层容器 |
| 工厂 | Room Definition | 生产能力定义 |
| 码头 | Dock | 外部接入点（Phase 2） |
| 港务局 | Governor | 路由查询 + 准入 |
| 航道图 | routing_rules | 静态路由表 |
| 货物 | Artifact | Task 的产物 |
| 仓库/集装箱 | Box | 产物存储 + 多下游交付（见 `box/`） |
| 船 | Task | 一次执行请求 |
| 工人 | Agent | 在 Room 内执行 |

"仓库"由 Box 独立建模（见 `box/` 需求目录）。航道图不是自动航运系统——港口只提供航道信息，船长（调用方）自己决定是否出航。

## 10. 实现路径

### v0.1 scope = Phase 0 + Phase 1

| 阶段 | 内容 | 端点 | 改动量 |
|------|------|------|--------|
| Phase 0 | DB migration + domain types + register-area + list-areas + get-area | 3 端点 | ~250 行 |
| Phase 1 | route + next 查询 | 2 端点 | ~150 行 |

### 后续

| 阶段 | 内容 | 端点 |
|------|------|------|
| Phase 2 | Dock 校验 + dock proxy | 1 端点 |
| Phase 3 | area_event_logs | 0 端点（内部记录） |

### Phase 0 register-area 的 Dock 处理

v0.1 的 `register-area` 接受 `docks` 和 `dock_bindings` 字段并原样存入 JSONB，但：
- 不校验 dock 内容（protocol、capability 等）
- 不校验 dock_bindings 引用
- 不启用 dock proxy 端点（返回 501）

这样 Area YAML 可以提前写 Dock 定义，Phase 2 激活时不需要重新注册 Area。

## 11. 待讨论（已收敛）

- [ ] Dock proxy 的 credential 存储方案
- [ ] area_event_logs 的 retention policy
- [ ] max_concurrent_tasks 的 enforcement 时机（Phase 1 还是后续）
