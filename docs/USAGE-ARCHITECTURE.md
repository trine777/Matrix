# Matrix 使用方道路图 (Usage Architecture)

Version: `v0.1`
Date: `2026-04-24`
Status: `Reference — 跨版本使用说明，不随单次迭代重写`

> 不描述代码怎么分包，描述**外部世界怎么开进来、在里面怎么走、结果怎么拿走**。
> 受众：接入 Matrix 的 agent 框架方、admin、集成开发。

---

## 0. 一张图

```
                    ┌──────────────────────────────────────────┐
                    │                 入口层                    │
                    │  Cockpit · Plugin · MCP · Admin HTTP     │
                    └──────────┬───────────────────────────────┘
                               │
                    ┌──────────▼───────────┐
                    │   身份层 (三元组)     │    caller × framework × model
                    │   RBAC + Attestation │    (D27 / D28 / D30)
                    └──────────┬───────────┘
                               │
        ┌──────────────────────┼──────────────────────┐
        │                      │                      │
   ┌────▼────┐            ┌────▼────┐            ┌────▼────┐
   │ 干活路  │            │ 议事路  │            │ 观察路  │
   │  Task   │            │ Topic   │            │ Cockpit │
   │  Room   │            │ Seat    │            │ X·Y·Z   │
   │  Flow   │            │ Phase   │            │         │
   └────┬────┘            │ Resolve │            └─────────┘
        │                 └────┬────┘
        │                      │
        ▼                      ▼
   ┌─────────────────────────────────┐
   │           能力层                 │
   │  Skill · MCP · Worker · Box     │
   └───────────────┬─────────────────┘
                   │
                   ▼
   ┌─────────────────────────────────┐
   │           存储层                 │
   │  artifacts · Box · Astrolabe    │
   └───────────────┬─────────────────┘
                   │
                   ▼
   ┌─────────────────────────────────┐
   │    治理层 (横切)                  │
   │  ACL · HMAC · PII · Audit Event │
   └─────────────────────────────────┘
```

---

## 1. 入口层 — 谁能开进来

| 入口 | 使用者 | 怎么接 | 什么时候用 |
|------|--------|--------|-----------|
| 🖥 **Cockpit** | 人 (admin / operator) | 浏览器访问 `/cockpit`，hash route | 日常巡检 + 排障 + 手动投料 |
| 🔌 **Plugin** | 外部 agent 框架 | 装 OpenClaw/Claude Code/CrewAI/Dify 插件 + 配 URL | agent 框架内无感接入 |
| ⚙️ **Matrix as MCP Server** (D27) | 任意 MCP client | 连 6 tools: `auth` / `claim_task` / `get_contract` / `submit_artifact` / `finish_node` / `status` | 不想写 plugin 的零代码接入 |
| 🛠 **Admin HTTP API** | 脚本 / CI / 自研系统 | 直接 `POST /api/admin/...` | 注册 Room / Area / 批量治理 |

**设计原则 (D21)**：Matrix 适配 agent 生态，不是 agent 适配 Matrix。协议复杂度下沉到 plugin 内部，Matrix 对外只暴露 6 个 MCP tool。

---

## 2. 身份层 — 车牌 + 驾照

### 三元组 (D27)

每次写操作必须带：

| 字段 | 含义 | 示例 |
|------|------|------|
| `caller_id` | 谁在开 | `trine` / `bot-seo-001` |
| `framework` | 开什么车 | `claude-code` / `openclaw` / `crewai` |
| `model` | 发动机 | `claude-opus-4-7` / `gpt-4` / `qwen-max` |

三元组写入 `audit_events.payload`，可回溯到具体人-工具-模型。

### RBAC (D17)

| 角色 | 权限 |
|------|------|
| **Admin** | 全域 · register/deregister · revoke token · 高危 Z=行 |
| **User** | 自己的 Room/Task · 普通 Z=行 |
| **Plugin Agent** | 仅 claim-task / submit-artifact，不能访问管理面 |

### 入 API 检查顺序

```
HTTP → RBAC → Attestation (三元组签名) → 业务逻辑 → Audit Event
```

