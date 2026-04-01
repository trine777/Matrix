# Discussion Room：讨论车间构界层定义

Version: `v0.9`
Date: `2026-03-31`
Status: `Draft — 构界层（v0.9: Agent 两层分离 + 双轨占用 + Seat 版本治理 + seat_id 不可变）`
Owner: `Matrix post-v1`
Layer: `构界层（定法·世界语法层）`
Related: `PRODUCT.md v0.5（产品层·显义）, APPEARANCE.md v0.5（外观层·立序）`
Relation: `互校互促（非串行依赖）`

---

## 0. 本文档的位置

> **法定其真，义定其名，序定其形；三者互校互促，涌现其场。**

本文档是构界层（定法）。三层关系不是串行交付，而是互相约束、互相促进、互相校正：

- **定法约束显义与立序**：产品语义与界面秩序不能违背已定的世界法则
- **显义校正定法**：如果用户无法理解，说明法则表达需要回校
- **立序校正定法**：如果秩序无法被空间化、首屏化、一眼感知，说明对象结构仍不够成立

构界层定义对象、关系、坐标与生成法则，只回答：

- 讨论车间的世界里有哪些对象？
- 它们之间允许什么关系？
- 它们遵循什么法则？

---

## 1. 起源：Room 的分化

Room 不再是单一形态。从执行车间分化出讨论车间，形成两种房间类型：

| 维度 | 执行车间 | 讨论车间 |
|------|---------|---------|
| 中心对象 | Task | Topic |
| 目标 | 产出交付物 | 形成判断 |
| 推进方式 | 线性 workflow（阶段推进） | 轮次制 deliberation（收敛推进） |
| Seat 含义 | 执行载体（Agent 占座干活） | 制度化席位（程序性权力载体） |
| 产出物 | Artifact + Deliverable | Resolution（结构化结论） |
| 质量标准 | 产出物质量 | 讨论过程与结论质量 |

两类房间可串联：讨论产出判断 → 执行落实；执行遇阻 → 回流讨论。

---

## 2. 对象定义

### 2.1 Topic（议题）

讨论车间的原子输入。对应执行车间的 Task Input。

- **本质**：一个可讨论的问题，不是一个可执行的指令
- **来源**：人工提交 / 执行车间回流（Task blocked → Topic）
- **必要构成**：
  - `title` — 议题标题
  - `question` — 核心问题（必须是问句或可判断的命题）
  - `background` — 背景与上下文
  - `constraints` — 讨论边界（不讨论什么）
  - `expected_output_type` — 期望产出类型（意图轴，描述"想要什么"，不描述"怎么达成"）
    - `decision` — 需要一个明确裁决
    - `recommendation` — 需要一组可选方案或建议
    - `risk_assessment` — 需要风险识别与多视角评估
    - 注意：`consensus / majority / split / escalated` 属于 resolution_type（结果轴），不在此枚举中
- **可选构成**：
  - `evidence_refs` — 已有证据/材料引用
  - `source_task_id` — 来源 Task（若从执行车间回流）
  - `urgency` — 紧急度

**法则**：Topic 在 Session 创建时冻结，讨论过程中不可修改 question 和 constraints。

### 2.2 Session（会议实例）

一次讨论的运行态。对应执行车间的 RoomInstance。

- **本质**：Topic 在讨论车间中的一次实例化
- **与 Topic 的关系**：一个 Topic 可产生多次 Session（如第一次未达共识，可重开）
- **owner**：Session 所有者。谁确认了 Topic，谁就是 owner。Owner 是治理权主体（暂停 Session、追加预算、承接 escalation），不是 Seat，不占席位
- **生命周期**：见 §3 状态机

**法则**：
- Session 创建时冻结 Topic 快照、Seat Plan 快照和 owner。运行期间均不可变更
- Owner 只能是人，不能是 Agent（治理权不可委托给被治理对象）

### 2.3 Seat（席位）

讨论车间的核心治理对象。

- **本质**：制度化席位 / 程序席位（constitutional seat）。权力属于 Seat，不属于 Agent
- **定义层**：Seat 定义在 Room（Seat Plan），实例化在 Session
- **构成**：
  - `seat_id` — 席位标识
  - `role` — 角色名称（主持席 / 领域专家席 / 质疑席 / 观察席 …）
  - `powers` — 程序性权力集合
  - `context_requirements` — 上下文准入要求
  - `cardinality` — 该席位在一次 Session 中可实例化几个（1 / 1..3 / 0..n）

**法则**：
- Agent 绑定 Seat 后继承该 Seat 的全部程序性权力，不多不少
- 绑定在 Session 生命周期内保持稳定；替换须作为正式事件处理，可审计
- 一个 Agent 在同一 Session 中只能绑定一个 Seat
- **多实例 Seat 的表态规则**：一个 Seat 是一个宪制位（constitutional seat），多实例是该宪制位的多个执行/表达通道。Exploring 阶段多实例可分别发言；Confirming 阶段必须收敛为一份 Seat Confirmation（one constitutional seat = one final confirmation）。若多实例内部无法一致，该席位 confirmation 默认为 `reserve`，所有实例的分歧立场记录在案

### 2.4 Power（程序性权力）

Seat 可激活的行动类型。

四类基础权力：

