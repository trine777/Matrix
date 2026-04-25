# 会议记录：Flow 触发机制与 Area 治理模型

Session ID: `inst-2fa810414c5dda5b4d5966b9`
Topic ID: `arch-002-flow-governance`
Date: `2026-04-01`
Resolution: **consensus（全体同意）**
Expected Output: `decision`

---

## 议题

**标题**: Flow 触发机制与 Area 治理模型

**问题**: (1) Flow 何时触发？(2) Area Owner 是谁？(3) Area 生命周期？(4) API 路径是否统一？

**前置**: 会议 1 已决定 D2（artifacts 表扩展 output_type）

---

## 讨论过程

### Exploring

**主持人**: 基于会议 1 的 D2（产物统一），本场讨论 Flow 如何触发、Area 如何治理。

**质疑者**: (1) Flow v1 应全手动——auto-trigger 看似优雅但 Owner 不审阅则 pending_flow 变死信。先手动验证再自动化。(2) Area Owner 同意独立，但需冲突规则：Room Owner 对入站有否决权。(3) 派生状态是不必要的复杂度，直接列 Room 状态。(4) /api/area/* 最多 5 个端点。

**专家**（补充发言）: (1) Flow 两阶段模型——auto-trigger 需满足审阅条件，未审阅进 pending_flow。(2) Area Owner 独立于 Room Owner，可跨 Room 调度。(3) Area 状态派生不级联。(4) /api/area/* 层叠加在 Room API 之上。

### Narrowing

**主持人**: Critic 的"v1 全手动"比 Expert 的"两阶段"更保守但更安全。Room Owner 否决权是双方共识。派生状态 v1 不需要。5 端点上限合理。

---

## 四项决策

### D5: Flow v1 全手动触发

v1 Flow 触发是**手动的**。Area Owner 调用 `POST /api/area/trigger-flow` 明确触发。不自动化——auto-trigger 是 v2 优化，基于 human_reviewed / is_final 条件门控。

理由：不自动化未经手动验证的流程。避免 pending_flow 死信队列。

### D6: Area Owner 独立 + Room Owner 入站否决权

- Area Owner 是单一人类身份（创建者）
- Area Owner 可：注册/注销 Room、定义 Flow 规则、手动触发 Flow
- Room Owner 对入站 Flow 有**否决权**（通过 `accept_inbound_flows` 开关）
- 分权原则：Area Owner 管路由，Room Owner 管准入

### D7: Area v1 无状态机

Area 是命名容器（area_id, owner_id, created_at），没有生命周期状态机。不聚合 Room 健康状态。UI/API 直接列出各 Room 的独立状态。Room 全部注销后 Area 为空但不自动删除。v2 再看是否需要状态。

### D8: 新增 /api/area/*，不统一现有 API

现有端点不改名。Area 端点限制 **5 个**：

1. `POST /api/area/register-room`
2. `POST /api/area/deregister-room`
3. `POST /api/area/define-flow`
4. `GET  /api/area/list-flows`
5. `POST /api/area/trigger-flow`

---

## 表态

| 席位 | 立场 | 理由 |
|------|------|------|
| 主持人 | **agree** | 4 项决策内部一致：手动 Flow 避免过早自动化，Area/Room 分权清晰 |
| 专家 | **agree** | 手动 Flow + 层叠 API 是最小侵入方案，pending_flow 队列是 v2 过渡 |
| 质疑者 | **agree** | 草案采纳三条护栏：v1 手动触发、Room Owner 入站否决、/api/area/* ≤5 端点 |

**结果**: **consensus（全体同意）** ✓

---

## 发现的流程问题

Expert 在 `framing` 阶段尝试 speak → 被拦截 → 放弃。原因：

1. **缺 Agent Worker 循环模式**：Agent 应轮询 get-session 等待正确 Phase，而非一次性脚本
2. **缺 DiscussionContract**：Agent 无法读取"下一步该做什么"的统一合约（会议 1 D3 已决定要加）
3. **Phase 拦截缺 retry 提示**：应返回 `{"retry_after":"exploring"}` 而非纯 error

---

## 两场会议合并：8 项决策总表

| # | 决策 | 会议 | 结论 |
|---|------|------|------|
| D1 | Room 抽象 | 1 | 统一概念，引擎独立 service |
| D2 | 产物模型 | 1 | 扩展 artifacts 表 + output_type |
| D3 | Contract | 1 | 先给讨论车间加 DiscussionContract |
| D4 | Agent 身份 | 1 | 暂不统一，加映射表 |
| D5 | Flow 触发 | 2 | **v1 全手动** |
| D6 | Area Owner | 2 | **独立 + Room Owner 入站否决** |
| D7 | Area 生命周期 | 2 | **v1 无状态机，命名容器** |
| D8 | API 路径 | 2 | **新增 /api/area/* ≤5 端点** |

**实施顺序**: D2 → D8 → D5/D6（Area 核心）→ D1 → D3 → D7 → D4