任一层失败立即 4xx + 写 audit (outcome=reject)。

---

## 3. 干活路 — Task Road

做事的人走这条。完整链路：

```
外部
  │  POST /api/task/create-task  { task_type, payload, (area_id 可选) }
  ▼
[Route 查询]   area_id 提供时: GET /api/area/{id}/route?task_type=...
  │
  ▼
Room (room_definition_id 绑定)
  │
  │  agent: POST /api/task/accept-task   → lease_id
  ▼
Seat (执行位) + Node (当前步骤)
  │
  │  agent: GET /api/task/get-contract   → 本 node 输入 + 允许 MCP
  │  agent: 本地跑 skill / LLM / 工具
  │  agent: POST /api/task/submit-artifact (HMAC 签名)
  ▼
Artifact (短期) → artifacts 表
  │
  │  agent: POST /api/task/finish-node  (校验 seat_id × caller)
  ▼
下一 node (同 room 内) 或 Flow 触发 (跨 room)
  │
  ▼
最终 Resolution → (落 Box / Astrolabe Collection)
```

### 关键契约

| 接口 | 校验 |
|------|------|
| `accept-task` | unique partial index 防重入 (D21)；不阻塞心跳 |
| `get-contract` | position=0 带原始 payload；后续 node 只见 upstream artifact |
| `submit-artifact` | `created_by_agent_id` 真写入 (D28)；HMAC 签名 (D30) |
| `finish-node` | `seat_id` 必须匹配 lease；下游 Flow 异步触发 |

### Reaper 策略

执行 Room 的 lease：只监测不门控，不自动 kill session (D21)。Heartbeat 用于 UI 显示"在不在线"。讨论 Room 的 lease 才受 reaper 管辖。

---

## 4. 议事路 — Discussion Road

做决定走这条。

```
POST /api/discussion/create-topic         { question, seat_requirements }
POST /api/discussion/confirm-topic        (locks in topic)
POST /api/discussion/join-seat            (chair/expert/critic, lease_id)
  │
  │  chair: 开场 → speak
  │  experts: speak (主张 + 证据)
  │  critics: speak (质疑 + 反提)
  ▼
Phase 推进: framing → exploring → narrowing → proposing → confirming
  │
  │  chair: POST /api/discussion/advance-phase
  ▼
各 seat: POST /api/discussion/submit-confirmation   (赞成 / 反对 / 修正)
  │
  ▼
POST /api/discussion/resolve   → Artifact (output_type=resolution, D2)
```

### 什么时候开议事路

- 决策影响 > 1 周工作 → 议事
- 架构变更 → 议事
- 多方都有利益 → 议事
- 个人执行细节 → **走干活路就行**

---

## 5. 布局层 — Area / Room / Flow

三个容器，从粗到细：

| 层 | 实体 | 作用 | 隐喻 |
|----|------|------|------|
| 域 | **Area** | 多 Room 聚合 + 跨 Room 路由规则 | 港口 |
| 单元 | **Room** | 一个能力域 (定义 task_type → node → skill) | 工厂 |
| 流 | **Flow** | 产物触发下游的声明 (A.artifact → B.task) | 航道图 |

### Area (港口) 关键点

- **治理不编排** (D7)：Area 不监听事件、不自动创建 Task、不强制 enforcement
- 只提供两个查询：`GET /route` (入站) · `GET /next` (出站)
- `allowed_task_types` 做准入；`max_concurrent_tasks` 只存储不强制 (v0.1)
- Dock (外部系统接入) 留 Phase 2，v0.1 不启用

### Room 七种生产类型 (当前)

`seo_engine` / `nail_forge` / `discussion` / `defi_trading` / `defi_analytics` / `contract_forge` / `wallet_fleet`

新类型通过 **Room Compiler** 注册：manifest → parse → validate (20 rules) → resolve → emit → register。

### Flow (航道图) 关键点

- **v1 只手动触发** (D5)：`POST /api/area/{id}/trigger-flow`
- Area Owner + Room Owner 双方都可否决入站 (D6)
- Flow 定义在 Area 层，不在 Room 内部

---

