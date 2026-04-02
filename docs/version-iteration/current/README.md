# Current Version Iteration

Version: `v0.9`
Date: `2026-04-02`
Status: `Active — Area + Box + D2 实现`
Owner: `Matrix post-v1`

---

## 已归档

1. `v0.1` ~ `v0.8` — see `../archive/`
2. `v0.9-reset-task` — Issue-006 reset-task 端点（PR #16, 2026-03-24 merged + deployed）

## 已关闭

- **Issue-006**: `POST /api/admin/reset-task` → resolved (PR #16, 2026-03-24)
- **Discussion Room**: ✅ PR #18 merged，生产验证通过（2026-04-02），3 场讨论会产出 8 项决策
- **Room Compiler**: ✅ 实现完成（2026-03-30），待归档 Python 脚本

## 活跃需求（按优先级排序）

### P0: D2 — 产物模型统一（output_type）

- **来源**：讨论会 ARCH-001 决策 D2
- **状态**：待实现
- **内容**：扩展 `artifacts` 表加 `output_type` 列（artifact / resolution），Resolution 存入 artifacts 表
- **影响**：Area Flow 匹配 + Box 入库的前提

### P1: Area — 房间集群容器

- **目录**：`area/`（3×3 scaffold 已建，含 D1-D8 决策输入）
- **旧文档**：`AREA.md` v0.4 已标记 SUPERSEDED
- **状态**：构界列待开
- **8 项架构决策**：`discussion-room/meetings/ARCH-001-ROOM-MODEL.md` + `ARCH-002-FLOW-GOVERNANCE.md`
- **范围**：
  - 注册表（Room 在 Area 下注册/注销）
  - 声明式 Flow（蓝图级规则 + 实例级触发，手动）
  - Area Owner + Room Owner 入站否决
  - 5 个 API 端点（register-room / deregister-room / define-flow / list-flows / trigger-flow）
  - v1 无状态机，命名容器

### P1: Box — 产物仓库

- **目录**：`box/`（3×3 已建，构界·定法 ◐）
- **状态**：构界列·定法进行中
- **范围**：独立存储容器，兼容通用格式，支持多下游消费者
- **依赖**：D2（output_type）确定 Box 入库的产物类型

### P2: D3 — DiscussionContract

- **来源**：讨论会 ARCH-001 决策 D3
- **状态**：待实现
- **内容**：`GET /api/discussion/contract/{lease_id}` 返回 DiscussionContract（session_id / current_phase / seat_role / powers / next_action / context_window）
- **影响**：Discussion Agent Worker 的前提

### P2: Discussion Agent Worker

- **来源**：讨论会实战暴露（Expert 被 framing 拦截后无 retry）
- **状态**：待实现
- **内容**：循环轮询模式，按 DiscussionContract 自动驱动 chair/expert/critic 讨论
- **依赖**：D3

### P3: Astrolabe — 愿景导航系统

- **目录**：`astrolabe/`（3×3，构界列进行中）
- **状态**：构界列·定法 ◐

### 被动: Module D — 评定轨 shadow → enforced

- **状态**：数据积累中
- **决策条件**：30+ 条评定轨数据 + 相关性 > 0.7

---

### 架构原则（不单独排期，融入实现）

- **D1**（Room 统一抽象）：Area/Box 实现时遵循——共享 5 张表，引擎独立 service
- **D4**（Agent 身份最小对齐）：Area v2 需要时再做
- **D7**（Area 无状态机）：Area v1 实现时遵循

## 需求依赖图

```
D2 (output_type)
 ├──→ Area (注册表 + Flow)
 ├──→ Box (入库类型)
 └──→ Flow 匹配

D3 (DiscussionContract)
 └──→ Discussion Agent Worker

Area ←→ Box（Area 的 Flow 可以路由到 Box）
```

---

## 讨论会决策索引

| # | 决策 | 会议 | 文档 |
|---|------|------|------|
| D1 | Room 统一抽象 | ARCH-001 | `discussion-room/meetings/ARCH-001-ROOM-MODEL.md` |
| D2 | 产物 output_type | ARCH-001 | 同上 |
| D3 | DiscussionContract | ARCH-001 | 同上 |
| D4 | Agent 身份最小对齐 | ARCH-001 | 同上 |
| D5 | Flow v1 手动触发 | ARCH-002 | `discussion-room/meetings/ARCH-002-FLOW-GOVERNANCE.md` |
| D6 | Area/Room Owner 分权 | ARCH-002 | 同上 |
| D7 | Area 无状态机 | ARCH-002 | 同上 |
| D8 | /api/area/* ≤5 端点 | ARCH-002 | 同上 |

## 开发规则

1. 新需求用 `_template/feature-scaffold/` 创建 3×3 目录
2. 每列完成后 Codex review，0 HIGH + 0 MEDIUM-HIGH 才推进
3. PR 不混入无关改动
4. 如果事情无法完成，可以报错，但不能伪造和跳过
