# 02 实体模型

## 枚举类型

```
TaskState:    created | ready | running | rule_checking | pending_review |
              blocked | failed | success | closed

SeatState:    unregistered | requesting | rejected | verified | plugin_loaded |
              running | blocked | finished | released

NodeType:     alignment | production | validation | acceptance
ArtifactRole: draft | formal | validation_report | acceptance_report
InputSource:  none | upstream | external
WorkflowType: engineering | creative
SkillType:    execution | exploration
Topology:     linear | parallel | loop | compound
BindingRole:  main | validator | attached
SessionScope: room | project

ValidationRuleType: schema_check | script_check | field_check | content_quality
ReviewDecision:     approved | rejected | abandoned
LogLevel:           info | warn | error
```

---

## Layer 0: Global Assets

### Skill

```yaml
skill_id: str                 # "skill-xxx"
name: str
skill_type: SkillType         # execution | exploration
skeleton:
  formula: str                # "a1 → a2 → a3"
  state_chain: [str]
  topology: Topology
  atoms:
    - atom_id: str
      transform: str
      method: str
      object: {}
expression:
  templates:
    - atom_id: str
      type: str               # "prompt"
      content: str            # system prompt
      parameters:
        - user_template: str
          temperature: float
          max_tokens: int
          output_parser: str
          role: str            # producer | validator | formatter
  style: {}
constraints:
  input: {}
  output: {}
  completion: {}
  allowed_tools: [str]
  allowed_scripts: [str]
```

### NodeTemplate

```yaml
node_template_id: str
name: str
description: str
node_type: NodeType
skills:
  main_skill_id: str
  attached_skill_ids: [str]
input:
  source: InputSource
  input_schema: {type: str}
output:
  artifact_type: str
  artifact_role: ArtifactRole
  format: str
  required_fields: [str]
  description: str
allowed_scripts: [str]
allowed_context_tools: [str]
structural_validation_rules:
  - rule_id: str
    type: ValidationRuleType
    target: str               # 逗号分隔字段名
    description: str
quality_gate:
  machine_check_enabled: bool
  human_review_required: bool
retry_policy:
  max_retries: int            # default 3
```

### WorkflowDefinition

```yaml
workflow_id: str
name: str
description: str
workflow_type: WorkflowType
steps:
  - step_id: str              # auto-generated
    node_template_id: str
    position: int             # 1-based
    is_final: bool
    input_binding:
      source: InputSource
      upstream_step_id: str?
    on_success: str
    on_validation_fail: str
    on_max_retries_exceeded: str
    on_human_reject: str?
```

---

## Layer 1: Room

### RoomSpec

```yaml
room_id: str
version: str                  # "v1"
name: str
description: str
auth_method: str              # "password"
credentials_hash: str
archived: bool
created_by: str
created_at: datetime
```

### Bindings

```yaml
skill_bindings:
  bindings: [{skill_id, role}]
  overrides: {}

node_bindings:
  bindings: [{node_template_id, position}]
  overrides: {}

workflow_bindings:
  available: [{workflow_id, is_default}]
  overrides: {}
```

### Room State（派生，不存储）

```
idle     = 无活跃任务
active   = 存在 ready/running/rule_checking/pending_review/success 任务
archived = room.archived = true（不可逆）
```

---

## Layer 2: Task

### TaskIdentity（不可变）

```yaml
task_id: str
room_id: str
workflow_id: str
seat_id: str
assigned_agent_id: str
assigned_reviewer_id: str
session_id: str?
created_at: datetime
```

### TaskLifecycle（可变）

```yaml
state: TaskState
current_step_index: int
retry_count: int
artifact_revision: int
max_revision_rounds: int      # default 3
started_at: datetime?
updated_at: datetime?
completed_at: datetime?
```

### Seat

```yaml
seat_id: str
task_id: str                  # v2.1: per-task, not per-room
agent_id: str?
state: SeatState
created_at: datetime
```

### Artifact

```yaml
artifact_id: str
task_id: str
node_id: str                  # = step_id
artifact_type: str
content: Any
version: int                  # = task.artifact_revision
created_at: datetime
created_by: str
```

### HumanReview

```yaml
task_id: str
reviewer_id: str
rounds:
  - round: int
    artifact_revision: int
    decision: ReviewDecision
    feedback: str?
selected_artifact_id: str?
score: int?                   # 1-5
comment: str?
completed_at: datetime?
```

### FinalArtifact

```yaml
task_id: str
artifact_id: str
content: Any
confirmed_at: datetime
confirmed_by: str
```

---

## Layer 3: Session

```yaml
session_id: str
scope: SessionScope           # room | project
room_id: str?
related_rooms: [str]
task_refs: [str]
created_at: datetime
closed_at: datetime?
```

---

## TaskContract（运行时生成，Agent 可见世界）

```yaml
task_id: str
step_id: str
node_template_id: str
name: str
description: str
node_type: NodeType
input:
  source: InputSource
  input_schema: {}
  refs: [{ref_id, ref_type, name}]
  upstream_artifact_id: str?
output:
  artifact_type: str
  artifact_role: str
  format: str
  required_fields: [str]
  description: str
skills:
  main: Skill?
  attached: [Skill]
allowed_scripts: [str]
allowed_context_tools: [str]
structural_validation_rules: [ValidationRule]
quality_gate:
  structural_check_enabled: bool
  machine_check_enabled: bool
  human_review_required: bool
flow_control:
  on_success: str
  on_validation_fail: str
  on_reject: str
runtime:
  retry_count: int
  max_retries: int
  artifact_revision: int
  max_revision_rounds: int
rejection_feedback: {items: [{round, feedback, reviewer_id}]}?
upstream_context: [{}]        # creative workflow only
```

**生成逻辑:**
```
TaskContract = merge(
  NodeTemplate[step.node_template_id],
  WorkflowStep[task.current_step_index],
  Task.runtime_state,
  upstream_artifacts,
  rejection_feedback,
)
Creative workflow: upstream_context = ALL prior step outputs
```
