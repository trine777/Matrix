# Discussion Room：铸形层·外观（成场）

Version: `v0.1`
Date: `2026-03-31`
Status: `Draft — 铸形层·外观（v0.1: 组件拆分 + 布局工程 + 阶段切换 + 异常视觉）`
Owner: `Matrix post-v1`
Layer: `铸形层（成场·空间工程层）`
Related: `../construction/APPEARANCE.md v0.5（构界层·立序）, KERNEL.md v0.5（铸形层·成器）, PRODUCT.md v0.3（铸形层·成路）`
Relation: `互校互促（非串行依赖）`

---

## 0. 本文档的位置

> **构界定法，铸形成器，行世为体。**

成场层把立序层的界面秩序翻译成可实现的组件结构和空间工程。三份铸形文档互相约束：

- **成器约束成场**：组件可用的数据来自 API（成器 §4），不能假设不存在的字段
- **成路约束成场**：用户可见状态和动作区来自成路 §4，组件的状态 prop 必须与之对齐
- **成场校正成器和成路**：如果组件无法在合理复杂度内实现某个交互设计，需要回校 API 或用户路径

不定义新的产品概念——那是显义层的事。不定义 API——那是成器的事。只回答：

- 首屏由哪些组件构成？
- 组件的 props / state 从哪来？
- 阶段切换时组件如何过渡？
- 异常态下组件如何表现？

---

## 1. 组件树

### 1.1 首屏组件结构

对应立序层 §1.2 首屏完成态的 5 个区域，拆分为组件：

```
<DiscussionPage>
  <TopicBar />                    — 议题区（固定顶部）
  <SessionLayout>
    <SeatPanel />                 — 席位区（左侧边）
    <MainArea>
      <PhaseProgress />           — 阶段进度条（主区域顶部）
      <DiscussionView />          — 讨论区 / 收敛面板（阶段决定主体）
        <SpeechList />            — 发言列表
        <ConvergencePanel />      — 收敛面板（共识/分歧/草案/表态）
      </DiscussionView>
      <ActionBar />               — 动作区（主区域底部）
    </MainArea>
  </SessionLayout>
</DiscussionPage>
```

### 1.2 组件职责

| 组件 | 职责 | 数据来源（成器 API） | 状态来源（成路 §4） |
|------|------|---------------------|-------------------|
| `TopicBar` | 显示议题标题、核心问题、目标标签 | `get-session → topic` | 静态，不随阶段变化 |
| `SeatPanel` | 显示席位状态列表 | `get-session → seats[]` | `seat.status` + `readiness.level` |
| `PhaseProgress` | 阶段进度条 + 轮次/修订计数 | `get-session → current_phase, round_count, revision_count` | 随 `advance-phase` 更新 |
| `SpeechList` | 发言流（按时间排序，带席位标签） | 轮询 `get-session → speeches[]`（或 v2 WebSocket） | 新发言追加 |
| `ConvergencePanel` | 共识/分歧/草案预览/表态结果 | `get-session → convergence` | 按阶段切换显示内容 |
| `ActionBar` | 当前用户可执行操作 | `get-session → available_actions[]` | 成路 §4.2 的 user_status + 角色 |

---

## 2. 组件 Props 与 API 数据映射

### 2.1 TopicBar

```typescript
interface TopicBarProps {
  title: string;                          // topic.title
  question: string;                       // topic.question
  expectedOutputType: string;             // "做一个决定" | "给出建议" | "评估风险"
  constraints?: string[];                 // topic.constraints（折叠区）
}
```

**渲染规则**：
- `title` 字号最大，固定不滚动
- `question` 在标题下方，始终可见
- `expectedOutputType` 渲染为标签（"本场目标：做一个决定"）
- `constraints` 默认折叠

### 2.2 SeatPanel

```typescript
interface SeatPanelProps {
  seats: SeatDisplay[];
}

interface SeatDisplay {
  seatRole: string;                       // "chair" | "expert" | "critic" | "observer"
  displayName: string;                    // "主持人" | "专家" | "质疑者" | "旁听"
  status: "ready" | "preparing" | "speaking" | "muted" | "vacant";
  instanceCount?: number;                 // 多实例时显示 "专家 ×3"
  isCurrentUser?: boolean;                // 高亮当前用户所在席位
}
```

