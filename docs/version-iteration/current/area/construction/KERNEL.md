# Area：构界层·内核（定法）

Version: `v0.2`
Date: `2026-04-02`
Status: `Draft — 构界层（v0.2: Codex review 修复 D8 违反 + schema 匹配 + room 校验 + veto 写权限）`
Owner: `Matrix post-v1`
Layer: `构界层（定法·世界语法层）`
Related: `PRODUCT.md（产品层·显义）, APPEARANCE.md（外观层·立序）`
Relation: `互校互促（非串行依赖）`
Input: `讨论会 D1-D8 决策 + World Model 推理（91 分，无 critical）`

---

## 0. 本文档的位置

> **法定其真，义定其名，序定其形；三者互校互促，涌现其场。**

构界层定义 Area 的世界语法。输入来自两场讨论会的 8 项决策（ARCH-001 + ARCH-002）。

### D1-D8 翻译完整性

| 决策 | 本文档覆盖 | 位置 |
|------|-----------|------|
| D1 Room 统一抽象 | ✓ §5 共享基础设施原则 | §5.1 |
| D2 output_type | ✓ §2.4 + §2.3 schema_filter | §2.3, §2.4 |
| D3 DiscussionContract | 不在 Area scope | 独立需求 |
| D4 Agent 身份 | 不在 Area scope | 独立需求 |
| D5 Flow 手动触发 | ✓ §3 | §3.1 |
| D6 Owner 分权 + 否决 | ✓ §4 含写权限定义 | §4 |
| D7 无状态机 | ✓ §2.1 + §5.4 不自动删除 | §2.1 |
| D8 ≤5 端点 | ✓ §6 严格 5 个 | §6 |

---

## 1. Area 是什么

> Area = 港口。Room = 工厂。Flow = 航线。

**一句话**：Area 是 Room 的上层容器，让多个 Room 的产物可以按规则流转。

Area 同时参与定义层（注册蓝图 + 定义 Flow 规则）和运行层（触发具体 Flow）。

### 1.1 Area 不是什么

- 不是 Room 的替代品——Area 不执行任务
- 不是编排引擎——v1 Owner 手动触发（D5）
- 不是状态机——v1 无 Area 级生命周期（D7）
- 不聚合 Room 健康——各 Room 独立生命周期（D7）

---

## 2. 对象定义

### 2.1 Area（区域）

| 字段 | 类型 | 说明 |
|------|------|------|
| `area_id` | string PK | 唯一标识 |
| `area_key` | string UNIQUE | 人类可读 key |
| `owner_id` | string | Area 所有者（创建者） |
| `created_at` | timestamp | 创建时间 |

**法则**：
- Area 是命名容器，没有状态机（D7）
- Room 全部注销后 Area 为空但不自动删除，需 Owner 显式删除（D7）

### 2.2 Area Room 注册（area_rooms）

| 字段 | 类型 | 说明 |
|------|------|------|
| `area_id` | string FK | 所属 Area |
| `room_definition_id` | string FK | 注册的 Room 蓝图 |
| `room_key` | string | Room 的 key（用于 Flow 匹配） |
| `accept_inbound_flows` | boolean | Room Owner 是否接受入站 Flow（D6） |
| `registered_at` | timestamp | 注册时间 |
| PK | `(area_id, room_definition_id)` | 同一 Room 不能在同一 Area 注册两次 |

**法则**：
- 注册的是蓝图（room_definitions），不是实例
- 一个 Room 可被多个 Area 注册（Room 不独占于 Area）
- `accept_inbound_flows` 默认 false——Room Owner 必须显式开启入站
- `(area_id, room_key)` 唯一——同一 Area 内不能有两个同 key 的 Room
- **写权限**（D6）：`accept_inbound_flows` 只能由 Room Owner 修改，Area Owner 不能改。修改通过 `POST /api/admin/set-room-inbound` 端点（在 admin 命名空间，不计入 Area 的 5 端点上限）

### 2.3 Flow 规则（area_flows）

| 字段 | 类型 | 说明 |
|------|------|------|
| `flow_id` | string PK | 规则唯一标识 |
| `area_id` | string FK | 所属 Area |
| `source_room_key` | string | 源 Room key（必须在 area_rooms 中） |
| `source_output_type` | string | 匹配的产出类型（artifact / resolution） |
| `source_schema_filter` | jsonb | 可选，对 content 做 schema 级过滤（如 `{"article_type": "seo"}` 必须存在） |
| `target_room_key` | string | 目标 Room key（必须在 area_rooms 中） |
| `target_task_type` | string | 在目标 Room 创建什么类型的 Task |
| `enabled` | boolean | 是否启用 |
| `created_at` | timestamp | 创建时间 |

**法则**：
- Flow 规则定义在蓝图级
- `source_room_key` 和 `target_room_key` 必须是本 Area 已注册的 Room——define-flow 时校验
- Flow 匹配按 `output_type` + 可选 `source_schema_filter` 做类型匹配
- **不做数据转换**——格式不匹配时拒绝，不自动转换（讨论会边界约束）
- 同一对 source→target 允许多条规则（不同 output_type 或不同 schema_filter）

