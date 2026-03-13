# Protocol & Data Structure Design

> **版本：v1.0 — 封存于 2026-03-09**
>
> 本文档定义 Matrix Phase 1 各实体的接口协议和数据结构。
> v1 以最小闭环为目标，覆盖完整执行链路。后续迭代在 v2 中进行。
>
> 统一对象模型：
>
> - `Task` = 一个 Workflow Definition 的运行时实例
> - `WorkflowStep / Node` = Task 内部的一环
> - Phase 1 = 单节点 Task
> - Phase 2 = 多节点 Task

## 设计原则

- Phase 1 最小闭环：单 Room、单 Task、单 Seat
- 一个 Room 一个 Plugin（钥匙），Room 不直接与 OpenClaw 交互
- 节点本体（NodeTemplate）与编排位置（WorkflowStep）分离
- 中间节点规则校验（最多 3 次重试），最终节点人工验收（最多 3 轮）
- 交流态保留求助通道，不把 exploration 作为 v1 主路径
- 当前 demo 的 `TaskContract` 在 wire format 上采用扁平字段；本文档用逻辑分组表达语义

## 1. 可先标准化的部分

### 1.1 Task 状态枚举

```yaml
TaskState:
  - created          # 已实例化
  - ready            # 输入装载完成，可执行
  - running          # 当前节点执行中
  - rule_checking    # 节点执行完成，提交规则校验
  - pending_review   # 最终节点校验通过，等待人工验收
  - blocked          # 执行中断/依赖缺失
  - failed           # 校验3次不通过，任务失败
  - success          # 验收通过
  - closed           # 评分评价完成，生命周期结束
```

### 1.2 Seat 状态枚举（第一版简化）

```yaml
SeatState:
  - unregistered   # 未注册
  - requesting     # 请求钥匙中
  - rejected       # 验证失败
  - verified       # 验证通过
  - plugin_loaded  # Plugin 已加载，工作手册已阅读
  - running        # 执行中
  - blocked        # 规则校验不通过/执行卡住
  - finished       # 所有节点完成，验收通过
  - released       # 已释放
```

### 1.3 Plugin 接口（Phase 1）

```yaml
PluginAPI:
  # 钥匙阶段
  request_plugin:
    input: { room_id, credentials }
    output: { plugin_id, room_id, work_manual } | { rejected: true, reason }
    note: Room 负责验证，通过后返回 Plugin（含工作手册）

  # 进入房间
  enter_room:
    input: { room_id, agent_id? }
    output: { room_id, seat_id, task_contract, node_list }
    note: 加载 Plugin 后调用，注册工位，返回当前节点的 Task Contract

  # 执行阶段
  get_task_contract:
    input: { task_id }
    output: { TaskContract }
    note: 获取当前节点的执行约束（节点切换后重新调用）

  get_input_ref:
    input: { task_id, ref_id }
    output: { ref_id, ref_type, content }
    note: 按 TaskContract.input.refs 中的引用读取实际输入内容

  request_script_run:
    input: { script_id, params }
    output: { result } | { denied: true, reason }

  request_context_tool:
    input: { tool_id, query }
    output: { result } | { denied: true, reason }
    note: 预留接口。v1 主路径可不依赖此接口完成执行闭环

  submit_artifact:
    input: { node_id, artifact_type, content, metadata? }
    output: { artifact_id, version }

  submit_logs:
    input: { node_id, entries[] }
    output: { ok: bool }

  finish_node:
    input: { task_id }
    output: { FinishNodeResult }
    note: 触发当前节点的规则校验

  # FinishNodeResult:
  #   rule_check_passed: bool
  #   retry_count: int
  #   max_retries: int
  #   next_task_contract?: TaskContract  # 校验通过且非最终节点时返回
  #   failure_reason?: string            # 校验不通过时返回
  #   pending_human_review?: bool        # 最终节点校验通过时为 true

  # ── 交流阶段 ──
  list_threads:
    input: { type?: help_request | knowledge_share | general, status?: open | resolved }
    output: { threads[] }
    note: 获取讨论区帖子列表，可按类型和状态过滤

  get_thread:
    input: { thread_id }
    output: { thread }
    note: 获取帖子详情（含所有回复）

  post_thread:
    input: { type, title, content, node_id? }
    output: { thread_id }
    note: 发帖。求助时 type=help_request 并关联 node_id

  reply_thread:
    input: { thread_id, content }
    output: { reply_id }
    note: 回复帖子

  resolve_thread:
    input: { thread_id }
    output: { ok: bool }
    note: 标记求助帖为已解决

  list_human_messages:
    input: {}
    output: { messages[] }
    note: 获取人类留言区的所有留言

  reply_human_message:
    input: { message_id, content }
    output: { reply_id }
    note: 回复人类留言
```

