# ROOM-PATCH-MECHANISM

Version: `v0.2`
Date: `2026-03-17`
Status: `Frozen`
Owner: `Matrix post-v1`
Depends: `DECISION-ROOM-EVOLUTION-PATH (C / 2C / 3C)`

---

## 1. Purpose

定义已部署房间的增量迭代机制：**Room Patch**。

定位：

- Room Patch 是 `compile → deploy` 之外的第二条部署路径
- 用于增量迭代（节点增删、workflow 调整），不用于首次部署或大版本升级
- 每次 patch 产出一条 micro-release，走 registry 写入 + release 记录 + 最小 activation check

参考决策：`DECISION-ROOM-EVOLUTION-PATH` Decision 1:C

---

## 2. 与其他文档的关系

```
CAPABILITY-GAPS            缺什么 → P0 data_evidence + visual_enrichment
         ↓
CONTENT-ROOM-EVOLUTION     怎么改 → 先胞式、再行技、再 node
         ↓
SEO-ARTICLE-PATH-V2        改什么 → cell schema / skill / artifact（v0.2）
         ↓
ROOM-ASSET-PACKAGING       怎么管 → 细粒度沉淀，release 级生效
         ↓
本文档                      怎么放 → patch API + micro-release
```

本文档只负责"机制"。Cell 的内容设计由 EVOLUTION + PATH-V2 负责。

---

## 3. Patch Types

### 3.1 add_node

在现有 workflow 的指定位置插入一个已注册的节点。

```yaml
room_key: seo_engine_room
workflow_key: article_path
node_template_id: node-data-evidence
position: 1
dry_run: true
```

效果：

```
before: keyword_research → article_write → content_optimize → deliver
after:  keyword_research → data_evidence → article_write → content_optimize → deliver
```

### 3.2 remove_node

从现有 workflow 中移除一个节点。

```yaml
room_key: seo_engine_room
workflow_key: article_path
node_template_id: node-content-optimize
dry_run: true
```

### 3.3 replace_node

替换 workflow 中的一个节点（用新版本替换旧版本）。

```yaml
room_key: seo_engine_room
workflow_key: article_path
old_node_template_id: node-article-write
new_node_template_id: node-article-write-v2
dry_run: true
```

### 3.4 evolve

整体替换 workflow 的全部 steps。

```yaml
room_key: seo_engine_room
workflow_key: article_path
nodes:
  - node-keyword-research
  - node-data-evidence
  - node-article-write
  - node-visual-enrichment
  - node-content-optimize
  - node-deliver
dry_run: true
```

---

## 4. Patch 生效路径：micro-release

每次 patch 不是直接写散资产生效，而是走一条最小 release 路径：

```
patch 指令
  → 1. 读当前 stable room + workflow
  → 2. 计算 changeset（dry_run 在此返回）
  → 3. 闭包验证（所有引用的 node/cell/skill 存在）
  → 4. 创建新 workflow + 新 room_definition（写 registry）
  → 5. activation check（验证新 room 可被 buildContract 组装）
  → 6. 创建 release 记录（状态取决于 target_env）
  → 7. 激活（见 §4.3 分层规则）
```

### 4.1 闭包验证（步骤 3）

验证 patch 后的 workflow 满足闭包规则：

- 每个 step 引用的 node_template 存在
- 每个 node_template 引用的 cell 存在
- 每个 cell 引用的 skill 都存在

这复用 admin service 已有的引用完整性检查。

### 4.2 activation check（步骤 5）

区分 C 和 B 的关键门槛。

在 release 激活前，对新 workflow 的第一个 node 执行一次 `buildContract` 模拟组装：

- 加载 node_template → cell_spec → skill_refs
- 验证 contract 可以正常构造
- 不创建任何 runtime 实体（不建 task、不建 instance）

如果组装失败，整个 patch 回滚，不产出 release。

### 4.3 激活语义分层

生产与开发共享 C 路径，但激活时机不同：