| 权力类型 | 含义 | 示例 |
|---------|------|------|
| 进入权 | 进入 Session 的资格 | join_session |
| 发言权 | 在讨论中表达观点 | speak, present_evidence |
| 程序权 | 控制讨论流程 | open_topic, close_round, call_speaker, propose_resolution, finalize |
| 排序权 | 影响发言顺序 | prioritize, yield |

**法则**：
- Power 的激活不仅取决于 Seat 身份，还取决于当前上下文充分度（Context-Gated）
- 激活公式：`SeatPolicy × ContextProfile × ActivationRule`
- 上下文不完整的 Seat 即使身份合法，程序权降级运行

### 2.5 Phase（讨论阶段）

讨论的结构化推进单元。对应执行车间的 Node，但不是线性的。

六阶段模型：

| 阶段 | 名称 | 目的 | 驱动者 |
|------|------|------|--------|
| 1 | Framing | 开题，定义讨论边界与预期产出 | 主持席 |
| 2 | Exploring | 各席位展开观点、证据、假设 | 全体有发言权席位 |
| 3 | Narrowing | 收敛分歧，标记共识点与争议点 | 主持席引导 |
| 4 | Proposing | 形成候选结论草案 | 主持席 |
| 5 | Confirming | 各席位对草案表态（同意/保留/反对 + 理由） | 全体有发言权席位 |
| 6 | Resolving | 综合表态，产出最终 Resolution | 主持席 |

**结构模型**：6 个 Phase 不是线性序列，而是**两个循环 + 一个终结**：

```
入口:     Phase 1 Framing
循环 A:   Phase 2 Exploring ↔ Phase 3 Narrowing   — round 驱动
循环 B:   Phase 4 Proposing ↔ Phase 5 Confirming  — revision 驱动
终结:     Phase 6 Resolving
```

**法则**：
- 循环 A（Phase 2↔3）可多轮（`round++`），由主持席判断是否收敛
- 循环 B（Phase 4↔5）可修订，确认失败后主持席可修改草案重新提交（`revision++`）
- **循环 B 不可退回循环 A，终结不可退回任何循环**——这是唯一的不可回退规则
- Phase 间转换由主持席的程序权驱动，不是自动推进

**预算模型**（两个循环各有独立预算）：
- **循环 A 预算**：`round_budget`（讨论轮次上限），创建时冻结
  - 轮次耗尽 → 触发 `stalled`
  - `stalled` 后 Owner 可通过治理动作追加 `extended_rounds`
  - 实际可用 = `round_budget + extended_rounds`
- **循环 B 预算**：`revision_budget`（草案修订次数上限），创建时冻结，默认值 2-3
  - 修订次数耗尽 → 触发 `no_consensus`（草案改了 N 次还过不了，问题不在草案）
  - `no_consensus` 后走 split / escalated 分叉
- **共同规则**：
  - 两个预算均创建时冻结，流程内不可修改
  - 追加是治理权行为（Owner），不是流程权行为——主持席不能自行追加

### 2.6 Resolution（结论）

讨论车间的结构化产出物。对应执行车间的 Deliverable。

- **resolution_type**（结果轴）：描述本场讨论最终达成的结论形态
  - `consensus` — 全体共识
  - `majority` — 多数同意，有保留意见
  - `split` — 分裂，无法收敛
  - `escalated` — 上升处理
- **与 `expected_output_type`（意图轴）的关系**：两者正交但有默认约束。`expected_output_type` 描述发起时的目标期待，`resolution_type` 描述实际结论形态。默认对齐规则：
  - `recommendation / risk_assessment` → 所有 resolution_type 均为合法结果（split = 多视角本身有价值）
  - `decision` → consensus / majority 为正常结果；**split 默认不可接受**（你要决定但没决定出来）→ 走 escalated。但 Owner 可显式豁免接受 split（这是治理动作，不是默认行为）
  - 质量门在 Phase 6 检查两轴对齐度——不对齐标记为"意图未达成"，非硬拦截
- **必要构成**（按 resolution_type 分条件）：
  - `session_id` — 所属 Session【所有类型必需】
  - `topic_id` — 所属 Topic【所有类型必需】
  - `resolution_type` — consensus / majority / split / escalated【所有类型必需】
  - `rounds_used` — 实际使用轮次【所有类型必需】
  - `revisions_used` — 实际使用修订次数【所有类型必需】
  - `human_reviewed` — 是否经人审阅，初始为 false【所有类型必需】
  - `seat_confirmations` — 各宪制席位最终表态【consensus / majority / split 必需；escalated 有则必填（早期阶段 escalate 可能无表态数据）】
  - `consensus_points` — 所有席位同意的点【consensus / majority 必需；split / escalated 可为空】
  - `divergence_points` — 仍有分歧的点，含各席位立场与理由【split 必需；escalated 有则必填（路径 A 有，路径 B 可能无）】
  - `escalation_reason` — 上升原因与建议处理方式【escalated 必需】
  - `escalation_source` — 上升来源【escalated 必需】：`no_consensus`（讨论分裂）/ `paused_capability`（程序门阻断）/ `paused_owner`（Owner 主动判断无法继续）
- **可选构成**：
  - `risks` — 识别到的风险
  - `assumptions` — 待验证假设
  - `action_items` — 可流转到执行车间的行动项
  - `evidence_chain` — 讨论中引用的证据索引

**产出路径**（按 resolution_type 区分）：
- consensus / majority / split：主持席在 Phase 6 触发 finalize → 生成 Resolution → 过完整三门
- escalated：系统自动生成 Resolution → 只过结构门（检查必填字段）→ 附在 Session 上归档