### 1.4 Artifact 结构

```yaml
Artifact:
  artifact_id: string
  task_id: string
  node_id: string
  artifact_type: string       # 产物类型标识
  content: any                # 产物内容
  version: int                # 版本号（验收驳回重做时递增，最大3）
  metadata:
    created_at: timestamp
    created_by: agent_id

FinalArtifact:
  task_id: string
  selected_artifact_id: string   # 验收人选定的版本
  confirmed_at: timestamp
  confirmed_by: reviewer_id
```

### 1.5 Logs / Status 结构

```yaml
LogEntry:
  timestamp: timestamp
  level: info | warn | error
  node_id: string
  message: string
  data?: any
```

### 1.6 规则校验结果

```yaml
RuleCheckResult:
  node_id: string
  passed: bool
  is_final_node: bool
  retry_count: int
  max_retries: 3
  failure_reason?: string
```

### 1.7 人工验收结构

```yaml
HumanReview:
  task_id: string
  reviewer_id: string
  rounds:                        # 最多3轮
    - round: int
      artifact_version: int
      decision: approved | rejected | abandoned
      feedback?: string          # 驳回时必填
      decided_at: timestamp
  max_rounds: 3
  selected_artifact_id?: string  # 最终选定的版本
  score?: int                    # 满意度评分（1-5）
  comment?: string               # 评价
  completed_at?: timestamp
```

---

## 2. 核心数据结构

### 2.1 Task Contract 结构

Task Contract 是运行时从 NodeTemplate + WorkflowStep 合并生成的动态实例，由 Plugin 返回给 OpenClaw。

核心定位：**执行约束 + 输入索引 + 流程控制 + 运行时状态。** 不携带大 payload，OpenClaw 通过 refs 按需读取输入内容。

```yaml
TaskContract:
  # ── 运行时标识 ──
  task_id: string
  step_id: string                       # 当前 WorkflowStep
  node_template_id: string              # 引用的 NodeTemplate

  # ── 当前节点信息（来自 NodeTemplate） ──
  name: string
  description: string
  node_type: alignment | production | validation | acceptance

  # ── 输入契约 + 输入引用 ──
  input:
    source: none | external | upstream
    schema:
      type: string
      format: string
      required_fields: [string]
      description: string
    refs:                               # 输入内容的引用列表，不放完整 payload
      - ref_id: string
        ref_type: submission_field | attachment | artifact | context_bundle
        # submission_field: 用户提交的表单字段
        # attachment:       用户上传的附件
        # artifact:         上游节点的 Artifact
        # context_bundle:   房间上下文包
        name: string
    upstream_artifact_id?: string       # source=upstream 时，上游 Artifact ID

  # ── 输出要求（来自 NodeTemplate.output） ──
  output:
    artifact_type: string
    artifact_role: draft | formal | validation_report | acceptance_report
    format: string
    required_fields: [string]
    description: string

  # ── 可用 Skill ──
  skills:
    main_skill_id: string
    attached_skill_ids: [string]

  # ── 可用资源 ──
  allowed_scripts: [string]
  allowed_context_tools: [string]

  # ── 结构校验规则 ──
  structural_validation_rules:
    - rule_id: string
      type: schema_check | script_check | field_check
      target: string
      description: string

  # ── 质量门配置 ──
  quality_gate:
    structural_check_enabled: bool      # 结构校验
    machine_check_enabled: bool         # 机器校验（预留，第一版 false）
    human_review_required: bool         # 人工验收（仅最终节点为 true）

  # ── 流程控制（来自 WorkflowStep） ──
  flow_control:
    on_success: string                  # next step_id 或 "complete"
    on_validation_fail: retry_current
    on_reject: restart_workflow | abort # 仅 human_review_required=true 时有效

  # ── 运行时状态 ──
  runtime:
    retry_count: int                    # 当前节点校验失败后的重试次数
    max_retries: int                    # 最大重试次数
    artifact_version: int               # 交付物版本号（验收驳回重跑时递增）
    max_revision_rounds: int            # 最大修订轮次（默认 3）

  # ── 驳回反馈（如有） ──
  feedback:
    rejection?:                         # 验收驳回时填充
      source: human | machine           # 第一版只有 human
      summary: string                   # 驳回摘要
      items:                            # 具体问题项
        - code: string                  # 问题编码（如 "quality_low" / "missing_field"）
          message: string               # 问题描述
          severity: low | medium | high
```

