# 05 关键流程

## 完整生命周期

```
Admin                   Agent                   Reviewer
  │                       │                       │
  ├─create-task──────→ Matrix                     │
  │                       │                       │
  │                 request-plugin ────→ Matrix    │
  │                 enter-room ────────→ Matrix    │
  │                       │                       │
  │                 ┌─ Per Node ──────────────┐    │
  │                 │  heartbeat-seat         │    │
  │                 │  submit-artifact        │    │
  │                 │  finish-node            │    │
  │                 │   ├ mid_pass → next     │    │
  │                 │   ├ fail → retry        │    │
  │                 │   └ final → review      │    │
  │                 └────────────────────────┘    │
  │                       │                       │
  │                  (seat → finished)            │
  │                       │                       │
  │                       │           review/status ←─┤
  │                       │           review/submit ←─┤
  │                       │            ├ approved → success
  │                       │            ├ rejected → running(v++)
  │                       │            └ abandoned → failed
  │                       │           review/score ←──┤
  │                       │            └ success → closed
```

## 审核决策流

```
pending_review
  ├─ approved
  │   ├─ human_review_required=true  → success → score → closed
  │   └─ human_review_required=false → closed (auto)
  │
  ├─ rejected
  │   ├─ revision < max → running (artifact_revision++, step=0, retry=0)
  │   │                   Agent 收到 rejection_feedback，从头重跑
  │   └─ revision ≥ max → 必须提供 selected_artifact_id
  │                       → success/closed (按 human_review_required)
  │
  └─ abandoned → failed → closed
```

## 结构验证

```
finish-node 触发 run_structural_validation():

  field_check:     content 必须包含 target 中列出的所有字段
  schema_check:    content 不能是 None
  content_quality: 所有字段值总长度 ≥ 100 chars
  script_check:    预留（未实现）

结果:
  全部通过 + !is_final → mid_pass（进入下一节点）
  全部通过 + is_final  → final_pass（进入审核）
  任一失败 + retry < max → fail_retry（重试当前节点）
  任一失败 + retry ≥ max → fail_exhausted（任务失败）
```

## TaskContract 生成

```
输入:
  task.workflow_id → WorkflowDefinition
  task.current_step_index → WorkflowStep
  step.node_template_id → NodeTemplate

合并:
  TaskContract = {
    task_id, step_id, node_template_id,
    name, description, node_type,           # from NodeTemplate
    input: {source, refs, upstream_id},     # from InputBinding + Artifact 查找
    output: {type, role, fields},           # from NodeTemplate.output
    skills: {main, attached},               # from Skill registry
    validation_rules,                       # from NodeTemplate
    quality_gate,                           # structural=true, machine, human=is_final
    flow_control,                           # from WorkflowStep
    runtime: {retry, max_retry, revision},  # from Task state
    upstream_context,                       # creative workflow: ALL prior outputs
    rejection_feedback,                     # if rejected before
  }
```

## Workflow Type 对 Context 的影响

```
engineering: 只有直接上游 artifact 可用
creative:    所有前序节点的 artifact 都收集到 upstream_context[]
```

## Room 演化流程

```
前置: room 无 active task

dry_run=true:
  → 返回 changeset 预览（新增/删除的节点、workflow 变化）

dry_run=false:
  → 创建新 Skill/NodeTemplate/Workflow
  → 更新 room bindings
  → 旧 workflow 保留（不影响已有任务）
  → 新任务使用新 workflow
```
