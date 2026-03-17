# Current Version Iteration

Version: `v0.2`
Date: `2026-03-17`
Status: `Frozen — 设计冻结，Block A-F 全部 PASS`
Owner: `Matrix post-v1`

---

用途：

- 承接新的 `post-v1` 版本需求
- 作为当前正在推进的迭代工作区

当前需求：

1. `SEO-CONTENT-ROOM-EVOLUTION.md`
核心问题：
- 是否应新开房间，还是在现有 `seo_engine_room` 内升级
- 如何把文章产物从纯文本链升级为"论证 + 证据 + 表达增强"的内容链

2. `SEO-ROOM-CAPABILITY-GAPS.md`
核心问题：
- 当前 `seo_engine_room` 已经具备哪些可运行能力
- 哪些器官钉已经能加载，但还不够专业
- 从专业 SEO 角度，还缺哪些关键能力与优先补齐顺序

3. `ROOM-ASSET-PACKAGING.md`
核心问题：
- 房间资产如何沉淀而不碎片化
- 为什么内部应按细资产管理，但对外必须按房间包交付

4. `ROOM-PATCH-MECHANISM.md`
核心问题：
- 已部署房间的增量迭代机制
- patch 如何生效（micro-release 路径）
- upstream artifact 如何传递

5. `DECISION-ROOM-EVOLUTION-PATH.md`（已冻结）
决策结果：
- D1: C — registry 写入 + release 记录 + activation check
- D2: 2C — upstream_artifacts 按 node_id 索引，含 artifact_id/type/version/content
- D3: 3C — Room Patch 先行验证机制，再 PATH-V2 做首笔业务 patch

6. `SEO-ARTICLE-PATH-V2.md`（v0.2，可执行）
执行设计：
- article_path v1 → v2：插入 node-data-evidence + 替换 node-article-write-v2
- 通过 room-evolve 生成 micro-release
- 10 个新资产（4 skill + 2 cell + 2 node + workflow + room）

7. `SEO-ROOM-EVOLUTION-DELIVERY-PLAN.md`
核心问题：
- 如何把当前房间演化需求拆成任务块推进
- 各任务块的依赖、交付物、验收标准和风险是什么

规则：

1. 新需求文档写在本目录下。
2. 历史方案请优先引用 `../archive/v0.1/` 与 `../archive/v0.2/`，不要直接回写归档文档。
3. 若形成新的冻结方案，再归档为新的版本目录。