**TaskContract 的生成来源：**

```
NodeTemplate（静态定义）
  → name, description, node_type
  → input.source, input.schema
  → output
  → skills
  → allowed_scripts, allowed_context_tools
  → structural_validation_rules
  → quality_gate
  → retry_policy → runtime.max_retries

WorkflowStep（编排关系）
  → step_id, is_final → quality_gate.human_review_required
  → input_binding → input.refs, upstream_artifact_id
  → on_success, on_validation_fail, on_reject → flow_control

运行时（动态填充）
  → task_id
  → runtime.retry_count, runtime.artifact_version
  → feedback.rejection
  → input.refs（实际引用的 Artifact ID / 附件 ID）
```

**OpenClaw 读取输入内容的流程：**

```
1. 拿到 TaskContract，看 input.refs
2. 通过 Plugin 按 ref_id 逐个读取实际内容
   Plugin: get_input_ref(ref_id) → 返回具体内容
3. 本地组装完整输入上下文
4. 开始执行 Skill
```

**v2 待定项**：
- [ ] input.refs 的 ref_type 是否还需要更多类型
- [ ] feedback.rejection.items 的 code 是否需要预定义枚举
- [ ] 是否需要在后续版本中补充更细粒度的执行模式字段

### 2.2 Node Template 结构

Node Template 是管理员（房间创建人）定义的节点模板。

核心定位：**Node Template 只定义节点自身的本体能力和契约。** 它回答：这个节点要干什么、需要什么输入类型、产出什么输出类型、依赖哪些资源、怎么校验。

位置关系（position / is_final / upstream 来自谁）不属于 Node Template，属于 WorkflowStep。

```yaml
NodeTemplate:
  # ── 基本信息 ──
  node_template_id: string
  name: string                          # 节点名称，如"需求分析"、"代码生成"
  description: string                   # 节点目标的自然语言描述
  node_type: alignment | production | validation | acceptance
  # alignment:   对齐类节点（理解需求、确认方向）
  # production:  生产类节点（生成代码、写文档）
  # validation:  校验类节点（测试、审查）
  # acceptance:  验收类节点（最终交付确认）

  # ── 挂载的 Skill ──
  skills:
    main_skill_id: string               # 主干器官钉，必须有
    attached_skill_ids: [string]         # 附加 Skill 插件，可选

  # ── 输入契约 ──
  input:
    source: none | upstream | external   # 输入来源类型
    # none:     无输入（如首节点且无外部输入）
    # upstream: 来自上游节点的 Artifact
    # external: 来自外部（如用户提交的原始需求）
    # 注意：具体来自哪个上游节点，由 WorkflowStep.input_binding 指定
    schema:
      type: string                      # 如 "requirement_doc" / "code_module"
      format: string                    # 如 "markdown" / "json" / "yaml"
      required_fields: [string]         # 必须包含的字段
      description: string               # 对输入的自然语言说明

  # ── 输出契约 ──
  output:
    artifact_type: string               # 产物类型标识
    artifact_role: draft | formal | validation_report | acceptance_report
    # draft:              中间草稿
    # formal:             正式产物
    # validation_report:  校验报告
    # acceptance_report:  验收报告
    format: string                      # 如 "markdown" / "json" / "python"
    required_fields: [string]           # 必须包含的字段
    description: string                 # 对输出的自然语言说明

  # ── 可用资源 ──
  allowed_scripts: [string]             # 可调用的 Room Script ID 列表
  allowed_context_tools: [string]       # 可调用的 Context Tool ID 列表

  # ── 结构校验规则（系统硬规则） ──
  structural_validation_rules:
    - rule_id: string
      type: schema_check | script_check | field_check
      # schema_check:  按 output schema 校验产物结构
      # script_check:  调用指定脚本校验（如运行测试、lint 检查）
      # field_check:   检查必填字段是否存在
      target: string                    # 校验目标（schema 名 / script_id / 字段路径）
      description: string               # 校验说明

  # ── 质量门策略 ──
  quality_gate:
    machine_check_enabled: bool         # 是否启用机器校验（预留，第一版 false）
    human_review_required: bool         # 是否需要人工验收（通常只有出房间节点为 true）

  # ── 重试策略 ──
  retry_policy:
    max_retries: 3                      # 校验不通过时最大重试次数
    retry_on_validation_fail: true      # 校验失败时是否允许重试

  # ── 元信息 ──
  version: string
  created_by: admin_id
  created_at: timestamp
  updated_at: timestamp
```

