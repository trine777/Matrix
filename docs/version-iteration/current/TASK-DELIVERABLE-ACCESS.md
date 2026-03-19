# Task Deliverable Access

Version: `v0.7`
Date: `2026-03-19`
Status: `In Implementation`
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
- 定义房间/路径级的交付策略槽位（`Room Deliverable Policy`）

本期不做：

- 交付胞式上线
- 交付资产包发布
- 多 Room 统一交付规则引擎
- 主 workflow 改造
- 基于启发式的全局成品定位规则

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

### 4.1 Phase 1 范围约束

**本期的首个策略实现仅支持 `seo_engine_room` 的 `article_path` 工作流。**

原因：不同 Room 的"可下载成品"含义不同。本期不做全局统一规则，但先把接口壳和房间/路径级交付策略槽位定义出来，再用 `seo_engine_room/article_path` 落第一份策略。

### 4.2 必须支持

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

### 4.3 本期不做

1. 不做交付胞式上线
2. 不做前端复杂预览器
3. 不做版本 diff
4. 不做 CMS 一键发布
5. 不做跨 Room 统一交付协议
6. 不做表达式/DSL 形式的通用 selector 引擎

---

## 5. 系统定位

这条需求是：

- `系统读接口`
- `review 后成品访问能力`
- `房间/路径级交付策略槽位`
- `Phase 1 首个策略实现限定在 seo_engine_room/article_path`

不是：

- 工坊资产锻造需求
- 房间交付链重构需求
- 多 Room 交付胞式需求
- 全局统一成品选择规则

---

## 6. 接口壳与策略槽位

本期目标接口：

- `GET /api/review/deliverable/{task_id}`
- `GET /api/review/deliverable/{task_id}/download`（Phase 1 可与上者共用同一定位结果）

### 6.1 通用接口壳

接口壳对所有 Room 通用，但**成品如何定位**由 Room/Path 策略决定。

无 deliverable policy 的 Room，端点 fallback 到 `is_final` 节点 artifact（兼容旧行为，deliverable 和 deliver_meta 指向同一个 artifact）。

### 6.2 Room Deliverable Policy

真正要沉淀的不是 SEO 规则本身，而是：

`Room Deliverable Policy`

建议的策略槽位如下：

```yaml
deliverable_policies:
  article_path:
    deliverable_selector:
      artifact_role: downloadable
    preview_selector:
      artifact_role: preview
    meta_selector:
      artifact_role: meta
    downloadable_artifact_roles:
      - downloadable
    meta_artifact_roles:
      - meta
    default_export_formats:
      - markdown
      - json
```

约束：

- `policy` 作用范围是 `room + path`
- Phase 1 只定义这个槽位，不做通用 DSL / 表达式引擎
- SEO 房间先用内部显式映射实现这份策略，后续再沉淀到 room definition

维护边界：

- `deliverable_policies[path_id]` 的**配置值**由 `room_definition` 维护，并跟随 room version 演化、发布、回滚
- policy 的**语法规则与允许值**由 Matrix 系统协议维护，例如：
  - `selector.by` 可取哪些值
  - `field` 如何解释
  - `default_export_formats` 允许哪些格式
  - `selected_artifact_id` 的覆盖条件如何校验
- Room 可以填策略值，但不发明新的 selector 语法

### 6.3 SEO Phase 1 的策略实现

在 `seo_engine_room/article_path` 中，当前策略等价于：

- `node-article-write` -> `downloadable`
- `node-article-write` -> `preview`
- `is_final` 节点（当前是 `node-deliver`） -> `meta`

也就是：

- `deliverable` = 正文内容
- `deliver_meta` = 交付元信息

该接口返回：

```json
{
  "task_id": "task-seo-004",
  "status": "approved",
  "deliverable": {
    "artifact_id": "art-xxx",
    "node_id": "node-article-write",
    "artifact_type": "article_content",
    "artifact_revision": 2,
    "content": { "article_draft": "# 完整文章正文...", "final_output": "..." },
    "content_hash": "sha256...",
    "generated_at": "2026-03-19T..."
  },
  "deliver_meta": {
    "artifact_id": "art-yyy",
    "node_id": "node-deliver",
    "artifact_type": "delivery_package",
    "artifact_revision": 1,
    "content": { "primary_output": {"title": "...", "seo_score": 92, "publish_ready": true} },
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
      "artifact_revision": 2,
      "generated_at": "2026-03-19T...",
      "review_decision": "approved"
    }
  ]
}
```

字段说明：

两个端点的区别：

- `GET /api/review/deliverable/{task_id}`：返回上述完整 JSON 结构
- `GET /api/review/deliverable/{task_id}/download`：直接返回 `deliverable.content` 中的正文作为文件下载（`Content-Type: text/markdown`，`Content-Disposition: attachment`）