**法则**：
- Resolution 一旦 finalize 不可修改
- `human_reviewed: false` 的 Resolution 产出的 action_items 不可自动流转为执行车间 Task（需 Owner 审阅后置为 true）
- action_items 可转化为执行车间的 Task（human_reviewed: true 时）
- **自动审阅规则**：如果 Owner 本人在 Session 中持有活跃 SeatLease（即 Owner 入座参与了讨论），Resolution finalize 时自动置 `human_reviewed: true`——Owner 已在场，不需要会后再审一遍。仅当 Owner 不入座（纯 AI 会议）时，`human_reviewed` 保持 false，需要会后手动审阅

---

## 3. 状态机

### 3.1 Session 状态机

```
                     ┌──── paused ◄──── Owner 可从任何活跃状态暂停
                     ↓       ↑           （程序门不可恢复阻断也触发）
seating → deliberating → concluding ──→ resolved ┐
   ↓          ↓              ↓                   │
seat_failed  stalled      no_consensus            │ 终态
   ↓          ↓           ↙        ↘            │ （自动归档）
cancelled   extended   resolved   escalated  ────┘
              ↓       (split)
          deliberating
           （继续）
```

`session_status` 的合法取值共 **11 个**（`created` 不再是 session 状态——Session 从 `seating` 开始；Topic 确认前没有 Session）。`archived` 不是 session_status，是存储生命周期动作。split 不是 session_status，是 resolution_type。

| 状态 | 含义 | 进入条件 | 退出路径 |
|------|------|---------|---------|
| `seating` | Topic 确认后 Session 创建，正在配座 | Owner confirm-topic | → deliberating / seat_failed / paused |
| `deliberating` | 正式讨论中，按 Phase 推进 | 所有必需 Seat 就绪 | → concluding / stalled / paused |
| `concluding` | 结论草案确认中 | 主持席触发 propose_resolution | → resolved / no_consensus / paused |
| `paused` | Owner 治理介入，一切冻结 | Owner 从任何活跃状态触发，或程序门不可恢复阻断 | → resume 回原状态 / cancelled / escalated |
| `seat_failed` | 配座失败 | seating 超时或无可用 Agent | → cancelled |
| `stalled` | 循环 A 预算耗尽 | round_budget + extended_rounds 用完 | → extended / cancelled |
| `extended` | 追加轮次预算后恢复 | Owner 授权追加 extended_rounds | → deliberating |
| `no_consensus` | 无法达成共识 | 循环 B revision_budget 耗尽，或 disagree 不可调和 | → resolved(split) / escalated |
| `resolved` | 形成最终 Resolution | 主持席触发 finalize | **终态**（自动归档） |
| `escalated` | 上升到更高权限处理 | 两条路径（见下） | **终态**（自动归档） |
| `cancelled` | 取消 | seat_failed / Owner 取消 | **终态**（自动归档） |

**终态规则**：resolved、escalated、cancelled 是终态，不可逆。到达终态后 Session 数据自动归档（存储生命周期），归档不是状态迁移。

**三种异常状态的语义边界**（不可混用）：

| 状态 | 语义 | 触发源 | 退出方式 |
|------|------|--------|---------|
| `stalled` | 预算耗尽，讨论本身可以继续 | 循环 A round_budget 用完 | Owner 追加 extended_rounds → extended → deliberating |
| `paused` | Owner 治理介入，一切冻结 | Owner 主动暂停 **或** 程序门不可恢复阻断 | Owner 修复后 resume / cancel / escalate |
| `no_consensus` | 循环 B 终结，讨论结论分裂 | revision_budget 耗尽或 disagree 不可调和 | Owner 判断 → resolved(split) 或 escalated |

**paused 状态规则**：
- 可从任何活跃状态（seating / deliberating / concluding）进入
- 进入时冻结：当前 Phase、发言队列、预算消耗计数、程序门评估
- 冻结时记录 `paused_from`（暂停前的状态），resume 时恢复到该状态
- 只有 Owner 可触发 pause / resume / cancel / escalate（暂停期间主持席无程序权）
- 程序门不可恢复阻断（如关键席位能力缺失）自动触发 paused，通知 Owner

**escalated 的两条进入路径**：

| 路径 | 来源 | 场景 | 语义 |
|------|------|------|------|
| A | no_consensus → escalated | 讨论分裂，Owner 判断 split 不可接受 | 讨论失败收敛，需要更高权限裁决 |
| B | paused → escalated | 程序门阻断或 Owner 主动判断无法继续 | 房间结构性问题，无法修复 |

**no_consensus 的分叉判断**：
- **只有 Owner 可做此判断**，主持席不可替代（无委托机制）
- 默认对齐规则：
  - `recommendation / risk_assessment` → split 默认可接受 → 主持席生成 Resolution(type=split) → finalize → resolved
  - `decision` → split **默认不可接受** → escalated。但 Owner 可显式豁免（治理动作，需记录理由）
- split 走正常 resolved 路径（finalize + 完整三门）；escalated 不走 finalize

**escalated 的 Resolution 产出**：
- escalated 时不走 Phase 6 finalize，系统自动生成 Resolution(type=escalated)
- **必填字段**（所有 escalated Resolution）：`escalation_reason` + `escalation_source`（`no_consensus` / `paused_capability` / `paused_owner`）
- **条件必填**（有则必填，无则留空）：`divergence_points`（路径 A 有，路径 B 可能无）、`seat_confirmations`（到达 concluding 才有）
- 只过结构门（按条件检查必填字段），不过过程门和质量门
- 该 Resolution 附在 Session 上归档，供 escalation 承接者参考

