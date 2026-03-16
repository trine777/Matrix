# API 规则

> 对齐 concept-model.md。规范性约束，v1 必须实现。

---

## 版本绑定

| 规则 | 描述 |
|------|------|
| **task_creation** | Task 冻结 room_definition_id + task_type，终身不变。Room Definition 演化不影响已有 RoomInstance |
| **path_binding** | workflow_path 冻结在 RoomInstance（enter-room 时选定），不冻结在 Task |
| **room_instance** | 每个 Task 入房时创建 RoomInstance，绑定 room_definition 快照 + 选定的 workflow_path |
| **retry_version** | retry 复用原 RoomInstance 的 workflow path，不重新解析 |
| **review_reject** | reject 可触发新 RoomInstance（revision++, step=0），复用同一 room_definition，重新 path dispatch |
| **room_archive** | archived Room Definition 只读，历史 RoomInstance/artifact 仍可查询 |
| **responses** | task 相关响应 MUST 包含 task_id + instance_id + room_definition_id |

## 并发规则

| 规则 | 描述 |
|------|------|
| **seat_exclusivity** | 一个 Seat 同时至多一个 Agent。第二个 Agent → 409 Conflict |
| **seat_lease** | Seat 有 TTL。Agent 必须定期 heartbeat。超时 → heartbeat_lost (宽限期) → released |
| **seat_per_instance** | RoomInstance 按 seat_policy 分配 Seat (v1 默认单 Seat) |
| **artifact_submit** | 同 (instance_id, node_id, version) 只接受一份 artifact (last-write-wins within revision) |
| **finish_node** | 幂等：同 (instance_id, step_index) 第二次调用返回缓存结果，不重复执行 |
| **room_evolve_lock** | Room Definition 演化需要无 active RoomInstance，否则 400 |

## 路径选择

路径选择发生在 enter-room 时（创建 RoomInstance 时），不在 create-task 时。

| 规则 | 描述 |
|------|------|
| **timing** | 路径在 enter-room 时选定，冻结在 RoomInstance 上 |
| **dispatch_rules** | Room Definition 声明 accepted_task_types + dispatch_rules，定义路径候选集 |
| **caller_input** | 调用方可传 task_type, intent_hint, path_hint (偏好非强制), priority_hint |
| **no_direct_path_id** | 调用方不应直接传 workflow_path_id（除非特权调试） |
| **entry_xingji** | 在候选集内评分选择，不发明未定义路径 |
| **audit_trail** | path_resolution 写入 RoomInstance: selected_path, candidates, trace, reason |

## 权限模型

| 角色 | 描述 | 端点范围 |
|------|------|---------|
| **admin** | 系统运营，创建 room/skill/cell/workflow | Admin API 全部 |
| **agent** | 执行 agent，跑 task | Plugin API（需先 request-plugin 认证）|
| **reviewer** | 审核人 | Review API（需 assigned 为 reviewer）|
| **viewer** | 只读 | Pixel API + / + /agent-kit |

### 认证序列

```
agent:  request-plugin(credentials) → enter-room(path selection → RoomInstance created) → {contract → submit → finish}* → 等 review
admin:  API Key / JWT
viewer: 无认证（公开只读）
```

## 幂等性规则

| 端点 | 幂等 Key |
|------|----------|
| create-task | hash(room_id + agent_id + task_type + timestamp_minute) |
| enter-room | hash(room_id + task_id + agent_id) |
| submit-artifact | hash(instance_id + node_id + artifact_revision) |
| finish-node | hash(instance_id + current_step_index) |
| review/submit | hash(task_id + decision + round) |

行为:
- 首次: 正常执行，存结果
- 重复: 返回缓存结果，不重执行
- 同 key 不同 body: 422 Conflict
- Key 过期: 24h

## 注册顺序

```
skill → cell → node_template → workflow → room_definition
```

每层引用完整性检查:
- Cell 引用已注册的 Skill
- NodeTemplate 引用已注册的 Cell (main_cell_id)
- Workflow 引用已注册的 NodeTemplate
- Room Definition 引用已注册的 Workflow

## 关闭策略

```
human_review_required=true:  approved → closed (score required before close)
human_review_required=false: approved → closed (auto-close, score optional)
统一适用于 approved 和 force_select 两条路径
唯一终态名: closed (不用 success)
```
