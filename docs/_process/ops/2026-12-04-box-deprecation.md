# Matrix Box · 冻结与迁移计划

> 日期：2026-12-04 · 状态：**Deprecated / Frozen**
> 相关：`docs/_process/ops/2026-12-04-service-boundary-map.md`

## 1. 决定

Matrix 自带的 Box（`internal/service/box.go` + `internal/api/http/box.go` + `box_*` 表）**冻结**：

- ❌ 不新增能力、不扩 API、不加表字段
- ✅ 现有行为保持不变（bugfix 可以）
- ✅ 新场景一律走 **box-model**（`docs/world_model_integration.md`）

## 2. 为什么不能直接下线

它不是纯重复代码，有三处真实依赖：

| 依赖方 | 用法 | 迁移难度 |
|---|---|---|
| `area.go`（flow 触发） | `StoreItem` 把 artifact 写进 `box_items` | 中：需要存储端口 |
| `discussion_attachment.go` | 附件正文存 `box_items.content`；消费记录在 `box_consumers`（迁移 025/027） | 高：要迁数据 |
| `attestation.go` | 读 box summary 做证明 | 低 |

直接删会丢讨论附件、断 Area 交付链。

## 3. 迁移路径（四步）

```
Step 1  冻结（本次）          不改代码行为，只打标记 + 写本文件
Step 2  端口化                内核定义 ArtifactStore 接口
                              Matrix Box 与 box-model 各做一个 adapter
Step 3  附件迁移              discussion_attachment 改为走 ArtifactStore
                              box_items 存量导出为 .boxpack
Step 4  下线 API              /api/box/* 转为只读归档（或 410）
                              box_* 表只读保留，不再写入
```

每一步验收：`go build ./...` + `go test ./...`（CI 带 Postgres）+ 一次真实 flow 冒烟。

## 4. 端口草案（Step 2）

```go
// internal/core/storage
type ArtifactStore interface {
    Put(ctx context.Context, p PutParams) (*ArtifactRef, error)
    Get(ctx context.Context, ref ArtifactRef) (*Artifact, error)
    List(ctx context.Context, q ListQuery) ([]ArtifactRef, error)
    Summary(ctx context.Context, scope string) (*Summary, error)
}
```

- `MatrixBoxAdapter`：包现有 `BoxService`，行为不变
- `BoxModelAdapter`：调 box-model 的 MCP/HTTP（`box_store` / `box_show`）
- 切换按 room/area 灰度，不一次性切

## 5. 什么时候算“真正下线”

同时满足：

1. `discussion_attachment` 不再写 `box_items`
2. Area flow 全部走 `ArtifactStore`（box-model adapter）
3. 存量 `box_items` 已导出为 `.boxpack` 并在 box-model 可查
4. 没有任何外部调用方（landing / 客户集成）再用 `/api/box/*`

## 6. 不做的事

- 不删表、不改现有 API 响应
- 不在此期间给 Box 加“临时兼容”功能
- 不把 Box 的代码复制进 box-model（只迁移数据与契约）