## 6. 能力层 — 跑在道路上的载具

| 类型 | 来源 | 挂到哪 | 调用方式 |
|------|------|--------|----------|
| **Skill** | 钉工坊 NailForge 编译 | Room node 声明 | Worker 运行时加载 |
| **MCP Tool** | 外部 server (Gemma/Astrolabe/custom) | Area level mount → contract 注入 | agent 通过 MCP 协议调用 |
| **Worker (行械)** | 独立进程 (bun/ts/py) | 任意 Room (按 room_type 匹配) | 轮询 claim-task |
| **Box** | 独立仓库 | Room artifact 多下游共用 | Room producer → Box → 多 consumer |

### 钉工坊 (NailForge) 三字诀

- **生成**：DSL / 自然语言 → 编译出可执行工件
- **固化**：skill 落盘版本化，下次直接 import
- **进化**：skill 可改写、合并、升级

### MCP 挂载

Area 级挂载 → `buildContract` 注入 → agent 连接使用。当前挂过：
- Gemma Elemental (风火土水空) :11435
- Astrolabe (星图) :8100 `xingtu-mcp-http`

---

## 7. 存储层 — 货放哪里

| 层 | 存什么 | 生命周期 | ACL |
|----|--------|----------|-----|
| `artifacts` 表 | Task 每 node 产物 | Task 生命周期 | Room 内 |
| **Box** | 跨 Task 长期共享产物 | 长期 | Room 约定消费者 |
| **Astrolabe (星图) Collection** | 结构化元数据 / 业务文档 / 决议 | 长期 + 版本化 | Collection ACL (D30) |

### Astrolabe 严谨定位 (2026-04-20)

- **是**：Metadata Reliability Layer (企业知识结构化治理层)
- **不是**：搜索引擎、知识检索系统、环境感知
- 7 类对象：Collection · Document · Relation · Event · AgentMemory · UniverseGoal · UniverseDelta
- Metric 引擎：6 算子 + JSON DSL filter (不 SQL 不 Python)
- 独立 repo：`trine777/astrolabe`，LanceDB 本地存储 + FastAPI :8000 + MCP :8100
- **数据不出域**：agent 只经 MCP tool 读，原始数据不进 agent context

---

## 8. 观察层 — Cockpit XYZ

Cockpit 是唯一的人类操作面。坐标系三轴：

```
X 实体 (看什么):  Area · Room · Flow · Task · Seat · MCP
Y 深度 (看多深):  概览 🟢🟡🔴 / 详情 (数值) / 溯源 (时间线)
Z 意图 (想干嘛):  观 (view) / 断 (diagnose) / 行 (act)
```

### URL 协议

```
GET /api/cockpit?area_id=xxx                                    → (Area, 概览, 观)
GET /api/cockpit?area_id=xxx&x=task&id=...&y=trace&z=diagnose   → 排查故障深入链路
```

### 三种典型路径

| 场景 | 路径 |
|------|------|
| 日常巡检 | 入口 → 🟢 → 走了 |
| 排查故障 | 入口 → 🔴 → issues[0] → Room 详情·断 → Task 溯源·观 → Task 详情·行 (reset) |
| 投放任务 | 入口 → Room 概览·行 → create-task → done |

### Z=行 权限三级

| 级别 | 动作 |
|------|------|
| **view** | Z=观 / Z=断 |
| **operate** | create-task / reset-task / retry / enable-flow |
| **govern** | deregister-room / unmount-MCP / revoke-token / 批量操作 |

所有 Z=行 要 preflight dry-run → confirm → execute，全写 audit_event。

---

## 9. 治理层 — 每公里一个检查站

| 检查 | 在哪触发 | 决议 |
|------|---------|------|
| **RBAC** | HTTP 入口 | 401 / 403 |
| **Attestation 三元组** | 所有写接口 (D27) | 拒绝无身份调用 |
| **Collection ACL** | Astrolabe 读写 (D30) | owner/readers/writers |
| **Artifact HMAC** | submit-artifact (D30) | 拒绝未签名 / 篡改 |
| **Outbound 声明** | contract 层 (D30) | 未声明的字段不得外流 |
| **PII 扫描** | Outbound artifact (Gemma Wind + 正则) | 阻断 / 脱敏 |
| **Audit Event** | 所有写操作 (D28) | 全链路可回放 |
| **Canonical Semantic Types** | 数据入 Astrolabe (D29) | 字段语义一致性 |

