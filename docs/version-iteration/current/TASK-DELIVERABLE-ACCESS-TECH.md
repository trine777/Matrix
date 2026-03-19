# Task Deliverable Access — 技术方案

Version: `v0.4`
Date: `2026-03-19`
Status: `Ready for implementation`
Owner: `Matrix post-v1`
Depends: `TASK-DELIVERABLE-ACCESS.md v0.3`

---

## 1. 改动清单

| 层 | 文件 | 改动 |
|----|------|------|
| SQL query | `db/query/room_instances.sql` | 新增 `ListCompletedInstancesByTask` |
| sqlc 生成 | `internal/store/postgres/room_instances.sql.go` | 重新生成 |
| Store | `internal/store/postgres/review_store.go` | 新增 4 个方法（包装已有 sqlc query） |
| Service | `internal/service/review.go` | 新增 `GetDeliverable` + 响应类型 |
| HTTP | `internal/api/http/review.go` | 新增路由 `GET /api/review/deliverable/{task_id}` |
| 不改 | 状态机、domain、engine、其他 service、其他 SQL | 零改动 |

---

## 2. 复用已有 vs 新增

| 需要的能力 | 已有 sqlc query | Store 层做什么 |
|-----------|----------------|---------------|
| 按 artifact_id 读完整 artifact（含 content） | `GetArtifact(artifact_id)` → `Artifact` | 包装为 `GetArtifactByID`，映射到 service DTO |
| 按 (instance_id, node_id) 读最新 artifact | `GetLatestArtifact(instance_id, node_id)` → `Artifact` | 包装为 `GetFinalArtifact`，映射到 service DTO |
| 读最新 review（含 selected_artifact_id） | `GetLatestReview(task_id)` → `ReviewRecord` | 包装为 `GetLatestReviewFull`，映射到 service DTO |
| 读 workflow steps | `GetWorkflowTemplate(workflow_template_id)` → `WorkflowTemplate` | 包装为 `GetWorkflowSteps`，只取 `.Steps` |
| 列出 task 的所有 completed instance | **无** | **新增 SQL** + Store 方法 |

结论：**只新增 1 条 SQL query**，其余 3 个 Store 方法是对已有 sqlc query 的包装映射。

---

## 3. 新增 SQL

```sql
-- name: ListCompletedInstancesByTask :many
SELECT * FROM room_instances
WHERE task_id = $1
  AND status = 'completed'
ORDER BY revision ASC;
```

---

## 4. Store 接口扩展

```go
// ReviewStore 新增方法（不改已有方法签名）

GetLatestReviewFull(ctx, taskID) (*ReviewRecordFull, error)
    // 底层调用: q.GetLatestReview(ctx, taskID)
    // 映射 pgtype.Text → string，含 SelectedArtifactID

GetArtifactByID(ctx, artifactID) (*ArtifactFull, error)
    // 底层调用: q.GetArtifact(ctx, artifactID)
    // 映射到含 Content 的 DTO

GetWorkflowSteps(ctx, workflowTemplateID) (json.RawMessage, error)
    // 底层调用: q.GetWorkflowTemplate(ctx, workflowTemplateID)
    // 只返回 .Steps

ListCompletedInstances(ctx, taskID) ([]InstanceInfo, error)
    // 底层调用: q.ListCompletedInstancesByTask(ctx, taskID)  ← 新增的 SQL
```

DTO（复用 service 层已有的 `ArtifactSummary` 模式，新增含 content 的版本）：

```go
type ReviewRecordFull struct {
    ReviewID           string
    Round              int
    Decision           string
    ReviewerID         string
    Score              *float64
    Feedback           string
    SelectedArtifactID string    // 从 pgtype.Text 映射
    CreatedAt          time.Time
}

type ArtifactFull struct {
    ArtifactID       string
    NodeID           string
    ArtifactType     string
    ArtifactRevision int
    Content          json.RawMessage
    ContentHash      string
    CreatedAt        time.Time
}
```

---

## 5. Service 层伪代码

### 错误处理规则

```
必须上抛的错误（DB 故障 → 500）:
  - GetTask
  - GetLatestCompletedInstance（2b 路径）
  - GetArtifactByID / GetFinalArtifact（最终 artifact 读取）
  - GetWorkflowSteps + resolveFinalNode

允许 ErrNotFound → nil 的场景:
  - GetLatestReviewFull: 无 review 时 → review_info = null（正常）
  - ListCompletedInstances: 空列表 → history = []（正常）

不允许静默吞掉的:
  - 非 ErrNotFound 的任何 DB 错误
```

### GetDeliverable