**法则**：
- resolved、cancelled、escalated 是终态，不可逆
- session_status 不会取值 `split`——split 是 resolved 状态下 Resolution 的 resolution_type
- session_status 不会取值 `archived`——归档是存储生命周期动作，不是状态
- escalated 可产生新 Session（更高权限的讨论车间）或转为人工处理
- stalled → extended 需要 Owner 授权，不可自动发生
- paused 是 Owner 的治理工具，不是流程自动产生的状态（程序门阻断除外）

---

## 4. Seat 三重门

讨论车间的 Seat 门控模型，与质控三重门结构对齐但治理对象不同。

### 4.1 结构门（席位结构门）— 定身份

检查 Seat 在本次 Session 中的结构合法性：
- Seat 是否在 Seat Plan 中
- Agent 是否完成合法绑定
- Seat Key 是否有效
- 是否发生非法替换

**性质**：硬门。不过则不可入座。

### 4.2 软阈门（准备度软阈门）— 定准备度

连续评估 Seat 当前的上下文充分度：
- 上下文分层：议题上下文 / 背景上下文 / 证据上下文 / 程序上下文 / 私有席位上下文
- 每层有最小充分度阈值
- 缺口可诊断、状态可升级

**性质**：软门。不过不阻断入座，但降级可激活的权力。服务优化，非硬拦截。

### 4.3 程序门（程序激活门）— 定行动权

根据当前 Session 状态动态决定该 Seat 此刻可激活哪些 Power：
- 当前 Phase 是什么
- 当前轮次和顺位
- 该 Seat 尝试执行的动作类型
- 该 Seat 的准备度等级（从软阈门继承）

**性质**：动态门。每次行动前实时计算。

**关键动作阻断处理**：如果程序门阻断了当前 Phase 推进所必需的动作（例如主持席无法 finalize、必需宪制席位无法提交 confirmation），且无替代路径：
- 暂时性阻断（上下文不足，可补充）→ 等待，软阈门状态升级后重试
- 不可恢复阻断（席位能力结构性缺失）→ Session 自动进入 `paused`，通知 Owner 介入。Owner 可：修复问题（替换 Agent、注入上下文）后 resume，或 cancel / escalate

---

## 5. 流程：一场讨论如何发生

本节描述从"提起议题"到"产出结论"的完整流程，以及人在其中的参与方式。

### 5.1 提起议题

议题有三种来源，对应三条提起路径：

**路径 A：人工提起**

```
人 → 提交 Topic（填写 question / background / constraints / expected_output_type）
   → 选择 Discussion Room（或由系统根据 Topic 类型匹配）
   → Session created
```

人是议题的发起者。系统不自动生成议题——所有讨论必须有明确的提问者。

**路径 B：执行车间回流**

```
执行车间 Node 触发 discussion_required
   → 系统自动生成 Topic（source_task_id = 原 Task，question = 阻塞原因）
   → 人确认 / 修改 Topic → Session created
```

执行遇阻时，系统草拟 Topic，但人必须确认。不允许全自动发起讨论——讨论是昂贵的，需要人判断"值不值得讨论"。

**路径 C：Review 争议升级**

```
Review 阶段 reviewer 与 agent 分歧 > 阈值
   → 系统标记争议，通知人
   → 人决定：直接裁决 / 发起讨论
   → 若发起 → Topic created → Session created
```

争议不自动升级为讨论。人是守门人。

**提起法则**：
- 所有 Topic 最终需要人的确认才能进入 Session
- Topic.question 必须是问句或可判断的命题，不接受模糊指令
- 一个 Topic 同一时间只能有一个 active Session

### 5.2 配座（Seating）

Session created 后进入 seating 阶段：

```
1. 激活 Seat Plan → 列出本次 Session 需要的所有席位
2. 为每个 Seat 匹配 Agent（或人）
   - 必需席位（cardinality min > 0）：必须填满才能开始
   - 可选席位（cardinality min = 0）：可空缺
3. 每个入座者过 Seat 三重门：
   - 结构门 → 身份合法？
   - 软阈门 → 上下文准备度？
   - 程序门 → 初始权力集计算
4. 必需席位就绪判定（minimum operational readiness）：
   - 占座不等于就绪。必需席位必须达到 Phase 1（Framing）入口所需的最小权力集
   - 例：主持席必须能 open_topic + call_speaker；质疑席必须有最小发言权
   - 后续 Phase 的准备度由程序门在运行时动态检查，seating 阶段不预检
5. 所有必需席位达到最低可行动准备度 → Session 进入 deliberating
   超时未就绪 → seat_failed → cancelled
```

**人的参与**：
- 人可以占据任何 Seat（包括主持席）
- 人也需要过三重门（身份合法 + 上下文充分度评估）
- 人与 Agent 在席位上权力平等——权力属于 Seat，不属于占据者的物种

### 5.3 讨论过程（Deliberation）

进入 deliberating 后，按 Phase 推进。以下是一场典型讨论的时序：

