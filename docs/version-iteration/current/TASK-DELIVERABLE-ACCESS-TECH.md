# Task Deliverable Access — 技术方案

Version: `v0.9`
Date: `2026-03-19`
Status: `Ready for implementation`
Owner: `Matrix post-v1`
Depends: `TASK-DELIVERABLE-ACCESS.md v0.7`

---

## 1. 改动清单

| 层 | 文件 | 改动 |
|----|------|------|
| SQL query | `db/query/room_instances.sql` | 新增 `ListCompletedInstancesByTask`（已完成） |
| sqlc 生成 | `internal/store/postgres/room_instances.sql.go` | 已重新生成 |
| Store | `internal/store/postgres/review_store.go` | 已有 5 个新方法，需改 `GetDeliverable` 的定位逻辑 |
| Service | `internal/service/review.go` | 改 `GetDeliverable`：双 artifact 定位 + deliverable policy |
| HTTP | `internal/api/http/review.go` | 已有路由，新增 download 路由 |
| 不改 | 状态机、domain、engine、其他 service、DB schema | 零改动 |

---

## 2. 架构：接口壳 + Deliverable Policy

```
GET /api/review/deliverable/{task_id}         → JSON（deliverable + deliver_meta + review_info + history）
GET /api/review/deliverable/{task_id}/download → 原始正文内容（Content-Type: text/markdown）

两个端点共享同一个 GetDeliverable 定位逻辑，download 端点只返回 deliverable.content 的正文部分。
```

### Deliverable Policy（Phase 1）

Phase 1 策略硬编码在 service 层，不改 DB schema：

```go
type DeliverablePolicy struct {
    DeliverableNodeID string  // 可下载成品所在的 node_id（空 = 用 is_final）
    MetaNodeID        string  // 交付元信息所在的 node_id（空 = 用 is_final）
    HasExplicitPolicy bool    // true = 命中了显式策略，false = fallback
}
```

Phase 1 策略查找逻辑：

```go
// Phase 1 策略表：直接按 room_key + workflow_template_id 注册。
// 不做前缀匹配、不做 path_id 反查。
//
// 系统事实：room_instances.workflow_path 存的是 workflow_template_id，
// 且 evolve 会产生新版本（wf-seo-article-v1 → article_path-v2 → article_path-v3）。
// Phase 1 把所有已知的 template_id 都列进来。
// Phase 2 应从 room_definition.workflow_paths 做 template_id → path_id 映射，
// 再按 path_id 查策略。

var deliverablePolicies = map[string]DeliverablePolicy{
    // seo_engine_room 的 article_path 所有已知版本
    "seo_engine_room:wf-seo-article-v1": {DeliverableNodeID: "node-article-write", HasExplicitPolicy: true},
    "seo_engine_room:article_path-v2":   {DeliverableNodeID: "node-article-write", HasExplicitPolicy: true},
    "seo_engine_room:article_path-v3":   {DeliverableNodeID: "node-article-write", HasExplicitPolicy: true},
}

func getDeliverablePolicy(roomKey, workflowTemplateID string) DeliverablePolicy {
    key := roomKey + ":" + workflowTemplateID
    if p, ok := deliverablePolicies[key]; ok {
        return p
    }
    // 无显式策略 → fallback 到 is_final
    return DeliverablePolicy{}
}
```

---

## 3. 复用已有 vs 新增

| 能力 | 已有 | 本次改动 |
|------|------|---------|
| 按 artifact_id 读完整 artifact | `GetArtifactByID` 已实现 | 不改 |
| 按 (instance_id, node_id) 读最新 artifact | `GetFinalArtifact` 已实现 | 不改 |
| 读最新 review（含 selected_artifact_id） | `GetLatestReviewFull` 已实现 | 不改 |
| 读 workflow steps | `GetWorkflowStepsRaw` 已实现 | 不改 |
| 列出 completed instances | `ListCompletedInstancesByTask` 已实现 | 不改 |
| 读 Room 定义的 room_key | `GetRoomDefinition` 已有但 `RoomDefInfo` 不含 room_key | **扩展 RoomDefInfo** |

需要扩展：

```go
// RoomDefInfo 增加 RoomKey 字段（从 room_definitions.room_key 映射）
type RoomDefInfo struct {
    RoomDefinitionID string
    RoomKey          string          // ← 新增
    InstancePolicy   json.RawMessage
}
```

---

## 4. 响应类型

