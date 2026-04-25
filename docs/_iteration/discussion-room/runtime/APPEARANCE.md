# Discussion Room：行世层·外观（成相）

Version: `v0.1`
Date: `2026-03-31`
Status: `Draft — 行世层·外观（v0.1: 组件实现规格 + CSS 变量 + 动效规格 + 响应式）`
Owner: `Matrix post-v1`
Layer: `行世层（成相·外观运行层）`
Related: `../engineering/APPEARANCE.md v0.1（铸形层·成场）, PRODUCT.md v0.1（行世层·成式）, KERNEL.md v0.1（行世层·入世）`
Relation: `成场定形 → 成相运行（实现，不重新设计）`

---

## 0. 本文档的位置

> **构界定法，铸形成器，行世为体。**

成相层把成场层的组件设计翻译成可直接开发的 CSS/组件/动效规格。开发者拿到这份文档应该能直接写样式和交互。

---

## 1. CSS 设计变量

### 1.1 颜色语义

```css
:root {
  /* 会议状态颜色 */
  --status-preparing: #6B7280;    /* 灰 — 准备中 */
  --status-active: #10B981;       /* 绿 — 进行中 */
  --status-needs-action: #F59E0B; /* 橙 — 需要处理 */
  --status-finished: #3B82F6;     /* 蓝 — 已结束 */
  --status-followup: #EF4444;     /* 红 — 需要跟进 */
  --status-closed: #9CA3AF;       /* 浅灰 — 已关闭 */

  /* 席位状态 */
  --seat-ready: #10B981;
  --seat-preparing: #F59E0B;
  --seat-speaking: #3B82F6;
  --seat-muted: #D1D5DB;
  --seat-vacant: transparent;

  /* 表态颜色 */
  --stance-agree: #10B981;
  --stance-reserve: #F59E0B;
  --stance-disagree: #EF4444;

  /* 阶段进度 */
  --phase-done: #D1FAE5;
  --phase-current: #10B981;
  --phase-pending: #E5E7EB;
  --phase-warning: #FEF3C7;

  /* 布局 */
  --seat-panel-width: 200px;
  --topbar-height: 80px;
  --action-bar-height: 64px;
  --phase-bar-height: 48px;

  /* 过渡 */
  --transition-phase: 300ms ease-out;
  --transition-overlay: 200ms ease-in;
}
```

### 1.2 暗色模式（v2）

v1 仅亮色。暗色预留变量命名空间但不实现。

---

## 2. 组件实现规格

### 2.1 TopicBar

```css
.topic-bar {
  position: sticky;
  top: 0;
  z-index: 100;
  height: var(--topbar-height);
  padding: 12px 24px;
  background: white;
  border-bottom: 1px solid #E5E7EB;
}

.topic-bar__title {
  font-size: 1.25rem;
  font-weight: 700;
  line-height: 1.4;
}

.topic-bar__question {
  font-size: 0.875rem;
  color: #6B7280;
  margin-top: 4px;
}

.topic-bar__badge {
  display: inline-block;
  padding: 2px 8px;
  border-radius: 4px;
  font-size: 0.75rem;
  background: #EFF6FF;
  color: #3B82F6;
}
```

**Props → DOM 映射**（对齐成场 §2.1）：
- `title` → `.topic-bar__title`
- `question` → `.topic-bar__question`
- `expectedOutputType` → `.topic-bar__badge`（"本场目标：做一个决定"）
- `constraints` → 折叠区，默认 `display: none`，点击展开

### 2.2 SeatPanel

```css
.seat-panel {
  width: var(--seat-panel-width);
  position: sticky;
  top: var(--topbar-height);
  height: calc(100vh - var(--topbar-height));
  overflow-y: auto;
  border-right: 1px solid #E5E7EB;
  padding: 16px 12px;
}

.seat-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px;
  border-radius: 6px;
  margin-bottom: 4px;
}

.seat-item--ready { opacity: 1; }
.seat-item--preparing { opacity: 0.6; }
.seat-item--speaking {
  background: #EFF6FF;
  box-shadow: 0 0 0 2px var(--seat-speaking);
}
.seat-item--muted { opacity: 0.3; pointer-events: none; }
.seat-item--vacant {
  border: 1px dashed #D1D5DB;
  opacity: 0.4;
}

.seat-item__indicator {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}
.seat-item--ready .seat-item__indicator { background: var(--seat-ready); }
.seat-item--preparing .seat-item__indicator { background: var(--seat-preparing); }
.seat-item--speaking .seat-item__indicator {
  background: var(--seat-speaking);
  animation: pulse 1.5s infinite;
}

@keyframes pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.4; }
}
```