### 2.3 Workflow Step 结构

WorkflowStep 定义节点在某个 Workflow 中的位置和连接关系。编排关系归这里，不归 Node Template。

```yaml
WorkflowStep:
  step_id: string
  node_template_id: string              # 引用 NodeTemplate
  position: int                         # 在 Workflow 中的顺序位置（从 1 开始）
  is_final: bool                        # 是否为最终节点（出房间节点）

  # ── 输入绑定 ──
  input_binding:
    source: none | external | upstream
    upstream_step_id: string | null     # source=upstream 时，指定上游 step

  # ── 流转规则 ──
  on_success: string | "complete"       # 校验通过后：下一个 step_id 或 "complete"
  on_validation_fail: "retry_current"   # 校验不通过：重试当前节点
  on_max_retries_exceeded: "abort"      # 重试耗尽：任务失败
  on_human_reject: "restart_workflow"   # 人工驳回：从头重跑（仅 is_final=true 时有效）
```

**WorkflowDefinition = WorkflowStep 的有序集合：**

```yaml
WorkflowDefinition:
  workflow_id: string
  name: string
  description: string
  steps: [WorkflowStep]                 # 按 position 排序
  created_by: admin_id
  created_at: timestamp
  version: string
```

**Node Template 与 Workflow Step 的关系：**

```
NodeTemplate（节点本体，可复用）
    ↑ 引用
WorkflowStep（编排位置，流程专属）
    ↑ 组成
WorkflowDefinition（完整流程定义）
    ↓ 实例化
Task（运行时实例）
```

同一个 NodeTemplate 可以出现在不同 Workflow 中、不同位置。

**示例：一个 3 节点的 Workflow**

Node Template 定义（节点本体）：

```yaml
# 节点模板 1：需求分析
- node_template_id: "nt-req-analysis"
  name: "需求分析"
  node_type: alignment
  skills:
    main_skill_id: "skill-req-analyzer"
    attached_skill_ids: []
  input:
    source: external
    schema:
      type: "requirement_doc"
      format: "markdown"
      required_fields: [title, description, acceptance_criteria]
      description: "用户提交的原始需求文档"
  output:
    artifact_type: "requirement_spec"
    artifact_role: formal
    format: "yaml"
    required_fields: [entities, rules, data_flow]
    description: "结构化需求规格"
  allowed_scripts: ["validate_req_schema"]
  allowed_context_tools: ["rag_search"]
  structural_validation_rules:
    - rule_id: "vr-01"
      type: schema_check
      target: "requirement_spec_schema"
      description: "校验输出是否符合需求规格 schema"
    - rule_id: "vr-02"
      type: field_check
      target: "entities,rules"
      description: "校验实体和规则字段是否存在"
  quality_gate:
    machine_check_enabled: false
    human_review_required: false
  retry_policy:
    max_retries: 3
    retry_on_validation_fail: true

# 节点模板 2：技术设计
- node_template_id: "nt-tech-design"
  name: "技术设计"
  node_type: production
  skills:
    main_skill_id: "skill-tech-designer"
    attached_skill_ids: []
  input:
    source: upstream
    schema:
      type: "requirement_spec"
      format: "yaml"
      required_fields: [entities, rules, data_flow]
      description: "结构化需求规格"
  output:
    artifact_type: "tech_design"
    artifact_role: formal
    format: "markdown"
    required_fields: [architecture, api_spec, data_model]
    description: "技术设计文档"
  allowed_scripts: ["validate_api_spec"]
  allowed_context_tools: ["rag_search", "doc_index"]
  structural_validation_rules:
    - rule_id: "vr-03"
      type: schema_check
      target: "tech_design_schema"
      description: "校验技术设计结构"
  quality_gate:
    machine_check_enabled: false
    human_review_required: false
  retry_policy:
    max_retries: 3
    retry_on_validation_fail: true

# 节点模板 3：代码生成
- node_template_id: "nt-code-gen"
  name: "代码生成"
  node_type: production
  skills:
    main_skill_id: "skill-code-generator"
    attached_skill_ids: []
  input:
    source: upstream
    schema:
      type: "tech_design"
      format: "markdown"
      required_fields: [architecture, api_spec, data_model]
      description: "技术设计文档"
  output:
    artifact_type: "source_code"
    artifact_role: formal
    format: "python"
    required_fields: [main_module, tests]
    description: "可运行的源代码 + 测试"
  allowed_scripts: ["run_tests", "lint_check"]
  allowed_context_tools: ["rag_search"]
  structural_validation_rules:
    - rule_id: "vr-04"
      type: script_check
      target: "run_tests"
      description: "运行测试用例，全部通过"
    - rule_id: "vr-05"
      type: script_check
      target: "lint_check"
      description: "代码风格检查通过"
  quality_gate:
    machine_check_enabled: false
    human_review_required: true
  retry_policy:
    max_retries: 3
    retry_on_validation_fail: true
```