```go
type DeliverableResp struct {
    TaskID             string                    `json:"task_id"`
    Status             string                    `json:"status"`
    Deliverable        DeliverableArtifact       `json:"deliverable"`
    DeliverMeta        *DeliverableArtifact      `json:"deliver_meta,omitempty"`
    ReviewInfo         *DeliverableReviewInfo    `json:"review_info"`
    VersionInfo        DeliverableVersionInfo    `json:"version_info"`
    History            []DeliverableHistoryEntry `json:"history"`
    HasExplicitPolicy  bool                      `json:"-"` // 内部字段，不序列化，供 download handler 判断
}

type DeliverableArtifact struct {
    ArtifactID       string          `json:"artifact_id"`
    NodeID           string          `json:"node_id"`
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
    ReviewDecision   *string   `json:"review_decision"`  // null = 未审核
}
```

与 v0.4 的差异：
- `FinalArtifact` → `Deliverable`（可下载正文）+ `DeliverMeta`（交付元信息）
- `DeliverableArtifact` 增加 `NodeID` 字段
- `DeliverMeta` 为 pointer（可能和 Deliverable 是同一个节点时省略）

---

## 5. Service 层伪代码

### 错误处理规则

```
必须上抛（→ 500）:
  - GetTask, GetLatestCompletedInstance, GetArtifactByID, GetFinalArtifact, GetWorkflowStepsRaw
  - 非 ErrNotFound 的任何 DB 错误

允许 ErrNotFound → nil:
  - GetLatestReviewFull: review_info = null
  - GetRoomDefinition: 用默认 maxRevRounds
  - ListCompletedInstances: history = []

history 构建中:
  - resolveFinalNode 失败 → 跳过该轮
  - GetFinalArtifact ErrNotFound → 跳过该轮
  - GetFinalArtifact 其他错误 → abort（500）
```

### GetDeliverable

```go
func (s *ReviewService) GetDeliverable(ctx context.Context, taskID string) (*DeliverableResp, error) {
    // 1. 读 task，验证状态
    task, err := s.store.GetTask(ctx, taskID)
    if err != nil { return nil, err }
    if !isDeliverableStatus(task.Status) { return nil, ErrConflict }

    // 2. 获取 room_key + latest instance（需要 workflowPath 做策略查找）
    room, err := s.store.GetRoomDefinition(ctx, task.MatchedRoomDefinitionID)
    if err != nil && !errors.Is(err, ErrNotFound) { return nil, err }
    roomKey := ""
    if room != nil { roomKey = room.RoomKey }

    // 3. 获取最新 completed instance
    inst, err := s.store.GetLatestCompletedInstance(ctx, taskID)
    if err != nil { return nil, err }

    // 4. 按 room_key + workflow_template_id 查找 deliverable policy
    policy := getDeliverablePolicy(roomKey, inst.WorkflowPath)

    // 4. 定位 deliverable（可下载成品）
    var deliverable *ArtifactFull
    var latestReview *ReviewRecordFull

    // 4a. selected_artifact_id 优先（须校验归属 + policy 命中）
    if task.Status == "approved" || task.Status == "closed" {
        review, err := s.store.GetLatestReviewFull(ctx, taskID)
        if err != nil && !errors.Is(err, ErrNotFound) { return nil, err }
        latestReview = review
        if review != nil && review.SelectedArtifactID != "" {
            art, err := s.store.GetArtifactByID(ctx, review.SelectedArtifactID)
            if err != nil && !errors.Is(err, ErrNotFound) { return nil, err }
            // 校验归属 + 命中 deliverable policy
            if art != nil && art.InstanceID == inst.InstanceID {
                if policy.DeliverableNodeID == "" || art.NodeID == policy.DeliverableNodeID {
                    deliverable = art
                }
            }
        }
    }

    // 4b. fallback：按 policy 的 DeliverableNodeID 定位
    if deliverable == nil {
        nodeID := policy.DeliverableNodeID
        if nodeID == "" {
            // 无 policy → fallback 到 is_final 节点（兼容旧行为）
            nodeID, err = s.resolveFinalNode(ctx, inst.WorkflowPath)
            if err != nil { return nil, err }
        }
        art, err := s.store.GetFinalArtifact(ctx, inst.InstanceID, nodeID)
        if err != nil { return nil, err }
        deliverable = art
    }

    // 5. 定位 deliver_meta（is_final 节点的交付元信息）
    var deliverMeta *DeliverableArtifact
    metaNodeID, err := s.resolveFinalNode(ctx, inst.WorkflowPath)
    if err == nil && metaNodeID != deliverable.NodeID {
        // 只在 meta 节点和 deliverable 节点不同时返回 deliver_meta
        metaArt, err := s.store.GetFinalArtifact(ctx, inst.InstanceID, metaNodeID)
        if err == nil {
            deliverMeta = mapDeliverableArtifact(metaArt)
        }
    }

    // 6. review_info（pending_review 固定 null）
    var reviewInfo *DeliverableReviewInfo
    if task.Status == "approved" || task.Status == "closed" {
        if latestReview == nil {
            r, err := s.store.GetLatestReviewFull(ctx, taskID)
            if err != nil && !errors.Is(err, ErrNotFound) { return nil, err }
            latestReview = r
        }
        if latestReview != nil && latestReview.Round == inst.Revision {
            reviewInfo = &DeliverableReviewInfo{
                Decision:   latestReview.Decision,
                ReviewerID: latestReview.ReviewerID,
                ApprovedAt: latestReview.CreatedAt,
                Score:      latestReview.Score,
            }
        }
    }

    // 7. version_info
    maxRevRounds := 3
    if room != nil { maxRevRounds = parseMaxRevisionRounds(room.InstancePolicy) }

    // 8. history
    history, err := s.buildDeliverableHistory(ctx, taskID, policy)
    if err != nil { return nil, err }

    return &DeliverableResp{
        TaskID:            taskID,
        Status:            task.Status,
        Deliverable:       *mapDeliverableArtifact(deliverable),
        DeliverMeta:       deliverMeta,
        ReviewInfo:        reviewInfo,
        VersionInfo: DeliverableVersionInfo{
            RevisionRound:     inst.Revision,
            MaxRevisionRounds: maxRevRounds,
        },
        History:            history,
        HasExplicitPolicy:  policy.HasExplicitPolicy,
    }, nil
}
```