### 治理数据闭环

```
任何写操作 → audit_event → 3 元组维度聚合
  ├─ 异常检测 (error_rate 突增)
  ├─ reputation 打分 (agent × framework × model)
  └─ 投喂 Astrolabe (Event + Metric)
```

---

## 10. 跑通案例 — 三条完整路线

### 路线 A · 外部 agent 执行一个 SEO 审稿任务

```
1. 用户 (Admin) 在 Cockpit: Room=seo_audit 概览·行 → create-task
     payload: { article_id: 'xxx' }
2. Matrix: Area routing → room=seo_audit → 等 agent
3. Claude Code plugin (已装):
     auth (三元组) → claim-task → get-contract → 本地跑
     → submit-artifact (review_report + HMAC)
     → finish-node
4. Flow (如定义): review_report → 下游 publish_room
5. Admin 在 Cockpit Task 溯源看事件链
```

### 路线 B · 5 人讨论形成决议

```
1. chair POST /create-topic: "海外业务切入点?"
2. chair POST /confirm-topic
3. 4 个 expert/critic POST /join-seat (lease_id)
4. 5 轮 speak (主张 + 质疑 + 投票)
5. chair POST /advance-phase (framing → ... → confirming)
6. 5 个 seat POST /submit-confirmation
7. POST /resolve → artifact (output_type=resolution)
8. resolution 自动写入 Astrolabe Collection (decisions) + Docker memory
```

### 路线 C · Admin 排查数据处理管道故障

```
1. /cockpit (smart_data area 概览 观) → 🔴 data_refinery fail=72%
2. /cockpit?x=room&id=data_refinery&y=detail&z=diagnose
     → 定位 node-transform 瓶颈
3. /cockpit?x=task&id=task-xxx&y=trace&z=observe
     → 事件时间线: T4→R2→R4→R5(fail)，错误 = schema 不匹配
4. /cockpit?x=task&id=task-xxx&y=detail&z=act
     → reset-task (preflight → confirm)
5. 如反复 fail → structural issue 标记，Room Owner 介入修 skill
```

---

## 11. 为什么这么修 (5 条核心约束)

| # | 约束 | 出处 |
|---|------|------|
| 1 | **可选而非必须**：Area/Box/Flow 都是上层容器，Room 单独跑也正常 | Area v0.1 |
| 2 | **不自动编排**：Area 只路由不触发，调用方自驱 | D7 |
| 3 | **身份先于执行**：所有写操作必须经过三元组 | D27 |
| 4 | **数据不出域**：agent 只经 MCP 读，原始数据不进 context | D30 |
| 5 | **每步可审计**：三元组 + HMAC + event log 全链路回放 | D28 |

---

## 12. 不在本文档范围

- 代码怎么分包 → `docs/20-protocol/` (L2) 和 `docs/_frozen/v1-engineering/`
- Agent 内部实现 → plugin 各自的 repo
- Worker (行械) 如何写 → `windborne-worker` repo
- Astrolabe 内部 → `trine777/astrolabe` repo
- 设计系统/UI → `windborneos/design/system/`

---

## 13. 相关文档

| 主题 | 位置 |
|------|------|
| Area 详细规格 | `docs/20-protocol/area.md` |
| Cockpit XYZ 坐标系 | `docs/30-integration/cockpit/README.md` |
| D21 Plugin Protocol v2 | `docs/30-integration/D21-plugin-protocol-v2.md` |
| D22 四元素 MCP | `docs/30-integration/D22-elemental-mcp.md` |
| D27 Matrix as MCP Server | 讨论 session inst-9040208a |
| D28 代码审计治理 | 讨论 session inst-f242380e |
| D30 业务文档管理 | 讨论 (Codex/Gemma 对抗评审) |
| 部署流程 | memory `process_deploy_workflow.md` |