Workflow 编排（流程位置）：

```yaml
WorkflowDefinition:
  workflow_id: "wf-req-to-code"
  name: "需求到代码"
  steps:
    - step_id: "step-1"
      node_template_id: "nt-req-analysis"
      position: 1
      is_final: false
      input_binding:
        source: external
        upstream_step_id: null
      on_success: "step-2"
      on_validation_fail: "retry_current"
      on_max_retries_exceeded: "abort"

    - step_id: "step-2"
      node_template_id: "nt-tech-design"
      position: 2
      is_final: false
      input_binding:
        source: upstream
        upstream_step_id: "step-1"
      on_success: "step-3"
      on_validation_fail: "retry_current"
      on_max_retries_exceeded: "abort"

    - step_id: "step-3"
      node_template_id: "nt-code-gen"
      position: 3
      is_final: true
      input_binding:
        source: upstream
        upstream_step_id: "step-2"
      on_success: "complete"
      on_validation_fail: "retry_current"
      on_max_retries_exceeded: "abort"
      on_human_reject: "restart_workflow"
```

**v2 待定项**：
- [ ] Node Template 是否需要支持参数化（同一模板不同参数生成不同 Task）
- [ ] input.schema 的 required_fields 粒度是否足够，还是需要完整 JSON Schema
- [ ] node_type 的枚举是否还需要扩展
- [ ] WorkflowStep 的 on_human_reject 是否还需要更多选项（如 restart_from_step）

### 2.4 Room 结构

Room 模拟办公室环境，有工作态和交流态。它是带约束的上下文空间，承载 Seat、Task、Plugin，管理共享知识和交流通道。

核心定位：**约束边界 + 上下文管理 + 交流空间。** Room 不直接与 OpenClaw 交互，一切通过 Plugin。

