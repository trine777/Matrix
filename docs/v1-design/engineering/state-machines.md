# 状态机转换表

> 三套完整转换表。每条: from → trigger → guard → to → side_effect。
> 来源标注: D=继承demo, N=新增, M=修改, P=持久化/状态机review新增
> 所有状态迁移、XingJi 事件与审核事件都写入 ExecutionEventLog (append-only)。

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
| approved | 中间 | 审核通过 (或自动通过)，等待评分/关闭 |
| rejected | 瞬态 | 审核驳回，立即转回 accepted 等待 Agent 重新入房 |
| failed | 终态 | 失败 |
| closed | 终态 | 正常关闭 |

### 转换表

| # | From | Trigger | Guard | To | Side Effect | 来源 |
|---|------|---------|-------|----|-------------|------|
| T1 | created | accept_task | accepted_task_types 匹配 | accepted | matched_room_definition_id set-once | M |
| T2 | created | reject_task | accepted_task_types 不匹配 | failed | log rejection_reason | N |
| T3 | accepted | assign_agent | agent 已 verified | assigned | — | N |
| T4 | assigned | enter_room | RoomInstance 创建成功 | in_progress | — | M |
| T5a | in_progress | instance_completed | is_final + human_review_required | pending_review | — | M |
| T5b | in_progress | instance_completed | is_final + !human_review_required | approved | 创建 ReviewRecord (decision=auto_approved, reviewer_id=system) | P |
| T6 | in_progress | instance_failed | RoomInstance → failed | failed | — | M |
| T7 | in_progress | abandon | — | failed | emit cancel_instance → RoomInstance failed (R7) | M |
| T8 | pending_review | approve | — | approved | 创建 ReviewRecord (decision=approved) | D |
| T9 | pending_review | force_select | revision ≥ max_revision_rounds | approved | 创建 ReviewRecord (decision=force_select); select_artifact | D |
| T10 | pending_review | reject | revision < max_revision_rounds | rejected | 创建 ReviewRecord (decision=rejected) | D |
| T11 | pending_review | abandon | — | failed | — | D |
| T12 | rejected | restart | — | accepted | rejection_feedback 记录; Agent 需重新 enter-room | M |
| T13 | approved | close | ReviewRecord 存在 (T5b/T8/T9 均已创建) | closed | confirm_final_artifact | M |

### 关键变化 vs Demo

- Demo 有 `ready`, `running`, `rule_checking`, `success` → v1 合并/重命名
- Demo 的 `running` 内部逻辑（节点推进、retry）下沉到 RoomInstance
- `rejected` 是瞬态：reject 后立即 restart → accepted，Agent 重新 enter-room 创建新 RoomInstance
- `approved` 取代 demo 的 `success`
- 终态: `closed` (唯一正常终态) 和 `failed` (唯一失败终态)。failed 不再转 closed
- T5 拆分: human_review_required → pending_review (T5a), 否则 → 直接 approved (T5b)
- T5b 自动通过也创建 ReviewRecord (decision=auto_approved)，保证所有 approved 路径有审核痕迹
- T7 abandon 不直接操作 Seat，通过 RoomInstance 级联释放
- T12 直接转 accepted (纯状态变更，无失败可能)，rejected 瞬态不悬空
- `assigned` 是 sticky 状态: enter_room 失败默认不迁移，直到成功进入房间或外部触发 abandon

---

## 2. RoomInstance 生命周期 (运行层)

### 状态

| 状态 | 类型 | 说明 |
|------|------|------|
| created | 初始 | 刚创建，path 已选定，chain 未装配 |
| running | 中间 | 节点执行中 |
| blocked | 中间 | 外部阻塞（等待输入/资源/Agent 掉线），可恢复 |
| retrying | 中间 | 质量门控失败，重试中 |
| completed | 准终态 | 所有节点完成 (仅可归档) |
| failed | 准终态 | 不可恢复的失败 (仅可归档) |
| archived | 终态 | 已归档，数据保留但不可操作 |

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
| R12 | created | start | resource/context unavailable (soft) | blocked | 记录 blocked_reason | blocked_reason_detected |
| R13 | created | start_failed | chain_assembly hard failure | failed | — | — |
| R14 | retrying | retry_ready | context still unavailable (soft) | blocked | 记录 blocked_reason | blocked_reason_detected |
| R15 | retrying | retry_setup_failed | hard failure | failed | — | — |
| R16 | completed | archive | — | archived | — | — |
| R17 | failed | archive | — | archived | — | — |
| R18 | running/retrying | seat_lost | 执行 Seat 因 grace_timeout 被释放 (S7) | blocked | blocked_reason=agent_lost, resumable=true | blocked_reason_detected |
| R19 | blocked | blocked_timeout | blocked_duration ≥ instance_policy.max_blocked_duration | failed | failure_reason=blocked_timeout | — |
| R20 | blocked | resume_hard_failure | resume-instance context_fetch 不可恢复 | failed | failure_reason=resume_hard_failure | — |