```
┌─────────────────────────────────────────────────────────┐
│ Phase 1: Framing                                        │
│                                                         │
│  主持席：开题，宣读 Topic.question 和 constraints       │
│  主持席：明确本次讨论的预期产出类型                      │
│  主持席：确认各席位准备就绪                              │
│  主持席 → 推进到 Phase 2                                │
├─────────────────────────────────────────────────────────┤
│ Phase 2: Exploring（可多轮）                            │
│                                                         │
│  主持席：点名 / 开放发言队列                            │
│  各席位：按顺位发言                                     │
│    - 领域专家席：陈述观点 + 提供证据                    │
│    - 质疑席：提出质疑 + 要求举证                        │
│    - 其他席位：补充、反驳、追问                         │
│  主持席：记录各方立场，判断是否充分展开                  │
│  主持席 → 推进到 Phase 3 / 继续 Phase 2                │
├─────────────────────────────────────────────────────────┤
│ Phase 3: Narrowing（可多轮）                            │
│                                                         │
│  主持席：总结当前共识点和分歧点                          │
│  各席位：对分歧点表态（同意收敛 / 坚持分歧 + 理由）    │
│  主持席：判断是否可收敛                                  │
│    - 已收敛 → 退出循环 A，进入循环 B（Phase 4）         │
│    - 未收敛 → 回到 Phase 2（round++）                   │
│    - round_budget + extended_rounds 用尽 → stalled      │
├──── 循环 B：草案修订 ──────────────────────────────────┤
│ Phase 4: Proposing                                      │
│                                                         │
│  主持席：起草候选 Resolution（含 consensus_points,      │
│          divergence_points, risks, action_items）        │
│  主持席 → 推进到 Phase 5                                │
├─────────────────────────────────────────────────────────┤
│ Phase 5: Confirming                                     │
│                                                         │
│  各席位：对 Resolution 草案逐项表态                      │
│    - agree：同意                                        │
│    - reserve：保留意见（同意执行，但记录分歧）          │
│    - disagree：反对（必须给出理由）                     │
│  多实例 Seat：内部收敛为一份 Seat Confirmation           │
│    （无法一致则默认 reserve，分歧立场记录在案）          │
│  主持席：汇总表态结果                                    │
│    - 全体 agree → Phase 6                               │
│    - 有 reserve 无 disagree → Phase 6（resolution_type  │
│      = majority，reserve 意见记录在案）                 │
│    - 有 disagree → 判断：                               │
│      · 可修改草案 → 回到 Phase 4（revision++）          │
│      · revision_budget 耗尽或不可调和 → no_consensus    │
│        → Owner 裁决：split 可接受 → resolved(split)     │
│                      split 不可接受 → escalated         │
│  注意：循环 B 不可退回循环 A                             │
├──── 终结 ──────────────────────────────────────────────┤
│ Phase 6: Resolving                                      │
│                                                         │
│  主持席：确定 Resolution 最终版本                        │
│  主持席 → finalize                                      │
│  Session → resolved（终态，自动归档）                    │
└─────────────────────────────────────────────────────────┘
```

**发言秩序法则**：
- 发言不是自由广播，而是受控队列
- 主持席控制发言顺序（call_speaker / 开放队列）
- 未被点名或未排入队列的席位不可发言
- 观察席全程无发言权，仅可记录

**循环法则**：
- 循环 A（Phase 2 + Phase 3）构成一个"轮次"（round），每轮结束时主持席判断：收敛？继续？僵局？预算：`round_budget`（+ 治理追加的 `extended_rounds`）
- 循环 B（Phase 4 + Phase 5）构成一个"修订"（revision），确认失败后主持席可修改草案重新提交。预算：`revision_budget`，耗尽后进入 `no_consensus`
- 两个预算均创建时冻结，流程内不可修改；追加需人通过治理动作授权
- 循环 B 不可退回循环 A——如果 Confirming 阶段发现需要重新讨论，应 escalate，不应倒退

### 5.4 投票与表态（Confirming）

Phase 5 是正式表态阶段，不是简单投票。区分：

| 概念 | 含义 |
|------|------|
| **表态（Confirmation）** | 对 Resolution 草案的结构化回应，必须包含 stance + reason |
| **投票（Voting）** | 仅 stance，无 reason，本系统不采用 |

表态规则：

1. **每个有发言权的宪制席位必须表态**，不可弃权（弃权 = 放弃程序权，需主持席确认）
2. **一个宪制席位提交一份 Confirmation**（one constitutional seat = one final confirmation）。多实例 Seat 内部先收敛；无法一致则该席位默认 `reserve`，所有实例分歧立场记录在案
3. **表态必须附理由**——即使是 agree 也需简述理由，确保不是盲从
4. **表态不可撤回**，但草案修订（revision++）后全体重新表态
5. **表态权重平等**——不因 Seat 类型不同而加权，主持席的 agree 和质疑席的 agree 权重相同

表态结果分类：

| 结果 | 条件 | resolution_type |
|------|------|-----------------|
| 全体 agree | 所有宪制席位 stance = agree | `consensus` |
| 多数同意 | 有 reserve，无 disagree | `majority`（reserve 意见记录在案，有 reserve 即非 consensus） |
| 分裂 | 有 disagree 且不可调和，Owner 裁决 split 可接受 | `split` |
| 上升 | 有 disagree 且不可调和，split 不可接受（如 decision 型议题） | `escalated` |

### 5.5 人的参与模型

人在讨论车间中不是旁观者，也不是超级管理员，而是**席位的一种占据者**。

#### 人可以扮演的角色