```go
func (s *ReviewService) GetDeliverable(ctx context.Context, taskID string) (*DeliverableResp, error) {
    // 1. 读 task，验证状态
    task, err := s.store.GetTask(ctx, taskID)
    if err != nil { return nil, err }  // 含 ErrNotFound → 404
    if !isDeliverableStatus(task.Status) { return nil, ErrConflict }

    // 2. 定位最终 artifact
    var finalArtifact *ArtifactFull
    var latestReview *ReviewRecordFull

    // 2a. approved/closed 时检查 selected_artifact_id
    if task.Status == "approved" || task.Status == "closed" {
        review, err := s.store.GetLatestReviewFull(ctx, taskID)
        if err != nil && !errors.Is(err, ErrNotFound) { return nil, err }
        latestReview = review
        if review != nil && review.SelectedArtifactID != "" {
            art, err := s.store.GetArtifactByID(ctx, review.SelectedArtifactID)
            if err != nil { return nil, err }  // 必须成功
            finalArtifact = art
        }
    }

    // 2b. fallback: is_final 节点
    if finalArtifact == nil {
        inst, err := s.store.GetLatestCompletedInstance(ctx, taskID)
        if err != nil { return nil, err }  // 必须成功

        finalNodeID, err := s.resolveFinalNode(ctx, inst.WorkflowPath)
        if err != nil { return nil, err }  // 必须成功

        art, err := s.store.GetFinalArtifact(ctx, inst.InstanceID, finalNodeID)
        if err != nil { return nil, err }  // 必须成功
        finalArtifact = art
    }

    // 3. review_info（仅 approved/closed 且轮次匹配）
    var reviewInfo *DeliverableReviewInfo
    if task.Status == "approved" || task.Status == "closed" {
        if latestReview == nil {
            r, err := s.store.GetLatestReviewFull(ctx, taskID)
            if err != nil && !errors.Is(err, ErrNotFound) { return nil, err }
            latestReview = r
        }
        inst, err := s.store.GetLatestCompletedInstance(ctx, taskID)
        if err != nil && !errors.Is(err, ErrNotFound) { return nil, err }
        if latestReview != nil && inst != nil && latestReview.Round == inst.Revision {
            reviewInfo = &DeliverableReviewInfo{
                Decision:   latestReview.Decision,
                ReviewerID: latestReview.ReviewerID,
                ApprovedAt: latestReview.CreatedAt,
                Score:      latestReview.Score,
            }
        }
    }

    // 4. version_info
    room, err := s.store.GetRoomDefinition(ctx, task.MatchedRoomDefinitionID)
    if err != nil && !errors.Is(err, ErrNotFound) { return nil, err }
    maxRevRounds := 3
    if room != nil { maxRevRounds = parseMaxRevisionRounds(room.InstancePolicy) }
    inst, err := s.store.GetLatestCompletedInstance(ctx, taskID)
    if err != nil && !errors.Is(err, ErrNotFound) { return nil, err }
    revisionRound := 1
    if inst != nil { revisionRound = inst.Revision }

    // 5. history
    history, err := s.buildHistory(ctx, taskID)
    if err != nil { return nil, err }

    return &DeliverableResp{ /* 组装 */ }, nil
}

func isDeliverableStatus(s string) bool {
    return s == "pending_review" || s == "approved" || s == "closed"
}
```

### resolveFinalNode

```go
func (s *ReviewService) resolveFinalNode(ctx context.Context, workflowTemplateID string) (string, error) {
    stepsJSON, err := s.store.GetWorkflowSteps(ctx, workflowTemplateID)
    if err != nil { return "", err }  // 必须成功

    var steps []struct {
        NodeTemplateID string `json:"node_template_id"`
        IsFinal        bool   `json:"is_final"`
    }
    if err := json.Unmarshal(stepsJSON, &steps); err != nil {
        return "", fmt.Errorf("parse workflow steps: %w", err)
    }
    for _, s := range steps {
        if s.IsFinal { return s.NodeTemplateID, nil }
    }
    return "", fmt.Errorf("no is_final step in workflow %s", workflowTemplateID)
}
```

### buildHistory

```go
func (s *ReviewService) buildHistory(ctx context.Context, taskID string) ([]DeliverableHistoryEntry, error) {
    instances, err := s.store.ListCompletedInstances(ctx, taskID)
    if err != nil { return nil, err }  // 必须成功

    reviews, err := s.store.ListReviewsByTask(ctx, taskID)
    if err != nil { return nil, err }  // 必须成功

    reviewByRound := map[int]string{}
    for _, r := range reviews { reviewByRound[r.Round] = r.Decision }

    var history []DeliverableHistoryEntry
    for _, inst := range instances {
        finalNodeID, err := s.resolveFinalNode(ctx, inst.WorkflowPath)
        if err != nil { continue }  // workflow 异常 → 跳过该轮（降级，不中断）

        art, err := s.store.GetFinalArtifact(ctx, inst.InstanceID, finalNodeID)
        if err != nil { continue }  // 无 final artifact → 跳过该轮（降级，不中断）

        var decision *string
        if d, ok := reviewByRound[inst.Revision]; ok {
            decision = &d
        }
        history = append(history, DeliverableHistoryEntry{
            RevisionRound:    inst.Revision,
            ArtifactID:       art.ArtifactID,
            ArtifactRevision: art.ArtifactRevision,
            GeneratedAt:      art.CreatedAt,
            ReviewDecision:   decision,  // nil = 未审核 → JSON null
        })
    }
    return history, nil
}
```

