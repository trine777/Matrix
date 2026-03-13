# Matrix Structure v1

> 本文件 = 系统的完整结构快照 + 进化记录。
> 版本号随结构变更递增。阅读当前版本即理解完整系统。

---

## 一、系统定位

治理层。不执行任务，只管任务怎么被执行。

```
Human（方向）→ Admin（定义）→ Matrix（治理）→ OpenClaw（执行）
                                  ↑                    ↓
                                  └── Plugin（桥接）←──┘
```

## 二、结构

### 五实体

```
Room        空间。1 Room = 1 Workflow + 1 Plugin + 1 Seat（v1）
Seat        席位。承载一个 agent 在 Room 内的生命周期
Task        任务。沿 Workflow 的 steps 顺序执行，产出 Artifact
Plugin      桥梁。OpenClaw 只通过 Plugin API 与 Room/Seat/Task 交互
Workflow    流程。有序 steps，每个 step 绑定一个 NodeTemplate
```

约束：五实体不增不减。扩展是横向复制（多 Room、多 Seat），不是纵向加层。

### 三机

```
Task  9态 15转   created→ready→running→rule_checking→{mid_pass|final_pass|fail}→...→closed
Seat  9态 10转   unregistered→requesting→verified→plugin_loaded→running→finished→released
Room  4态  3转   created→active→completed→archived
```

转换表格式：`[from, to, trigger, guard?, effect?]`

终止保证：
- Task 到 closed 不可回退
- retry_count ≤ max_retries（单节点最多 4 次执行）
- artifact_version ≤ max_revision_rounds（工作流最多 3 个版本）

### 三层 API

```
Admin   6 端点    register_skill, create_node_template, create_workflow, create_room, create_task, setup_demo
Plugin  15 端点   request_plugin, enter_room, task_contract, input_ref, script_run, submit_artifact, submit_logs, finish_node, threads(5), human_messages(2)
Review  3 端点    status, submit, score
```

### 信息流

```
Admin 注册 Skill → 创建 NodeTemplate(skill_ids) → 创建 Workflow(steps[template_id]) → 创建 Room(workflow_id) → 创建 Task

OpenClaw → request_plugin(credentials) → enter_room → 循环 { get_contract → submit_artifact → finish_node } → pending_review

Reviewer → get_status → submit_review(approved|rejected|abandoned) → submit_score → task closed
```

### 存储

11 个集合，全部 dict：skills, node_templates, workflows, rooms, seats, tasks, plugins, artifacts, final_artifacts, human_reviews, logs

threads 不是独立集合，嵌套在 Room.communication 内。

### 关键机制

**TaskContract**：运行时生成，不持久化。= merge(NodeTemplate + WorkflowStep + Task 运行态)。是 OpenClaw 在每个节点看到的"合同"——输入来源、输出要求、验证规则、重试预算。

**finish_node 四路分支**：
```
structural_validation 通过?
  ├─ 是 + 非终节点 → mid_pass:    advance step, retry=0
  ├─ 是 + 终节点   → final_pass:  → pending_review
  ├─ 否 + 可重试   → fail_retry:  retry_count++, 留在当前节点
  └─ 否 + 已耗尽   → fail_exhausted: → failed
```

**reject 重启**：reviewer reject → artifact_version++, step_index=0, retry_count=0, 整个 workflow 从头来。version ≥ max 时 reviewer 必须 force_select，不能再拒。

## 三、约束

```
access:     OpenClaw 永不直接访问 Room/Seat/Task，全部经 Plugin
binding:    Plugin:Room = 1:1
state:      pending_review 仅当 is_final=true
retry:      starts 0, max=3 → 4 total attempts, resets on advance/restart
version:    starts 1, max=3 → 3 complete runs, force_select after
flow:       严格顺序, step_index +1, reject 回 0, is_final 在最后
structural: workflow 恰好 1 个 is_final 在末位, positions 1..n 连续
spiral:     output_state ≥ input_state, output_entropy < input_entropy
```

## 四、文件