字段说明：

- `deliverable`：**可下载的成品 artifact**——由当前 room/path 的 deliverable policy 选出
- `deliver_meta`：交付元信息 artifact，由当前 room/path 的 meta policy 选出
- `review_info`：当 task 处于 `pending_review` 状态时为 `null`（尚未审核）
- `approved_at`：取自 `review_records.created_at`（当 decision=approved 时）
- `history[].review_decision`：该 revision round 的审核结果，未审核时为 `null`

---

## 7. 最终成品定位规则

### 设计约束

"可下载成品"和"is_final 节点 artifact"不是同一个概念：

- `node-article-write`：产出正文（`article_draft` + `final_output`）
- `node-deliver`：产出交付元信息（`primary_output: {title, seo_score, ...}`）

成品定位不能用启发式规则（如"content 最大的 artifact"），因为这在非 SEO Room 中不成立。

### Phase 1 规则（SEO 的首个策略实现）

```
1. 若 review 有 selected_artifact_id：
   a. 校验该 artifact 属于 task 的最新 completed instance
   b. 校验该 artifact 命中当前 path 的 deliverable policy
      （Phase 1 等价于 node_id == node-article-write）
   c. 两者都通过 → 作为 deliverable
   d. 任一不通过 → fall through 到规则 2

2. 默认定位：
   a. 找到该 task 的最新 completed instance
   b. 按 deliverable policy 选出正文 artifact
      （Phase 1 等价于取 node-article-write 节点的最新 revision artifact）
   c. 按 meta policy 选出交付元信息 artifact
      （Phase 1 等价于取 is_final=true 节点的 artifact）

3. 历史版本：
   按 revision round 聚合，每轮取 deliverable policy 命中的 artifact
   （Phase 1 等价于 node-article-write 的最终 artifact）
```

**Phase 1 内部仍会显式映射 `node-article-write`，但它属于 SEO 策略实现，不宣称为 Matrix 全局规则。**

### Phase 2 方向（后续）

在 Room/Path 层正式落 `deliverable_policy`，并在 Node 定义中引入 `deliverable_role` 标记：

```yaml
# 未来的 node 定义扩展
node_template_id: node-article-write
deliverable_role: primary_content    # ← 新增

node_template_id: node-deliver
deliverable_role: meta               # ← 新增
```

有了显式标记后，成品定位规则变为：
- `deliverable` = 取 `deliverable_role: primary_content` 的节点 artifact
- `deliver_meta` = 取 `deliverable_role: meta` 的节点 artifact

这样任何 Room 都能填自己的策略，不需要启发式。

---

## 8. 实现前提

| 查询 | 当前状态 | 需要 |
|------|---------|------|
| 读最新 review 的 `selected_artifact_id` | 已实现 `GetLatestReviewFull` | 已有 |
| 读 workflow steps 的 `is_final` 标记 | 已实现 `GetWorkflowStepsRaw` | 已有 |
| 读 artifact 完整 content（按 ID） | 已实现 `GetArtifactByID` | 已有 |
| 读 artifact 完整 content（按 instance+node） | 已实现 `GetFinalArtifact` | 已有（复用，传 node-article-write） |
| 列出 task 所有 completed instance | 已实现 `ListCompletedInstancesByTask` | 已有 |

注意：不再需要 `ListArtifactsByInstanceFull`。Phase 1 直接按 node_id 定位，不需要遍历全量 artifact。

---

## 9. 验收标准

| ID | 标准 |
|----|------|
| A1 | 对 seo_engine_room 的 `pending_review` / `approved` / `closed` task，返回 `node-article-write` 的完整正文 content |
| A2 | 响应包含 `artifact_revision`、`generated_at` |
| A3 | 响应包含审核信息；`pending_review` 时 `review_info` 为 `null` |
| A4 | 响应包含 `history` 数组，每条含 `review_decision` |
| A5 | `deliverable.content` 包含可直接下载的正文，不是交付元信息 |
| A6 | `deliver_meta` 返回 `is_final` 节点的交付元信息 |
| A7 | 只读不写，不改现有 review 状态机语义 |
| A8 | `selected_artifact_id` 须属于 task 的 instance 且命中当前 path 的 deliverable policy，否则 fall through |

---

## 10. 成功标准

如果用户在一个 SEO task 完成后，`GET /api/review/deliverable/{task_id}` 返回的 `deliverable.content` 包含完整文章正文，可直接复制/下载使用，且 `deliver_meta` 单独返回交付元信息，这条需求就成立。

---

## 11. 后续关系

- Phase 2：把 `Room Deliverable Policy` 正式写入 room/path 定义，并引入 `deliverable_role`
- 交付胞式：后续多 Room 协同交付时复用，不作为本期前提
