# Skill Protocol Design

> 状态：收敛版草案。
>
> 本文档描述 Matrix 中 Skill 的标准化结构，并明确它与 `Task`、`NodeTemplate`、`WorkflowStep` 的关系。
>
> 当前统一约定：
>
> - `Task` = 一个 Workflow Definition 的运行时实例
> - `Node / Step` = Task 内部的一环
> - Skill 绑定在节点上，由 OpenClaw 在本地执行
> - v1 主路径只要求 `Execution Skill`
> - `Exploration Skill` 保留为后续扩展能力，不作为当前主执行链路

## 1. Skill 在 Matrix 里的位置

Skill 不是 workflow，也不是 task。

Skill 的定位是：

- 描述一个节点内部应如何完成工作
- 为 OpenClaw 提供稳定的执行骨架
- 把“业务执行方式”和“流程编排位置”分离

关系如下：

```text
Skill Registry
  ↓
NodeTemplate
  ↓
WorkflowStep
  ↓
Task（运行时实例）
  ↓
OpenClaw 本地执行 Skill
```

边界如下：

- `NodeTemplate` 定义节点本体能力与约束
- `WorkflowStep` 定义节点在 workflow 中的位置
- `Task` 持有当前执行到哪个节点
- `Skill` 只负责“当前节点怎么做”

## 2. 标准化结构

Skill 的统一结构：

```text
Skill = Skeleton Protocol + Expression Plugin + Constraints
```

### 2.1 Skeleton Protocol

Skeleton Protocol 是稳定结构核，描述执行动作链。

```yaml
SkeletonProtocol:
  skill_id: string
  name: string
  skill_type: execution | exploration

  formula: string
  state_chain: [void, raw, struct, eval, form]
  content_flow: [L, K, C, D]
  topology: linear | parallel | loop | compound

  atoms:
    - atom_id: string
      transform: Pv | Tf | St | Ev | Gn
      method: string
      object:
        content: L | C | D | K | M | Y
        structure: a | s | t | g | b
        carrier: m | f | r | p | d
      input_state: void | raw | struct | eval | form
      output_state: void | raw | struct | eval | form
```

约束解释：

- `formula` 是可读表达
- `atoms` 是可执行层真正依赖的结构化定义
- `topology` 描述动作链形态

### 2.2 Expression Plugin

Expression Plugin 是可替换表达层，描述每个原子在具体场景下怎么落地。

```yaml
ExpressionPlugin:
  plugin_id: string
  target_skill_id: string

  scene:
    domain: string
    target_organ: string

  templates:
    - atom_id: string
      type: prompt | code | script | hybrid
      content: string
      parameters:
        - name: string
          type: string
          required: bool

  style:
    tone: string
    format: string
    language: string
```

### 2.3 Constraints

Constraints 定义 Skill 的边界，但它最终仍要服从 Task 当前节点约束。

```yaml
SkillConstraints:
  input:
    required_content_facets: [L, K, C, D]
    schema: {}
    from_upstream: bool

  output:
    expected_content_facets: [L, K, C, D]
    schema: {}
    artifact_type: string

  completion:
    expected_final_state: form | eval | struct
    content_flow_valid: bool
    rules:
      - type: schema_check | script_check | manual_check
        target: string

  allowed_tools: [tool_id, ...]
  allowed_scripts: [script_id, ...]
```

## 3. v1 有效类型

### 3.1 Execution Skill

这是当前 v1 主路径唯一需要跑通的 Skill 类型。

```yaml
ExecutionSkill:
  skill_type: execution

  properties:
    produces_artifact: true
    bound_by_task_contract: true
    can_call_room_scripts: true
    can_read_input_refs: true
```

Execution Skill 的职责：

- 读取当前节点的 Task Contract
- 按输入引用组装上下文
- 在本地执行骨架中的原子链
- 在需要时通过 Plugin 请求 Room Script
- 生成并提交节点 Artifact

### 3.2 Exploration Skill

Exploration Skill 保留，但不属于当前 v1 主链路。

```yaml
ExplorationSkill:
  skill_type: exploration

  properties:
    produces_artifact: false
    no_side_effects: true
    optional_in_v1: true
```

当前约束：

- 可以作为后续扩展能力保留
- 不作为当前主文档和主 API 的必经路径
- 不应反向主导 v1 的 Task / Seat / Plugin 状态机设计

## 4. Skill 与 Task 的关系

Skill 自身不能决定流程位置。

流程位置来自：

- `WorkflowStep.position`
- `WorkflowStep.is_final`
- `Task.current_step_index`

Skill 在运行时只知道：

- 当前处理的是哪个 `step_id`
- 当前节点允许什么输入、输出、脚本和校验
- 当前产物应提交为什么 `artifact_type`

因此统一关系如下：

```text
NodeTemplate
  ├─ 描述当前节点目标
  ├─ 挂 main_skill_id / attached_skill_ids
  ├─ 定义 allowed_scripts / allowed_context_tools
  └─ 定义 structural_validation_rules

WorkflowStep
  ├─ 决定该节点在 workflow 中的位置
  ├─ 决定输入来自 external 还是 upstream
  └─ 决定 on_success / on_human_reject

Task
  ├─ 持有 workflow 运行状态
  ├─ 持有 current_step_index
  └─ 在运行时生成当前节点的 TaskContract

Skill
  └─ 根据当前 TaskContract 执行当前节点
```

