# 04 API 合约（45 端点）

## Pixel API — 3 端点（只读渲染）

| Method | Path | 用途 | 出参 |
|--------|------|------|------|
| GET | `/api/pixel/rooms` | 房间列表 + 状态摘要 | [{room_id, name, state, step_count, completed_runs, workflow_type}] |
| GET | `/api/pixel/rooms/{room_id}` | 房间布局 + 区域 | {room_id, name, state, zones: [{index, step_id, name, node_type, icon, color}]} |
| GET | `/api/pixel/rooms/{room_id}/state` | 运行时状态 | {room_state, task, contract, seat, artifacts(摘要)} |

家具映射:
- alignment → compass_table (compass, indigo)
- production → anvil (hammer, amber)
- validation → scales (balance, green)
- acceptance → stamp_desk (seal, red)

---

## Admin API — 25 端点（定义 + 管理）

### 资产注册

| Method | Path | 入参 | 出参 |
|--------|------|------|------|
| POST | `/register-skill` | name, skeleton, expression?, constraints? | skill_id |
| GET | `/skill/{id}` | — | Skill |
| GET | `/skills` | — | [Skill] |
| POST | `/create-node-template` | name, node_type, skills, input, output, rules, quality_gate?, retry_policy? | node_template_id |
| GET | `/node-template/{id}` | — | NodeTemplate |
| GET | `/node-templates` | — | [NodeTemplate] |
| POST | `/create-workflow` | name, workflow_type, steps | workflow_id |
| GET | `/workflow/{id}` | — | WorkflowDefinition |
| GET | `/workflows` | — | [WorkflowDefinition] |

### 房间管理

| Method | Path | 入参 | 出参 |
|--------|------|------|------|
| POST | `/create-room` | name, workflow_id, password | room_id |
| POST | `/setup-room` | name, workflow_id, password（幂等） | room_id |
| GET | `/room/{id}` | — | RoomSpec |
| GET | `/rooms` | — | [RoomSpec] |
| POST | `/archive-room` | room_id | ok |
| POST | `/room-evolve` | room_id, dry_run, nodes | changeset / workflow_id |
| POST | `/room-add-node` | room_id, node, dry_run | changeset / workflow_id |

### 任务管理

| Method | Path | 入参 | 出参 |
|--------|------|------|------|
| POST | `/create-task` | room_id, agent_id, reviewer_id, external_input? | task_id |
| POST | `/reset-task` | task_id | ok |
| GET | `/task/{id}` | — | Task |
| GET | `/task/{id}/history` | — | [versions] |
| GET | `/task/{id}/artifacts` | — | [Artifact] |
| GET | `/tasks` | — | [Task] |
| POST | `/task/{id}/retry` | task_id | ok |
| GET | `/artifact/{id}` | — | Artifact (含 content) |
| POST | `/submit-external-input` | task_id, content | ok |
| POST | `/setup-demo` | — | room_id, task_id, password |

---

## Plugin API — 13 端点（Agent 执行）

### 认证阶段

| Method | Path | 入参 | 出参 | 状态变化 |
|--------|------|------|------|---------|
| POST | `/request-plugin` | room_id, credentials, agent_id? | room_manual, rejected | seat: unregistered→requesting→verified |
| POST | `/enter-room` | room_id, task_id?, agent_id? | seat_id, task_contract, node_list | seat: verified→plugin_loaded→running, task: ready→running |

前置规则: enter-room 必须在 request-plugin 之后，否则 403。

### 执行阶段

| Method | Path | 入参 | 出参 | 状态变化 |
|--------|------|------|------|---------|
| GET | `/task-contract/{task_id}` | — | TaskContract | — |
| POST | `/submit-artifact` | node_id, artifact_type, content, task_id? | artifact_id, version | — |
| POST | `/submit-logs` | node_id, entries | ok | — |
| POST | `/finish-node` | task_id | rule_check_passed, retry_count, next_task_contract?, pending_human_review | 见下方 |
| POST | `/input-ref` | task_id, ref_id（deprecated） | content | — |
| GET | `/upstream-artifacts/{task_id}` | — | [{artifact_id, content}] | — |

finish-node 分支:
- **mid_pass**: task running, advance step, 返回 next_task_contract
- **final_pass**: task → pending_review, seat → finished
- **fail_retry**: retry_count++, 返回 failure_reason
- **fail_exhausted**: task → failed

### 座位管理

| Method | Path | 入参 | 出参 | 状态变化 |
|--------|------|------|------|---------|
| POST | `/heartbeat-seat` | seat_id | renewed: true | 刷新 created_at |
| POST | `/release-seat` | seat_id | ok | seat → released |
| POST | `/abandon-task` | task_id | ok | task → failed, seat → released |
| POST | `/retry-task` | task_id | ok | retry_count=0, task → running |
| POST | `/request-script-run` | script_id, args | result / denied | 受 allowed_scripts 限制 |

---

## Review API — 4 端点（人工审核）

| Method | Path | 入参 | 出参 | 状态变化 |
|--------|------|------|------|---------|
| GET | `/status/{task_id}` | — | artifacts, review_history, nodes | — |
| POST | `/submit` | task_id, decision, feedback?, selected_artifact_id? | new_state | 见下方 |
| POST | `/score` | task_id, score(1-5), comment? | state | success → closed, seat → released |
| GET | `/page/{task_id}` | — | HTML 交互页面 | — |

submit 分支:
- **approved + human_review_required**: task → success（需 score）
- **approved + !human_review_required**: task → closed（auto-close）
- **rejected + revision < max**: task → running (v++, step=0, retry=0, 带反馈)
- **rejected + revision ≥ max**: 必须提供 selected_artifact_id → success/closed
- **abandoned**: task → failed, seat → released
