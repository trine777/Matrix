# 004: Revision Round 缺少上一轮产物和审核上下文

Status: `Open`
Date: `2026-03-18`
Severity: `Medium`
Component: `Plugin API / get-contract`

---

## 问题

Task 被 reject 后，Agent 重新 enter-room 创建新 RoomInstance，但新一轮的 TaskContract 不包含上一轮的产物和审核反馈。Agent 只能从零开始重做，无法基于上一轮的文章做针对性修改。

## 当前行为

| 信息 | 新一轮可见？ | 途径 |
|------|------------|------|
| input_payload | ✓ | contract.input.task_input |
| 审核 feedback | ✓ | GET /api/review/status/{task_id}（需主动调用） |
| 上一轮产物 | ✗ | 被旧 instance_id 隔离 |

## 根因

`buildContract`（`internal/service/plugin.go:1389`）的 `upstream_artifacts` 只查当前 instance 的产物：

```go
art, _ := s.store.GetLatestArtifact(ctx, instanceID, st.NodeTemplateID)
```

rejected 后创建的是新 instance，旧 instance 的产物对新 instance 不可见。

## 期望行为

当 `current_revision > 1` 时，TaskContract 应额外包含：

1. `previous_artifacts` — 上一轮最终 instance 各节点的产物
2. `review_feedback` — 上一轮审核的 feedback 文本

Agent 拿到 contract 后无需额外调用即可基于上一轮结果改进。

## 建议方案

在 `buildContract` 中：

1. 查 task 的 `current_revision`
2. 若 > 1，查上一个 `completed` 状态的 RoomInstance
3. 从旧 instance 读取各节点最终产物，注入 `contract.input.previous_artifacts`
4. 查最近一条 review record，注入 `contract.input.review_feedback`

## 影响范围

- `internal/service/plugin.go` — buildContract
- `internal/service/plugin.go` — TaskContract / TaskContractInput 结构体
- 可能需要新增 store 方法：GetPreviousCompletedInstance

## 不在本 issue 范围

- review-status 的 feedback 暴露（已修复，PR #7）
- 多轮产物的 diff 比较
- 自动合并审核意见到 prompt
