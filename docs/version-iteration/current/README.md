# Current Version Iteration

Version: `v0.7`
Date: `2026-03-19`
Status: `Open — workspace reset after v0.6 archive`
Owner: `Matrix post-v1`

---

用途：

- 承接新的 `post-v1` 版本需求
- 作为当前工作区入口
- 与 `archive/v0.1/`、`archive/v0.2/`、`archive/v0.3/` 隔离

当前状态：

1. `seo_engine_room article_path v2 Phase 1` 已归档到 `../archive/v0.3/`。
2. `Execution Contract` 已归档到 `../archive/v0.4/`。
3. `Task Intake` 已归档到 `../archive/v0.5/`。
4. `SEO Quality Runtime` 已归档到 `../archive/v0.6/`。
5. 当前工作区已重置，准备承接下一轮需求。
6. 新需求应从本目录重新起文档，不直接修改归档版本。

当前需求：
- [TASK-DELIVERABLE-ACCESS.md](./TASK-DELIVERABLE-ACCESS.md)
  - 主需求：系统迭代，提供 task 粒度最终成品获取与下载能力
- [REVIEWED-DELIVERABLE-PACKAGE.md](./REVIEWED-DELIVERABLE-PACKAGE.md)
  - 状态：背景草案，已降级为非当前主线
- [DELIVERABLE-NAIL-ORDER.md](./DELIVERABLE-NAIL-ORDER.md)
  - 状态：资产储备，后续多 Room 交付胞式可复用
- [DELIVERABLE-NAIL-SPECS.md](./DELIVERABLE-NAIL-SPECS.md)
  - 状态：资产储备，非本期主实现前提

新需求建议最小结构：

1. 一个主需求文档
2. 一个执行/交付文档
3. 如需冻结决策，再补 decision 文档

规则：

1. 新文档必须带：
- `Version`
- `Date`
- `Status`
- `Owner`

2. 若引用历史结论，应显式指向：
- `../archive/v0.1/`
- `../archive/v0.2/`
- `../archive/v0.3/`

3. 当前轮次完成后，再整体归档，不在归档目录继续演化。
