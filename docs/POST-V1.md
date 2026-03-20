# POST-V1: 从"能跑"到"能用、能配、能接 agent"

> v1 核心引擎闭环完成 (M0-M7)。下一阶段不再推 milestone，转为产品化。

---

## 一、v1 收口

### 已交付

| 层 | 交付件 | 状态 |
|----|--------|------|
| 骨架 | Go 服务、四层路由、CI、健康检查 | 已交付 |
| 数据 | Postgres schema、sqlc、迁移、domain types | 已交付 |
| 引擎 | 三套状态机转换表 (T1-T13, R1-R20, S1-S10)、gate evaluation、path dispatch | 已交付 |
| Admin | 5 个注册端点 (skill/cell/node/workflow/room) + create-task + accept-task | 已交付 |
| Plugin | 8 个端点、TaskContract、幂等、auth closure、blocked/resume | 已交付 |
| Review | 4 个端点 + deliverable + download、ACL、T8/T9/T10→T12/T11/T13 | 已交付 |
| Deploy | deploy/room 端点、W1 validator、publish/smoke/promote pipeline | 已交付 |
| Evolve | room-add-node、room-remove-node、room-evolve、env-layered activation | 已交付 |
| Reaper | S5→S7→R18 掉线链、R19→T6 超时链、grace period 恢复 | 已交付 |
| 测试 | service-level E2E、HTTP E2E、invariant、idempotency、evolve integration | 已交付 |
| 部署 | Fly.io (nrt)、GitHub Actions CI/CD、Docker | 已交付 |

### post-v1 已完成迭代（v0.1 → v0.7）

| 迭代 | 交付 | 状态 |
|------|------|------|
| v0.1 | Room Bundle 设计（asset versioning、publish workflow） | 已归档 |
| v0.2 | 单命令房间部署（`POST /api/deploy/room`） | 已归档 |
| v0.3 | SEO Room Evolution（room patch、article_path v2、upstream_artifacts 2C） | 已归档 |
| v0.4 | Execution Contract（TaskContract 嵌入 skill、closure validation） | 已归档 |
| v0.5 | Task Intake（create-task + accept-task、远端执行验证） | 已归档 |
| v0.6 | SEO Quality Runtime（语义质量门） | 已归档 |
| v0.7 | Task Deliverable Access（deliverable + download 端点、DeliverablePolicy） | 已归档 |

### 已知简化 (v1 scope cut)

| 简化项 | 说明 | 影响范围 |
|--------|------|---------|
| 单 Seat | `max_seats=1`，无并行执行 | Seat 调度 |
| Caller 指定 Room | 无 global room matching | 路由层 |
| Path dispatch 简化 | v1 取第一个 workflow path | 路由层 |
| Tools 直接调用 | Matrix 不代理工具调用 | Agent 层 |
| Communication 端点 | 7 个通信端点未实现 | Agent 协作 |
| Memory 集成 | 未连接 MCP memory 服务 | 知识留存 |

---

## 二、当前系统能力

### 数据

- 28 个 API 端点
- 58 个 SEO Room bundle 资产（36 skills + 9 cells + 9 nodes + 3 workflows + 1 room）
- ~25,000 行 Go 代码（51 源文件 + 23 测试文件）
- 2 个 DB migration

### 已验证的端到端链路

1. **SEO 文章生产**：create-task → accept → request-plugin → enter-room → 4 节点（keyword-research → article-write → content-optimize → deliver）→ pending_review → approve → close
2. **Room 演化**：deploy bundle → room-evolve（add/remove node）→ activation check → 新版本 workflow + room
3. **交付物下载**：`GET /api/review/deliverable/{task_id}` → 正文 content（node-article-write）+ 元信息（node-deliver）+ review info + history
4. **文件下载**：`GET /api/review/deliverable/{task_id}/download` → text/markdown 文件

### 已沉淀的资产储备（未上线）

| 资产 | 位置 | 状态 |
|------|------|------|
| 交付胞式 bundle（18 skills + 1 cell） | `build/reviewed_deliverable_package/` | 编译通过，deploy + evolve 验证通过，已回退 |
| 交付胞式编译脚本 | `scripts/compile_deliverable_package.py` | 可重复执行 |
| slide-toolkit MCP server | `tools/mcp/slide-toolkit/` | 本地验证通过（render_chart + render_pptx） |

---

## 三、下一阶段方向

### 已识别的 6 个系统缺口（推理引擎产出）

| 缺口 | 级别 | 需要的 Agent 形态 | 对应文章 |
|------|------|-----------------|---------|
| plugin_api 无生产者 | HIGH | Dispatcher Agent | — |
| admin_api 无生产者 | HIGH | Architect Agent | — |
| workshop 无生产者 | HIGH | Workshop Agent | — |
| agent_capability_model 无生产者 | HIGH | Self-Report Agent | `output/matrix-agent-capability-model-seat-matching.md` |
| 零 Artifact 类型体系 | MEDIUM | 所有 Agent 需定义产物类型 | `output/matrix-artifact-type-system-version-protocol.md` |
| cross_room_coordinator 孤立 | LOW | Coordinator Agent | — |

### 已规划但未启动的 Room

| Room | 状态 | 关键依赖 |
|------|------|---------|
| product-deck Room（产品介绍 PPT） | 器官钉设计完成，MCP server 验证通过 | tool_bindings 机制 |

### Phase 2 技术方向

| 方向 | 来源 | 说明 |
|------|------|------|
| Deliverable Policy 沉淀到 Room 定义 | v0.7 | `room_definitions.deliverable_policies` JSONB 列 |
| Node `deliverable_role` 标记 | v0.7 | 替代硬编码的 node_id 策略映射 |
| tool_bindings in Skill | PPT Room 设计 | Skill YAML 增加 MCP 工具声明，Contract 透传 |
| ToolSpec 资产类型 | PPT Room 设计 | 工具作为独立资产注册，activationCheck 验证可用性 |
| Agent Capability Profile | 推理引擎缺口 | 能力声明 + 动态匹配 + 性能历史 |
| Artifact Type Registry | 推理引擎缺口 | 类型注册表 + Schema 验证 + 跨实例追溯 |

---

## 四、当前迭代

**v0.8 Node Gate（节点放行三门）** — Module A+B 已完成，Module C（execution_summary）待实现

三层放行：结构门 + 过程门（执行证据摘要 → 风险信号）+ 质量门（硬规则 enforced + LLM 评定 shadow）。剩余工作：`FinishNodeReq` 增加 `ExecutionSummary` 字段 + review/deliverable 返回执行摘要。

详见 `docs/version-iteration/current/`。

---

## 五、后续方向

| 优先级 | 方向 | 说明 |
|--------|------|------|
| 当前 | **Node Gate 三门** | v0.8，Module C（execution_summary）待实现 |
| 近期 | Room 产品化 | PPT Room + tool_bindings + deliverable policy 沉淀 |
| 近期 | Artifact 治理 | 类型注册表 + Schema 验证 + 跨实例追溯 |
| 中期 | Agent 能力模型 | 从 caller 静态指定到系统动态匹配 |

> 核心判断：引擎和交付链路已闭环。当前在补质量控制层，之后扩展 Room 和 Agent 智能化。
