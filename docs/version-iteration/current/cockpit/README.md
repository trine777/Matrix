# Cockpit — 驾驶舱操作界面规格

Version: `v0.1`
Date: `2026-04-16`
Status: `Draft — Codex reviewed, 修正后`
Owner: `Matrix post-v1`

---

## 0. 本文档的位置

驾驶舱有两套坐标系，互不替代：

| 坐标系 | 用途 | 定义位置 |
|--------|------|---------|
| **产品 3×3** | 后端查询组织（数据怎么存和查） | 本目录 `product-grid.md` |
| **操作 XYZ** | 前端交互组织（人怎么看和用） | 本文件 |

产品 3×3 = store 层的查询分类。操作 XYZ = 用户导航和交互的结构。
诊断引擎做桥梁：从产品 3×3 的原始数据，翻译成操作 XYZ 的用户语言。

---

## 1. 操作坐标系定义

### 三轴

```
Z 意图（做什么）
│
│  行 ─── 改变系统状态（已有 + 新建）
│  断 ─── 理解系统（诊断 + 归因 + 建议）
│  观 ─── 感知系统（颜色 + 指标 + 时间线）
│
└──────────────── X 实体（看什么东西）
╱  Area    Room    Flow    Task    Seat    MCP
╱
Y 深度（看多深）
╱
概览 ─── 色 + 一句话
详情 ─── 指标 + 列表
溯源 ─── 因果链 + 原始记录
```

### X 轴 — 实体（6 个）

| X | 含义 | 对应 DB 实体 | 从左到右 = 聚焦 |
|---|------|-------------|----------------|
| Area | 整个职业域 | areas, area_rooms, area_flows | 最粗 |
| Room | 一个能力域 | room_definitions, area_rooms | ↓ |
| Flow | 一条流转规则 | area_flows, area_flow_events | ↓ |
| Task | 一个具体任务 | tasks, room_instances, artifacts | ↓ |
| Seat | 一个执行位（agent 的运行时身份） | seats, agent_tokens | ↓ |
| MCP | 一个外接工具 | area_mcps, audit_events(mcp.*) | 独立维度 |

**设计决策**：
- Agent → Seat：可操作的是 seat（释放、heartbeat），agent 身份是 metadata
- +Flow：路由断裂、下游饥饿是高频故障，需要一等观测和操控
- Task 和 Seat 分开：Task 是工作单元，Seat 是执行者资源，关注点不同

### Y 轴 — 深度（3 层）

| Y | 用户问题 | 输出形式 | 信息密度 |
|---|---------|---------|---------|
| 概览 | 「正常吗？」 | 🟢🟡🔴 + 一行文字 | 低（人话） |
| 详情 | 「具体什么情况？」 | 数值 + 列表 + 比率 | 中（指标） |
| 溯源 | 「为什么？怎么来的？」 | 因果链 + 时间线 + 原始记录 | 高（机器数据） |

**从上到下是下钻**：先看颜色 → 不对就看数字 → 还不懂就追链路。

**溯源的 per-entity 契约**（每个 X 的溯源含义不同）：
- Task = execution_event_logs + artifacts + review_records
- Room = config/version 演进 + task 结果聚合
- Flow = 单次触发的上下游 artifact 链
- Area = topology/audit 事件时间线
- Seat = lease/heartbeat/action 历史
- MCP = mount/use/error 历史

### Z 轴 — 意图（3 层）

| Z | 动词 | 含义 | 副作用 | 权限 |
|---|------|------|--------|------|
| 观 | 看 | 感知系统状态 | 零 | view |
| 断 | 判 | 理解 + 决策（诊断、归因、建议） | 零 | view |
| 行 | 做 | 改变系统（修改已有 + 创建新的） | 改变状态 | operate / govern |

**Z=行 的设计原则**：
1. **薄封装**：cockpit 不重写逻辑，调用已有 admin/area/plugin API
2. **确认机制**：高风险操作需要确认（dry-run → confirm）
3. **审计追踪**：每个 action 写 audit_event（intent + actor + target + outcome）
4. **权限分级**：view（观+断）/ operate（常规行）/ govern（高危行）

---

## 2. 进化机制（v0.1 预留栏位，v0.2 填充）

进化不是第四轴，是贴在每个数据点上的时间标签。

**v0.1 状态**：API schema 已预留 `evolution` 字段，当前返回 null。填充逻辑在 v0.2 实现。

### 三层