| 场景 | 人占据的 Seat | 说明 |
|------|-------------|------|
| 人主持 AI 讨论 | 主持席 | 人控制议程、点名、推进阶段、起草结论 |
| 人作为领域专家参与 | 领域专家席 | 人提供 Agent 不具备的领域判断或隐性知识 |
| 人作为最终决策者 | 裁决席（特殊席位） | 当 escalated 时，人做最终裁决 |
| 人旁听 AI 讨论 | 观察席 | 人观察但不干预，事后审阅 Resolution |
| 纯 AI 讨论 | 人不入座 | 人只在 Session 前确认 Topic，Session 后审阅 Resolution |

#### 人的特殊权力

虽然"权力属于 Seat"，但 Owner 有两项**席位外特权**（Owner 定义见 §2.2）：

1. **Session 级干预权**：Owner 可以在任何时刻将 Session 置为 `paused`（不需要主持席权力）
   - paused 期间一切冻结（Phase、发言队列、预算消耗、程序门）
   - 暂停后 Owner 可：观察、注入新证据、替换 Agent、追加 extended_rounds、resume、cancel、escalate
   - 程序门不可恢复阻断也会自动触发 paused，通知 Owner
   - 这不是 Seat 权力，是 Owner 的治理权（见 §3.1 paused 状态规则）

2. **no_consensus 裁决权**：当 Session 进入 `no_consensus` 时，只有 Owner 可判断 split 是否可接受（无委托机制）

3. **Escalation 承接权**：当 Session escalated 时，Owner 是默认承接者
   - 人可以：直接裁决、发起更高权限讨论、搁置
   - Agent 不能承接 escalation（防止递归）

#### 人的参与时机

```
Session 前：确认 Topic → 决定是否值得讨论
Session 中：占据 Seat 参与 / 行使 Session 级干预权
Session 后：审阅 Resolution → 决定 action_items 是否流转执行
```

**法则**：
- 人不是必须参与每次讨论，但必须在关键节点有参与入口
- 纯 AI 讨论的 Resolution 标记为 `human_reviewed: false`，直到人审阅后改为 `true`
- `human_reviewed: false` 的 Resolution 产出的 action_items 不可自动流转为执行车间 Task（需人确认）

---

## 6. 关系定义

用四类标准关系（组成/约束/实例化/演化）表达对象间关系：

### 6.1 组成关系（composed_of）

```
Discussion Room ──composed_of──→ Seat Plan
Seat Plan ──composed_of──→ Seat[]
Seat ──composed_of──→ Power[]
Deliberation Path ──composed_of──→ Phase[]
Session ──composed_of──→ Owner + Topic snapshot + Seat Plan snapshot + Session Memory + paused_from?
Resolution ──composed_of──→ session_id + topic_id + resolution_type + rounds_used + revisions_used + human_reviewed + seat_confirmations? + consensus_points? + divergence_points? + escalation_reason? + escalation_source? + action_items? + evidence_chain?
```

### 6.2 约束关系（constrains）

```
Discussion Room ──constrains──→ Seat Plan（房间定义可接受的席位构型）
Seat Plan ──constrains──→ Session（Session 必须满足 Seat Plan 的 cardinality）
Phase ──constrains──→ Power activation（某些 Power 只在特定 Phase 可激活）
Topic.constraints ──constrains──→ 讨论边界
round_budget ──constrains──→ Phase 2-3 循环次数（循环 A）
revision_budget ──constrains──→ Phase 4-5 修订次数（循环 B）
Context Readiness ──constrains──→ Power 激活等级
```

### 6.3 实例化关系（instantiates）

```
Session ──instantiates──→ Discussion Room（一次讨论 = 房间定义的一次实例化）
Seated Agent ──instantiates──→ Seat（Agent 绑定 = 席位的一次实例化）
Round ──instantiates──→ Phase 2-3 sequence（每轮 = 阶段骨架的一次执行）
Resolution ──instantiates──→ Output Schema（结论 = 产出协议的一次填充）
```

### 6.4 演化关系（evolves_to）

```
Discussion Room v1 ──evolves_to──→ Discussion Room v2（Seat Plan 调整 / Phase 模型升级）
Seat Plan patch ──evolves_to──→ 新版 Seat Plan（增删席位 / 调整权力）
Deliberation Path patch ──evolves_to──→ 新版 Phase 模型
```

**法则**：演化只影响新 Session，不影响已创建的 Session（与执行车间一致）。

---

## 7. 与执行车间的串联法则

### 7.1 回流（执行 → 讨论）

```
执行车间 Task blocked/disputed
    → 系统草拟 Topic（source_task_id = 原 Task，question = 阻塞原因）
    → 人确认 / 修改 Topic（总法则：所有 Topic 需人确认才能创建 Session）
    → 创建 Discussion Room Session
    → 讨论产出 Resolution
```

触发条件：
- 执行车间 Node 标记 `discussion_required: true`
- Review 阶段产生争议（reviewer 与 agent 分歧超过阈值）
- Task 多次 rejected，需要方向性判断

### 7.2 流转（讨论 → 执行）

```
Resolution.action_items
    → 转化为执行车间 Task（新建或恢复）
    → Resolution 作为 Task 的 input context 注入
```

### 7.3 不变量

- 讨论车间不产出 Artifact（只产出 Resolution）
- 执行车间不做 deliberation（只做 execution）
- 串联通过 Topic ↔ Task 的引用关系，不通过直接共享状态

---

## 8. 讨论车间的质量门

