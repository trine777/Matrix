# Discussion Room：行世层·产品（成式）

Version: `v0.1`
Date: `2026-03-31`
Status: `Draft — 行世层·产品（v0.1: 前端页面规格 + 通知集成 + 结论页模板）`
Owner: `Matrix post-v1`
Layer: `行世层（成式·产品运行层）`
Related: `../engineering/PRODUCT.md v0.3（铸形层·成路）, KERNEL.md v0.1（行世层·入世）`
Relation: `成路落地 → 成式运行（实现，不重新设计）`

---

## 0. 本文档的位置

> **构界定法，铸形成器，行世为体。**

成式层把成路层的用户路径翻译成可直接开发的前端页面规格。开发者拿到这份文档应该能直接写页面。

---

## 1. 页面清单

| 页面 | 路由 | 入口 | 数据源 |
|------|------|------|--------|
| 发起议题 | `/discussion/new` | 主导航 / 执行回流通知 | 无（表单提交） |
| 会议页 | `/discussion/{session_id}` | 发起后跳转 / 通知链接 | `GET /api/discussion/get-session` |
| 结论页 | `/discussion/{session_id}/resolution` | 会议结束后跳转 | `GET /api/discussion/get-session`（status=resolved/escalated） |
| 议题待确认 | `/discussion/pending` | 通知"你有待确认的议题" | `GET /api/discussion/list-topics?confirmed=false`（owner 由 X-Caller-ID 确定） |

---

## 2. 发起议题页

### 2.1 表单字段

| 字段 | UI 控件 | 映射 API 字段 | 必填 | 校验 |
|------|--------|-------------|------|------|
| 标题 | 单行文本 | `title` | 是 | 最大 200 字 |
| 核心问题 | 多行文本 | `question` | 是 | 必须含 ? 或可判断命题 |
| 背景说明 | 富文本 | `background` | 否 | — |
| 不讨论什么 | 标签输入 | `constraints[]` | 否 | — |
| 期望结论类型 | 下拉选择 | `expected_output_type` | 是 | decision/recommendation/risk_assessment |
| 已有材料 | 文件上传+链接 | `evidence_refs[]` | 否 | — |
| 紧急度 | 切换 | `urgency` | 否 | 默认 normal |

### 2.2 提交流程

```
用户填写表单 → 点击"发起议题"
  → POST /api/discussion/create-topic
  → 成功 → 自动 POST /api/discussion/confirm-topic（如果用户选择直接开始）
         或跳转到待确认页（如果用户选择稍后确认）
  → 跳转到 /discussion/{session_id}
```

### 2.3 来自执行的预填

当从通知"你有待确认的议题"进入时，表单预填：
- `title`: 系统生成的标题
- `question`: 阻塞原因
- `background`: 来源任务信息
- `expected_output_type`: "decision"
- 用户可修改所有字段后确认

---

## 3. 会议页

### 3.1 数据轮询

```typescript
// 每 3 秒轮询（seating 阶段）
// 进入 deliberating 后降低到每 5 秒
// v2 切换为 WebSocket

// 注意：这些请求命中 Landing 代理层（landing/server.js），不是浏览器直连 Matrix API。
// Landing 代理负责注入 X-Caller-ID 头部（见铸形层 KERNEL.md §4.2 认证模型）。
const poll = async () => {
  const data = await fetch(`/api/discussion/get-session?session_id=${id}`);
  setSession(data);
};

useInterval(poll, session.status === 'seating' ? 3000 : 5000);
```

### 3.2 页面区块与数据绑定

| 区块 | 组件 | 数据字段 | 更新频率 |
|------|------|---------|---------|
| 议题区 | `TopicBar` | `session.topic.*` | 静态 |
| 席位区 | `SeatPanel` | `session.seats[]` | 每次轮询 |
| 阶段进度 | `PhaseProgress` | `session.current_phase`, `round_count`, `revision_count` | Phase 变化时 |
| 讨论区 | `SpeechList` | `session.speeches[]` | 每次轮询追加 |
| 收敛面板 | `ConvergencePanel` | `session.convergence` | Phase 变化时 |
| 动作区 | `ActionBar` | `session.available_actions[]` | 每次轮询 |
| 暂停遮罩 | `PauseOverlay` | `session.status === 'paused'` | 状态变化时 |

