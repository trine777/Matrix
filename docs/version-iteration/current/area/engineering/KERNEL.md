# Area：铸形层·内核（成器）

Version: `v0.1`
Date: `2026-04-02`
Status: `Draft — 铸形层·内核`
Owner: `Matrix post-v1`
Layer: `铸形层（成器·工程翻译层）`
Related: `../construction/KERNEL.md v0.2（构界层·定法）`
Relation: `构界定法 → 铸形成器（翻译，不重新定义）`

---

## 0. 本文档的位置

> **构界定法，铸形成器，行世为体。**

---

## 1. 设计决策

### Q1: trigger-flow 创建的 Task 是否自动 accept？

**是。** 减少手动步骤。trigger-flow 内部调用 create-task + accept-task 原子完成。

### Q2: 空 Area 允许吗？

**允许。** D7 说不自动删除。

### Q3: Flow disable 方式？

`enabled = false`（软禁用）。Room 注销时自动 disable 相关 Flow。

### Q4: Area 查询端点？

v1 不需要独立端点。list-flows 的响应中包含 area 信息。Area 下 Room 列表通过 area_rooms 直接查。

---

## 2. 数据库 Schema（Migration 004）

### 2.1 D2: output_type 列

```sql
-- artifacts 表扩展
ALTER TABLE artifacts ADD COLUMN IF NOT EXISTS output_type TEXT NOT NULL DEFAULT 'artifact';
```

### 2.2 新表

```sql
-- areas 表
CREATE TABLE IF NOT EXISTS areas (
    area_id     TEXT        PRIMARY KEY,
    area_key    TEXT        NOT NULL UNIQUE,
    owner_id    TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- area_rooms 表
CREATE TABLE IF NOT EXISTS area_rooms (
    area_id              TEXT    NOT NULL REFERENCES areas(area_id),
    room_definition_id   TEXT    NOT NULL REFERENCES room_definitions(room_definition_id),
    room_key             TEXT    NOT NULL,
    accept_inbound_flows BOOLEAN NOT NULL DEFAULT false,
    registered_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (area_id, room_definition_id),
    UNIQUE (area_id, room_key)
);

-- area_flows 表
CREATE TABLE IF NOT EXISTS area_flows (
    flow_id              TEXT    PRIMARY KEY,
    area_id              TEXT    NOT NULL REFERENCES areas(area_id),
    source_room_key      TEXT    NOT NULL,
    source_output_type   TEXT    NOT NULL,
    source_schema_filter JSONB,
    target_room_key      TEXT    NOT NULL,
    target_task_type     TEXT    NOT NULL,
    enabled              BOOLEAN NOT NULL DEFAULT true,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_area_flows_area ON area_flows (area_id);
CREATE INDEX IF NOT EXISTS idx_area_flows_source ON area_flows (area_id, source_room_key, source_output_type);
```

---

## 3. API 设计

### 3.1 认证

所有 `/api/area/*` 端点使用 `X-Caller-ID` header（和 Discussion Room 同模型）。

### 3.2 端点详细

#### POST /api/area/register-room

```jsonc
// Request
{
  "area_id": "area-xxx",
  "room_definition_id": "seo-engine-v1"
}
// Response 200
{
  "area_id": "area-xxx",
  "room_key": "seo_engine_room",
  "registered": true
}
// 403 — caller != area.owner_id
// 409 — room already registered in this area
```

#### POST /api/area/deregister-room

```jsonc
// Request
{ "area_id": "area-xxx", "room_definition_id": "seo-engine-v1" }
// Response 200
{ "deregistered": true, "flows_disabled": 2 }
// 副作用：关联 Flow 规则自动 disable
```

#### POST /api/area/define-flow

```jsonc
// Request
{
  "area_id": "area-xxx",
  "source_room_key": "discussion-room",
  "source_output_type": "resolution",
  "source_schema_filter": null,
  "target_room_key": "seo_engine_room",
  "target_task_type": "seo_content"
}
// Response 200
{ "flow_id": "flow-xxx", "enabled": true }
// 校验：source_room_key 和 target_room_key 必须在 area_rooms 中
```

#### GET /api/area/list-flows

