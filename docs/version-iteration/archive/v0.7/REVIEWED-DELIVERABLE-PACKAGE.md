# Reviewed Deliverable Package

Version: `v0.4`
Date: `2026-03-19`
Status: `Parked — superseded by TASK-DELIVERABLE-ACCESS`
Owner: `Matrix post-v1`

---

## 1. 文档状态

本文件已降级为背景草案。

当前主需求已切换为：

- [TASK-DELIVERABLE-ACCESS.md](./TASK-DELIVERABLE-ACCESS.md)

原因：

- 当前真正要做的是 task 粒度最终成品获取与下载
- 不是交付胞式/资产包主线

本文件保留，作为后续多 Room 交付胞式的背景参考。

---

## 2. 原始背景

当前 Matrix 在任务执行完成后，已经可以产生 `artifact`，并进入 `pending_review` → `approved` → `closed`。但用户无法直接获取最终成品——需要查 DB 或从 JSON 里手工摘正文。

核心场景：**文章发布生产后，可下载。**

---

## 3. 原始拆分与决策

### 2.1 本期做：GET deliverable 端点

新增一个只读 API 端点，直接返回最终成品内容。

**端点**：`GET /api/review/deliverable/{task_id}`

**返回**：

```json
{
  "task_id": "task-seo-004",
  "status": "approved",
  "final_artifact": {
    "artifact_id": "art-xxx",
    "artifact_type": "delivery_package",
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
      "status": "approved"
    }
  ]
}
```

**定位最终成品的规则**：

1. 找 task 的 latest completed instance
2. 在该 instance 中找 `is_final=true` 节点（deliver）的最新 revision artifact
3. 返回完整 content（不是 summary）

**约束**：

- 只读端点，不改任何状态
- 只对 `pending_review` / `approved` / `closed` 状态的 task 可用
- 不改现有 review 状态机语义
- 历史版本定义为 per revision round 的 deliver artifact（不暴露节点内 retry）

### 2.2 暂挂：交付胞式资产

交付胞式（`cell-reviewed-deliverable-package`）已完成编译验证：

- 6 个家族 → 18 skills + 1 cell + 1 node
- Bundle 校验 184/184 PASS
- 本地 deploy + evolve 验证通过（activation_check PASSED）
- 已回退：SEO Room 恢复到 v1 的 4 节点 workflow

**暂挂原因**：当前场景只需要"文章生产后可下载"，不需要走完整的 deliverable workflow。

**后续定位**：作为**多 Room 通用的传输胞式**，当以下场景出现时再启用：

- 跨 Room 交付物需要统一包装格式
- 需要复杂交付操作（多格式导出、水印、签名）
- 需要交付物的独立生命周期管理

已编译的资产保留：

- 编译脚本：`scripts/compile_deliverable_package.py`
- Bundle 产物：`build/reviewed_deliverable_package/`
- 源家族：`灵钉冶坊/成品库/deliverable_forge/`（6 个家族）

---

## 4. 原始验收标准（草案）

| ID | 标准 |
|----|------|
| A1 | `GET /api/review/deliverable/{task_id}` 对 approved/closed task 返回完整 artifact content |
| A2 | 响应包含 `artifact_revision`、`generated_at` |
| A3 | 响应包含 `review_info`（decision、reviewer_id、score） |
| A4 | 响应包含 `history` 数组（per revision round 的 deliver artifact） |
| A5 | 不改现有 review 状态机语义，只读不写 |
| A6 | pending_review 状态也可查询（预览用途） |

---

## 5. 原始成功标准

用户在 SEO 任务完成后，一个 GET 请求拿到文章正文 + 版本信息 + 审核状态，可直接下载使用。