---

## 6. 响应类型

```go
type DeliverableResp struct {
    TaskID        string                    `json:"task_id"`
    Status        string                    `json:"status"`
    FinalArtifact DeliverableArtifact       `json:"final_artifact"`
    ReviewInfo    *DeliverableReviewInfo    `json:"review_info"`
    VersionInfo   DeliverableVersionInfo    `json:"version_info"`
    History       []DeliverableHistoryEntry `json:"history"`
}

type DeliverableArtifact struct {
    ArtifactID       string          `json:"artifact_id"`
    ArtifactType     string          `json:"artifact_type"`
    ArtifactRevision int             `json:"artifact_revision"`
    Content          json.RawMessage `json:"content"`
    ContentHash      string          `json:"content_hash"`
    GeneratedAt      time.Time       `json:"generated_at"`
}

type DeliverableReviewInfo struct {
    Decision   string    `json:"decision"`
    ReviewerID string    `json:"reviewer_id"`
    ApprovedAt time.Time `json:"approved_at"`
    Score      *float64  `json:"score,omitempty"`
}

type DeliverableVersionInfo struct {
    RevisionRound     int `json:"revision_round"`
    MaxRevisionRounds int `json:"max_revision_rounds"`
}

type DeliverableHistoryEntry struct {
    RevisionRound    int       `json:"revision_round"`
    ArtifactID       string    `json:"artifact_id"`
    ArtifactRevision int       `json:"artifact_revision"`
    GeneratedAt      time.Time `json:"generated_at"`
    ReviewDecision   *string   `json:"review_decision"`          // null = 未审核
}
```

---

## 7. HTTP 层

```go
mux.HandleFunc("GET /api/review/deliverable/{task_id}", h.getDeliverable)

func (h *reviewHandler) getDeliverable(w http.ResponseWriter, r *http.Request) {
    if h.svc == nil { notImplemented(w, r); return }
    taskID := r.PathValue("task_id")
    if taskID == "" { writeError(w, 400, "task_id required"); return }
    resp, err := h.svc.GetDeliverable(r.Context(), taskID)
    if err != nil { writeReviewError(w, err); return }
    writeJSON(w, 200, resp)
}
```

---

## 8. review_info 构建规则

```
if task.status == "pending_review":
    review_info = null
    // 即使存在上一轮 rejected review_record 也不返回

if task.status ∈ {"approved", "closed"}:
    review = GetLatestReviewFull(task_id)
    instance = GetLatestCompletedInstance(task_id)
    if review != nil && review.round == instance.revision:
        review_info = { decision, reviewer_id, approved_at, score }
    else:
        review_info = null
```

---

## 9. 错误处理总表

| 查询 | ErrNotFound | 其他 DB 错误 |
|------|-------------|-------------|
| `GetTask` | → 404 | → 500 |
| `GetLatestReviewFull` | → review_info = null | → 500 |
| `GetArtifactByID` | → 500（selected artifact 必须存在） | → 500 |
| `GetLatestCompletedInstance` | → 404（无 completed instance） | → 500 |
| `GetWorkflowSteps` | → 500（workflow 必须存在） | → 500 |
| `GetFinalArtifact` | → 404（无 final artifact） | → 500 |
| `ListCompletedInstances` | → history = [] | → 500 |
| `ListReviewsByTask` | → reviewByRound 为空 | → 500 |
| `resolveFinalNode`（in history） | → 跳过该轮（降级） | N/A |
| `GetFinalArtifact`（in history） | → 跳过该轮（降级） | N/A |

---

## 10. 验收对照

| 验收 ID | 对应实现 |
|---------|---------|
| A1 | `GetDeliverable` 对 pending_review/approved/closed 返回完整 content |
| A2 | `DeliverableArtifact.ArtifactRevision` + `GeneratedAt` |
| A3 | `DeliverableReviewInfo`；pending_review 固定 null；approved/closed 要求 round == revision |
| A4 | `DeliverableHistoryEntry.ReviewDecision` |
| A5 | `Content` 直接返回原始 artifact content |
| A6 | 调用方从 `Content` 提取文本即可下载 |
| A7 | 全链路只读，无写操作 |

---

## 11. 不改什么

- 不改 `review_records` / `artifacts` / `workflow_templates` 表 schema
- 不改已有 sqlc query（只新增 1 条 `ListCompletedInstancesByTask`）
- 不改现有 `ReviewStatus` / `ReviewSubmit` / `CloseTask` 逻辑
- 不改状态机
- 不新增 artifact_type
- 不新增表