### 2.4 output_type（统一产物类型，D2）

扩展 `artifacts` 表加 `output_type` 列。

| 值 | 来源 | 说明 |
|----|------|------|
| `artifact` | 执行车间 | 默认值 |
| `resolution` | 讨论车间 | Discussion Room 结论 |

---

## 3. Flow 触发机制（D5）

### 3.1 手动触发（v1）

```
Owner 调 POST /api/area/trigger-flow
  body: { flow_id, source_artifact_id }
  ↓
校验链：
  1. flow_id 存在、enabled、属于 caller 的 Area
  2. source_artifact_id 存在
  3. source artifact 来自 flow.source_room_key 对应的 Room
     （通过 artifact → room_instance → room_definition → room_key 追溯）
  4. artifact.output_type 匹配 flow.source_output_type
  5. 如果 flow.source_schema_filter 非空，artifact.content 必须包含指定字段
  6. target_room 的 accept_inbound_flows = true
  ↓
创建 Task：
  task_type = flow.target_task_type
  input_payload = { source_artifact_id, source_output_type, flow_id, ... }
  matched_room_definition_id = target room definition
  ↓
返回 { task_id, flow_execution_id }
```

### 3.2 Flow 执行记录

每次 trigger-flow 记录一条执行记录（复用 `execution_event_logs`）：

```
event_type = "flow_triggered"
entity = "area"
payload = { flow_id, source_artifact_id, target_task_id, area_id }
```

---

## 4. Owner 分权模型（D6）

| 角色 | 权力 | 不能做 |
|------|------|--------|
| **Area Owner** | 创建 Area、注册/注销 Room、定义 Flow 规则、手动触发 Flow | 不能进入 Room 内部、不能改 accept_inbound_flows |
| **Room Owner** | 修改 `accept_inbound_flows` 开关、管理 Room 内部一切 | 不能定义跨 Room Flow 规则 |

**写权限明确**：
- `area_rooms.accept_inbound_flows`：只能由 Room Owner 通过 `POST /api/admin/set-room-inbound` 修改
- `area_flows.*`：只能由 Area Owner 通过 `/api/area/define-flow` 修改

**冲突规则**：Area Owner 建了 Flow 规则指向 Room B，但 Room B Owner 关了入站 → trigger-flow 拒绝（返回 409），Flow 规则保留但不可执行。

---

## 5. 与现有系统的关系

### 5.1 共享基础设施原则（D1）

D1 定义的 Room 共享层（5 张表）：`room_definitions / room_instances / seat_leases / event_logs（DB 表名 execution_event_logs）/ quality_gates`。Area 不重建这些，而是在其之上添加注册表和 Flow 层。

Area 额外触及的表（非 D1 范围，由 D2/D5 驱动）：`artifacts`（读 output_type 做 Flow 匹配）、`tasks`（trigger-flow 创建 Task）。

### 5.2 与 Box 的关系（v1 限制）

v1 Flow 只支持 Room-to-Room 路由。Box 作为 Flow target/source 是 v2 功能——需要 Box 实现后定义 Box 的 output_type 和 task_type 语义。

### 5.3 与 Discussion Room 的关系

- Discussion Room 可注册到 Area
- Resolution（output_type = "resolution"）可作为 Flow source
- Resolution.action_items 通过 Flow 流转为执行车间 Task

### 5.4 与执行车间的关系

- 执行车间 Artifact（output_type = "artifact"）可作为 Flow source
- trigger-flow 创建 Task，复用现有 create-task + accept-task 链路（自动 accept）

### 5.5 Area 不删除规则（D7）

Room 全部注销后 Area 为空但不自动删除。Flow 规则在 source/target Room 注销时自动 disable（不删除），Owner 重新注册 Room 后可重新 enable。

---

## 6. 5 个 API 端点（D8 严格遵守）

| # | 端点 | 方法 | 调用者 | 说明 |
|---|------|------|--------|------|
| 1 | `/api/area/register-room` | POST | Area Owner | 注册 Room 蓝图到 Area |
| 2 | `/api/area/deregister-room` | POST | Area Owner | 从 Area 注销 Room |
| 3 | `/api/area/define-flow` | POST | Area Owner | 定义 Flow 规则 |
| 4 | `/api/area/list-flows` | GET | Any authenticated | 列出 Area 的 Flow 规则 |
| 5 | `/api/area/trigger-flow` | POST | Area Owner | 手动触发一条 Flow |

**Area 创建**：`POST /api/admin/create-area`（在 admin 命名空间，不计入 D8 的 5 端点上限）。
**Room 入站控制**：`POST /api/admin/set-room-inbound`（在 admin 命名空间，Room Owner 操作）。

---

## 7. 开放问题（待铸形层回答）

1. trigger-flow 创建的 Task 是否自动 accept-task？（建议：自动，减少手动步骤）
2. 同一 Area 允许空（无 Room）吗？（建议：允许，D7 已说不自动删除）
3. Flow 规则 disable 时是软删除还是标记 enabled=false？（建议：enabled=false）
4. Area 查询端点（列出 Area 下的 Room）是否需要？（建议：v1 不需要，Room 列表从 area_rooms 直接查）
