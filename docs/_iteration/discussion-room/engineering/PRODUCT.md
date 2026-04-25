# Discussion Room：铸形层·产品（成路）

Version: `v0.3`
Date: `2026-03-31`
Status: `Draft — 铸形层·产品（v0.3: 认证头替代 owner_id + 通知 v1 简化为轮询 + 升级后续动作调用链）`
Owner: `Matrix post-v1`
Layer: `铸形层（成路·产品工程层）`
Related: `../construction/PRODUCT.md v0.5（构界层·显义）, KERNEL.md v0.5（铸形层·成器）`
Relation: `显义定名 → 成路落地（翻译为工程路径）`

---

## 0. 本文档的位置

> **构界定法，铸形成器，行世为体。**

铸形层三份文档互相约束、互相促进、互相校正：

- **成路约束成器**：用户路径需要的数据如果 API 没返回，成器必须补充
- **成器约束成路**：成路的调用链不能假设不存在的端点或字段
- **成场校正成路**：如果界面动作区需要的操作成路没定义，成路必须补充

成路层把显义层的产品语言翻译成可实现的工程路径。不重新定义用户概念——那是显义层的事。只回答：

- 用户主流程如何映射到 API 调用链？
- 通知在哪触发、发给谁、格式是什么？
- 结论页的数据 schema 和渲染规则是什么？
- 6 种用户可见状态如何从 11 个内核状态计算？

---

## 1. 用户路径 → API 调用链

### 1.1 发起议题

```
用户填写议题表单 → 前端调用
  POST /api/discussion/create-topic
    → 返回 topic_id, status: pending_confirmation
  → 用户点击"确认发起"
  POST /api/discussion/confirm-topic
    → 内部：create discussion task → accept task → CreateDiscussionSession（独立方法，不走 enter-room）
    → 返回 session_id, status: seating
  → 前端跳转到会议页
```

**表单字段映射**：

| 用户看到的 | API 字段 | 必填 |
|-----------|---------|------|
| 问题是什么 | `question` | 是 |
| 标题 | `title` | 是 |
| 背景说明 | `background` | 否 |
| 不讨论什么 | `constraints[]` | 否 |
| 期望结论类型 | `expected_output_type` | 是（下拉：做决定/给建议/评风险） |
| 已有材料 | `evidence_refs[]` | 否（文件上传或链接） |
| 紧急度 | `urgency` | 否（默认 normal） |

### 1.2 等待就绪

```
前端进入会议页 → 轮询
  GET /api/discussion/get-session?session_id=xxx
    → 返回 status, seats[], current_phase
  → 当 status 变为 deliberating（API 层公开名，内部存储为 running）
  → 前端切换到讨论视图
```

**轮询策略**：seating 阶段每 3 秒轮询一次。进入 deliberating 后切换为 WebSocket 或 SSE（v2）。

**状态名称约定**：API 层始终返回公开名称（seating/deliberating/concluding/resolved/escalated/cancelled 等），不暴露内部存储值（running/completed）。服务层在 get-session 响应中做翻译。

**席位状态渲染**：从 `seats[]` 中读取每个 seat 的 `seat_role`、`status`、`readiness.level`，映射为显义层定义的 5 种视觉状态（已就绪/准备中/发言中/暂时无法发言/空缺）。

### 1.3 参与讨论

```
发言：
  POST /api/discussion/speak
    body: { session_id, lease_id, content, evidence_ref? }
    → 返回 speech_id, timestamp

Phase 推进（仅主持席）：
  POST /api/discussion/advance-phase
    body: { session_id, lease_id, target_phase, reason }
    → 返回 current_phase, round_count, revision_count
    → 前端更新阶段进度条

表态（Confirming 阶段）：
  POST /api/discussion/submit-confirmation
    body: { session_id, lease_id, stance, reason }
    → 返回 confirmation_id
```

### 1.4 Owner 治理动作

```
POST /api/discussion/owner-action
  // owner 身份由 X-Caller-ID 头部确定，不在 body 中传
  body: { session_id, action, ...action_specific_fields }

动作映射：
  暂停 → action: "pause"
  恢复 → action: "resume"
  取消 → action: "cancel"
  追加轮次 → action: "extend_rounds", extend_amount: N
  接受分歧 → action: "accept_split", override_reason: "..."（decision 型必填）
  转交处理 → action: "escalate"
  审阅结论 → action: "review_resolution", review_confirmed: true

  // 升级后续动作（escalated 状态下 Owner 可用）：
  直接裁决 → action: "escalation_adjudicate", adjudication_decision: "..."
  发起更高权限讨论 → action: "escalation_reopen", reopen_room_definition_id: "..."
  搁置 → action: "escalation_shelve", shelve_reason: "..."
```

### 1.5 结论消费

