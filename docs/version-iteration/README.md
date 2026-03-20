# Version Iteration Docs

Version: `v0.8`
Date: `2026-03-19`
Status: `Active Index`
Owner: `Matrix post-v1`

---

用途：

- 作为 `post-v1` 版本迭代文档总入口
- 把已完成的一轮迭代文档归档
- 为新的版本需求留出干净的当前工作区

边界：

- `docs/v1-design/` 只描述 `v1` 冻结规范
- `docs/POST-V1.md` 只描述路线与优先级
- 本目录只描述 `post-v1` 的版本化演进、打包、发布与后续需求

## 归档索引

| 版本 | 主题 | 核心交付 |
|------|------|---------|
| `v0.1` | Room Bundle 设计 | RoomBundle、asset versioning、publish workflow |
| `v0.2` | 单命令房间部署 | `POST /api/deploy/room`、seo_engine bundle 首次部署 |
| `v0.3` | SEO Room Evolution Phase 1 | room patch、micro-release、upstream_artifacts 2C、article_path v2 |
| `v0.4` | Execution Contract | TaskContract 嵌入 skill 定义、closure validation、create-task/accept-task |
| `v0.5` | Task Intake | task template、material registry、context assembly、本地+远端执行验证 |
| `v0.6` | SEO Quality Runtime | SEO 专用 runtime agent、semantic quality gate |
| `v0.7` | Task Deliverable Access | `GET /api/review/deliverable/{task_id}` + `/download`、DeliverablePolicy、双 artifact 定位（deliverable + deliver_meta） |

## 当前工作区

`current/` — **v0.8 Node Gate（节点放行三门）**。需求 v0.8 + 分析 v0.3 + 技术方案 v0.3 + 项目管理 v0.2。Module A+B 已完成，Module C（execution_summary）待实现。

## 归档规则

1. 每份文档必须带 `Version`、`Date`、`Status`、`Owner`。
2. 当前轮次完成后整体归档到 `archive/v{N}/`，不在归档目录继续演化。
3. 若新需求引用历史结论，应显式指向归档版本（如 `../archive/v0.7/`）。
