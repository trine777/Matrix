# Current Version Iteration

Version: `v0.4`
Date: `2026-03-17`
Status: `Open — workspace reset after v0.3 archive`
Owner: `Matrix post-v1`

---

用途：

- 承接新的 `post-v1` 版本需求
- 作为当前工作区入口
- 与 `archive/v0.1/`、`archive/v0.2/`、`archive/v0.3/` 隔离

当前状态：

1. 当前工作区已重置为空。
2. `seo_engine_room article_path v2 Phase 1` 已归档到 `../archive/v0.3/`。
3. 新需求应从本目录重新起文档，不直接修改归档版本。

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
