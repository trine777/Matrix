# Current Version Iteration

Version: `v0.8`
Date: `2026-03-19`
Status: `Active — Node Gate Phase 1a + 1b implemented, execution_summary 待补齐`
Owner: `Matrix post-v1`

---

用途：

- 承接新的 `post-v1` 版本需求
- 作为当前工作区入口

当前状态：

1. `seo_engine_room article_path v2 Phase 1` 已归档到 `../archive/v0.3/`。
2. `Execution Contract` 已归档到 `../archive/v0.4/`。
3. `Task Intake` 已归档到 `../archive/v0.5/`。
4. `SEO Quality Runtime` 已归档到 `../archive/v0.6/`。
5. `Task Deliverable Access` 已归档到 `../archive/v0.7/`。
6. `current/` 中与 `v0.7` 完全一致的重复副本已清理。
7. 当前主需求为 [NODE-QUALITY-GATE.md](./NODE-QUALITY-GATE.md)。
8. 当前状态：Phase 1a（硬规则 + 过程门）+ Phase 1b（HTTP LLM 评定轨 shadow + 反馈注入 contract）已完成。
9. 新需求应从本目录重新起文档，不直接修改归档版本。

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

2. 若引用历史结论，应显式指向归档目录（如 `../archive/v0.7/`）。

3. 当前轮次完成后，再整体归档，不在归档目录继续演化。