对齐质控三重门结构，检查对象从产出物转为讨论过程与结论：

| 门 | 检查对象 | 检查内容 |
|----|---------|---------|
| 结构门 | Resolution 结构 | resolution_type 与内容一致。**按 type 分条件**：consensus/majority 要求 consensus_points 非空 + seat_confirmations 齐全；split 要求 divergence_points 非空 + seat_confirmations 齐全；escalated 要求 escalation_reason + escalation_source 非空（seat_confirmations 和 divergence_points 有则检查，无则跳过——早期阶段 escalate 可能无此数据） |
| 过程门 | 讨论过程 | 每个有发言权的宪制席位至少发言 N 次、若 Topic.evidence_refs 非空则必须在讨论中被引用（同时检查 evidence_chain）、无违规操作（越权发言/跳过席位） |
| 质量门 | 结论质量 | 是否回答了 Topic.question、分歧是否被正视（非压制）、action_items 是否可执行、expected_output_type 与 resolution_type 是否对齐（不对齐标记为"意图未达成"，非硬拦截） |

**法则**：
- 三门顺序不变——结构门 → 过程门 → 质量门，前门不过后门不评
- Resolution(type=escalated) 只过结构门，不过过程门和质量门（讨论已失败收敛，质量无从评估）

---

## 9. 7 槽位映射总表

| 槽位 | 执行车间 | 讨论车间 |
|------|---------|---------|
| Input | Task Input Schema | Topic Schema |
| Path | Workflow Paths | Deliberation Path（6 Phase + 轮次制） |
| Capability | Cells + Skills | Seat Plan（席位构型 + Powers） |
| State Model | Task/Instance/Seat 三状态机 | Session 状态机 + Seat 三重门 |
| Output | Output Schema → Deliverable | Resolution Schema → Resolution |
| Memory | Local memory slots | Session Memory（讨论上下文、每轮摘要、证据链） |
| Quality | 质控三重门（产出物） | 质控三重门（讨论过程与结论） |

---

## 10. Agent 两层模型与双轨占用（v0.9 新增，2026-03-31）

> **核心判断**：同一个 Agent 身份可以跨多个 Room lineage 持有资格，但"是否只能出现在一个 Room"不能一刀切，必须由 Room 类型决定：讨论房锁身份，生产房锁实例。

### 10.1 Agent 两层分离

Agent 不是单层对象。必须区分身份层和运行层，否则讨论房的上下文排他约束会拖垮生产房的吞吐，或者生产房的并发需求冲掉讨论房的制度严肃性。

| 层 | 对象 | 含义 | 生命周期 |
|----|------|------|---------|
| 身份层 | **AgentLineage** | Agent 的身份与能力谱。决定它在哪些 Room / Seat lineage 上有资格 | 长期存在，跨 Room、跨 Session |
| 运行层 | **AgentRuntime** | 某次真正进入 Room 的运行体。是 AgentLineage 的一个实例化 | 随 Session / Task 创建与销毁 |

**AgentLineage** 的构成：
- `agent_id` — Agent 全局唯一标识
- `capabilities` — 能力标签集合
- `seat_qualifications` — 在各 Room 的席位资格列表（Room + Seat lineage + 版本区间）
- `history` — 历史任务记录、评分、稳定性指标
- `capacity` — 并发运行实例上限（生产 Room 用）

**AgentRuntime** 的构成：
- `runtime_id` — 运行实例唯一标识
- `agent_id` — 所属 AgentLineage
- `active_room` — 当前所在 Room
- `active_session` — 当前所在 Session
- `active_seat_lease` — 当前持有的 SeatLease

### 10.2 SeatLease（席位租约）

无论哪种 Room，最终的占位关系都是 SeatLease——某个 AgentRuntime 在某个 Session / Seat 上的占位租约。

- `lease_id` — 租约唯一标识
- `runtime_id` — 持有该租约的 AgentRuntime
- `session_id` — 所属 Session
- `seat_id` — 占据的 Seat
- `seat_version` — 绑定时的 Seat 版本快照
- `granted_at` — 授予时间
- `released_at` — 释放时间（null = 活跃中）
- `release_reason` — 释放原因（session_ended / replaced / timeout / cancelled）

**法则**：
- SeatLease 是占位的唯一凭证，所有权力激活、发言记录、表态记录均挂在 SeatLease 上
- SeatLease 在 Session 生命周期内保持稳定；替换须作为正式事件处理，新建 SeatLease、旧 SeatLease 标记 release_reason=replaced

### 10.3 双轨占用规则

Room 类型决定占用语义，不一刀切：

**规则 A：讨论型占用（Discussion Room）**

- 一个 AgentLineage 同一时刻只能有一个 active AgentRuntime 在 Discussion Room 中
- 同一 Session 中一个 AgentRuntime 只能绑定一个宪制 Seat
- 不能一边主持 A 会一边去 B 会当质疑席——防止上下文撕裂
- 占用排他粒度：**AgentLineage 级**

**规则 B：生产型占用（Production Room）**

- 一个 AgentLineage 可派生多个 AgentRuntime，在多个生产 Room 并发占位
- 每个 AgentRuntime 同一时刻只服务一个执行 Seat
- 同一 AgentLineage 的并发 AgentRuntime 数量受 `capacity` 上限约束
- 占用排他粒度：**AgentRuntime 级**（实例排他，身份不排他）