### buildDeliverableHistory

```go
func (s *ReviewService) buildDeliverableHistory(ctx context.Context, taskID string, policy DeliverablePolicy) ([]DeliverableHistoryEntry, error) {
    instances, err := s.store.ListCompletedInstances(ctx, taskID)
    if err != nil { return nil, err }

    reviews, err := s.store.ListReviewsByTask(ctx, taskID)
    if err != nil { return nil, err }

    reviewByRound := map[int]string{}
    for _, r := range reviews { reviewByRound[r.Round] = r.Decision }

    var history []DeliverableHistoryEntry
    for _, inst := range instances {
        // 按 policy 定位 deliverable 节点
        nodeID := policy.DeliverableNodeID
        if nodeID == "" {
            n, err := s.resolveFinalNode(ctx, inst.WorkflowPath)
            if err != nil { continue }
            nodeID = n
        }
        art, err := s.store.GetFinalArtifact(ctx, inst.InstanceID, nodeID)
        if errors.Is(err, ErrNotFound) { continue }
        if err != nil { return nil, err }

        var decision *string
        if d, ok := reviewByRound[inst.Revision]; ok { decision = &d }

        history = append(history, DeliverableHistoryEntry{
            RevisionRound:    inst.Revision,
            ArtifactID:       art.ArtifactID,
            ArtifactRevision: art.ArtifactRevision,
            GeneratedAt:      art.CreatedAt,
            ReviewDecision:   decision,
        })
    }
    if history == nil { history = []DeliverableHistoryEntry{} }
    return history, nil
}

func mapDeliverableArtifact(a *ArtifactFull) *DeliverableArtifact {
    return &DeliverableArtifact{
        ArtifactID:       a.ArtifactID,
        NodeID:           a.NodeID,
        ArtifactType:     a.ArtifactType,
        ArtifactRevision: a.ArtifactRevision,
        Content:          a.Content,
        ContentHash:      a.ContentHash,
        GeneratedAt:      a.CreatedAt,
    }
}
```

---

## 6. HTTP 层

