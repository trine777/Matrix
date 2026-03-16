# API 规则

> 对齐 concept-model.md。规范性约束，v1 必须实现。

---

## 版本绑定

| 规则 | 描述 |
|------|------|
| **task_creation** | Task 冻结 task_type (W1)。Room 通过 requested_room_key 或 room_definition_id 指定，matched_room_definition_id 在 room-match 时 set-once。Room Definition 版本化不可变，演化不影响已有 RoomInstance |
| **path_binding** | workflow_path 冻结在 RoomInstance（enter-room 时选定），不冻结在 Task |
| **room_instance** | 每个 Task 入房时创建 RoomInstance，绑定 room_definition 快照 + 选定的 workflow_path |
| **retry_version** | retry 复用原 RoomInstance 的 workflow path，不重新解析 |
| **review_reject** | reject 后 Task 回到 accepted，Agent 重新 enter-room 创建新 RoomInstance（revision++），复用同一 room_definition，重新 path dispatch。enter-room 是创建 RoomInstance 的唯一入口 |
| **room_archive** | archived Room Definition 只读，历史 RoomInstance/artifact 仍可查询 |
| **responses** | instance-bound 响应 MUST 包含 task_id + instance_id + room_definition_id。create-task 响应只含 task_id + matched_room_definition_id + status (尚无 instance) |

## 并发规则

| 规则 | 描述 |
|------|------|
| **seat_exclusivity** | 一个 Seat 同时至多一个 Agent。第二个 Agent → 409 Conflict |
| **seat_lease** | Seat 有 TTL。Agent 必须定期 heartbeat。超时 → heartbeat_lost (宽限期) → released |
| **seat_per_instance** | RoomInstance 按 seat_policy 分配 Seat (v1 默认单 Seat) |
| **artifact_submit** | 幂等：submit_request_id 去重。artifact_revision 服务端递增，content 不可变 |
| **finish_node** | 幂等：finish_request_id 去重。第二次调用返回缓存结果，不重复执行 |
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
| **reviewer** | 审核人 | Review API（需在 Review ACL 中有 active 记录）|
| **viewer** | 只读 | Pixel API + / + /agent-kit |

### 认证序列

```
agent:  request-plugin(credentials) → enter-room(path selection → RoomInstance created) → {contract → submit → finish}* → 等 review
        blocked 恢复: resume-instance → {contract → submit → finish}* → 等 review
admin:  API Key / JWT
viewer: 无认证（公开只读）
```

## 幂等性规则

| 端点 | 幂等 Key |
|------|----------|
| create-task | 调用方提供 idempotency_key (required)。无服务端自动生成 |
| enter-room | enter_room_request_id (调用方提供, required) + UNIQUE(task_id, revision) 兜底 |
| submit-artifact | submit_request_id (调用方提供, required) |
| finish-node | finish_request_id (调用方提供, required) |
| resume-instance | resume_request_id (调用方提供, required) |
| review/submit | review_request_id (调用方提供, required) |
| close-task | close_request_id (调用方提供, required) |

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
approved → closed: guard ReviewRecord 存在 (T5b/T8/T9 均已创建)
failed: 真正终态，不转 closed。log_report 在进入 failed 时完成
终态: closed (正常完成) + failed (失败)。两者均无出边
所有进入 approved 的路径 (含自动通过 T5b) 都创建 ReviewRecord
```
