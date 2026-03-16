# 06 存储模型

## 四层目录结构

```
data/
├── global/                              # Layer 0: 全局资产（跨房间复用）
│   ├── skills/{skill_id}/skill.json
│   ├── node_templates/{id}/template.json
│   └── workflows/{id}/workflow.json
│
├── rooms/                               # Layer 1: 房间定义（静态）
│   └── {room_id}/
│       ├── spec.json                    # RoomSpec (write-once)
│       ├── skill_bindings.json
│       ├── node_bindings.json
│       ├── workflow_bindings.json
│       ├── room_manual/
│       ├── materials/
│       └── artifact_schema/
│
├── tasks/                               # Layer 2: 任务执行（运行时）
│   └── {task_id}/
│       ├── task.json                    # TaskIdentity (write-once)
│       ├── state.json                   # TaskLifecycle (mutable)
│       ├── seat.json
│       ├── input/
│       ├── artifacts/{artifact_id}.json
│       ├── output/final_artifact.json
│       ├── logs/events.json
│       └── review.json
│
└── sessions/                            # Layer 3: 共享上下文（可选）
    └── {session_id}/
        ├── session.json
        ├── shared_memory/
        ├── context/
        └── cache/
```

## 原子写入协议

```
写入步骤:
  1. json.dumps(data) → write to path.tmp
  2. if path exists: rename path → path.bak
  3. os.replace(path.tmp, path)           # 原子操作

读取步骤:
  1. try: read path.json
  2. except: fallback to path.json.bak
```

## 崩溃恢复

```
startup → store.heal():
  - 扫描所有 task
  - 如果 state = rule_checking → 退回 blocked
  - 修复后 save()
```

## Store 内存结构

```python
# Layer 0
skills: dict[str, Skill]
node_templates: dict[str, NodeTemplate]
workflows: dict[str, WorkflowDefinition]

# Layer 1
room_specs: dict[str, RoomSpec]
skill_bindings: dict[str, SkillBinding]
node_bindings: dict[str, NodeBinding]
workflow_bindings: dict[str, WorkflowBinding]

# Layer 2
tasks: dict[str, Task]
seats: dict[str, Seat]
artifacts: dict[str, Artifact]
final_artifacts: dict[str, FinalArtifact]
human_reviews: dict[str, HumanReview]
logs: dict[str, list]

# Layer 3
sessions: dict[str, SessionState]

# Auth (内存)
verified_agents: set[tuple[str, str]]    # (agent_id, room_id)
```