### XingJi Event 消费映射

| XingJi Event | 消费转换 |
|-------------|---------|
| cell_chain_built | R1 |
| context_ready | R8, R10 |
| gate_passed | R2, R3 |
| gate_failed | R4, R5 |
| blocked_reason_detected | R6, R12, R14, R18 |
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
| S1 | idle | reserve | agent_id valid | reserved | 记录 agent_id; lease_generation++ |
| S2 | reserved | occupy | agent heartbeat 首次到达 | occupied | 启动 TTL 计时 |
| S3 | reserved | timeout | reserve 超时 | released | — |
| S4 | occupied | heartbeat | lease_generation 匹配 | occupied | 刷新 TTL |
| S5 | occupied | heartbeat_timeout | TTL 过期 | heartbeat_lost | 启动 grace_period 计时 |
| S6 | heartbeat_lost | heartbeat | grace_period 内 + lease_generation 匹配 | occupied | 刷新 TTL |
| S7 | heartbeat_lost | grace_timeout | grace_period 过期 | released | 触发 R18 (RoomInstance running/retrying → blocked) |
| S8 | reserved/occupied/heartbeat_lost | force_release | RoomInstance.status ∈ {completed, failed, blocked, archived} 或 admin_override | released | — |
| S9 | reserved/occupied/heartbeat_lost | instance_done | RoomInstance completed/failed | released | — |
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

### lease_generation 规则

```yaml
lease_generation:
  increment_on: S1 (新租约建立时，idle → reserved)
  inherit_on: S2 (reserved → occupied 继承当前值，不递增)
  guard_on: S4, S6 (heartbeat 必须携带匹配的 generation)
  purpose: 防止陈旧 heartbeat 污染状态
  note: Agent 拿到 generation 后到首次心跳之间值不会变化
```

### Agent 掉线恢复策略

```yaml
agent_disconnect_policy:
  principle: "掉线不是失败，掉线恢复失败才是失败"

  disconnect_chain:
    1. Seat heartbeat_lost (S5) → grace_period 开始
    2. grace_period 内 heartbeat 到达 (S6) → 恢复 occupied，继续执行
    3. grace_period 过期 (S7) → Seat released
    4. R18: RoomInstance running/retrying → blocked (agent_lost, resumable=true)
    5. Task 保持 in_progress (不升级为 failed)

  recovery_chain:
    1. resume-instance 由调度器/admin/orchestrator 触发 (不由普通 get-contract 触发)
    2. 校验 agent 权限 + seat_policy (是否允许 takeover)
    3. 为同一 RoomInstance 创建新 Seat (旧 Seat 保持 released)
    4. context_fetch_xingji 恢复上下文
    5. 成功: R8 (blocked → running)，重新生成 TaskContract
    6. 失败 (soft): 保持 blocked
    7. 失败 (hard): blocked → failed，Task → failed

  timeout_chain:
    1. blocked_duration ≥ instance_policy.max_blocked_duration
    2. R19: RoomInstance blocked → failed
    3. T6: Task in_progress → failed

  takeover_rules:
    - 允许另一个已 verified Agent 接手 blocked 实例
    - 必须通过 resume-instance 受控恢复流程
    - 接手创建新 Seat，不复用旧 Seat (审计可追溯)
    - RoomInstance / revision 不变，仅 execution carrier 更换
```

---

## 4. 三机关系 — 跨机协调

### Seat → RoomInstance 事件传递