**状态映射**（从成器 API seats[] 推导）：

| API seat.status | readiness.level | → SeatDisplay.status |
|----------------|------------------------|---------------------|
| occupied | full | `ready` |
| occupied | partial/minimal | `preparing` |
| occupied + 正在发言 | — | `speaking` |
| occupied + 程序门降级 | — | `muted` |
| idle（cardinality 允许空缺） | — | `vacant` |

### 2.3 PhaseProgress

```typescript
interface PhaseProgressProps {
  currentPhase: "framing" | "exploring" | "narrowing" | "proposing" | "confirming" | "resolving";
  roundCount: number;
  revisionCount: number;
  roundBudgetWarning?: boolean;           // 轮次即将用完
}
```

**渲染规则**：
- 6 个阶段节点水平排列
- 讨论↔收敛 之间双向箭头 + "第 N 轮"
- 起草↔确认 之间双向箭头 + "第 N 版"
- `roundBudgetWarning` 时进度条处出现警示徽标

### 2.4 ConvergencePanel

```typescript
interface ConvergencePanelProps {
  phase: string;
  // 按阶段显示不同内容
  viewpoints?: ViewpointGroup[];          // exploring: 各方观点按席位分组
  consensus?: string[];                   // narrowing: 共识点
  divergence?: DivergencePoint[];         // narrowing: 分歧点
  draft?: ResolutionDraft;                // proposing: 草案预览
  confirmations?: SeatConfirmation[];     // confirming: 各席位表态
  finalResolution?: Resolution;           // resolving: 最终结论
}
```

**阶段切换规则**：面板内容随 `phase` 变化，但保留前一阶段的数据（可回看），当前阶段数据视觉突出。

### 2.5 ActionBar

```typescript
interface ActionBarProps {
  userRole: "owner" | "chair" | "expert" | "critic" | "observer" | "none";
  userStatus: string;                     // 成路 §4.1 的 6 种 user_status
  currentPhase: string;
  availableActions: Action[];             // 服务端计算，前端直接渲染
}

interface Action {
  id: string;                             // "pause" | "speak" | "advance_phase" | ...
  label: string;                          // "暂停会议" | "发言" | ...
  style: "primary" | "secondary" | "danger" | "confirm";
  requiresConfirmation?: boolean;         // decision 型 accept_split 需二次确认
  confirmMessage?: string;
  payload?: Record<string, any>;          // 动作附带参数（如 extend_amount, override_reason）
  target?: string;                        // advance_phase 的目标 Phase
  reason?: string;                        // advance_phase 的推进理由
}
```

**渲染规则**：
- `availableActions` 为空时 ActionBar 隐藏（旁听者）
- `requiresConfirmation` 为 true 时，点击弹出确认对话框（含 `confirmMessage` + 理由输入框）
- `style: "danger"` 用于取消/升级，视觉警示

---

## 3. 阶段切换动效

### 3.1 视觉重心迁移

对应立序层 §3 的阶段权重表，组件空间按以下规则调整：

| 阶段 | SpeechList 占比 | ConvergencePanel 占比 | 过渡方式 |
|------|----------------|---------------------|---------|
| framing | 最小（议题区扩展） | 隐藏 | — |
| exploring | 70% | 30% | 收敛面板从右侧滑入 |
| narrowing | 30% | 70% | 收敛面板扩大，发言区收窄 |
| proposing | 隐藏 | 100%（草案全屏） | 发言区淡出 |
| confirming | 30%（表态列表） | 70%（草案锁定展示） | 表态区从底部展开 |
| resolving | 隐藏 | 100%（结论全屏） | 过渡到结论页 |

### 3.2 过渡规则

