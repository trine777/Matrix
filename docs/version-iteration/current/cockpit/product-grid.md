# Cockpit — 产品 3×3 查询层

Version: `v0.1`
Date: `2026-04-16`
Status: `Implemented — 已部署测试环境验证`
Related: `README.md（操作 XYZ 交互层）`

---

## 0. 本文档的位置

产品 3×3 定义数据怎么查和存。操作 XYZ（见 README.md）定义人怎么看和用。
本文档是后端实现的权威参考。

---

## 1. 产品坐标系

```
         ┌─────────────────┬─────────────────┬─────────────────┐
         │   构界 (定义态)   │   铸形 (执行态)   │   行世 (产出态)   │
┌────────┼─────────────────┼─────────────────┼─────────────────┤
│ 内核   │ [1,1] 规则书健康  │ [1,2] 引擎仪表   │ [1,3] 质量门禁   │
├────────┼─────────────────┼─────────────────┼─────────────────┤
│ 产品   │ [2,1] 能力图谱   │ [2,2] 吞吐看板    │ [2,3] 交付记录   │
├────────┼─────────────────┼─────────────────┼─────────────────┤
│ 外观   │ [3,1] 变更日志   │ [3,2] 活动流      │ [3,3] 注意力板   │
└────────┴─────────────────┴─────────────────┴─────────────────┘
                          + MCP 面板（独立维度）
```

## 2. 9 Cell + MCP 数据内容

### [1,1] 构界·内核 — 规则书健康

rooms/skills/workflows/flows/tokens 的计数和状态分布。

来源表：`room_definitions`, `skill_specs`, `workflow_templates`, `areas`, `area_flows`, `agent_tokens`

### [1,2] 铸形·内核 — 引擎仪表

instance 状态分布, seat 状态分布, 24h 状态跳转数, 24h 重试数。

来源表：`room_instances`, `seats`, `execution_event_logs`

### [1,3] 行世·内核 — 质量门禁

content integrity 违规数, failure_reason 聚合, 幂等命中数(global)。

来源表：`room_instances`, `idempotency_records`

### [2,1] 构界·产品 — 能力图谱

支持的 task types, room 容量, flow 图, 已挂 MCP 列表。

来源表：`room_definitions`, `area_rooms`, `area_flows`, `area_mcps`

### [2,2] 铸形·产品 — 吞吐看板

任务数(created/completed/failed/in_progress), artifacts 数, 平均耗时, 按 room 拆分, flow 触发数。

来源表：`tasks`, `artifacts`, `execution_event_logs`, `area_flow_events`

### [2,3] 行世·产品 — 交付记录

审批数(auto/human), 平均/最大 review 轮次, 平均 score, box 入库/消费数。

来源表：`review_records`, `box_items`, `box_consumers`

### [3,1] 构界·外观 — 变更日志

时间段内的 audit_events 变更记录（排除 mcp.* 和 agent.*）。

来源表：`audit_events`

### [3,2] 铸形·外观 — 活动流

在线 agent 列表(agent/room/node/task/since), 最近关键状态转换事件。

来源表：`seats`, `room_instances`, `execution_event_logs`

### [3,3] 行世·外观 — 注意力板

pending_review 任务, blocked 任务, heartbeat_lost seats, 到期 token, disabled MCP。

来源表：`tasks`, `room_instances`, `seats`, `agent_tokens`, `area_mcps`

### MCP 面板

mount 列表(key/type/endpoint/status), agent 上报的 tool_call 聚合(by mcp, by tool)。

来源表：`area_mcps`, `audit_events` (event_type = 'mcp.tool_call')

## 3. 实现文件

| 文件 | 职责 |
|------|------|
| `internal/service/cockpit.go` | CockpitService + CockpitStore 接口 + 全部 DTO |
| `internal/service/cockpit_diagnosis.go` | Z=1 诊断引擎（规则 + 进化） |
| `internal/store/postgres/cockpit_store.go` | 11 个聚合 SQL 方法 |
| `internal/api/http/cockpit.go` | GET /api/cockpit handler |

## 4. API

```
GET /api/cockpit?area_id=xxx&since=RFC3339&until=RFC3339
Authorization: Bearer {JWT}
权限: area admin

返回: { diagnosis, construction, engineering, runtime, mcp }
```