| 环境 | patch 后状态 | 激活方式 | deprecate 旧版本时机 |
|------|-------------|---------|---------------------|
| dev | `active` | 立即生效 | patch 执行时立即 deprecate |
| staging | `staged` | 需显式 `POST /api/deploy/promote` | promote 时才 deprecate |
| prod | `staged` | 需显式 promote + 人工确认 | promote 时才 deprecate |

所有环境都执行 activation check（buildContract 模拟），但 staging/prod 只创建 staged release，
不立即 deprecate 旧版本。旧版本在 promote 之前保持 stable，新 task 仍使用旧版本。

---

## 5. Versioning Rules

### 5.1 每次 patch 生成新 workflow version

```
wf-seo-article-v1  (version=1, status=stable)
  ↓ add_node(data_evidence, pos=1)
wf-seo-article-v2  (version=2, status=stable, supersedes_id=wf-seo-article-v1)
```

旧 workflow 何时 deprecated 由激活语义决定（见 §4.3）。

### 5.2 每次 patch 生成新 room_definition version

```
room-seo-engine-v1  (version=1, workflow_paths → [wf-seo-article-v1, ...])
  ↓ patch
room-seo-engine-v2  (version=2, workflow_paths → [wf-seo-article-v2, ...], supersedes_id=room-seo-engine-v1)
```

旧 room_definition 何时 deprecated 由激活语义决定（见 §4.3）。

### 5.3 每次 patch 产出一条 release 记录

```
release: patch-seo-engine-20260317-001
  bundle_key: seo_engine
  room_definition_id: room-seo-engine-v2
  lifecycle_action: patch
  status: active
  supersedes_release_id: <前一条 release>
```

### 5.4 底层资产不自动版本化

Patch 只生成新的 workflow + room_definition + release。

被引用的 node_template、cell、skill 必须事先通过 register API 注册好。

### 5.5 版本号规则

- `workflow_template_id`: `{workflow_key}-v{version}` (例: `wf-seo-article-v2`)
- `room_definition_id`: `{room_key}-v{version}` (例: `room-seo-engine-v2`)
- `release_id`: `patch-{bundle_key}-{date}-{seq}`
- version 取当前 key 的 `max(version) + 1`

---

## 6. upstream_artifacts 升级

参考决策：`DECISION-ROOM-EVOLUTION-PATH` Decision 2:2C

### 6.1 当前问题

`buildContract` 只传前一个节点的 artifact。workflow 步骤增多后，后续节点丢失早期节点的输出。

### 6.2 新结构

upstream_artifacts 从 `json.RawMessage`（单个）改为 `map[node_id] → ArtifactRef`：

```json
{
  "upstream_artifacts": {
    "node-keyword-research": {
      "artifact_id": "art-abc123",
      "artifact_type": "node_output",
      "artifact_revision": 1,
      "content": { "keyword_clusters": [...], "intent_map": [...] }
    },
    "node-data-evidence": {
      "artifact_id": "art-def456",
      "artifact_type": "node_output",
      "artifact_revision": 1,
      "content": { "evidence_pack": [...], "citation_map": [...] }
    }
  }
}
```

### 6.3 改动范围

| 文件 | 改动 |
|------|------|
| `internal/service/plugin.go` | `buildContract` 收集所有 `position < current` 的 artifact |
| `internal/service/plugin.go` | `TaskContractInput.UpstreamArtifacts` 类型改为 `map[string]ArtifactRef` |
| `internal/service/smoke_test.go` | mock 适配新结构 |
| `internal/service/deploy_test.go` | mock 适配新结构 |

---

## 7. API Design

### 7.1 POST /api/admin/room-add-node

Request:

```json
{
  "room_key": "seo_engine_room",
  "workflow_key": "article_path",
  "node_template_id": "node-data-evidence",
  "position": 1,
  "target_env": "dev",
  "dry_run": true
}
```

Response (dry_run=true):