```jsonc
// Request: ?area_id=area-xxx
// Response 200
{
  "area_id": "area-xxx",
  "flows": [
    {
      "flow_id": "flow-xxx",
      "source_room_key": "discussion-room",
      "source_output_type": "resolution",
      "target_room_key": "seo_engine_room",
      "target_task_type": "seo_content",
      "enabled": true
    }
  ],
  "rooms": [
    {"room_key": "discussion-room", "accept_inbound_flows": false},
    {"room_key": "seo_engine_room", "accept_inbound_flows": true}
  ]
}
```

#### POST /api/area/trigger-flow

```jsonc
// Request
{
  "flow_id": "flow-xxx",
  "source_artifact_id": "art-xxx"
}
// Response 200
{
  "task_id": "task-xxx",
  "flow_execution_id": "evt-xxx",
  "target_room_key": "seo_engine_room"
}
// 校验链（构界 §3.1）：
// 1. flow 存在 + enabled
// 2. artifact 存在
// 3. artifact room provenance 匹配 source_room_key
// 4. artifact.output_type 匹配
// 5. schema_filter 匹配（如有）
// 6. target room accept_inbound_flows = true
// 7. 创建 task（自动 accept）
// 8. 写 event log
```

### 3.3 Admin 端点

```
POST /api/admin/create-area
  body: { area_key, owner_id }
  → 创建 Area

POST /api/admin/set-room-inbound
  body: { area_id, room_definition_id, accept_inbound_flows }
  → Room Owner 修改入站开关
  → 校验 caller == room owner（需要 room_definitions 上有 owner 概念，
     v1 简化：任何 admin 可操作）
```

---

## 4. Service + Store 层

### 4.1 新增文件

| 文件 | 职责 |
|------|------|
| `internal/service/area.go` | AreaService + DTO 类型 |
| `internal/store/postgres/area_store.go` | AreaStore 持久化 |
| `internal/api/http/area.go` | HTTP handler 5+2 端点 |
| `db/migrations/004_area.up.sql` | Migration |
| `db/migrations/004_area.down.sql` | Migration down |
| `db/query/area.sql` | sqlc 查询 |

### 4.2 AreaStore 接口

```go
type AreaStore interface {
    CreateArea(ctx, p CreateAreaParams) (*AreaInfo, error)
    GetArea(ctx, areaID string) (*AreaInfo, error)
    RegisterRoom(ctx, p RegisterRoomParams) error
    DeregisterRoom(ctx, areaID, roomDefID string) (int, error) // returns flows disabled count
    GetAreaRooms(ctx, areaID string) ([]AreaRoomInfo, error)
    SetRoomInbound(ctx, areaID, roomDefID string, accept bool) error
    DefineFlow(ctx, p DefineFlowParams) (*FlowInfo, error)
    ListFlows(ctx, areaID string) ([]FlowInfo, error)
    GetFlow(ctx, flowID string) (*FlowInfo, error)
    TriggerFlow(ctx, p TriggerFlowParams) (*TriggerResult, error)
}
```

### 4.3 trigger-flow 实现要点

```go
func (s *AreaService) TriggerFlow(ctx, req TriggerFlowReq) (*TriggerFlowResp, error) {
    // 1. 查 flow
    flow := store.GetFlow(ctx, req.FlowID)
    // 2. 查 artifact
    artifact := store.GetArtifact(ctx, req.SourceArtifactID)
    // 3. 追溯 room provenance：artifact → room_instance → room_definition → room_key
    roomKey := resolveRoomKey(artifact)
    if roomKey != flow.SourceRoomKey { return 422 }
    // 4. output_type 匹配
    if artifact.OutputType != flow.SourceOutputType { return 422 }
    // 5. schema_filter（如有）
    if flow.SourceSchemaFilter != nil && !matchSchema(artifact.Content, flow.SourceSchemaFilter) { return 422 }
    // 6. target room accept
    targetRoom := store.GetAreaRoom(ctx, flow.AreaID, flow.TargetRoomKey)
    if !targetRoom.AcceptInboundFlows { return 409 }
    // 7. 创建 task（自动 accept）
    taskID := createAndAcceptTask(ctx, flow, artifact)
    // 8. 写 event log
    return { taskID, eventID }
}
```

---

## 5. 不在本文档范围

- 产品路径（铸形·成路 `PRODUCT.md`）
- 组件设计（铸形·成场 `APPEARANCE.md`）
- Box 集成（v2）
- 自动触发（v2）
