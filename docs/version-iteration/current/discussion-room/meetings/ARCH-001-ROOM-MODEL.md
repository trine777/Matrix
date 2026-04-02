# 会议记录：Room 统一模型与产物抽象

Session ID: `inst-1d5e3e54aeebc5d00d12e4aa`
Topic ID: `arch-001-room-model`
Date: `2026-04-01`
Resolution: **majority（2 agree + 1 reserve）**
Expected Output: `decision`

---

## 议题

**标题**: Room 统一模型与产物抽象

**问题**: (1) Room 是统一抽象还是多态？(2) Artifact/Resolution 是否统一？(3) Contract 模式是否扩展到讨论车间？(4) Agent 身份是否统一？

---

## 讨论过程（5 条发言）

### Exploring

**主持人**: 核心问题是 Room 到底是一个统一运行时还是多种独立实现。这个答案决定了产物模型、Contract 模式和 Agent 身份是否需要统一。

**专家**: 四点判断——(1) Room 应是统一抽象+可插拔引擎，共享层 5 张表，差异层是执行引擎 vs 审议引擎；(2) 产物统一为 Output 抽象，Flow 按 output_type+content schema 匹配；(3) Contract 扩展到讨论车间，Agent 循环=读合约→执行→读合约；(4) Agent 身份统一，AgentLineage 跨 Room。

**质疑者**: 四点质疑——(1) 可插拔引擎是过早抽象，只有 2 种 Room，共享基础设施即可；(2) 扩展 artifacts 表加 output_type 列，不要新表；(3) Contract 先只给讨论车间，不动执行车间；(4) Agent 统一低优先高风险，延后。

### Narrowing

**主持人**: 共识——Room 方向统一，差异在引擎层；产物需要统一模型；Contract 扩展方向对。分歧——统一的激进程度（一步到位 vs 最小改动）。

---

## 四项决策

### D1: Room 是统一抽象，引擎独立 service

Room 共享 `room_definitions / room_instances / seat_leases / event_logs / quality_gates` 五张表和概念。引擎层（执行引擎 NodePipeline / 审议引擎 PhaseCycle）各自独立 service，不建 plugin interface。当第三种 Room 类型出现时再评估是否需要抽象 Engine 接口。

### D2: 产物模型统一，扩展 artifacts 表

扩展现有 `artifacts` 表，新增 `output_type` 列（enum: artifact / resolution）。Resolution 以 JSONB 存入同表。Flow 按 `output_type + content schema` 匹配产物。不新建 Output 表。

迁移步骤：(a) 加 output_type 列默认 artifact → (b) resolutions 表数据迁入 artifacts → (c) Flow 匹配器读 output_type。

### D3: Contract 扩展到讨论车间，不回推执行车间

讨论车间 Agent 采用 DiscussionContract（字段：session_id / current_phase / seat_role / powers / next_action / context_window）。执行车间保持现有 Contract 不变。当两边 Contract 稳定后，提取公共 ContractBase 接口，但不在本轮做。

### D4: Agent 身份暂不统一，做最小对齐

保持两套认证。新增 `agent_lineage` 表记录 Agent 跨 Room 身份映射。当 Area v2 需要跨 Room 调度时再统一认证。

---

## 表态

| 席位 | 立场 | 理由 |
|------|------|------|
| 主持人 | **agree** | 四项决策均采取渐进统一路线，避免过早抽象 |
| 专家 | **agree** | 技术可行且必要。优先级：D2 > D3 > D4 > D1 |
| 质疑者 | **reserve** | 方向同意，保留：每一步都应最小改动，不同时重构所有东西 |

**结果**: majority — Critic 保留意见已被草案采纳（不建 plugin、扩展而非新建、先讨论后执行、身份延后）

## 实施顺序

**D2（数据层）→ D1（共享表）→ D3（Contract）→ D4（身份映射）**

## 发现的 Bug

- `get-session` 对 Agent 返回 `forbidden`：lease 记录中 `AgentID` 为空字符串。`GetSeatLease` 查 runtime 获取 agent_id 时未成功匹配。需修复 `seatLeaseToInfo` 或在 `JoinSeatAtomic` 中持久化 agent_id 到 lease。
