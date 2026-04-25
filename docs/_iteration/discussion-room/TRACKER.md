# Discussion Room：开发跟踪表

Date: `2026-03-31` → Closed `2026-04-02`
Branch: `feat/discussion-room` → **Merged** (PR #18)
Status: **✅ CLOSED — 后端实现完成，生产验证通过**
Scope: **后端实现**（前端页面/组件/CSS 不在本次 scope，待前端技术栈确定后单独排期）

## 生产验证结果（2026-04-01~02）

- 3 场讨论会在生产环境成功运行
- Area 设计讨论：8 项架构决策产出（D1-D8）
- 发现并修复：confirm-topic FK 顺序 + lease AgentID 空 + Phase 拦截提示
- 发现待做：DiscussionContract（D3 决策）+ Discussion Agent Worker

---

## 总览

| 维度 | 内容 |
|------|------|
| 新增文件 | 6 个（migration ×2, sqlc query ×1, store ×1, service ×1, handler ×1） |
| 修改文件 | 5 个（main.go 接线, reaper.go 加分支, plugin.go heartbeat 分支 + discussion_required 回流, plugin handler heartbeat 分支, domain/enums.go 新增状态） |
| 新增表 | 7 张（topics, resolutions, agent_lineages, agent_runtimes, seat_leases, discussion_speeches, discussion_confirmations） |
| 新增 enum 值 | 9 个 |
| 新增端点 | 9 个（/api/discussion/*） |
| 估计代码量 | ~2500 行 Go |

---

## 阶段拆解

### P1: 数据层（Migration + sqlc）

| ID | 任务 | 文件 | 验证方式 | 状态 |
|----|------|------|---------|------|
| P1.1 | 编写 Migration 003 up.sql | `db/migrations/003_discussion_room.up.sql` | `psql -f` 无报错 | ○ |
| P1.2 | 编写 Migration 003 down.sql | `db/migrations/003_discussion_room.down.sql` | up → down → up 幂等 | ○ |
| P1.3 | 编写 sqlc 查询 | `db/query/discussion.sql` | `sqlc generate` 无报错 | ○ |
| P1.4 | 运行 sqlc generate | `internal/store/postgres/` | 生成代码编译通过 | ○ |
| P1.5 | Go 编译通过 | — | `go build ./...` | ○ |

### P2: Store 层

| ID | 任务 | 文件 | 验证方式 | 状态 |
|----|------|------|---------|------|
| P2.1 | DiscussionStore 结构 + 构造函数 | `internal/store/postgres/discussion_store.go` | 编译通过 | ○ |
| P2.2 | Topic CRUD | 同上 | 单元测试 | ○ |
| P2.3 | Session 创建（CreateDiscussionSession，status=seating，不走 EnterRoom） | 同上 | 单元测试 | ○ |
| P2.4 | SeatLease CRUD + AgentLineage 排他查询 | 同上 | 单元测试 | ○ |
| P2.5 | Speech / Confirmation 写入 + 查询（Confirmation 按 seat_id 去重） | 同上 | 单元测试 | ○ |
| P2.6 | Resolution CRUD + SetHumanReviewed | 同上 | 单元测试 | ○ |
| P2.7 | PersistDiscussionTransition — 全部 19 个 branch（含 seat_timeout, disagree_deadlock, auto_review） | 同上 | 单元测试 | ○ |
| P2.8 | Seating 超时检测 + seat_failed → cancelled 自动转换 | 同上 | 单元测试 | ○ |

### P3: Service 层

| ID | 任务 | 文件 | 验证方式 | 状态 |
|----|------|------|---------|------|
| P3.1 | DiscussionService 结构 + DiscussionStore 接口定义 | `internal/service/discussion.go` | 编译通过 | ○ |
| P3.2 | CreateTopic + ConfirmTopic（含 discussion task 适配器创建） | 同上 | mock 单元测试 | ○ |
| P3.3 | JoinSeat（三重门 + AgentLineage 排他 + SeatLease 创建 + seat_version 从冻结快照取） | 同上 | mock 单元测试 | ○ |
| P3.4 | Speak（发言队列 + Phase 校验：只在 exploring/narrowing/confirming 允许） | 同上 | mock 单元测试 | ○ |
| P3.5 | AdvancePhase（Phase 转换校验 + 预算检查 + round/revision 计数 + stalled/no_consensus 触发） | 同上 | mock 单元测试 | ○ |
| P3.6 | SubmitConfirmation（stance 校验 + seat_id 去重 + disagree_deadlock 判断） | 同上 | mock 单元测试 | ○ |
| P3.7 | Resolve（finalize + 结构门 enforced + 过程门/质量门 shadow + auto_review 当 Owner 入座时） | 同上 | mock 单元测试 | ○ |
| P3.8 | OwnerAction — pause/resume/cancel（paused_from 记录/恢复） | 同上 | mock 单元测试 | ○ |
| P3.9 | OwnerAction — extend_rounds（stalled → extended → running）/ accept_split（走 finalize 路径）/ escalate | 同上 | mock 单元测试 | ○ |
| P3.10 | OwnerAction — review_resolution（含 action_items → create-task + accept-task 流转）/ inject_evidence / replace_agent | 同上 | mock 单元测试 | ○ |
| P3.11 | OwnerAction — escalation_adjudicate / reopen / shelve | 同上 | mock 单元测试 | ○ |
| P3.12 | GetSession（聚合查询 + dbStatusToPublic 翻译 + available_actions 按调用者身份计算 + resolution 含 _display 字段） | 同上 | mock 单元测试 | ○ |
| P3.13 | ListTopics（按 X-Caller-ID 过滤） | 同上 | mock 单元测试 | ○ |
| P3.14 | Seating 超时定时器（或复用 Reaper 扫描 seating 状态超时的 session） | 同上 | mock 单元测试 | ○ |

### P4: Handler 层

| ID | 任务 | 文件 | 验证方式 | 状态 |
|----|------|------|---------|------|
| P4.1 | 认证中间件：X-Caller-ID（人类）+ X-Agent-ID + X-Agent-Credential（Agent，复用 request-plugin 认证流程）| `internal/api/http/discussion.go` | 单元测试 | ○ |
| P4.2 | 9 个 HTTP handler（含错误码：401/403/409/422） | 同上 | 编译通过 | ○ |
| P4.3 | main.go 接线 | `cmd/matrix-api/main.go` | 编译通过 + 启动无 panic | ○ |
| P4.4 | 执行→讨论回流：finish-node 检测 discussion_required flag → 自动 create-topic + 通知 Owner | `internal/service/plugin.go` | 单元测试 | ○ |

### P5: Heartbeat + Reaper

| ID | 任务 | 文件 | 验证方式 | 状态 |
|----|------|------|---------|------|
| P5.1 | 修改 heartbeat handler：讨论车间按 lease_id 续约 seat_leases.last_heartbeat | `internal/api/http/plugin.go` + `internal/service/plugin.go` | 编译通过 + 现有心跳测试不回归 | ○ |
| P5.2 | Reaper 查 seat_leases.last_heartbeat（讨论车间） | `internal/worker/reaper.go` | 编译通过 | ○ |
| P5.3 | 讨论车间超时：释放 lease + 主持席丢失触发 paused（integrity_pause branch） | 同上 | 单元测试 | ○ |
| P5.4 | 执行车间 heartbeat + reaper 逻辑不变（回归测试） | 同上 | 现有测试全绿 | ○ |

### P6: 集成测试

| ID | 任务 | 文件 | 验证方式 | 状态 |
|----|------|------|---------|------|
| P6.1 | 主路径 E2E：create-topic → confirm → join-seat(chair+expert+critic) → speak → advance(exploring→narrowing→proposing) → submit-confirmation → resolve | `tests/discussion_e2e_test.go` | `go test -run TestDiscussion` | ○ |
| P6.2 | 轮次耗尽：stalled → owner extend_rounds → extended → deliberating 继续 | 同上 | 同上 | ○ |
| P6.3 | 修订耗尽：revision_budget 用完 → no_consensus → accept_split(recommendation 型) → resolved(split) | 同上 | 同上 | ○ |
| P6.4 | Decision 型豁免：no_consensus → accept_split(decision 型，需 override_reason) → resolved(split) + owner_override event | 同上 | 同上 | ○ |
| P6.5 | Disagree 僵局：submit-confirmation(disagree) × 多轮 → disagree_deadlock → no_consensus → escalate | 同上 | 同上 | ○ |
| P6.6 | Paused → escalate → escalation_adjudicate | 同上 | 同上 | ○ |
| P6.7 | Seating 超时：join-seat 不齐 → seat_timeout → seat_failed → cancelled | 同上 | 同上 | ○ |
| P6.8 | Reaper 主持席超时：chair heartbeat 过期 → integrity_pause → paused | 同上 | 同上 | ○ |
| P6.9 | 认证：匿名请求 → 401 | 同上 | 同上 | ○ |
| P6.10 | 权限：非 owner 尝试 owner-action → 403 | 同上 | 同上 | ○ |
| P6.11 | AgentLineage 排他：同一 Lineage 二次 join-seat → 403 | 同上 | 同上 | ○ |
| P6.12 | Handler 错误码：speak 非当前发言阶段 → 409，advance-phase 非法转换 → 409，confirmation 缺 reason → 422 | 同上 | 同上 | ○ |
| P6.13 | 结构门：Resolution 缺 consensus_points(consensus 型) → 结构门拦截 finalize | 同上 | 同上 | ○ |
| P6.14 | 结构门完整性：confirmationsComplete 检查所有必需 seat_id 均已表态 | 同上 | 同上 | ○ |
| P6.15a | 过程门+质量门 shadow：finalize 时记录过程门/质量门评分但不阻断（v1 shadow 模式） | 同上 | 同上 | ○ |
| P6.15b | 执行→讨论回流：finish-node(discussion_required=true) → 自动 create-topic + Owner 确认 → Session 创建 | 同上 | 同上 | ○ |
| P6.15 | Auto-review：Owner 入座参与 → finalize 后 human_reviewed=true 自动设置 | 同上 | 同上 | ○ |
| P6.16 | Review → 执行流转：review_resolution → action_items → create-task + accept-task | 同上 | 同上 | ○ |
| P6.17 | 全量 `go test ./...` 不回归 | — | CI green | ○ |

### P7: Review + PR

| ID | 任务 | 验证方式 | 状态 |
|----|------|---------|------|
| P7.1 | 自 review：diff 检查 + 跑 simplify | `git diff` | ○ |
| P7.2 | Codex review：0 HIGH + 0 MEDIUM-HIGH | Codex | ○ |
| P7.3 | 创建 PR → main | `gh pr create` | ○ |
| P7.4 | 更新需求状态：discussion-room README + 父 README | 文档 | ○ |

---

## 依赖图

```
P1 (Migration + sqlc)
 ↓
P2 (Store) ──→ P5 (Reaper，依赖 P2 的 ReleaseLease + PersistDiscussionTransition)
 ↓
P3 (Service)
 ↓
P4 (Handler)
 ↓
P6 (E2E Tests)
 ↓
P7 (Review + PR)
```

P5 依赖 P1+P2，可与 P3 并行。

---

## Scope 排除

以下不在本次开发 scope：

| 排除项 | 原因 | 对应文档 |
|--------|------|---------|
| 前端页面（发起议题/会议页/结论页/待确认页） | 待前端技术栈确定 | runtime/PRODUCT.md |
| 组件 CSS / 布局 / 动效 | 同上 | runtime/APPEARANCE.md |
| 独立通知服务 | v2 | engineering/PRODUCT.md §2.3 |
| WebSocket / SSE 推送 | v2 | engineering/PRODUCT.md §2.3 |
| 移动端适配 | v2 | runtime/APPEARANCE.md §5 |
| `POST /api/evolve/set-active-minor` | Seat 版本治理端点，依赖 Discussion Room 实际使用后才有意义 | engineering/KERNEL.md Q12 |

---

## 风险点

| 风险 | 影响 | 缓解 |
|------|------|------|
| sqlc 不支持某些 PostgreSQL 语法（LATERAL jsonb_each） | P1 阻塞 | 手写 SQL fallback |
| 现有 Reaper 测试依赖特定 instance/seat 状态 | P5 回归 | 先跑现有测试确认 baseline |
| enum ADD VALUE 在事务中不可用 | P1 阻塞 | Migration 不在事务中（每条 ALTER 独立） |
| Seating 超时需要定时扫描机制 | P3.14 | 复用 Reaper 的定时扫描，加 seating 超时检查 |

---

## 完成定义

- [ ] `go build ./...` 通过
- [ ] `go test ./...` 全绿（含新增 17 个 E2E + 现有不回归）
- [ ] Codex review 0 HIGH + 0 MEDIUM-HIGH
- [ ] PR 创建，描述含变更摘要
- [ ] discussion-room/README.md 行世列·内核标 ✓（产品/外观待前端排期）
