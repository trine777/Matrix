# 状态机转换表

> 三套完整转换表。每条: from → trigger → guard → to → side_effect。
> 来源标注: D=继承demo, N=新增, M=修改

---

## 1. Task 状态机 (业务治理层)

### 状态

| 状态 | 类型 | 说明 |
|------|------|------|
| created | 初始 | Task 刚创建 |
| accepted | 中间 | Room matching 通过，等待分配 |
| assigned | 中间 | 已分配给 Agent，等待入房 |
| in_progress | 中间 | RoomInstance 运行中 |
| pending_review | 中间 | 最终节点完成，等待人工审核 |
| approved | 中间 | 审核通过，等待评分/关闭 |
| rejected | 瞬态 | 审核驳回，触发新 RoomInstance 后立即转走 |
| failed | 终态 | 失败 |
| closed | 终态 | 正常关闭 |

### 转换表

| # | From | Trigger | Guard | To | Side Effect | 来源 |
|---|------|---------|-------|----|-------------|------|
| T1 | created | accept_task | accepted_task_types 匹配 | accepted | — | N |
| T2 | created | reject_task | accepted_task_types 不匹配 | failed | log rejection_reason | N |
| T3 | accepted | assign_agent | agent 已 verified | assigned | — | N |
| T4 | assigned | enter_room | RoomInstance 创建成功 | in_progress | 关联 instance_id | M |
| T5 | in_progress | instance_completed | RoomInstance → completed 且 is_final | pending_review | — | M |
| T6 | in_progress | instance_failed | RoomInstance → failed | failed | — | M |
| T7 | in_progress | abandon | — | failed | release seats | D |
| T8 | pending_review | approve | — | approved | — | D |
| T9 | pending_review | force_select | revision ≥ max_revision_rounds | approved | select_artifact | D |
| T10 | pending_review | reject | revision < max_revision_rounds | rejected | — | D |
| T11 | pending_review | abandon | — | failed | — | D |
| T12 | rejected | restart | — | in_progress | revision++; 创建新 RoomInstance | M |
| T13 | approved | close | score recorded 或 !human_review_required | closed | confirm_final_artifact | M |
| T14 | failed | close | — | closed | log_report | D |

### 关键变化 vs Demo

- Demo 有 `ready`, `running`, `rule_checking`, `success` → v1 合并/重命名
- Demo 的 `running` 内部逻辑（节点推进、retry）下沉到 RoomInstance
- `rejected` 是瞬态：reject 后立即 restart → in_progress
- `approved` 取代 demo 的 `success`
- 终态只有 `closed` 和 `failed`

---

## 2. RoomInstance 生命周期 (运行层)

### 状态

| 状态 | 类型 | 说明 |
|------|------|------|
| created | 初始 | 刚创建，path 已选定，chain 未装配 |
| running | 中间 | 节点执行中 |
| blocked | 中间 | 外部阻塞（等待输入/资源） |
| retrying | 中间 | 质量门控失败，重试中 |
| completed | 终态 | 所有节点完成 |
| failed | 终态 | 不可恢复的失败 |

### 转换表

| # | From | Trigger | Guard | To | Side Effect | XingJi Event |
|---|------|---------|-------|----|-------------|-------------|
| R1 | created | start | chain_assembly 成功 | running | 装配首节点 Cell，生成 TaskContract | cell_chain_built |
| R2 | running | gate_passed | !is_final_node | running | advance_node; chain_assembly 装配下一节点; retry_count=0 | gate_passed |
| R3 | running | gate_passed | is_final_node | completed | — | output_emitted |
| R4 | running | gate_failed | retry_count < max_retries | retrying | retry_count++ | gate_failed |
| R5 | running | gate_failed | retry_count ≥ max_retries | failed | — | gate_failed |
| R6 | running | blocked_detected | — | blocked | 记录 blocked_reason | blocked_reason_detected |
| R7 | running | abandon | — | failed | — | — |
| R8 | blocked | unblocked | — | running | — | context_ready |
| R9 | blocked | abandon | — | failed | — | — |
| R10 | retrying | retry_ready | context_fetch 成功 | running | 重新生成 TaskContract | context_ready |
| R11 | retrying | abandon | — | failed | — | — |

