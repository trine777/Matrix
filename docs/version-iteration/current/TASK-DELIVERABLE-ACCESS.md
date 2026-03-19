# Task Deliverable Access

Version: `v0.3`
Date: `2026-03-19`
Status: `Proposed`
Owner: `Matrix post-v1`

---

## 1. 背景

当前 Matrix 已经具备：

- task 执行
- artifact 产出
- review 审核

但用户在任务完成后，仍然缺少一个稳定的系统入口去拿"最终成品"。

当前问题不是缺交付资产包，而是缺一个系统能力：

`给定 task_id，系统能直接返回最终成品及其审核/版本信息，并支持下载使用。`

---

## 2. 本期目标

把这条需求收成一个系统迭代需求，而不是资产打包需求。

本期只做：

- task 粒度的最终成品获取
- 用户可下载成品
- 返回最小版本/审核信息
- 提供最小历史版本入口

本期不做：

- 交付胞式上线
- 交付资产包发布
- 多 Room 通用交付链
- 主 workflow 改造

---

## 3. 用户故事

### 3.1 获取成品

作为任务发起人或审核人，我希望给定 `task_id` 就能直接获取最终成品，而不是再去查 artifact 表或手工摘 JSON。

### 3.2 下载成品

作为成品使用者，我希望能直接下载最终成品，用于发布、存档或外部流转。

### 3.3 查看版本与审核状态

作为使用者，我希望知道：

- 当前成品来自哪个 revision
- 何时生成
- 是否已审核通过

### 3.4 查看历史入口

作为使用者，我希望至少能看到该 task 的历史交付版本入口。

---

## 4. 本期范围

### 4.1 必须支持

1. `task 粒度 get`
   - 给定 `task_id` 获取最终成品

2. `下载`
   - 用户可下载最终成品

3. `版本号 / 时间`
   - 返回 `artifact_revision`
   - 返回 `generated_at`
   - 若存在则返回 `approved_at`

4. `审核信息`
   - 返回 review decision / reviewer / score 等最小审核信息

5. `历史版本入口`
   - 返回当前 task 的历史交付记录列表

### 4.2 本期不做

1. 不做交付胞式上线
2. 不做前端复杂预览器
3. 不做版本 diff
4. 不做 CMS 一键发布
5. 不做跨 Room 统一交付协议

---

## 5. 系统定位

这条需求是：

- `系统读接口`
- `review 后成品访问能力`

不是：

- 工坊资产锻造需求
- 房间交付链重构需求
- 多 Room 交付胞式需求

因此当前主实现应优先落在：

- `review / deliverable read path`

而不是：

- `skills / cells / nodes / bundle`

---

## 6. 最小接口目标

本期目标接口：

- `GET /api/review/deliverable/{task_id}`

该接口返回：

```json
{
  "task_id": "task-seo-004",
  "status": "approved",
  "final_artifact": {
    "artifact_id": "art-xxx",
    "artifact_type": "content",
    "artifact_revision": 1,
    "content": { "..." },
    "content_hash": "sha256...",
    "generated_at": "2026-03-19T..."
  },
  "review_info": {
    "decision": "approved",
    "reviewer_id": "reviewer-001",
    "approved_at": "2026-03-19T...",
    "score": 42
  },
  "version_info": {
    "revision_round": 1,
    "max_revision_rounds": 3
  },
  "history": [
    {
      "revision_round": 1,
      "artifact_id": "art-xxx",
      "artifact_revision": 1,
      "generated_at": "2026-03-19T...",
      "review_decision": "approved"
    }
  ]
}
```

字段说明：

- `final_artifact.artifact_type`：返回原始 artifact 的类型（由 Agent 提交时声明），本端点不引入新类型
- `final_artifact.content`：原始 artifact 的完整 content，不做二次包装
- `review_info`：当 task 处于 `pending_review` 状态时为 `null`（尚未审核）
- `approved_at`：取自 `review_records.created_at`（当 decision=approved 时）
- `history[].review_decision`：该 revision round 的审核结果（`approved` / `rejected` / `force_select`），未审核时为 `null`
- `history`：per revision round 的 final-node artifact，不包含节点内 retry 中间产物

---

## 7. 最终成品解析规则

```
1. 若 review 明确 selected_artifact_id → 以该 artifact 为准
2. 否则：
   a. 找到该 task 的最新 completed instance
   b. 查该 instance 绑定的 workflow 的 steps
   c. 找到 is_final=true 的 step 对应的 node_template_id
   d. 取该 node 的最新 revision artifact
3. 历史版本：按 revision round 聚合，每轮取 is_final 节点的最终 artifact
```

说明：

- 用 `is_final=true` 定位最终节点，而非硬编码 `node-deliver`，确保任何 Room 都能用
- 不展开节点内 retry 历史

---

## 8. 实现前提

本端点依赖以下查询能力，当前 ReviewStore 尚未提供，需要在实现阶段新增：

| 查询 | 当前状态 | 需要新增 |
|------|---------|---------|
| 读最新 review 的 `selected_artifact_id` | `ListReviewsByTask` 返回 ReviewInfo，不含 selected_artifact_id | 扩展 ReviewInfo 或新增查询 |
| 读 workflow steps 的 `is_final` 标记 | 无现成查询（evolve 内部有，但未暴露给 review） | 新增 `GetWorkflowSteps(workflow_template_id)` |
| 读 artifact 完整 content | `ListArtifactsByInstance` 只返回 ArtifactSummary（无 content） | 新增 `GetArtifactContent(artifact_id)` |
| 读 review_records.created_at 作为 approved_at | `ListReviewsByTask` 已返回 created_at | 已有，可直接使用 |

这些是实现层面的前提，不改现有接口语义，只新增 store 查询方法。

---

## 9. 验收标准

| ID | 标准 |
|----|------|
| A1 | 对 `pending_review` / `approved` / `closed` 的 task，`GET /api/review/deliverable/{task_id}` 返回最终 artifact 的完整 content |
| A2 | 响应包含 `artifact_revision`、`generated_at` |
| A3 | 响应包含审核信息（`decision`、`reviewer_id`、`score`）；`pending_review` 时 `review_info` 为 `null` |
| A4 | 响应包含 `history` 数组，每条含 `review_decision`（该轮审核结果，非 task 状态） |
| A5 | `final_artifact.content` 为原始 artifact content，不引入新的 artifact_type 或二次包装 |
| A6 | 返回的 content 可直接作为文件内容下载 |
| A7 | 只读不写，不改现有 review 状态机语义 |

---

## 10. 成功标准

如果用户在一个 SEO task 完成后，能通过一个 task 粒度系统入口拿到最终文章并下载使用，而不再需要手工查 artifact 细节，这条需求就成立。

---

## 11. 后续关系

交付胞式资产不是本期主线，但可以作为后续能力储备。

它的定位改为：

- 后续多 Room 协同交付时复用
- 后续复杂交付包装时启用

不再作为本期主需求的实现前提。
