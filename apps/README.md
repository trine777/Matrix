# apps/ · 示例应用

这里放**用 Matrix 做出来的应用**，不是 Matrix 本身。

| 规则 | 说明 |
|---|---|
| 不属于内核 | 内核（`internal/core`、`internal/engine`、`internal/service`）不得 import `apps/` 里的任何东西 |
| 可以独立部署 | 每个 app 有自己的运行方式，不要求进 `matrix-api` 二进制 |
| 可以删除 | 示例应用的生命周期由业务决定，删掉不影响治理运行时 |

## 目录

| 目录 | 说明 | 状态 |
|---|---|---|
| `seo-worker/` | SEO 文章生成执行器（Node.js + Kimi，含 poller），2026-12-04 从根目录 `agent-worker/` 移入 | 示例，未部署 |

> 历史文档 `docs/10-identity/D34-admin-endpoint-auth.md` 里出现的 `agent-worker/...`
> 路径是当时的记录，指向现在的 `apps/seo-worker/`。