### 3.3 动作提交

所有用户操作通过 `ActionBar` 按钮触发：

```typescript
const handleAction = async (action: Action) => {
  if (action.requiresConfirmation) {
    const reason = await showConfirmDialog(action.confirmMessage);
    if (!reason) return;
    action.payload.override_reason = reason;
  }

  switch (action.id) {
    case 'speak':
      await post('/api/discussion/speak', { session_id, lease_id, content: inputText });
      break;
    case 'advance_phase':
      await post('/api/discussion/advance-phase', { session_id, lease_id, target_phase: action.target, reason: action.reason });
      break;
    case 'submit_confirmation':
      await post('/api/discussion/submit-confirmation', { session_id, lease_id, stance, reason });
      break;
    default:
      // owner_id 由服务端从 X-Caller-ID 头部确定，不在请求体中传
      await post('/api/discussion/owner-action', { session_id, action: action.id, ...action.payload });
  }
  poll(); // 立即刷新
};
```

---

## 4. 结论页

### 4.1 进入条件

当 `session.status` 变为 `resolved` 或 `escalated` 时，自动跳转到结论页。

### 4.2 渲染模板

```html
<div class="resolution-page">
  <!-- 1. 议题回顾（始终显示） -->
  <section class="topic-recap">
    <h1>{{ resolution.topic.title }}</h1>
    <p class="question">{{ resolution.topic.question }}</p>
    <span class="badge">{{ resolution.topic.expected_output_type_display }}</span>
  </section>

  <!-- 2. 结论类型标签（始终显示） -->
  <div class="resolution-type">
    <span class="badge {{ resolution.resolution_type }}">
      {{ resolution.resolution_type_display }}
    </span>
    <!-- 意图对齐提示（条件显示） -->
    <span v-if="!resolution.intent_alignment.aligned" class="warning">
      {{ resolution.intent_alignment.note }}
    </span>
  </div>

  <!-- 3. 共识点（consensus_points 非空时） -->
  <section v-if="resolution.consensus_points?.length" class="consensus">
    <h2>达成共识的点</h2>
    <ul>
      <li v-for="point in resolution.consensus_points">{{ point }}</li>
    </ul>
  </section>

  <!-- 4. 分歧点（divergence_points 非空时） -->
  <section v-if="resolution.divergence_points?.length" class="divergence">
    <h2>仍有分歧的点</h2>
    <div v-for="d in resolution.divergence_points" class="divergence-item">
      <p>{{ d.point }}</p>
      <div v-for="pos in d.positions" class="position">
        <strong>{{ pos.seat_role_display }}:</strong> {{ pos.reason }}
      </div>
    </div>
  </section>

  <!-- 5. 各席位表态（seat_confirmations 非空时） -->
  <section v-if="resolution.seat_confirmations?.length" class="confirmations" collapsible>
    <h2>各席位表态</h2>
    <div v-for="c in resolution.seat_confirmations" class="confirmation">
      <span class="role">{{ c.display_name }}</span>
      <span class="stance {{ c.stance }}">{{ c.stance_display }}</span>
      <p>{{ c.reason }}</p>
    </div>
  </section>

  <!-- 6. 升级说明（escalated 时） -->
  <section v-if="resolution.escalation_reason" class="escalation">
    <h2>升级说明</h2>
    <p>{{ resolution.escalation_reason }}</p>
    <span class="badge">{{ resolution.escalation_source }}</span>
  </section>

  <!-- 7. 风险（非空时） -->
  <section v-if="resolution.risks?.length" class="risks">
    <h2>识别到的风险</h2>
    <ul><li v-for="r in resolution.risks">{{ r }}</li></ul>
  </section>

  <!-- 8. 待验证假设（非空时） -->
  <section v-if="resolution.assumptions?.length" class="assumptions">
    <h2>待验证假设</h2>
    <ul><li v-for="a in resolution.assumptions">{{ a }}</li></ul>
  </section>

  <!-- 9. 下一步行动（非空时） -->
  <section v-if="resolution.action_items?.length" class="actions">
    <h2>下一步行动</h2>
    <div v-for="item in resolution.action_items" class="action-item">
      <p>{{ item.description }}</p>
      <span class="priority">{{ item.priority }}</span>
      <button v-if="item.can_convert_to_task && resolution.human_reviewed"
              @click="convertToTask(item)">
        转为执行任务
      </button>
    </div>
  </section>

  <!-- 10. 会议统计（展开区） -->
  <section class="stats" collapsible>
    <p>讨论轮次：{{ resolution.rounds_used }} 轮 · 草案修订：{{ resolution.revisions_used }} 次</p>
    <p>结论时间：{{ formatDate(resolution.finalized_at) }}</p>
  </section>

  <!-- 11. 证据链（展开区） -->
  <section v-if="resolution.evidence_chain?.length" class="evidence" collapsible>
    <h2>引用的证据</h2>
    <ul><li v-for="e in resolution.evidence_chain">{{ e }}</li></ul>
  </section>

  <!-- 12. 审阅按钮（仅纯 AI 会议：human_reviewed=false 时显示） -->
  <!-- 如果 Owner 入座参与了讨论，finalize 时自动 human_reviewed=true，此栏不显示 -->
  <div v-if="!resolution.human_reviewed" class="review-bar">
    <button @click="reviewResolution" class="primary">确认审阅</button>
    <p class="hint">这是一场纯 AI 会议。审阅后可将下一步行动转为执行任务</p>
  </div>

  <!-- 13. 升级后续操作（escalated 且 isOwner 时） -->
  <div v-if="resolution.resolution_type === 'escalated' && isOwner" class="escalation-actions">
    <button @click="ownerAction('escalation_adjudicate')">直接裁决</button>
    <button @click="ownerAction('escalation_reopen')">发起更高权限讨论</button>
    <button @click="ownerAction('escalation_shelve')">搁置</button>
  </div>
</div>
```