```json
{
  "dry_run": true,
  "changeset": [
    "insert node-data-evidence at position 1",
    "before: node-keyword-research → node-article-write → node-content-optimize → node-deliver",
    "after: node-keyword-research → node-data-evidence → node-article-write → node-content-optimize → node-deliver"
  ],
  "new_workflow_id": "wf-seo-article-v2",
  "new_room_id": "room-seo-engine-v2",
  "step_count": 5
}
```

Response (dry_run=false):

```json
{
  "dry_run": false,
  "changeset": ["..."],
  "new_workflow_id": "wf-seo-article-v2",
  "new_room_id": "room-seo-engine-v2",
  "release_id": "patch-seo-engine-20260317-001",
  "step_count": 5,
  "deprecated": ["wf-seo-article-v1", "room-seo-engine-v1"],
  "activation_check": "passed"
}
```

### 7.2 POST /api/admin/room-remove-node

Request:

```json
{
  "room_key": "seo_engine_room",
  "workflow_key": "article_path",
  "node_template_id": "node-content-optimize",
  "target_env": "dev",
  "dry_run": true
}
```

### 7.3 POST /api/admin/room-evolve

Request:

```json
{
  "room_key": "seo_engine_room",
  "workflow_key": "article_path",
  "nodes": [
    "node-keyword-research",
    "node-data-evidence",
    "node-article-write",
    "node-content-optimize",
    "node-deliver"
  ],
  "target_env": "dev",
  "dry_run": true
}
```

---

## 8. Implementation Scope

### 8.1 SQL

新增到 `db/query/definitions.sql`：

```sql
-- name: GetMaxWorkflowVersionByKey :one
SELECT COALESCE(MAX(version), 0)::int FROM workflow_templates WHERE workflow_key = $1;

-- name: GetMaxRoomVersionByKey :one
SELECT COALESCE(MAX(version), 0)::int FROM room_definitions WHERE room_key = $1;
```

### 8.2 Service

```
internal/service/evolve.go
```

- `EvolveService`
- `AddNode(ctx, req) → PatchResult`
- `RemoveNode(ctx, req) → PatchResult`
- `Evolve(ctx, req) → PatchResult`

内部流程：读 stable → 计算 changeset → 闭包验证 → 写 registry → activation check → 写 release → deprecate

### 8.3 HTTP

```
internal/api/http/evolve.go
```

三个端点，受 `MATRIX_DEPLOY_TOKEN` 保护。

### 8.4 upstream_artifacts

修改 `buildContract` + `TaskContractInput` 类型。

---

## 9. Constraints

1. **Patch 不创建底层资产** — node/cell/skill 必须事先注册
2. **一次 patch 只改一条 workflow** — 不支持同时改多条 path
3. **workflow 最后一步必须是 is_final** — patch 自动维护此约束
4. **不支持条件化执行** — v1 所有 node 线性顺序执行
5. **activation check 必须通过** — 否则整个 patch 回滚
6. **需要 deploy auth** — 受 `MATRIX_DEPLOY_TOKEN` 保护

---

## 10. Definition of Done

1. 三个 HTTP 端点可调用
2. dry_run=true 返回人可读的 changeset
3. dry_run=false 走完 micro-release 路径（闭包验证 → 写 registry → activation check → release 记录）
4. activation check 失败时整个操作回滚
5. 旧版本被 deprecated
6. 新 task 使用新版本，已有 task 不受影响
7. upstream_artifacts 按 node_id 索引传递
8. 通过集成测试验证

---

## 11. Next Step

按 Decision 3:3C 执行：

1. ~~实现 Room Patch 机制（本文档 §8）~~ (done, add/remove/evolve 三端点已实现)
2. ~~用现有已注册节点做一次 add/remove 验证机制可用性~~ (done, integration test 通过)
3. ~~出 SEO-ARTICLE-PATH-V2（设计 data_evidence cell）~~ (done, v0.2)
4. 用 Room Patch 插入 data_evidence，验证端到端效果 — **CURRENT**