**法则**：
- Discussion Room 锁的是"人"（AgentLineage），Production Room 锁的是"工位实例"（AgentRuntime）
- 混合场景：一个 AgentLineage 可以同时有一个 Runtime 在 Discussion Room + 多个 Runtime 在 Production Room，因为两类 Room 的排他域互不干涉
- `capacity` 只约束 Production Room 的并发 Runtime 数量，不约束 Discussion Room（Discussion Room 天然只允许 0 或 1）

---

## 11. Seat 版本治理（v0.9 新增，2026-03-31）

> **核心判断**：Room 版本治理统一（Discussion / Production 共用），Agent 占用语义分流。

### 11.1 seat_id 不可变法则

`seat_id` 在 Room 定义层一经分配即不可变（immutable）。

**理由**：
- seat_id 被 Resolution.seat_confirmations、Power 激活记录、讨论过程日志、审计追踪等多处引用
- 宪制位的标识天然应该稳定——变的是谁坐上去（Agent 绑定），不是位子本身的编号
- Room 演化中 Seat Plan 可以增删席位，但通过废弃旧 seat_id + 新建新 seat_id 实现，不通过修改已有 seat_id 的值

**法则**：
- seat_id 在 Room 内唯一，创建后不可修改
- 需要调整席位时，走 Seat Plan 演化：废弃旧 seat_id → 新建新 seat_id
- 跨版本的"同名 seat_id"表示设计者声明了延续关系，但系统不自动合并历史（弱继承）

### 11.2 版本模型：major.minor

Seat 版本走 `major.minor` 二级模型：

- **major 版本**（v1 → v2）：断代式变更（breaking change）。权力集重构、角色语义变更、上下文要求根本调整
- **minor 版本**（v2.1 → v2.2 → v2.3）：兼容式变更（additive / fix）。权力微调、上下文要求补充、描述性修订

### 11.3 大版本断代规则

v2 创建后，v1 的所有席位对 Agent 新绑定关闭：

- Agent 不能再绑定 v1 的 Seat，必须迁移到 v2
- 在途 Session 不受影响——Session 创建时冻结了 Seat Plan 快照，跑完即止
- 在途 Session 结束后，v1 的 SeatLease 自然失效，不可续租

**法则**：
- 大版本切断新绑定，不杀在途
- 所有 v1 在途 Session 结束后，v1 自动归档
- 大版本断代是 Room owner 的治理权行为

### 11.4 小版本兼容规则

同一 major 下的 minor 版本共存有效（v2.1 / v2.2 / v2.3 均可用）：

- Room owner 指定 `active_minor`——新绑定默认走 `active_minor`
- Agent 不自选版本，由系统指定
- 已在途的 Session / Workflow 固定在创建时的 minor 版本快照，不受后续 `active_minor` 切换影响

**两类 Room 的差异**：

| 维度 | Discussion Room | Production Room |
|------|----------------|-----------------|
| 治理优先 | 制度优先——新制度立即生效 | 稳定优先——防止不稳定切换 |
| minor 切换 | active_minor 变更后，新 Session 即用新版 | active_minor 变更后，新 Task/SeatLease 用新版 |
| 灰度 | 不需要灰度——讨论房是离散会议 | 可做灰度切换（部分 Task 走新 minor，部分走旧） |
| 回滚 | 不回滚——新 Session 用新版，旧 Session 已冻结 | 可回滚 active_minor 到更早 minor |

**法则**：
- 两类 Room 的版本治理结构一致（major 断代 + minor 兼容 + active_minor 系统指定）
- 演化只影响新 Session / 新 Workflow，不影响在途快照
- 小版本发布不要求所有 worker 瞬时升级——在途执行 snapshot 固定创建时版本

### 11.5 Seat 继承模型总结

| 层面 | 继承方式 | 理由 |
|------|---------|------|
| Room 演化（跨 major） | 弱继承——seat_id 同名表示声明性延续，不自动合并历史 | 与 Seat Plan 快照冻结原则一致 |
| 跨 Session（同 major） | 不继承状态，可引用上下文（`prior_sessions`） | 与 Task 引用 Artifact 的模式对齐 |
| 跨房间类型 | 不继承——关联挂在 AgentLineage 画像上 | Seat 语义不同，不应强行打通 |

---

## 12. 开放问题（待铸形层回答）

1. Seat Plan 的声明格式是否纳入 Room Compiler 管线？
2. Session Memory 的存储结构（每轮摘要如何索引、证据链如何关联）
3. Phase 间转换的 API 语义（主持席调用什么端点推进？）
4. Agent 绑定 Seat 的选择算法（谁来决定哪个 Agent 坐哪个 Seat？）
5. ~~escalated 的上升路径~~ → 已定义：Owner 承接，可发起新 Session 或人工处理（§3.1）
6. 讨论车间是否需要独立的 Reaper（超时清理机制）？
7. paused 状态的超时策略（paused 多久后自动 cancel？还是永不超时？）
8. 多实例 Seat 内部收敛的实现机制（LLM 摘要？投票？主实例代表？）
9. Owner 显式豁免 decision+split 的记录格式与审计要求
10. （v0.9 新增）AgentLineage / AgentRuntime 的数据库 schema 与 API 设计
11. （v0.9 新增）SeatLease 与执行车间现有 heartbeat + lease_generation 机制的统一方案
12. （v0.9 新增）`active_minor` 的管理端点（谁设置、怎么灰度、怎么回滚）
13. （v0.9 新增）AgentLineage.capacity 的默认值与调整策略