## 5. Resource 调用协议

Skill 本地执行时可能需要外部资源，但资源调用必须走 Plugin。

### 5.1 Room Script 调用

这是 v1 主路径中的有效调用方式。

```text
OpenClaw 本地执行 Skill
  → 某个 atom 需要调用脚本
  → OpenClaw 通过 Plugin 发起 request_script_run(script_id, params)
  → Plugin 校验 script_id 是否被当前节点允许
  → 允许：执行并返回结果
  → 拒绝：返回 denied
```

### 5.2 Context Tool 调用

这是保留能力，不是当前主路径强依赖。

```text
OpenClaw 可选地通过 Plugin 发起 request_context_tool(tool_id, query)
  → Plugin 校验是否允许
  → 允许：返回 context result
  → 拒绝：返回 denied
```

### 5.3 Resource Binding

```yaml
AtomResourceBinding:
  atom_id: string
  resource_type: context_tool | room_script
  resource_id: string
```

解释：

- 原子本身不直接持有系统权限
- 资源绑定由表达层配置
- 最终是否允许仍由 Plugin 按 Task 当前节点约束校验

## 6. 约束传递

统一约束传递链路：

```text
NodeTemplate
  → main_skill_id / attached_skill_ids
  → allowed_scripts
  → allowed_context_tools
  → structural_validation_rules
      ↓
TaskContract
  → 当前节点输入 / 输出
  → 当前节点 allowed_scripts / allowed_context_tools
  → 当前节点 validation rules
      ↓
Plugin
  → 运行时校验 OpenClaw 请求是否合法
      ↓
Skill
  → 在本地执行时只能使用当前节点允许的资源
```

关键规则：

- Skill 自己不能越权
- Plugin 负责最终校验
- TaskContract 是运行时唯一有效边界

## 7. 示例

### 示例：需求分析 Skill

```yaml
skeleton:
  skill_id: "skill-req-analyzer"
  name: "Requirement Analyzer"
  skill_type: execution
  formula: "Pv(read) → St(parse) → St(extract) → Ev(validate) → Tf(format) → Pv(output)"
  state_chain: [void, raw, struct, eval, form]
  content_flow: [L, L, K, K, K, K]
  topology: linear
  atoms:
    - atom_id: a1
      transform: Pv
      method: read
      object: { content: L, structure: t, carrier: f }
      input_state: void
      output_state: raw
    - atom_id: a2
      transform: St
      method: parse
      object: { content: L, structure: t, carrier: m }
      input_state: raw
      output_state: struct
    - atom_id: a3
      transform: St
      method: extract
      object: { content: K, structure: s, carrier: m }
      input_state: struct
      output_state: struct
    - atom_id: a4
      transform: Ev
      method: validate
      object: { content: K, structure: t, carrier: m }
      input_state: struct
      output_state: eval
    - atom_id: a5
      transform: Tf
      method: format
      object: { content: K, structure: t, carrier: f }
      input_state: eval
      output_state: form
    - atom_id: a6
      transform: Pv
      method: output
      object: { content: K, structure: t, carrier: r }
      input_state: form
      output_state: form

expression:
  plugin_id: "expr-req-analyzer-v1"
  target_skill_id: "skill-req-analyzer"
  scene:
    domain: "Software Engineering"
    target_organ: "Language Hub"
  templates:
    - atom_id: a1
      type: prompt
      content: "Read the requirement document completely."
    - atom_id: a2
      type: prompt
      content: "Parse the requirement into structured sections."
    - atom_id: a3
      type: prompt
      content: "Extract entities, rules, and data flow."
    - atom_id: a4
      type: script
      content: "validate_req_schema"
    - atom_id: a5
      type: prompt
      content: "Format the result as a requirement specification."
    - atom_id: a6
      type: code
      content: "submit_artifact()"
  style:
    tone: "professional"
    format: "markdown"
    language: "en"

constraints:
  input:
    required_content_facets: [L]
    schema:
      type: object
      required: [requirement]
    from_upstream: false
  output:
    expected_content_facets: [K]
    schema:
      type: object
      required: [entities, rules, data_flow]
    artifact_type: "requirement_spec"
  completion:
    expected_final_state: form
    content_flow_valid: true
    rules:
      - type: field_check
        target: "entities,rules,data_flow"
  allowed_tools: ["rag_search"]
  allowed_scripts: ["validate_req_schema"]
```

## 8. 当前结论

这份协议当前只承担三件事：

- 说明 Skill 在 Matrix 中的正确层级
- 定义 Skill 的稳定结构核
- 明确 v1 主路径以 `Execution Skill` 为主，而不是以 `exploration` 为主

如果后续重新激活 exploration，它应当作为附加能力回到协议里，而不是重新改写 Task / Seat / Plugin 的主模型。
