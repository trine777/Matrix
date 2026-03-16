# Matrix v1 — 系统工程讨论稿 (INFORMATIONAL — 非规范来源)

> **⚠️ 本文档已降级为历史讨论记录，不作为实现依据。**
> 规范来源仅限: concept/{concept-model, contracts, api-rules, data-ownership}.md + engineering/*.md
> 本文中的开放问题已在正式规范中冻结 (详见 state-machines.md Agent 掉线恢复策略)。
> **注意**: 下文 demo 交互链描述 (§决策3 等) 已被 plugin-api.md 协议顺序约束取代，请勿据此实现。

> 不是 demo 的翻译。从"这个系统到底在解决什么问题"开始重新推导。

---

## 〇、demo 回顾：什么活了，什么该死

### 活下来的（已验证的设计决策）

| 决策 | 验证方式 | 结论 |
|------|---------|------|
| Task 状态机 9 态 15 转换 | 完整生命周期跑通 + 双系统验证 | **核心资产，直接继承** |
| Seat 状态机 9 态 11 转换 | 握手→执行→完成→释放 全链路 | **核心资产，直接继承** |
| 四层边界 Matrix/Skill/Agent/External | Agent 实验验证质量公式 | **架构约束，不可违反** |
| TaskContract 作为 Agent 唯一接口 | Agent 只看 contract，不碰内部 | **接口契约，直接继承** |
| 灵钉编译 → Workflow | 9 个器官钉编译部署 | **领域工具，独立演化** |
| 结构验证（field_check 等） | finish-node 通过率 100% | **保留，但需扩展** |

### 该死的（demo 原型债务）

| 问题 | 根因 | 影响 |
|------|------|------|
| 内存 dict + JSON 文件 | 原型期快速验证 | 无法并发，无法查询，无法扩容 |
| 同步请求-响应 | FastAPI 单进程 | Agent 必须 poll，无法推送 |
| store.verified_agents = set() | 认证状态放内存 | 重启丢失，不可分布式 |
| 全量遍历找 task | `for t in store.tasks.values()` | O(n)，无索引 |
| 心跳靠 Agent 主动 POST | 无超时检测 | 僵尸 seat 永远不释放 |
| 单进程单实例 | 无拆分设计 | 一个 room 崩全系统崩 |

### 该问的（demo 没回答的问题）

1. **一个 room 同时跑 100 个 task 会怎样？**
2. **10000 个 room 的 workflow 注册/查询怎么办？**
3. **Agent 掉线后 seat 怎么自动回收？**
4. **审核人看到的制品怎么实时更新？**
5. **task 失败后的重调度策略是什么？**
6. **多租户隔离到什么粒度？**

---

## 一、系统定位重审

### Matrix 是什么

```
Matrix = 有限状态机引擎 + 结构化制品管道 + 合约生成器

输入: Workflow 定义 + Agent 认证 + 制品提交
输出: 状态转换事件 + TaskContract + 验证结果 + 审核流程

不是: 任务调度器 / 内容生成器 / LLM 网关 / 文件存储
```

### 核心能力边界（v1 不能越界）

```
✅ Matrix 做:
  - 管理 Task/Seat 状态转换（谁能做什么，什么时候）
  - 生成 TaskContract（告诉 Agent 该做什么）
  - 结构验证（制品是否符合格式要求）
  - 审核流程编排（approve/reject/score）
  - Workflow 版本管理（演化隔离）

❌ Matrix 不做:
  - 调用 LLM（Agent 层的事）
  - 定义内容质量标准（Skill 层的事）
  - 存储大文件（外部存储的事）
  - 调度 Agent 进程（基础设施的事）
```

---

## 二、生产约束（v1 的硬需求）

### 2.1 规模假设

| 维度 | demo 实际 | v1 目标 |
|------|---------|---------|
| 并发 room | 1 | 1000+ |
| 并发 task/room | 1 | 100+ |
| 并发 agent | 1 | 500+ |
| 总 task 存量 | ~10 | 100万+ |
| 制品大小 | <100KB JSON | 最大 10MB |
| API QPS | <1 | 1000+ |
| 可用性 | 开发机 | 99.9% |

### 2.2 部署约束

| 约束 | 要求 |
|------|------|
| 无状态 API | 任意实例可处理任意请求 |
| 水平扩展 | API 层 + Worker 层独立扩缩 |
| 零停机升级 | 滚动更新，状态机版本兼容 |
| 数据持久性 | 不丢 task/artifact，可容忍短暂不可用 |
| 多租户 | 逻辑隔离（同库不同 tenant_id）或物理隔离 |

---

## 三、架构决策点（需要讨论）

### 决策 1: 状态机宿主

**选项 A: 自建状态机（demo 路线增强）**
- 状态转换表硬编码，数据库存当前态
- 转换逻辑 = 一条 UPDATE WHERE state = ? AND trigger = ?
- 优点: 完全可控，无外部依赖
- 缺点: 自己实现分布式锁、重试、超时

**选项 B: 工作流引擎（Temporal / Durable Execution）**
- Task 生命周期 = 一个 Temporal Workflow
- 每个状态转换 = 一个 Activity
- 优点: 自带持久化、重试、超时、可观测性
- 缺点: 引入重依赖，学习曲线，状态机语义可能不完全匹配

**选项 C: 事件溯源（Event Sourcing）**
- 不存当前态，只存事件流
- 当前态 = replay(events)
- 优点: 完整审计日志，可回放
- 缺点: 实现复杂，查询需要投影

**倾向?**

---

### 决策 2: 存储架构

**选项 A: PostgreSQL（关系型）**
```
tables: skills, node_templates, workflows, rooms, tasks, seats, artifacts, reviews
```
- 优点: 强一致，事务，成熟生态
- 缺点: schema 演化需要 migration，JSON 字段性能

**选项 B: PostgreSQL + 对象存储**
- 结构化数据 → PG
- 制品 content → S3/MinIO（PG 只存 metadata + ref）
- 优点: 大制品不打爆数据库
- 缺点: 两个系统的一致性

**选项 C: MongoDB**
- 文档模型天然匹配（Skill/NodeTemplate/TaskContract 都是嵌套 JSON）
- 优点: schema-flexible，JSON 原生
- 缺点: 事务支持弱，状态机转换需要额外保护

**倾向?**

---

### 决策 3: 通信模型

**demo 问题**: Agent 必须同步 poll（request-plugin → enter-room → submit → finish → 循环）

**选项 A: REST + WebSocket 推送**
- 写操作 = REST POST（状态转换）
- 读/监听 = WebSocket（状态变更事件推送）
- Agent: REST 提交 → WS 收 next_contract / retry 指令
- 审核人: WS 收到 pending_review 通知

**选项 B: gRPC 双向流**
- 全双工，Agent 和 Matrix 持续对话
- 优点: 高性能，类型安全
- 缺点: 浏览器端需要 gRPC-Web 代理

**选项 C: 消息队列（任务分发）**
- Matrix → Queue → Agent（推模式）
- Agent → Queue → Matrix（结果回传）
- 优点: 天然解耦，削峰
- 缺点: 增加延迟，需要处理消息丢失

**选项 D: REST（保持简单）+ SSE 推送**
- 和 A 类似但用 SSE 替代 WebSocket
- 优点: 更简单，HTTP 原生
- 缺点: 单向推送

**倾向?**

---

### 决策 4: 技术栈

**当前 v1**: Python 3.14 + FastAPI + Pydantic + 文件系统

**候选方向:**

| 方向 | 语言 | 框架 | 适合场景 |
|------|------|------|---------|
| **A: Go** | Go | Gin/Echo + sqlc/GORM | 高并发、低延迟、部署简单 |
| **B: Rust** | Rust | Axum + SQLx | 极致性能、类型安全 |
| **C: TypeScript** | TS | NestJS/Hono + Prisma/Drizzle | 全栈统一、前后端共享类型 |
| **D: Python 增强** | Python | FastAPI + SQLAlchemy + Celery | 最小迁移成本 |
| **E: Java/Kotlin** | Kotlin | Spring Boot + jOOQ | 企业级生态 |

**选择标准:**
- 状态机 + 并发 → 强类型语言优先（Go/Rust/TS）
- 团队能力 → ?
- 灵钉编译器 → Python 生态（YAML 处理），可独立部署
- 前端 → 当前有 React（front/），需要考虑 API 类型共享

**倾向?**

---

### 决策 5: 认证与多租户

**v1**: `credentials_hash` 明文比较 + `store.verified_agents` 内存 set

**选项 A: API Key + Tenant 隔离**
```
每个 tenant 一组 API Key（admin_key + agent_key + reviewer_key）
所有数据表加 tenant_id 列
```

**选项 B: JWT + RBAC**
```
角色: admin, agent, reviewer
JWT 携带: tenant_id, role, agent_id
Room 级别: password 仍保留（二次认证）
```

**选项 C: OAuth2 + 外部 IdP**
```
接入企业 SSO（Google/Azure AD/自建）
Matrix 只校验 token，不管身份
```

**倾向?**

---

### 决策 6: 座位回收与心跳

**demo 问题**: heartbeat-seat 靠 Agent 主动调用，无超时检测

**方案:**
```
seat.last_heartbeat = timestamp
seat.ttl = 60s（可配置）

后台 Worker:
  每 30s 扫描一次
  if now - seat.last_heartbeat > seat.ttl:
    seat.state = released
    task.state = blocked（或 failed，取决于策略）
    emit event: seat_timeout
```

**问题:**
- 超时后 task 应该 blocked 还是 failed？
- 是否允许另一个 agent 接手 blocked 的 task？
- Agent 重连后能否恢复上下文？

---

### 决策 7: 事件系统

**v1**: 无事件系统，所有操作同步完成

**v1 需要的事件:**

```
事件类型:
  task.created
  task.state_changed {from, to, trigger}
  seat.state_changed {from, to}
  artifact.submitted {task_id, node_id, artifact_id}
  review.submitted {task_id, decision}
  review.scored {task_id, score}
  room.state_changed {room_id, from, to}
  seat.timeout {seat_id, task_id}

消费者:
  - Pixel 前端（实时渲染）
  - 审核通知（pending_review → 推送）
  - 监控告警（failed rate, timeout rate）
  - Memory 钩子（task closed → 经验记录）
  - 计费系统（artifact submitted → 计量）
```

**实现选项:**
- A: PostgreSQL LISTEN/NOTIFY（简单，单 PG 实例）
- B: Redis Streams（轻量，支持消费组）
- C: Kafka（重量，大规模）
- D: 内嵌 EventEmitter + WebSocket 广播（最简）

**倾向?**

---

## 四、v1 模块拆分提案

### 不拆微服务，但拆模块边界

```
matrix-v2/
├── core/                    # 状态机引擎（纯逻辑，无 IO）
│   ├── task_machine         # Task 状态机 + 转换规则
│   ├── seat_machine         # Seat 状态机 + 转换规则
│   ├── contract_builder     # TaskContract 生成
│   ├── validator            # 结构验证引擎
│   └── types                # 所有实体类型定义
│
├── storage/                 # 持久化层（可替换实现）
│   ├── repository           # CRUD 接口定义
│   ├── postgres/            # PostgreSQL 实现
│   └── migrations/          # schema 迁移
│
├── api/                     # HTTP 层
│   ├── admin/               # Admin 端点
│   ├── plugin/              # Agent 端点
│   ├── review/              # 审核端点
│   ├── pixel/               # 可视化端点
│   ├── auth/                # 认证中间件
│   └── events/              # WebSocket/SSE 事件推送
│
├── worker/                  # 后台任务
│   ├── seat_reaper          # 心跳超时回收
│   ├── event_dispatcher     # 事件分发
│   └── cleanup              # 过期数据清理
│
├── compiler/                # 灵钉编译器（独立模块）
│   ├── organ_compiler       # compile_organ
│   ├── skill_mapper         # nail → skill 映射
│   └── deployer             # 编译结果 → API 调用
│
├── sdk/                     # Client SDK（多语言）
│   ├── python/
│   ├── typescript/
│   └── go/
│
└── deploy/                  # 部署配置
    ├── docker/
    ├── k8s/
    └── terraform/
```

### 关键分层原则

```
core/ 不依赖任何框架和 IO
  ↓ 被引用
storage/ 只依赖数据库驱动
  ↓ 被引用
api/ 依赖 core + storage + HTTP 框架
  ↓ 并行
worker/ 依赖 core + storage，不依赖 api

compiler/ 完全独立，可以单独部署
sdk/ 完全独立，只依赖 HTTP client
```

---

## 五、状态机迁移策略

### 直接继承的规则（不改）

```
Task: 9 states, 15 transitions — 完整继承
Seat: 9 states, 11 transitions — 完整继承
Room state: derived(idle/active/archived) — 完整继承
八大不变量 — 完整继承
```

### 需要增强的规则

```
1. 状态转换必须是原子操作（数据库事务）
2. 每次转换产生事件（event sourcing 或 outbox pattern）
3. 并发转换保护:
   UPDATE tasks SET state = $new
   WHERE task_id = $id AND state = $old
   → affected_rows = 0 means concurrent conflict

4. 座位超时: 新增 seat.ttl + 后台 reaper
5. Task 超时: 新增 task.deadline（可选）
6. 批量操作: 同一 room 批量创建 task
```

---

## 六、数据模型演化

### v1 → v1 变化

```diff
+ tenant_id: str              # 所有实体加租户
+ created_by: str             # 审计字段
+ updated_at: datetime        # 审计字段

Task:
+ deadline: datetime?         # 任务截止时间
+ priority: int               # 调度优先级
+ tags: [str]                 # 分类标签
+ parent_task_id: str?        # 任务链（Room 递归）

Seat:
+ last_heartbeat: datetime    # 心跳时间戳
+ ttl_seconds: int            # 超时阈值
+ reconnect_token: str?       # 断线重连凭证

Artifact:
- content: Any                # 不再内嵌
+ content_ref: str            # 改为引用（S3 key 或 blob id）
+ content_size: int           # 大小
+ content_hash: str           # 完整性校验

Room:
+ tenant_id: str
+ max_concurrent_tasks: int   # 并发限制
+ default_ttl: int            # 默认 seat 超时
```

---

## 七、待定问题清单

> 以下问题需要在实施前明确回答。

| # | 问题 | 影响范围 | 选项 |
|---|------|---------|------|
| 1 | 技术栈选择？ | 全局 | Go / Rust / TS / Python+ / Kotlin |
| 2 | 状态机宿主？ | core/ | 自建 / Temporal / Event Sourcing |
| 3 | 数据库？ | storage/ | PG / PG+S3 / MongoDB |
| 4 | 通信模型？ | api/ + sdk/ | REST+WS / gRPC / MQ / REST+SSE |
| 5 | 认证方案？ | api/auth/ | API Key / JWT / OAuth2 |
| 6 | 事件系统？ | worker/ | PG NOTIFY / Redis / Kafka / 内嵌 |
| 7 | Agent 掉线策略？ | core/ | blocked+可接手 / failed+重建 |
| 8 | 多租户粒度？ | 全局 | 逻辑隔离 / 物理隔离 |
| 9 | 编译器是否独立服务？ | compiler/ | 嵌入 API / 独立 CLI / 独立服务 |
| 10 | SDK 优先语言？ | sdk/ | Python / TS / Go |
| 11 | 制品存储上限？ | storage/ | 1MB / 10MB / 无限(S3) |
| 12 | 是否保留 Pixel API？| api/pixel/ | 保留 / 合并到 admin / 单独前端 BFF |

---

## 八、迁移路径

### Phase 0: 确定决策（本文档讨论完成）
- 回答第七章所有问题
- 确定技术栈 + 架构模式

### Phase 1: Core 引擎
- 状态机 + 类型 + Contract 生成 + 验证
- 纯逻辑，100% 单元测试覆盖
- 不依赖任何框架

### Phase 2: Storage + API
- 数据库 schema + migration
- Admin API（资产注册）
- Plugin API（Agent 执行）
- 认证中间件

### Phase 3: 审核 + 事件
- Review API
- 事件系统
- WebSocket/SSE 推送
- 座位回收 Worker

### Phase 4: 编译器 + SDK
- 灵钉编译器迁移或独立部署
- Client SDK（目标语言）
- 端到端测试

### Phase 5: 生产化
- 监控 + 告警
- CI/CD
- 文档 + OpenAPI
- 压力测试