### 4.3 独立性验证

结论页必须满足显义层质量标准 §7.5："哪怕不看讨论过程，只看结论页，也能明白原问题/达成了什么/没达成什么/接下来怎么办"。

验证方法：直接访问 `/discussion/{session_id}/resolution`（不经过会议页），页面应完整可读。

---

## 5. 通知集成

### 5.1 通知数据结构

```typescript
interface Notification {
  notification_id: string;
  type: 'discussion_event';
  event: string;        // 见成路 §2.1 触发事件列表
  session_id: string;
  topic_title: string;
  message: string;
  priority: 'high' | 'medium' | 'low';
  actions: NotificationAction[];
  read: boolean;
  created_at: string;
}

interface NotificationAction {
  label: string;
  route: string;                        // 前端路由跳转，如 /discussion/inst-xxx
  action_url?: string;                  // 后端 API（可选，用于通知内直接操作）
  payload?: Record<string, any>;        // action_url 的请求体
}
```

### 5.2 通知入口

**v1 简化**：不实现独立通知服务。前端通过 `get-session` 轮询感知状态变化（`user_status` / `user_status_detail` 变化时弹出 toast 提示）。

- 会议状态变为 `needs_action` → toast "需要你处理"
- 会议状态变为 `needs_followup` → toast "需要你跟进"
- 会议状态变为 `finished` → toast "会议已结束"

v2：独立通知铃铛 + `/api/notifications/unread` + WebSocket。

---

## 6. 不在本文档范围

- 后端 API 实现（行世·入世 `KERNEL.md`）
- 组件 CSS/动效实现（行世·成相 `APPEARANCE.md`）
- 用户认证/权限系统（平台层）
- 国际化（v2）