| 层 | 问题 | 输出 | v0.1 | v0.2 |
|---|------|------|------|------|
| 快照 | 现在是什么 | 值 | ✅ | — |
| 趋势 | 在变好还是变坏 | 方向(↗→↘) + 幅度(delta) | 🔲 栏位预留 | ✅ 填充 |
| 模式 | 有没有规律 | recurring / periodic / structural | 🔲 栏位预留 | ✅ 填充 recurring，其余 v0.3 |

### v0.1 预留的数据结构

所有 `CellHealth`、`Issue`、`OkItem`、`Diagnosis` 都带可选 `evolution` 字段：

```json
{
  "evolution": {
    "direction": "improving",    // improving | stable | degrading
    "vs_prev": -0.12,             // 对比上一次快照的变化
    "window": "7d",               // 对比窗口
    "pattern": "recurring"        // null | recurring | periodic | structural
  }
}
```

v0.1 永远返回 `null`。v0.2 实现后自动填充。前端可以今天就读 `evolution` 字段，拿不到就按无数据处理。

### 趋势

```
趋势 = f(当前窗口, 对比窗口)

方向:
  ↗ improving  — 指标在往好的方向走
  → stable     — 波动 <5%
  ↘ degrading  — 指标在往坏的方向走
```

### 趋势与诊断的关系

**趋势影响排序/紧急度，不影响 severity 底线。**

| 指标状态 | 趋势方向 | severity | 排序 |
|---------|---------|----------|------|
| 超阈值 | ↘ 恶化中 | 不变 | 排前（更紧急） |
| 超阈值 | → 稳定 | 不变 | 正常位置 |
| 超阈值 | ↗ 改善中 | 不变 | 排后（在自愈） |
| 未超阈值 | ↘ 恶化中 | 新增 low 预警 | — |

理由：改善中的严重问题仍然是严重的，降级会掩盖真实风险。

### 模式识别（v1 scope）

v1 只做 **recurring**：同一个 issue type 在同一个 coord 连续 N 次出现。

```
如果 issue (coord, type) 连续出现 ≥3 次且未被 resolve → 标记为 structural
structural issue 的 severity 不自动提升，但在 UI 中标注 ⚠ recurring
```

periodic 和 structural（基于拓扑 diff）留 v2，需要 event_logs 时序分析。

### 快照存储

```sql
CREATE TABLE IF NOT EXISTS cockpit_snapshots (
    snapshot_id  TEXT        PRIMARY KEY,
    area_id      TEXT        NOT NULL,
    captured_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    metrics      JSONB       NOT NULL,  -- 关键指标压缩
    issues       JSONB       NOT NULL   -- 当次诊断的 issue 列表
);
CREATE INDEX IF NOT EXISTS idx_cockpit_snap_area_time
    ON cockpit_snapshots (area_id, captured_at DESC);
```

去重：同一 area 每小时最多存 1 份快照。

---

## 3. 有效功能格

6 X × 3 Y × 3 Z = 54 个理论格。标注有效格、无效格、v2 格。

### Area（域级）

| | Y=概览 | Y=详情 | Y=溯源 |
|---|--------|--------|--------|
| **Z=观** | ✅ 整体健康色 + 诊断摘要 + top anomalies | ✅ 完整 3×3 cell 指标 | ✅ Area 事件时间线 |
| **Z=断** | ✅ issues 列表（按严重性 + 趋势排序） | ✅ 失败归因 + room 横向对比 + 瓶颈定位 | ✅ flow 链路断裂分析 |
| **Z=行** | ✅ trigger-flow, 一键健康检查 | ✅ 批量 reset stale tasks/seats | ○ v2: 管道重建（批量 re-enable flow） |

### Room（房间级）

| | Y=概览 | Y=详情 | Y=溯源 |
|---|--------|--------|--------|
| **Z=观** | ✅ 🟢🟡🔴 + task 数 + fail_rate + 活跃 seat 数 | ✅ 按 node 拆分成功率、artifact 数、seat 使用率 | ✅ room_definition 版本演进 |
| **Z=断** | ✅ fail_rate 异常检测（对比 area 内其他 room） | ✅ 瓶颈 node 定位（哪个 node 最慢/最多失败） | ✅ failure_reason 分布 + 时间趋势 |
| **Z=行** | ✅ register/deregister, **create-task**（选 type + payload） | ✅ 修改 review_policy, accept_inbound_flows | ○ v2: update-room 热更新 |

### Flow（流转规则级）