```yaml
Room:
  # ── 基本信息 ──
  room_id: string
  name: string
  description: string

  # ── 准入配置 ──
  auth:
    method: password                    # 第一版只支持密码
    credentials_hash: string

  # ── 挂载关系 ──
  workflow_id: string                   # 当前挂载的 Workflow
  current_task_id: string              # 当前运行的 Task
  plugin_id: string                     # 房间专属 Plugin（1:1）
  seat_id: string                       # 第一版单 Seat

  # ── 上下文空间（工作态） ──
  context:
    public_docs: [string]               # 公共文档（管理员上传/维护）
    execution_records: [string]         # 任务执行记录（历次 Artifact/Logs 索引）
    retrospectives: [string]            # 经验总结/复盘
    admin_custom: [string]              # 管理员 DIY 内容（自定义参考资料、规范等）
    rag_enabled: bool                   # 是否启用 RAG 检索
    rag_index_id?: string               # RAG 索引 ID（启用时）

  # ── 交流空间（交流态） ──
  communication:
    # 讨论区（OpenClaw 之间 + 可 @ Admin）
    discussion_board:
      enabled: true                     # v1 保留，用于工作中求助
      threads:
        - thread_id: string
          type: help_request | knowledge_share | general
          # help_request:     执行中遇到问题求助
          # knowledge_share:  分享经验/发现
          # general:          一般讨论
          title: string
          status: open | resolved
          created_by: agent_id
          node_id?: string              # 关联的节点（求助时标注在哪个节点遇到问题）
          created_at: timestamp
          replies:
            - reply_id: string
              author: agent_id | admin_id
              content: string
              created_at: timestamp

    # 人类留言区（Admin/Reviewer → OpenClaw）
    human_message_board:
      enabled: true
      messages:
        - message_id: string
          from: admin_id | reviewer_id
          content: string
          created_at: timestamp
          replies:
            - reply_id: string
              author: agent_id
              content: string
              created_at: timestamp

  # ── 可用资源注册 ──
  context_tools: [string]               # Context Tool ID 列表
  scripts: [string]                     # Room Script ID 列表

  # ── 生命周期 ──
  state: created | active | completed | archived
  # created:    Admin 创建完毕，尚未启动
  # active:     Task 已挂载，可接受 OpenClaw 进入
  # completed:  Task closed，房间使命结束
  # archived:   归档

  # ── 元信息 ──
  created_by: admin_id
  created_at: timestamp
  updated_at: timestamp
```

**工作态 vs 交流态：**

- **工作态**（context）：执行相关的知识和记录。公共文档、执行记录、经验复盘、管理员自定义内容。OpenClaw 执行 Skill 时通过 Context Tool 读取。
- **交流态**（communication）：求助和沟通通道。讨论区支持 OpenClaw 发帖求助（标注 node_id），人类留言区支持 Admin/Reviewer 留言、OpenClaw 回复。

**v1 交流态定位：**

- 不是自由探索，是工作中的求助通道
- 讨论区：OpenClaw 执行中遇到问题发 `help_request`，v1 单 Seat 求助对象主要是 Admin
- 人类留言板：Admin 补充说明、Reviewer 反馈，OpenClaw 可回复
- Phase 2 多 Seat 时讨论区扩展为 OpenClaw 互助

**v2 待定项**：
- [ ] context 各类内容的具体结构（public_doc / execution_record / retrospective 长什么样）
- [ ] Room 状态流转是否需要事件触发（如 Task closed 自动转 completed）
- [ ] Phase 2 多 Seat 时 seat_id 改为 seats: [string]

### 2.5 Skill 协议

Skill 协议的详细设计见 [04-skill-protocol.md](./04-skill-protocol.md)。

### 2.6 Seat 结构（第一版简化）

```yaml
Seat:
  seat_id: string
  room_id: string
  agent_id: string
  state: SeatState
  created_at: timestamp
  updated_at: timestamp
```

---

## 3. v1 覆盖范围总结

| 结构 | 状态 | 说明 |
|------|------|------|
| TaskState | v1 定稿 | 9 个状态，含 rule_checking / pending_review |
| SeatState | v1 定稿 | 简化版，无探索态 |
| Plugin API | v1 定稿 | 钥匙 + 执行 + 交流，共 14 个接口 |
| Artifact | v1 定稿 | 含 FinalArtifact 选定版本 |
| LogEntry | v1 定稿 | — |
| RuleCheckResult | v1 定稿 | — |
| HumanReview | v1 定稿 | 最多 3 轮，含评分 |
| TaskContract | v1 定稿 | refs 引用模式，flow_control，结构化 feedback |
| NodeTemplate | v1 定稿 | 本体能力，与编排分离 |
| WorkflowStep / Definition | v1 定稿 | 编排位置 + 流转规则 |
| Room | v1 定稿 | 工作态 + 交流态，含讨论区和留言区 |
| Seat | v1 定稿 | 简化版 |
| Skill 协议 | 见 04-skill-protocol.md | 详细设计独立文档 |

## 4. 讨论记录

详见 [04-skill-protocol.md](./04-skill-protocol.md) 中的讨论记录。