```
Matrix/
  ROOM.md                          Room 0 宣言
  docs/
    matrix-spec.yaml               规格（entities, machines, api, constraints）
    STRUCTURE.md                   本文件
  src/                             System A
    models.py                      13 枚举 + 39 模型
    engine.py                      StateMachine + 转换表 + TaskContract 生成 + 结构验证
    store.py                       内存存储
    app.py                         FastAPI 入口
    sdk.py                         SDK 客户端
    api/admin.py                   6 端点
    api/plugin.py                  15 端点
    api/review.py                  3 端点
  generated/                       System B（子 agent 从制品独立生成，未读 src/）
    （同构目录）
  workspace/00-meta/
    room-meta.yaml                 Room 元结构
  archive/docs/                    11 份原始文档
```

## 五、已验证

| 验证内容 | 方式 | 结果 |
|---|---|---|
| 完整生命周期 | setup→plugin→enter→3 nodes→review→score→close | 12 步全通过 |
| 状态机逻辑 | 枚举值 + 转换表逐条比对 | 13 枚举 + 28 转换完全一致 |
| reject-restart | v1 制品被拒 → version 2 重新提交 → 通过 | 治理机制正常 |
| 制品→代码 | 独立 agent 从制品生成第二套系统 | 功能验收一致 |
| 精确度边界 | 精确定义→一致；文字描述→合理发散 | 制品精确度决定生成收敛度 |

## 六、进化规则

每次结构变更更新本文件版本号，检查五条不变量：

```
1. 螺旋降熵     每圈产出比输入更结构化
2. 五实体守恒    Room+Seat+Task+Plugin+Workflow 不增不减
3. 终止有界      closed 不可回退, retry 有限, version 有限
4. 转换表冻结    运行时不可修改状态机定义
5. 自指闭合      可描述/验证/修正自己, 不可改治理规则
```

---

## 进化日志

### v1 (current)

**scope**: 1 room, 1 seat, 1 agent, multi-node workflow

**经历**:
```
11 份原始文档 → matrix-spec.yaml → src/ 代码 → 系统自产制品(v1, 13处不一致)
→ reject+restart → v2 制品(42/42通过) → 子agent生成 generated/ → 双系统验收通过
→ Skill 接通：TaskContract 交付完整 Skill 对象（skeleton/expression/constraints），非仅 ID
```

**结构特征**:
- 线性工作流（step_index 只能 +1）
- 单 Seat per Room
- 内存存储（无持久化）
- 状态机守卫存而不评（src/）或存且评（generated/）
- TaskContract.skills 交付完整 Skill 对象（main + attached），OpenClaw 可直接读取执行协议

**已知局限**:
- Workflow 不支持条件分支（on_success 只能指向固定 step_id）
- 单 agent，无协调机制
- Room 间无通信
- setup_demo 硬编码 3 节点流程
- Skill 的 atoms/templates/constraints 由 Admin 定义，setup_demo 仅填充 formula

### v2 (planned)

**scope**: +条件分支, +动态编排

**预期变更**:
```
WorkflowStep.on_success: step_id | "complete"
  → on_success: step_id | "complete" | { condition: expr, branches: [{when, goto}] }
```

**不变量影响**: 五实体不变, 转换表不变, API 路径不变。只扩展 WorkflowStep 的 on_success 字段类型。

### v3 (planned)

**scope**: +multi-agent

**预期变更**:
```
Room.seat_id: string → Room.seat_ids: [string]
新增: 协调机制（锁、同步点）
```

**不变量影响**: Seat 状态机不变, 每个 Seat 独立运转。Room 实体增加一个字段。

### v4 (planned)

**scope**: +cross-room

**预期变更**:
```
新增: InputSource.cross_room（从其他 Room 的 FinalArtifact 读取）
新增: Proposal 机制（Room 间的请求/接受）
```

**不变量影响**: 五实体可能 +1（Proposal）。需要评估是否突破五实体守恒，或将 Proposal 作为特殊 Artifact。