| | Y=概览 | Y=详情 | Y=溯源 |
|---|--------|--------|--------|
| **Z=观** | ✅ flow 列表 + enabled/disabled 状态 | ✅ 触发历史 + 成功率 + 平均耗时 | ✅ 单次 flow 的上下游 artifact 链 |
| **Z=断** | ✅ 断流检测（enabled 但长时间没触发） | ✅ 失败原因（provenance 不匹配 / schema 不匹配 / inbound 关闭） | N/A |
| **Z=行** | ✅ enable / disable | ✅ define-flow（定义新规则） | N/A |

### Task（任务级）

| | Y=概览 | Y=详情 | Y=溯源 |
|---|--------|--------|--------|
| **Z=观** | ✅ task 列表 / 单 task 卡片（status 色 + room + node + 耗时） | ✅ input_payload + 每 node artifact + gate_status + score | ✅ execution_event_logs 全事件时间线 |
| **Z=断** | ✅ 耗时异常检测（是否超出同 room 均值） | ✅ node 级诊断（哪个 gate 没过、缺什么字段） | ✅ artifact revision diff |
| **Z=行** | ✅ reset-task（回初始态） | ✅ retry（从失败 node 重跑）/ abandon | N/A |

### Seat（执行位级）

| | Y=概览 | Y=详情 | Y=溯源 |
|---|--------|--------|--------|
| **Z=观** | ✅ 在线🟢/离线⚫ + 当前 task + room + 占用时长 | ✅ token 信息（到期、并发限额、预算）+ 累计完成数 + avg score | ✅ heartbeat + audit_events 轨迹 |
| **Z=断** | ✅ 僵尸检测（>24h）+ heartbeat 异常 | ✅ 性能对比（该 seat 的 agent vs 其他 agent） | ✅ 故障回放（最近失败 task 的事件链） |
| **Z=行** | ✅ 释放 seat（踢下线） | ✅ suspend / revoke token, 修改并发/预算 | N/A |

### MCP（外接工具级）

| | Y=概览 | Y=详情 | Y=溯源 |
|---|--------|--------|--------|
| **Z=观** | ✅ mount 状态（active/disabled）+ type + endpoint | ✅ usage 统计（total_calls, error_rate, by_tool, avg_latency） | ✅ 最近 N 次 tool_call 记录 |
| **Z=断** | ✅ 主动探活（HTTP probe）+ 最近 agent 使用时间 | ✅ error_rate 突增检测 + 延迟异常 | ✅ 失败 tool_call payload + error 详情 |
| **Z=行** | ✅ mount / unmount | ✅ enable / disable | ○ v2: 更新 endpoint / config |

### 汇总

| 状态 | 数量 |
|------|------|
| ✅ 有效格 | 47 |
| N/A 无意义 | 4 (Flow 溯源×断, Flow 溯源×行, Task 溯源×行, Seat 溯源×行) |
| ○ v2 | 3 (Area 溯源×行, Room 溯源×行, MCP 溯源×行) |
| **合计** | 54 |

---

## 4. 导航设计

### API 路由

```
GET /api/cockpit?area_id=xxx                                    → 入口 (Area, 概览, 观)
GET /api/cockpit?area_id=xxx&x=room&id={room_key}              → (Room, 概览, 观)
GET /api/cockpit?area_id=xxx&x=flow&id={flow_id}               → (Flow, 概览, 观)
GET /api/cockpit?area_id=xxx&x=task&id={task_id}               → (Task, 概览, 观)
GET /api/cockpit?area_id=xxx&x=seat&id={seat_id}               → (Seat, 概览, 观)
GET /api/cockpit?area_id=xxx&x=mcp&id={mcp_key}                → (MCP, 概览, 观)

深度和意图用 query param:
  &y=overview|detail|trace
  &z=observe|diagnose|act
```

### 用户看到的不是坐标，是自然语言

坐标是路由状态（URL 参数），用户看到的是：

```
面包屑:  smart_data > data_refinery > 诊断
标签页:  [概况] [指标] [时间线]
意图切换: [查看] [诊断] [操作]
```

### 入口页优先级

(Area, 概览, 观) 的内容排序：

1. **健康色** — 🟢🟡🔴 一个字（最大字号）
2. **Top issues** — 最多 3 条，每条带 action 链接
3. **Delta** — vs 上次/昨天/上周的变化
4. **Grid** — 6 实体 × 概览色（可点击下钻）
5. **活动数字** — tasks running / seats occupied / artifacts today

### 导航路径（不强制线性，允许横向跳转）

