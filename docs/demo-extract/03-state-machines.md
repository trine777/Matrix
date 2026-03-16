# 03 状态机

## Task 状态机（9 states, 15 transitions）

### 转换表

| # | From | To | Trigger | Guard | Effect |
|---|------|----|---------|-------|--------|
| 1 | created | ready | input_loaded | — | — |
| 2 | ready | running | start_node | — | — |
| 3 | running | rule_checking | finish_node | — | — |
| 4 | running | blocked | interrupted | — | — |
| 5 | blocked | ready | recovered | — | — |
| 6 | rule_checking | running | mid_pass | !is_final | advance_step; retry_count=0 |
| 7 | rule_checking | running | fail_retry | retry_count < max_retries | retry_count++ |
| 8 | rule_checking | pending_review | final_pass | is_final | — |
| 9 | rule_checking | failed | fail_exhausted | retry_count >= max_retries | notify |
| 10 | pending_review | success | approve | — | — |
| 11 | pending_review | running | reject | version < max | version++; step=0; retry=0 |
| 12 | pending_review | success | force_select | version >= max | select_artifact |
| 13 | pending_review | failed | abandon | — | — |
| 14 | failed | closed | finalize | — | log_report |
| 15 | success | closed | finalize | — | confirm_final_artifact; record_score |

### 图示

```
[*] → created ─→ ready ─→ running ←──────────────────┐
                    ↑          │  ↑                    │
               [recovered]  [finish_node] [fail_retry] │
                    │          ↓  │                    │
                 blocked   rule_checking               │
                              │  │  │                  │
               [mid_pass]─────┘  │  └──[fail_exhausted]→ failed → closed
             (advance_step)      │                              ↑
                                 │[final_pass]                  │
                                 ↓                              │
                          pending_review                        │
                           │    │    │                          │
                  [approve]─┘   │    └──[abandon]───────────────┘
                     ↓    [reject]
                  success  (v++,step=0)
                     │         │
                 [finalize]    ↓
                     ↓      running
                  closed
```

### 关闭策略

- `human_review_required = true` → approved 进 success，score 后才 closed
- `human_review_required = false` → approved 直接 auto-close
- 评分策略对 approved 和 force_select 统一

### 额外触发

- `abandon-task`: ready/running/rule_checking/blocked → failed
- `retry-task`: running/rule_checking/blocked → running (重置 retry_count)

---

## Seat 状态机（9 states, 11 transitions）

### 转换表

| # | From | To | Trigger |
|---|------|----|---------|
| 1 | unregistered | requesting | request_plugin |
| 2 | requesting | rejected | auth_failed |
| 3 | requesting | verified | auth_passed |
| 4 | verified | plugin_loaded | load_plugin |
| 5 | plugin_loaded | running | enter_room |
| 6 | running | blocked | execution_blocked |
| 7 | blocked | running | unblocked |
| 8 | running | finished | task_completed |
| 9 | finished | running | reject_restart |
| 10 | finished | released | release_seat |
| 11 | released | unregistered | reset |

### 图示

```
[*] → unregistered ─→ requesting ─→ verified ─→ plugin_loaded ─→ running
                          │                                        │   ↑
                     [auth_failed]                        [task_completed]│
                          ↓                                        ↓   │
                       rejected                                finished ─┘
                                                               │  (reject_restart)
                                                          [release_seat]
                                                               ↓
                                                            released → unregistered
```

### Terminal States

- rejected（认证失败）
- released（正常释放，可 reset 到 unregistered）

---

## Room State（派生规则，不存储）

```
idle     = 所有 task 为 closed/failed，或无 task
active   = 存在 ready/running/rule_checking/pending_review/success 的 task
archived = room.archived = true（不可逆，active 时不可归档）
```

---

## 交叉验证结果（2026-03-15）

```
Task transitions: spec 15 = engine.py 15 = 流程图.md 15 ✓
Seat transitions: spec 11 = engine.py 11 = 流程图.md 11 ✓
API endpoints:    api-protocol 45 = code 45 ✓
Field names:      artifact_revision consistent across all layers ✓
```