```go
// 两个路由
mux.HandleFunc("GET /api/review/deliverable/{task_id}", h.getDeliverable)
mux.HandleFunc("GET /api/review/deliverable/{task_id}/download", h.downloadDeliverable)

func (h *reviewHandler) getDeliverable(w http.ResponseWriter, r *http.Request) {
    if h.svc == nil { notImplemented(w, r); return }
    taskID := r.PathValue("task_id")
    if taskID == "" { writeError(w, 400, "task_id required"); return }
    resp, err := h.svc.GetDeliverable(r.Context(), taskID)
    if err != nil { writeReviewError(w, err); return }
    writeJSON(w, 200, resp)
}

func (h *reviewHandler) downloadDeliverable(w http.ResponseWriter, r *http.Request) {
    if h.svc == nil { notImplemented(w, r); return }
    taskID := r.PathValue("task_id")
    if taskID == "" { writeError(w, 400, "task_id required"); return }
    resp, err := h.svc.GetDeliverable(r.Context(), taskID)
    if err != nil { writeReviewError(w, err); return }

    // Phase 1: /download 只支持有显式 deliverable policy 的 room/path。
    // 无 policy 时 deliverable 等于 is_final artifact（可能是 JSON 元数据），
    // 不适合作为文件下载，返回 409。
    if !resp.HasExplicitPolicy {
        writeError(w, 409, "download not supported for this room/path (no deliverable policy)")
        return
    }

    // 从 deliverable.content 提取正文（SEO article_path 专用）
    var content map[string]interface{}
    json.Unmarshal(resp.Deliverable.Content, &content)

    var body string
    if v, ok := content["final_output"]; ok {
        body, _ = v.(string)
    } else if v, ok := content["article_draft"]; ok {
        body, _ = v.(string)
    } else {
        raw, _ := json.MarshalIndent(content, "", "  ")
        body = string(raw)
    }

    w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
    w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s.md\"", taskID))
    w.Write([]byte(body))
}
```

---

## 7. review_info 构建规则

```
if task.status == "pending_review":
    review_info = null

if task.status ∈ {"approved", "closed"}:
    review = GetLatestReviewFull(task_id)
    instance = GetLatestCompletedInstance(task_id)
    if review != nil && review.round == instance.revision:
        review_info = { decision, reviewer_id, approved_at, score }
    else:
        review_info = null
```

---

## 8. selected_artifact_id 校验规则

```
if selected_artifact_id 非空:
    art = GetArtifactByID(selected_artifact_id)
    校验 1: art.instance_id == task 的最新 completed instance
    校验 2: art.node_id 命中 deliverable policy
            （Phase 1 = node-article-write，无 policy 时跳过此检查）
    两者都通过 → 作为 deliverable
    任一不通过 → fall through 到默认定位
```

---

## 9. 错误处理总表

| 查询 | ErrNotFound | 其他 DB 错误 |
|------|-------------|-------------|
| `GetTask` | → 404 | → 500 |
| `GetRoomDefinition` | → 用默认值 | → 500 |
| `GetLatestCompletedInstance` | → 404 | → 500 |
| `GetLatestReviewFull` | → review_info = null | → 500 |
| `GetArtifactByID` (selected) | → fall through 到默认定位 | → 500 |
| `GetFinalArtifact` (deliverable) | → 404 | → 500 |
| `GetFinalArtifact` (meta) | → deliver_meta = null | 不上抛 |
| `resolveFinalNode` (meta) | → deliver_meta = null | 不上抛 |
| `ListCompletedInstances` | → history = [] | → 500 |
| `ListReviewsByTask` | → reviewByRound 为空 | → 500 |
| `GetFinalArtifact` (in history) | ErrNotFound → 跳过 | 其他 → 500 |

---

## 10. 验收对照

| 验收 ID | 对应实现 |
|---------|---------|
| A1 | `Deliverable` 返回 `node-article-write` 正文 content（SEO Room） |
| A2 | `DeliverableArtifact.ArtifactRevision` + `GeneratedAt` |
| A3 | `DeliverableReviewInfo`；pending_review 固定 null；round == revision 匹配 |
| A4 | `DeliverableHistoryEntry.ReviewDecision`（*string，null = 未审核） |
| A5 | `Deliverable.Content` 包含正文，`DeliverMeta.Content` 包含元信息，分开返回 |
| A6 | `deliver_meta` 返回 is_final 节点（仅当和 deliverable 不同节点时） |
| A7 | 全链路只读，无写操作 |
| A8 | `selected_artifact_id` 须归属 + 命中 policy，否则 fall through |

---

## 11. 不改什么

- 不改 DB schema（`room_definitions` 不加 `deliverable_policies` 列——Phase 2）
- 不改已有 sqlc query
- 不改现有 `ReviewStatus` / `ReviewSubmit` / `CloseTask` 逻辑
- 不改状态机
- 不新增 artifact_type
- 不新增表
- Phase 1 策略硬编码在 service 层，不引入通用 DSL