```
会议结束后 → 前端跳转到结论页
  GET /api/discussion/get-session?session_id=xxx
    → 返回 status: resolved, resolution: {...}

审阅：
  POST /api/discussion/owner-action
    body: { action: "review_resolution", review_confirmed: true }
    → resolution.human_reviewed = true

流转执行：
  对每个 action_item:
    POST /api/admin/create-task
    POST /api/admin/accept-task
```

---

## 2. 通知系统

### 2.1 通知触发点

| 触发事件 | 通知对象 | 通知内容 | 优先级 |
|---------|---------|---------|--------|
| Topic 待确认（执行回流） | Owner | "你有一个待确认的议题：{title}" | 高 |
| 所有席位就绪 | Owner + 所有入座者 | "会议已开始：{title}" | 中 |
| 配座超时 | Owner | "会议无法组建：{title}" | 高 |
| Phase 切换 | 所有入座者 | "会议进入{phase_name}阶段" | 低 |
| 被点名发言 | 被点名席位 | "轮到你发言了" | 中 |
| 进入 Confirming | 所有有发言权席位 | "请对结论草案表态" | 高 |
| 轮次即将用完 | Owner | "讨论轮次即将用完（剩余 {N}）" | 中 |
| 轮次耗尽（stalled） | Owner | "讨论轮次已用完，需要你处理" | 高 |
| 未达成一致（no_consensus） | Owner | "各方未达成一致，需要你裁决" | 高 |
| 会议卡死（paused by system） | Owner | "会议遇到问题，需要你处理" | 高 |
| 会议结束（resolved） | Owner + 所有入座者 | "会议已结束：{title}" | 中 |
| 升级处理（escalated） | Owner | "会议需要你跟进：{title}" | 高 |
| 纯 AI 会议待审阅 | Owner | "会议已结束，请审阅结论" | 高 |

### 2.2 通知格式

v1 统一为 JSON 消息，存入通知队列表（或直接推送）：

```jsonc
{
  "notification_id": "notif-xxx",
  "recipient_id": "user-xxx",
  "type": "discussion_event",
  "event": "stalled",           // 对应触发事件
  "session_id": "inst-xxx",
  "topic_title": "...",
  "message": "讨论轮次已用完，需要你处理",
  "priority": "high",
  "actions": [                  // 可执行的下一步（显义层 §7.3 要求）
    {"label": "追加轮次", "route": "/discussion/inst-xxx", "action_url": "/api/discussion/owner-action", "payload": {"action": "extend_rounds"}},
    {"label": "结束会议", "route": "/discussion/inst-xxx", "action_url": "/api/discussion/owner-action", "payload": {"action": "cancel"}}
  ],
  "created_at": "..."
}
```

### 2.3 通知渠道

v1：通知数据写入 `execution_event_logs`（event_type = 'discussion_notification'），前端通过 `GET /api/discussion/get-session` 的轮询间接感知状态变化。**v1 不实现独立的通知端点**——`/api/notifications/unread` 是 v2 范围。前端通过 `user_status` 和 `user_status_detail` 的变化驱动 UI 提示。v2：独立通知服务 + WebSocket 推送 + 邮件。

---

## 3. 结论页 Schema

### 3.1 结论页数据结构

从 `GET /api/discussion/get-session` 返回的 resolution 对象渲染：

```jsonc
{
  "resolution_id": "res-xxx",
  "topic": {
    "title": "...",
    "question": "...",
    "expected_output_type": "decision",
    "expected_output_type_display": "做一个决定"  // 服务端翻译
  },
  "resolution_type": "majority",
  "resolution_type_display": "多数同意",    // 服务端翻译
  "intent_alignment": {                     // 意图轴 vs 结果轴对齐
    "aligned": true,
    "note": null                            // 不对齐时："此议题期望做决定，但未能达成一致"
  },
  "consensus_points": ["..."],
  "divergence_points": [
    {"point": "...", "positions": [{"seat_role": "expert", "seat_role_display": "专家", "stance": "...", "reason": "..."}]}
  ],
  "seat_confirmations": [
    {"seat_role": "chair", "display_name": "主持人", "stance": "agree", "stance_display": "同意", "reason": "..."}
  ],
  "risks": ["..."],
  "assumptions": ["..."],
  "action_items": [
    {"description": "...", "priority": "high", "can_convert_to_task": true}
  ],
  "rounds_used": 3,
  "revisions_used": 1,
  "human_reviewed": false,
  "escalation_reason": null,          // escalated 时填充
  "escalation_source": null,          // escalated 时填充：no_consensus / paused_capability / paused_owner
  "evidence_chain": ["..."],
  "created_at": "...",
  "finalized_at": "..."
}
```

### 3.2 结论页渲染规则