### 2.3 PhaseProgress

```css
.phase-progress {
  height: var(--phase-bar-height);
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 0 24px;
  border-bottom: 1px solid #E5E7EB;
  overflow-x: auto;
}

.phase-node {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 4px 12px;
  border-radius: 16px;
  font-size: 0.75rem;
  white-space: nowrap;
  transition: var(--transition-phase);
}

.phase-node--done { background: var(--phase-done); color: #065F46; }
.phase-node--current { background: var(--phase-current); color: white; font-weight: 600; }
.phase-node--pending { background: var(--phase-pending); color: #9CA3AF; }
.phase-node--warning { background: var(--phase-warning); color: #92400E; }

.phase-arrow { color: #D1D5DB; font-size: 0.75rem; }
.phase-arrow--loop { color: var(--phase-current); font-weight: 600; }

.phase-counter {
  font-size: 0.625rem;
  color: #6B7280;
  margin-top: 2px;
}
```

### 2.4 SpeechList

```css
.speech-list {
  flex: 1;
  overflow-y: auto;
  padding: 16px 24px;
}

.speech-item {
  display: flex;
  gap: 12px;
  padding: 12px 0;
  border-bottom: 1px solid #F3F4F6;
}

.speech-item__avatar {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: #E5E7EB;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 0.75rem;
  flex-shrink: 0;
}

.speech-item__body {
  flex: 1;
}

.speech-item__header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}

.speech-item__role {
  font-size: 0.75rem;
  font-weight: 600;
  color: #374151;
}

.speech-item__time {
  font-size: 0.625rem;
  color: #9CA3AF;
}

.speech-item__content {
  font-size: 0.875rem;
  line-height: 1.6;
  color: #1F2937;
}

/* 阶段分隔线 */
.phase-divider {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 16px 0;
  color: #6B7280;
  font-size: 0.75rem;
}

.phase-divider::before,
.phase-divider::after {
  content: '';
  flex: 1;
  height: 1px;
  background: #E5E7EB;
}
```

### 2.5 ConvergencePanel

```css
.convergence-panel {
  border-left: 1px solid #E5E7EB;
  padding: 16px;
  overflow-y: auto;
  transition: var(--transition-phase);
}

.consensus-item {
  padding: 8px 12px;
  background: #D1FAE5;
  border-radius: 6px;
  margin-bottom: 8px;
  font-size: 0.875rem;
}

.divergence-item {
  padding: 8px 12px;
  background: #FEE2E2;
  border-radius: 6px;
  margin-bottom: 8px;
  font-size: 0.875rem;
}

.confirmation-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  margin-bottom: 4px;
}

.confirmation-item__stance--agree { color: var(--stance-agree); }
.confirmation-item__stance--reserve { color: var(--stance-reserve); }
.confirmation-item__stance--disagree { color: var(--stance-disagree); }
```

### 2.6 ActionBar

```css
.action-bar {
  height: var(--action-bar-height);
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 24px;
  border-top: 1px solid #E5E7EB;
  background: white;
}

.action-btn {
  padding: 8px 16px;
  border-radius: 6px;
  font-size: 0.875rem;
  cursor: pointer;
  border: none;
  transition: background 150ms;
}

.action-btn--primary { background: #3B82F6; color: white; }
.action-btn--secondary { background: #F3F4F6; color: #374151; }
.action-btn--danger { background: #FEE2E2; color: #DC2626; }
.action-btn--confirm { background: #D1FAE5; color: #065F46; }

/* 发言输入框（speak 动作时出现） */
.speak-input {
  flex: 1;
  padding: 8px 12px;
  border: 1px solid #D1D5DB;
  border-radius: 6px;
  font-size: 0.875rem;
  resize: none;
}
```

### 2.7 PauseOverlay

```css
.pause-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.3);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 200;
  animation: fadeIn var(--transition-overlay);
}

.pause-overlay__card {
  background: white;
  border-radius: 12px;
  padding: 32px;
  text-align: center;
  max-width: 400px;
}

@keyframes fadeIn {
  from { opacity: 0; }
  to { opacity: 1; }
}
```

---

## 3. 布局实现

### 3.1 整体布局（CSS Grid）

