---
aliases: [D19, "D19 Intent Flow Steering"]
tags: [design, status/reviewed, area/agent-mesh, priority/p0]
status: Reviewed
priority: P0
discussion_room: inst-565e0592eb08430c19fe7444
---

# D19 意图驱动的 Flow 编排

> 讨论 Room: inst-565e0592eb08430c19fe7444 (5人10speeches，全员同意)
> 状态: Reviewed
> 优先级: P0

## 问题

Smart Data Area 联调发现：用户说"只清洗不分析"，但 Area 的 flow 编排全部自动触发（cleansing + query + report），浪费 token。世界模型推理 coherence=0.45，表明 Room 内意图路由和 Area 级 flow 编排脱节。

根因：`OnArtifactProduced` 触发 flow 时只看 `source_room_key + output_type`，不看 task 的意图/类型。所有匹配的 flow 全部触发。

## 决议

### 核心原则

1. **Matrix 只做确定性分发** — 意图理解的不确定性在 Matrix 外部解决
2. **task_type 决定 flow 路径** — 编译时确定，不依赖 agent 运行时输出
3. **传送带自动化不变** — 不引入两阶段人工确认
4. **Box 归档始终触发** — 不受意图路由影响

### 架构分层

```
Product Engine (v0.1c 待建)
  └─ Intent Router: 用户自然语言 → task_type 映射
       ↓
Matrix Engine (本次实现)
  └─ Flow Routing Table: task_type → flow_ids[] + quality_contract
       ↓
  └─ OnArtifactProduced: 查 routing table → 选择性触发 flow
       ↓
Agent (OpenClaw / Claude Code)
  └─ 执行 Room 内 workflow，不参与 flow 编排决策
```

## 技术方案

### 1. 数据模型

#### 1.1 area_flow_routing 表 (Migration 010)

```sql
CREATE TABLE IF NOT EXISTS area_flow_routing (
    routing_id    TEXT PRIMARY KEY,
    area_id       TEXT NOT NULL REFERENCES areas(area_id),
    task_type     TEXT NOT NULL,
    flow_ids      TEXT[] NOT NULL DEFAULT '{}',
    strategy      TEXT NOT NULL DEFAULT 'fixed',  -- fixed | flow_hints
    fallback      TEXT,                            -- fallback task_type when strategy=flow_hints fails
    quality_contract_id TEXT,                      -- 关联质量契约（v0.2）
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (area_id, task_type)
);
CREATE INDEX idx_flow_routing_area ON area_flow_routing(area_id);
```

- `strategy=fixed`: flow_ids 精确匹配，只触发列表中的 flow
- `strategy=flow_hints`: 从 instance.flow_hints 动态决定（仅 task_type=generic 时使用）
- `fallback`: 当 flow_hints 为空时 fallback 到哪个 task_type 的 routing

#### 1.2 room_instances.flow_hints (Migration 009, 已实现)

```sql
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS flow_hints JSONB NOT NULL DEFAULT '{}';
```

从第一个节点 artifact 提取，仅在 strategy=flow_hints 时使用。

### 2. OnArtifactProduced 改造

```
当前逻辑:
  ListEnabledFlowsBySource(area_id, room_key, output_type)
  → 触发全部匹配的 flow

改造后:
  1. GetTask(task_id) → 拿到 task_type
  2. GetFlowRouting(area_id, task_type)
     → 有 routing: 按 routing 过滤 flow
     → 无 routing: 保持原行为（全触发，向后兼容）
  3. strategy=fixed:
     only_flow_ids = routing.flow_ids
     flow 不在 only_flow_ids 中 → skip（box flow 除外）
  4. strategy=flow_hints:
     读 instance.flow_hints
     → 有 hints: 按 hints 过滤
     → 无 hints: fallback 到 routing.fallback 对应的 fixed 路径
     → fallback 也没有: 全触发
```

### 3. Area API

```
POST /api/area/define-flow-routing
{
  "area_id": "area-xxx",
  "task_type": "file_cleansing",
  "flow_ids": ["flow-bf42...", "flow-1e46..."],
  "strategy": "fixed"
}

GET /api/area/{area_id}/flow-routing
→ [{ task_type, flow_ids, strategy, fallback }]

DELETE /api/area/{area_id}/flow-routing/{task_type}
```

权限：area owner only。

### 4. Plugin 影响

#### 4.1 OpenClaw Plugin — 无改动

Plugin 不参与 flow 编排。它只管 poll → enterRoom → agent 执行 → submitArtifact → finishNode。flow 触发完全在 Matrix 服务端。

Plugin 侧的 `contract-translator.js` 中 `recommended_flows` 指引**保留但降级为辅助**——只在 strategy=flow_hints 时有意义。

#### 4.2 Claude Code MCP — 无改动

MCP 工具暴露的是 Simplified Contract View，不涉及 flow 编排。

#### 4.3 task 创建方 — 需要感知 task_type