- 阶段切换时使用 300ms ease-out 过渡，不突然跳转
- 阶段分隔线在 SpeechList 中插入（日期分隔线样式 + 阶段名称标记）
- PhaseProgress 当前节点高亮过渡：旧节点 200ms 淡出 → 新节点 200ms 淡入
- TopicBar 和 PhaseProgress 始终固定，不参与过渡

---

## 4. 异常态组件表现

### 4.1 paused（会议暂停）

```
<DiscussionPage>
  <PauseOverlay>                          — 半透明遮罩
    <PauseMessage>会议已暂停</PauseMessage>
    <OwnerActionBar>                      — 仅 Owner 可见
      [恢复会议] [取消会议] [转交处理]
    </OwnerActionBar>
  </PauseOverlay>
  <!-- 底层组件仍渲染，可透过遮罩看到 -->
</DiscussionPage>
```

- 底层所有组件保持渲染但不可交互（pointer-events: none）
- SpeechList 停止追加新消息
- ActionBar 被 OwnerActionBar 替代

### 4.2 stalled（轮次耗尽）

- PhaseProgress 变为警示色（橙/红色调）
- ActionBar 替换为 Owner 专属操作：[追加讨论轮次] [结束会议]
- SpeechList 冻结（灰色遮罩提示"讨论已暂停"）

### 4.3 no_consensus（未达成一致）

- ConvergencePanel 高亮分歧区（红色边框/背景）
- ActionBar 替换为 Owner 裁决区
  - recommendation/risk_assessment 型：[接受分歧作为结论] [转交处理]
  - decision 型：[转交处理]（主按钮）+ [仍然接受分歧…]（次按钮，需二次确认）

### 4.4 escalated（需要跟进）

- SpeechList 变为只读（灰显）
- ConvergencePanel 显示升级说明
- ActionBar 替换为 Owner 后续操作：[直接裁决] [发起更高权限讨论] [搁置]
- TopicBar 添加"需要你跟进"标签

### 4.5 seat_failed / cancelled（已关闭）

- 全界面只读
- TopicBar 添加"已关闭"标签
- 如果有讨论记录，SpeechList 可浏览
- ActionBar 显示 [查看记录] [重新发起]

---

## 5. 响应式布局策略

v1 仅桌面端。基本规则：

| 视口宽度 | SeatPanel | 布局 |
|---------|-----------|------|
| ≥ 1200px | 侧边栏固定 | 三栏：SeatPanel + SpeechList + ConvergencePanel |
| 900-1199px | 侧边栏可收起 | 两栏：SpeechList + ConvergencePanel |
| < 900px | v2 | 移动端布局待定 |

---

## 6. 与成器/成路的接口契约

### 6.1 成场 → 成器：数据需求

成场组件需要成器 API 返回以下字段（如缺失需回校成器）：

| 组件 | 需要的字段 | 成器 API 端点 |
|------|-----------|-------------|
| TopicBar | `topic.title`, `topic.question`, `topic.expected_output_type`, `topic.constraints` | `get-session` |
| SeatPanel | `seats[].seat_role`, `seats[].status`, `seats[].readiness.level` | `get-session` |
| PhaseProgress | `current_phase`, `round_count`, `revision_count` | `get-session` |
| SpeechList | `speeches[]` （含 seat_role, content, timestamp） | `get-session` 或独立端点 |
| ConvergencePanel | `convergence` 对象（按阶段不同） | `get-session` |
| ActionBar | `available_actions[]` | `get-session` |

**已对齐**：成器 `get-session` 响应已在 KERNEL.md §4.2 中定义完整 schema，包含 `speeches[]`、`convergence`、`available_actions[]`。

### 6.2 成场 → 成路：状态契约

成场的 `ActionBar` 渲染完全依赖成路 §4 定义的 6 种 user_status 和对应动作列表。如果成路新增或修改用户状态，成场必须同步更新。

---

## 7. 不在本文档范围

- 具体视觉风格（颜色、字体、间距）——待设计系统
- 产品概念和翻译表（构界·显义）
- API 数据模型（铸形·成器）
- 用户路径和通知系统（铸形·成路）
- 移动端适配（v2）
- 动画库/框架选型（行世层）