| 区块 | 显示条件 | 数据来源 |
|------|---------|---------|
| 议题回顾 | 始终显示 | `topic.title` + `topic.question` |
| 结论类型标签 | 始终显示 | `resolution_type_display` |
| 意图对齐提示 | `intent_alignment.aligned == false` | `intent_alignment.note` |
| 达成共识的点 | `consensus_points` 非空 | `consensus_points[]` |
| 仍有分歧的点 | `divergence_points` 非空 | `divergence_points[]` + 各席位立场 |
| 各席位表态 | `seat_confirmations` 非空时显示（escalated 可能无表态数据） | `seat_confirmations[]` |
| 风险 | `risks` 非空 | `risks[]` |
| 待验证假设 | `assumptions` 非空 | `assumptions[]` |
| 下一步行动 | `action_items` 非空 | `action_items[]` + 转执行按钮 |
| 审阅按钮 | `human_reviewed == false` | → 调用 owner-action(review_resolution) |
| 证据链 | 展开区 | `evidence_chain[]` |

### 3.3 结论页独立性检验

显义层质量标准 §7.5 要求结论页可独立成立。渲染规则确保：

- 议题回顾始终在顶部（不依赖讨论过程上下文）
- 结论类型用自然语言（"多数同意"而非 "majority"）
- 分歧点含各方立场和理由（不需要看讨论记录就能理解）
- 下一步行动含优先级和转执行入口

---

## 4. 用户可见状态计算

### 4.1 状态映射函数

服务端在 `get-session` 响应中返回 `user_status`（6 种）和 `user_status_detail`：

```go
func computeUserStatus(dbStatus string, sessionType string) (userStatus, detail string) {
    if sessionType != "discussion" {
        return // 执行车间不走此逻辑
    }
    switch dbStatus {
    case "seating":
        return "preparing", "会议正在组建，等人到齐"
    case "running":
        return "in_progress", "" // detail 由 current_phase 补充
    case "concluding":
        return "in_progress", "结论确认中"
    case "extended":
        return "in_progress", "已追加轮次，继续讨论"
    case "paused":
        return "needs_action", "会议已暂停，等待处理"
    case "stalled":
        return "needs_action", "讨论轮次已用完"
    case "no_consensus":
        return "needs_action", "各方未达成一致"
    case "completed":
        return "finished", "会议已结束"
    case "escalated":
        return "needs_followup", "需要你跟进"
    case "seat_failed", "cancelled":
        return "closed", "会议已关闭"
    default:
        return "unknown", ""
    }
}
```

### 4.2 前端状态渲染

| user_status | 显示文案 | 颜色语义 | 动作区 |
|-------------|---------|---------|--------|
| `preparing` | 准备中 | 灰/蓝 | 等待 / 取消 |
| `in_progress` | 进行中 | 绿 | 参与 / 观察 |
| `needs_action` | 需要你处理 | 橙 | 对应治理动作 |
| `finished` | 已结束 | 完成色 | 审阅 / 转执行 |
| `needs_followup` | 需要你跟进 | 橙/红 | 裁决 / 发起新讨论 / 搁置 |
| `closed` | 已关闭 | 灰 | 查看记录 / 重新发起 |

---

## 5. 来自执行车间的议题

### 5.1 回流路径工程化

当执行车间 `finish-node` 检测到 `discussion_required` flag：

```
1. 系统自动调用 POST /api/discussion/create-topic
   body: {
     title: "执行阻塞：{node_id}",
     question: "执行阻塞：{blocking_reason}",
     background: "来自任务 {task_id}，节点 {node_id}",
     constraints: [],
     expected_output_type: "decision",     // 执行回流默认需要决定
     source_task_id: "{task_id}",
     owner_id: "{task.requester_id}",
     urgency: "urgent"
   }
2. 通知 Owner："你有一个待确认的议题"
3. Owner 通过 confirm-topic 确认（confirm-topic 支持携带覆盖字段，
   Owner 可在确认时修改 title/question/background/expected_output_type）
4. 或直接 confirm-topic 不做修改
```

### 5.2 结论流转执行

当 Owner 审阅结论并确认 action_items：

```
对每个 action_item:
  POST /api/admin/create-task
    body: {
      task_type: "{derived_from_room}",
      requester_id: "{owner_id}",
      input_payload: {
        source_resolution_id: "{resolution_id}",
        action_description: "{action_item.description}",
        priority: "{action_item.priority}"
      }
    }
  POST /api/admin/accept-task
    body: { task_id: "{new_task_id}", room_definition_id: "{execution_room_id}" }
```

---

## 6. 不在本文档范围

- 内核数据模型和状态机实现（铸形·成器 `KERNEL.md`）
- 组件设计与布局工程（铸形·成场 `APPEARANCE.md`）
- 产品概念定义和翻译表（构界·显义 `../construction/PRODUCT.md`）
- WebSocket/SSE 实时推送（v2）