```css
.discussion-page {
  display: grid;
  grid-template-rows: var(--topbar-height) var(--phase-bar-height) 1fr var(--action-bar-height);
  grid-template-columns: var(--seat-panel-width) 1fr;
  grid-template-areas:
    "topic   topic"
    "seats   phase"
    "seats   main"
    "seats   actions";
  height: 100vh;
  overflow: hidden;
}

.topic-bar    { grid-area: topic; }
.seat-panel   { grid-area: seats; }
.phase-progress { grid-area: phase; }
.main-area    { grid-area: main; overflow: hidden; }
.discussion-view { display: flex; height: 100%; overflow: hidden; }
.action-bar   { grid-area: actions; }
```

### 3.2 主区域动态分割

```css
/* 阶段决定 SpeechList 和 ConvergencePanel 的比例 */
.discussion-view[data-phase="framing"] .speech-list { flex: 0; }
.discussion-view[data-phase="framing"] .convergence-panel { flex: 0; }

.discussion-view[data-phase="exploring"] .speech-list { flex: 7; }
.discussion-view[data-phase="exploring"] .convergence-panel { flex: 3; }

.discussion-view[data-phase="narrowing"] .speech-list { flex: 3; }
.discussion-view[data-phase="narrowing"] .convergence-panel { flex: 7; }

.discussion-view[data-phase="proposing"] .speech-list { flex: 0; display: none; }
.discussion-view[data-phase="proposing"] .convergence-panel { flex: 1; }

.discussion-view[data-phase="confirming"] .speech-list { flex: 3; }
.discussion-view[data-phase="confirming"] .convergence-panel { flex: 7; }

.discussion-view[data-phase="resolving"] .speech-list { flex: 0; display: none; }
.discussion-view[data-phase="resolving"] .convergence-panel { flex: 1; }
```

### 3.3 响应式（≥ 900px 仅）

```css
@media (max-width: 1199px) {
  .discussion-page {
    grid-template-columns: 0 1fr;
  }
  .seat-panel {
    position: fixed;
    left: -200px;
    transition: left 200ms;
    z-index: 150;
  }
  .seat-panel.open {
    left: 0;
    box-shadow: 4px 0 12px rgba(0,0,0,0.1);
  }
}
```

---

## 4. 动效规格

### 4.1 阶段切换

| 触发 | 效果 | 时长 | 曲线 |
|------|------|------|------|
| Phase 变化 | 主区域比例过渡 | 300ms | ease-out |
| Phase 变化 | PhaseProgress 节点高亮迁移 | 200ms | ease-out |
| Phase 变化 | SpeechList 插入分隔线 | 立即 | — |

### 4.2 席位状态变化

| 触发 | 效果 | 时长 |
|------|------|------|
| 席位就绪 | 透明度 0.6→1 | 200ms |
| 开始发言 | 蓝色边框 + 脉冲动画 | 持续 |
| 发言结束 | 回到正常状态 | 200ms |

### 4.3 异常态

| 触发 | 效果 | 时长 |
|------|------|------|
| paused | PauseOverlay fadeIn | 200ms |
| resume | PauseOverlay fadeOut | 200ms |
| stalled | PhaseProgress 节点变 warning 色 | 300ms |
| no_consensus | ConvergencePanel divergence 区红色边框 | 300ms |

---

## 5. 立序质量标准验证清单

对应构界·立序 §6 的 6 条质量标准，在实现后逐条验证：

| 标准 | 验证方法 | 通过条件 |
|------|---------|---------|
| 6.1 首屏可判题 | 截图首屏，遮住发言区 | 能读出议题标题和问题 |
| 6.2 首屏可判席 | 截图首屏 | 能数出几个参会者、谁是主持 |
| 6.3 首屏可判阶段 | 截图首屏 | 能指出当前阶段和轮次 |
| 6.4 首屏可判收敛 | 截图首屏 | 能找到共识/分歧区域 |
| 6.5 首屏可判动作 | 截图首屏 | 能看到当前可操作按钮 |
| 6.6 异常不失序 | 截图 paused/stalled 状态 | 底层结构仍可见 |

---

## 6. 不在本文档范围

- 后端 API 实现（行世·入世 `KERNEL.md`）
- 页面路由和数据绑定（行世·成式 `PRODUCT.md`）
- 设计系统全局规范（跨产品）
- 图标/插画资源
- 移动端适配（v2）