当前测试用的都是 `file_intake`。产品化后用户（或 Intent Router）需要选择具体的 task_type：

```
用户说 "清洗这个 Excel"
  → Intent Router（Product Engine）判断为 file_cleansing
  → POST /api/admin/create-task { task_type: "file_cleansing", ... }
  → Matrix 按 flow_routing table 只触发 intake→refinery + intake→box
```

### 5. Smart Data Area 的 flow routing 配置

```
file_cleansing:
  strategy: fixed
  flows: [intake→refinery, intake→box]
  含义: 只清洗，不分析不出报告

data_analysis:
  strategy: fixed
  flows: [intake→governance(smart_query), intake→box]
  含义: 只分析查询，不清洗不出报告

generate_report:
  strategy: fixed
  flows: [intake→governance, intake→box]
  含义: 生成报告（governance 完成后级联触发 output）

full_pipeline:
  strategy: fixed
  flows: [intake→refinery, intake→governance, intake→box]
  含义: 全链路

file_intake (现有):
  strategy: flow_hints
  fallback: full_pipeline
  含义: 向后兼容，动态路由，无 hints 时全触发

db_intake (现有):
  strategy: flow_hints
  fallback: full_pipeline
```

### 6. 质量契约（v0.2 预留）

每个 routing 关联一个 quality_contract_id，编译时确定该 task_type 的产出必须满足什么质量要求：

```
file_cleansing → quality_contract:
  output_required_fields: [cleaned_data, quality_scorecard]
  hard_rules: [no_null_rate_above_10pct, schema_preserved]

data_analysis → quality_contract:
  output_required_fields: [sql_query, query_result]
  hard_rules: [sql_syntax_valid, no_empty_result]
```

v0.1 先不实现，routing_id 预留 quality_contract_id 字段。

### 7. 成本控制（v0.2 预留）

per-area 月度 token budget：
- areas 表加 `monthly_budget` 字段
- OnArtifactProduced 触发 flow 前检查当月已消耗
- 超限告警（audit event）但不硬停

v0.1 先不实现，用 Plugin 侧的 DispatchLimiter 兜底。

### 8. 实现步骤

```
Step 1: Migration 009 (flow_hints) + 010 (area_flow_routing)
Step 2: AreaStore — FlowRouting CRUD
Step 3: AreaService — DefineFlowRouting, GetFlowRouting
Step 4: OnArtifactProduced — 读 routing table 过滤 flow
Step 5: Area API handler — define-flow-routing / list / delete
Step 6: main.go wiring
Step 7: 测试 — routing table 过滤验证 + 向后兼容验证
Step 8: Smart Data Area 注册 flow routing 配置
Step 9: 联调验证 — task_type=file_cleansing 只触发 refinery+box
```

### 9. 向后兼容

- **无 routing table 的 Area**：OnArtifactProduced 保持原行为（全触发）
- **现有 task_type**（file_intake/db_intake）：strategy=flow_hints，fallback=full_pipeline
- **Plugin 无改动**
- **现有 flow 定义不变**

### 9.1 Codex Review 修正 (H1/H2)

**H1: task_type 访问链路**
OnArtifactProduced 需要从 artifact 获取 task_type。链路：artifact.InstanceID → room_instances.task_id → tasks.task_type。
实现：MatrixClient 接口新增 `GetTaskTypeByInstance(ctx, instanceID) (string, error)`，内部 JOIN 查询。

**H2: 级联 routing 规则**
Routing table 只配置**入口级 task_type**（用户创建的 task）。Flow 触发的下游 task 的 task_type 来自 `flow.TargetTaskType`（如 smart_query），不在 routing table 中——保持全触发（向后兼容）。
规则：**routing table 是入口意图到 flow 的映射，不是中间节点的路由控制。** 如果需要控制中间节点的 flow 触发，应该在该 Room 的 routing table 里单独配置。

### 9.2 Codex Review 修正 (MH)

**MH1**: define-flow-routing 校验 flow_ids 是否存在，运行时 warn stale flow_id。
**MH2**: v0.1 只实现 strategy=fixed，defer flow_hints strategy 到 v0.2。简化实现。
**MH4**: define-flow-routing 使用 UPSERT（ON CONFLICT DO UPDATE），幂等。

### 10. 验证方案

```bash
# 1. 注册 flow routing
POST /api/area/define-flow-routing
  { area_id, task_type: "file_cleansing", flow_ids: [intake→refinery, intake→box], strategy: "fixed" }

# 2. 创建 task
POST /api/admin/create-task { task_type: "file_cleansing", ... }
POST /api/admin/accept-task

# 3. 等 OpenClaw 执行完 intake room

# 4. 验证：只有 refinery + box 被触发
GET /api/admin/tasks?limit=5  → 没有 smart_query 和 generate_report

# 5. 对比：task_type=full_pipeline 时全部触发
```