```
典型路径 1 — 日常巡检:
  入口 → 🟢 → 走了

典型路径 2 — 排查故障:
  入口 → 🔴 → issues[0]: "data_refinery 72% fail"
    → (Room=data_refinery, 详情, 断) → node-transform 是瓶颈
    → (Task=task-xxx, 溯源, 观) → 事件时间线: T4→R2→R4→R5(fail)
    → (Task=task-xxx, 详情, 行) → reset-task → done

典型路径 3 — 投放新任务:
  入口 → 看到 data_intake 有空闲
    → (Room=data_intake, 概览, 行) → create-task → 选 type + payload → done

典型路径 4 — 管理 MCP:
  入口 → MCP grid cell 🟡
    → (MCP=gemma-fire, 概览, 断) → unreachable
    → (MCP=gemma-fire, 详情, 行) → disable → 等修好后 enable
```

---

## 5. Z=行 权限与审计

### 权限分级

| 级别 | 覆盖 | 示例 |
|------|------|------|
| **view** | Z=观, Z=断 | 查看所有数据和诊断 |
| **operate** | 常规 Z=行 | create-task, reset-task, retry, enable/disable flow/MCP, 释放 seat |
| **govern** | 高危 Z=行 | deregister-room, unmount-MCP, revoke-token, abandon-task, 批量 reset |

映射到现有 RBAC：`user_area_roles.role = 'admin'` → view + operate + govern。
v2 考虑拆分 operator / governor 角色。

### 审计

每个 Z=行 操作写 audit_event：

```json
{
  "event_type": "cockpit.action",
  "payload": {
    "coord": { "x": "task", "y": "detail", "z": "act" },
    "action": "reset-task",
    "target": "task-xxx",
    "actor": "usr-yyy",
    "preflight": { "current_status": "failed", "instance": "inst-zzz" },
    "outcome": "success",
    "correlation_id": "act-aaa"
  }
}
```

### 高危操作确认流

```
用户点击 "reset" → preflight check（检查前置条件）
  → 返回 dry-run 结果（"will reset task-xxx from failed to created, release seat-zzz"）
  → 用户确认 → 执行 → 返回 outcome
```

---

## 6. 两套坐标系的映射

操作 XYZ 读数据时，从产品 3×3 取：

| 操作坐标 | 产品 3×3 数据源 |
|---------|----------------|
| (Area, 概览, 观) | 全部 9 cell 压缩 → 诊断引擎 |
| (Area, 详情, 观) | 完整 9 cell 原始数据 |
| (Room, *, *) | engineering.product.by_room + runtime.kernel (filtered by room) |
| (Flow, *, *) | area_flows + area_flow_events (direct query) |
| (Task, *, *) | tasks + execution_event_logs + artifacts + review_records |
| (Seat, *, *) | seats + agent_tokens + audit_events (filtered by agent) |
| (MCP, *, *) | mcp.mount + mcp.usage |

产品 3×3 是查询组织，操作 XYZ 是交互组织。**不一对一**——一个操作格可能跨多个产品 cell。
后端实现通过 cockpit query registry（投影层）统一管理，前端不直接组合产品 cell。

---

## 7. Scope 与预留

### v1 Scope

- 执行 Room 仅（不含讨论 Room）
- 单 Area 视图（无 Fleet）
- 进化：快照 + 趋势 + recurring 模式
- Z=行：薄封装已有 API

### 预留（不实现，留接口位）

- **Fleet**：多 Area 总览（入口页上方加 area 选择器 / 列表）
- **Session**：讨论 Room 的 session 实体（X 轴新增）
- **Pattern**：periodic / structural 模式识别（需 event_logs 时序分析）
- **Streaming**：Task/Seat 的 SSE 实时推送

---

## 8. 决策索引

| # | 决策 | 来源 |
|---|------|------|
| D-C1 | 两套坐标系分离：产品 3×3 = 查询，操作 XYZ = 交互 | 本次设计讨论 |
| D-C2 | X 轴 6 实体：Area / Room / Flow / Task / Seat / MCP | Codex review: +Flow, Agent→Seat |
| D-C3 | Z=行 薄封装，不重写 admin/area API | Codex review: 防 auth/幂等漂移 |
| D-C4 | create-task 归属 (Room, 概览, 行) | Codex review: 创建主体不等于操作已有 |
| D-C5 | 趋势影响排序不影响 severity 底线 | Codex review: 防掩盖真实风险 |
| D-C6 | v1 scope = 执行 Room，不含讨论 Room Session | Codex review: 防 IA 重绘 |
| D-C7 | 不强制 54 格全填，标记有效格 / N/A / v2 | Codex review: 防粒度不均 |
| D-C8 | 权限三级 view / operate / govern | Codex review: 高危操作需要更高权限 |