| Seat 转换 | RoomInstance 触发 | 条件 |
|----------|------------------|------|
| S7 (heartbeat_lost → released, grace_timeout) | R18 (running/retrying → blocked) | blocked_reason=agent_lost, resumable=true |

### RoomInstance → Task 事件传递

| RoomInstance 转换 | Task 触发 | 条件 |
|------------------|----------|------|
| R3 (running → completed) | T5a (→ pending_review) 或 T5b (→ approved) | is_final_node; 按 human_review_required 分流 |
| R5 (running → failed) | T6 (in_progress → failed) | — |
| R13 (created → failed) | T6 (in_progress → failed) | start_failed |
| R15 (retrying → failed) | T6 (in_progress → failed) | retry_setup_failed |
| R19 (blocked → failed) | T6 (in_progress → failed) | blocked_timeout |
| R20 (blocked → failed) | T6 (in_progress → failed) | resume_hard_failure |
| R7/R9/R11 (→ failed) | — | abandon 由 Task 下发，不回传 |

### Task → RoomInstance 事件传递

| Task 转换 | RoomInstance 操作 |
|----------|-----------------|
| T7 (in_progress → failed, abandon) | emit cancel_instance → 当前 RoomInstance → failed (R7) |
| T12 (rejected → accepted) | — (Agent 重新 enter-room 创建新 RoomInstance) |

### RoomInstance → Seat 事件传递

| RoomInstance 转换 | Seat 触发 |
|------------------|----------|
| R3 (→ completed) | S9 (reserved/occupied/heartbeat_lost → released) |
| R5/R7/R9/R11/R13/R15/R19/R20 (→ failed) | S9 (reserved/occupied/heartbeat_lost → released) |

> **级联规则**: Task 不直接操作 Seat。Task 发业务级信号 (abandon/cancel)，RoomInstance 执行状态迁移，Seat 由 RoomInstance 级联释放。
> **掉线规则**: Seat 掉线 (S7) 向上传递至 RoomInstance (R18 → blocked)，Task 保持 in_progress。仅 blocked 超时 (R19) 或恢复硬失败才升级为 failed。

---

## 5. 不变量验证检查表

| 不变量 | 检查方式 |
|--------|---------|
| 终态不可逆 | closed/failed(Task) / archived(RoomInstance) / recycled(Seat) 无出边 ✓ |
| 准终态收敛 | completed/failed(RoomInstance) 只能转 archived ✓ |
| retry 有界 | R4 guard: retry_count < max_retries ✓ |
| version 有界 | T9 guard: revision ≥ max → force_select ✓ |
| blocked 有界 | R19 guard: blocked_duration ≥ max_blocked_duration → failed ✓ |
| 座位排他 | S1-S2 一条链路，occupied 无分叉 ✓ |
| XingJi 不改状态 | XingJi 只产 event，转换表消费 event ✓ |
| 每个非终态有出边 | 含 created (R1/R12/R13)、retrying (R10/R14/R15/R11)、blocked (R8/R9/R19/R20) 的出口 ✓ |
| 每个非初始态有入边 | 所有非初始状态检查通过 ✓ |
| lease_generation 防陈旧 | S4/S6 guard: 匹配; S1 递增; S2 继承不递增 ✓ |
| 审核可追溯 | T8/T9/T10 均创建 append-only ReviewRecord ✓ |
| 事件可审计 | 所有状态迁移写入 ExecutionEventLog (append-only) ✓ |
| Task 不直接操作 Seat | T7 通过 RoomInstance 级联释放 ✓ |
| Seat 掉线不直接失败 | S7 → R18 (blocked)，仅 R19 (timeout) 才升级为 failed ✓ |
| 瞬态不悬空 | rejected 有 restart (T12) → accepted，纯状态变更无失败分支 ✓ |
| 审核分流 | T5a/T5b 按 human_review_required 分流，不遗漏 ✓ |
| 审核一致 | 所有进入 approved 的路径 (T5b/T8/T9) 都创建 ReviewRecord ✓ |
| assigned sticky | enter_room 失败不迁移 assigned 状态，显式设计选择 ✓ |
| force_release 守卫 | S8 仅允许 instance 非运行态 (completed/failed/blocked/archived) 或 admin_override，running/retrying 不可主动释放 ✓ |
