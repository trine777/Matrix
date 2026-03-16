# 边界契约

> 对齐 concept-model.md。技术栈无关，v1 直接继承。

---

## 系统身份

```
Matrix 是: 执行治理运行时（管 HOW，不管 WHAT）
Matrix 不是: 任务执行器 / 内容评判者 / Agent 运行时 / 数据管道
一句话: "Matrix 是房间的规则书，不是房间里干活的人"
```

## 四层契约

### Matrix 层

| 维度 | 内容 |
|------|------|
| **拥有** | 状态机转换（Task/RoomInstance/Seat）、结构验证、流程控制、XingJi 执行、RoomInstance 管理、Artifact 存储、Review 流程 |
| **委托** | 内容生成→Agent+Skill/Cell、内容质量→Reviewer、上下文→allowed_context_tools、脚本→allowed_scripts |
| **禁止** | 修改 Artifact content、向 Agent push 指令、绕过状态机、无契约跨 Room 直接共享运行态数据 (允许通过 Output Contract / Task Handoff 受控传递) |

### Agent 层

| 维度 | 内容 |
|------|------|
| **拥有** | Prompt 构建、LLM 调用、输出解析、格式合规 |
| **委托** | 内容约束→Skill/Cell、流程推进→Matrix、产出存储→Matrix |
| **禁止** | 添加内容约束覆盖 Skill、直接访问 Room/Seat/RoomInstance、跳过 finish-node、自行判断通过/失败 |
| **契约** | Agent = 透明管道。适配 XingJi 提供的执行上下文，但不拥有 XingJi 主权。质量 = 模型能力 × Skill 约束 × 协议层质量 |

### Skill/Cell 层

| 维度 | 内容 |
|------|------|
| **拥有** | 领域知识、内容约束（字数/结构/风格）、认知骨架、执行模板、完成标准 |
| **层级** | Skill = 原子执行单元；Cell = 最小可运行编组（多 Skill 围绕一个短程目标） |
| **委托** | 执行→Agent、验证→Matrix、存储→Matrix |
| **禁止** | 引用运行时状态、指定 Agent 实现、修改流程控制 |
| **契约** | Skill/Cell 拥有内容的一切，但不拥有执行 |

### External 层 (Blocking)

| 角色 | 协议 | 保证 |
|------|------|------|
| Human Reviewer | Review API (status/submit/close/abandon) | 只在 Task pending_review 或 approved 态可操作，影响 Task 状态，不是 fire-and-forget |

### External 层 (Non-blocking)

| 角色 | 协议 | 保证 |
|------|------|------|
| Memory System | hook 触发 (task closed) | 失败不影响任务状态 (fire-and-forget) |
| Context Tools | v1: Agent 直接调用 (allowlist 通过 TaskContract 传递) | Matrix 不代理，仅提供 allowlist |
| Scripts | v1: Agent 直接调用 (allowlist 通过 TaskContract 传递) | Matrix 不代理，仅提供 allowlist |
| Workshop | 异步离线 | 吸收反馈、演化能力、promote 需审批(v1) |

---

## API 层契约

### Admin

- register 版本化不可变（新版本 = 新记录，不覆盖旧版本；supersedes_id 链接前代）
- create 有引用完整性检查
- workflow 有结构校验（positions 连续、恰好 1 个 is_final 在末位）
- 调用顺序: skill → cell → node_template → workflow → room

### Plugin

- 正常执行: request-plugin → enter-room → {get-contract → submit-artifact → finish-node}* → 等 review
- blocked 恢复: resume-instance → {get-contract → submit-artifact → finish-node}* → 等 review
- submit-artifact 的 node_id 必须等于 room_instance.current_node
- finish-node 确定性分支
- 前置: request-plugin 做身份验证, enter-room 需 verified agent
- entry_xingji 在 enter-room 时执行路径选择

### Review