### XingJi Event 消费映射

| XingJi Event | 消费转换 |
|-------------|---------|
| cell_chain_built | R1 |
| context_ready | R8, R10 |
| gate_passed | R2, R3 |
| gate_failed | R4, R5 |
| blocked_reason_detected | R6 |
| output_emitted | R3 |
| retry_requested | R4 (隐含在 gate_failed + guard) |

---

## 3. Seat 状态机 (执行承载层)

### 状态

| 状态 | 类型 | 说明 |
|------|------|------|
| idle | 初始 | Seat 已创建，未分配 |
| reserved | 中间 | 已为 Agent 预留 |
| occupied | 中间 | Agent 占座执行中 |
| heartbeat_lost | 瞬态 | 心跳丢失，宽限期内 |
| released | 中间 | 已释放，可回收 |
| recycled | 终态 | 已回收 |

### 转换表

| # | From | Trigger | Guard | To | Side Effect |
|---|------|---------|-------|----|-------------|
| S1 | idle | reserve | agent_id valid | reserved | 记录 agent_id |
| S2 | reserved | occupy | agent heartbeat 首次到达 | occupied | 启动 TTL 计时 |
| S3 | reserved | timeout | reserve 超时 | released | — |
| S4 | occupied | heartbeat | — | occupied | 刷新 TTL |
| S5 | occupied | heartbeat_timeout | TTL 过期 | heartbeat_lost | 启动 grace_period 计时 |
| S6 | heartbeat_lost | heartbeat | grace_period 内 | occupied | 刷新 TTL |
| S7 | heartbeat_lost | grace_timeout | grace_period 过期 | released | 通知 RoomInstance |
| S8 | occupied | release | agent 主动 | released | — |
| S9 | occupied | instance_done | RoomInstance completed/failed | released | — |
| S10 | released | recycle | — | recycled | 清理资源 |

### heartbeat_lost 宽限期

```yaml
heartbeat_lost:
  type: transient_state
  entry_trigger: TTL 过期 (S5)
  exit_recover: heartbeat 到达 (S6) → 恢复 occupied
  exit_timeout: grace_period 过期 (S7) → released
  default_grace_period: 30s  # 可配置
  default_ttl: 300s          # 可配置
```

---

## 4. 三机关系 — 跨机协调

### RoomInstance → Task 事件传递

| RoomInstance 转换 | Task 触发 | 条件 |
|------------------|----------|------|
| R3 (running → completed) | T5 (in_progress → pending_review) | is_final_node |
| R5 (running → failed) | T6 (in_progress → failed) | — |
| R7/R9/R11 (→ failed) | T7 (in_progress → failed) | abandon |

### Task → RoomInstance 事件传递

| Task 转换 | RoomInstance 操作 |
|----------|-----------------|
| T12 (rejected → in_progress) | 创建新 RoomInstance (重新 path dispatch) |
| T7 (→ failed) | 当前 RoomInstance → failed |

### RoomInstance → Seat 事件传递

| RoomInstance 转换 | Seat 触发 |
|------------------|----------|
| R3 (→ completed) | S9 (→ released) |
| R5/R7/R9/R11 (→ failed) | S9 (→ released) |

---

## 5. 不变量验证检查表

| 不变量 | 检查方式 |
|--------|---------|
| 终态不可逆 | closed/failed/completed/recycled 无出边 ✓ |
| retry 有界 | R4 guard: retry_count < max_retries ✓ |
| version 有界 | T9 guard: revision ≥ max → force_select ✓ |
| 座位排他 | S1-S2 一条链路，occupied 无分叉 ✓ |
| XingJi 不改状态 | XingJi 只产 event，转换表消费 event ✓ |
| 每个非终态有出边 | 所有中间状态检查通过 ✓ |
| 每个非初始态有入边 | 所有非初始状态检查通过 ✓ |