- review-submit 只在 Task pending_review 态接受
- reject 后 Task 回到 accepted，Agent 重新 enter-room 创建新 RoomInstance (revision++)
- 第 max_revision_rounds 次后 reject 变 force_select
- approved → close 仅需 ReviewRecord 存在 (T5b/T8/T9 均已创建)。score 是 ReviewRecord 可选字段，不是 close 门控

---

## 不变量（跨版本恒成立）

### 结构不变量

| 不变量 | 规则 |
|--------|------|
| 转换表冻结 | 状态机转换表是代码常量，运行时不可修改 |
| 终态不可逆 | closed 和 failed 均为真正终态，无出边。failed 不再转 closed |
| 单 final | 每个 Workflow 恰好 1 个 is_final=true step，且在末位 |
| Node 绑 Cell | Node 必须绑定 Cell (main_cell_id)，不直接绑定 Skill |
| Cell 轻编排 | Cell 内部不允许嵌套 Workflow、不允许无界循环、不允许任意 DAG |
| Petal 不入链 | Petal 不进入 runtime 调度链 (Workflow→Node→Cell→Skill) |
| 单 Skill Cell | 即使只需一个 Skill 的 Node，也包装成单 Skill Cell |

### 终止不变量

| 不变量 | 规则 |
|--------|------|
| retry 有界 | retry_count ≤ max_retries，单节点执行次数有上限 |
| revision 有界 | Task revision (RoomInstance 轮次) ≤ max_revision_rounds; 节点 retry_count ≤ max_retries |
| 强制关闭 | version 耗尽 → force_select；retry 耗尽 → fail_exhausted |

### 信息不变量

| 不变量 | 规则 |
|--------|------|
| 熵降 | output_state ≥ input_state（信息态只升不降）|
| 螺旋收敛 | output_entropy < input_entropy |
| 自指 | room_0.produces = room_definition |

### XingJi 不变量

| 不变量 | 规则 |
|--------|------|
| 正交 | 状态机 = WHEN，XingJi = HOW，二者正交不重叠 |
| 事件驱动 | XingJi 产出 execution events，状态机消费 events 决定转换 |
| 不改状态 | XingJi 不直接修改状态机状态 |
| 不造路径 | entry_xingji 不能发明 Room Definition 中未定义的路径 |

### 访问不变量

| 不变量 | 规则 |
|--------|------|
| Plugin 桥接 | Agent 永不直接访问 Room/Seat/RoomInstance |
| 级联释放 | Task 不直接操作 Seat。abandon 通过 RoomInstance 级联释放 |
| Review 门 | pending_review 仅当 is_final=true |
| Task 冻结 | Task 冻结 task_type (W1)。matched_room_definition_id 在 room-match 时 set-once，终身不变 |
| Path 冻结 | workflow_path 冻结在 RoomInstance（enter-room 时选定），不在 Task |
| 座位排他 | 一个 Seat 同时至多一个 active Agent |
| 制品单调 | artifact_revision 只增不减 |
| 演化隔离 | Room Definition 版本化不可变，演化产出新版本 (supersedes_id 链接)，不影响已有 RoomInstance |
| 握手前置 | enter-room 必须在 request-plugin 之后 |
| 内容分层 | 列表返回摘要，全文走 artifact/{id} |
| 定义只读 | RoomInstance 运行时不可修改 Room Definition |

---

## 进化契约

### 冻结（不可改/删）

- 状态机转换表（可新增，不可修改/删除）
- API 路径
- 核心实体命名和字段（可加字段，不可改/删）
- 运行时主链: Workflow → Node → Cell → Skill（层级不可变）

### 可扩展

- WorkflowStep → 条件分支
- Seat → 多 Seat per RoomInstance
- XingJi → 新增类型（v1 预留接口的 mode_switch, batch, feedback）
- Petal → 可能未来进入 runtime 调度链
- Cell 编排原语 → 可新增（但不允许任意 DAG）

### 迁移规则

- 新版本 MUST 能加载旧版本数据无报错
- 新增字段用 default 值，旧字段 soft deprecation
