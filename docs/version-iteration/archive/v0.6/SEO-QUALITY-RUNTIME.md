# SEO 内容质量运行时需求

Version: `v0.1`
Date: `2026-03-18`
Status: `Implemented — archived in v0.6`
Owner: `Matrix post-v1`
Depends on:
- `TASK-INTAKE.md`
- `../archive/v0.4/EXECUTION-CONTRACT-GAP.md`

---

## 0. 结论先行

`Task Intake` 这轮已经通过，问题不再是“任务能不能发起”或“Room 能不能接单”。

当前暴露出来的下一阶段核心问题是：

`内容质量不稳定。`

更具体地说：

1. Matrix 已经能把 `TaskContract`、`skill_refs`、`skills[]` 下发给 agent。
2. 但第三方/临时 agent 只要交出“结构上合格”的 artifact，就可能一路推进到 `pending_review`。
3. 平台当前主要检查 `output_required_fields`，没有把 `semantic_quality` 真正做成运行时门槛。

因此下一阶段不应继续扩展 task intake，而应解决：

`谁来稳定地产出高质量内容，以及谁来拦住低质量内容。`

---

## 1. 问题定义

本轮验证已经证明：

- `Task Intake -> create-task -> accept-task` 可用
- `Room -> Workflow -> Contract` 可用
- 远程 runtime agent 也能接任务并推进 workflow

但同样证明了两个质量缺口：

### 1.1 Agent 质量缺口

第三方或临时 agent 可以：

- 跑通 Plugin API
- 提交 artifact
- 推进节点

但不能保证：

- 按 `cell.skills[]` 的顺序和语义执行
- 真正消费 `TaskContract` 中的 `skills[].expression / constraints`
- 在长节点执行期间稳定 `heartbeat / resume`
- 产出符合房间预期质量的文章

### 1.2 平台质量缺口

平台当前的 `finish-node` 主要做的是结构检查：

- 字段存在
- artifact 是 JSON object

而不是内容质量检查：

- 论点是否充实
- 品牌语义是否准确
- 是否真正消费了上下文
- 是否只是空泛改写

结果是：

`低质量内容也可能被推进到 pending_review。`

---

## 2. 下一阶段目标

为 `seo_engine_room` 补一层真正可控的质量运行时。

最小目标分两块：

### A. 专用 SEO Runtime Agent

不是通用第三方 agent，而是 `Matrix-aware` 的专用执行体。

它至少必须：

1. 以 `TaskContract` 为第一真相
2. 理解并执行 `cell.skills[]`
3. 消费 `upstream_artifacts`
4. 在长节点期间稳定 `heartbeat`
5. 支持 `blocked -> resume`
6. 在提交前做本地自检

### B. 语义质量门

让平台不只检查“字段有没有”，还要检查“内容是否像样”。

最小要覆盖：

1. 主题一致性
2. 品牌定位一致性
3. 关键关键词覆盖
4. 结构完整性
5. 上下文消费痕迹
6. 明显空泛/模板化内容拦截

---

## 3. Phase 1 边界

Phase 1 只解决最核心的 SEO 文章质量问题。

### 包含

1. 一个 `seo_content` 专用 runtime agent
2. `article_path` 写作链的基本执行质量保证
3. `node-article-write` / `node-content-optimize` / `node-deliver` 的最小语义门
4. 执行日志中能看见：
   - 当前 node
   - 使用了哪些 skill
   - 是否消费了 upstream artifact

### 不包含

1. 所有房间的通用 agent 平台
2. 多 agent 协作框架
3. Web UI
4. 复杂打分系统
5. 自动 reviewer 替代人工 review

---

## 4. 关键决策

### D1. 质量问题的优先解法

`先补专用 agent，再补强语义 gate。`

原因：

- 只有 gate，没有好 agent，系统只会频繁拒稿
- 只有好 agent，没有 gate，系统仍然不可控
- 但工程顺序上必须先有一个可控执行体，再定义稳定 gate

### D2. Task Intake 不再是当前主问题

`Task Intake 本轮视为通过。`

后续质量需求不再回到“怎么发起任务”，而是聚焦：

- 执行质量
- 运行稳定性
- 内容语义质量

### D3. 第三方 agent 的定位

`第三方 agent 只保留为接入验证工具，不再作为生产级执行体。`

---

## 5. 验收标准

### Q1. 专用 agent

针对一个新的 `seo_content` 任务：

- 能完整跑到 `pending_review`
- 能稳定维持 seat，不因为长节点变成 `agent_lost`
- 执行日志可说明当前 node 与 skill 使用情况

### Q2. 内容质量

最终文章至少满足：

1. 主题不跑偏
2. 品牌解释准确
3. 项目定位出现且自然
4. 关键词覆盖自然，不堆砌
5. 至少有明确结构分层
6. 不是模板化空话

### Q3. 平台 gate

当产出明显低质量时：

- 不应直接进入 `pending_review`
- 应被拦在运行时，返回 `retry` 或 `failed`

---

## 6. 下一步文档

如果这个方向确认，下一步建议拆两份：

1. `SEO-RUNTIME-AGENT.md`
   - 专用 agent 的能力边界
   - skill 执行语义
   - heartbeat / resume 策略

2. `SEO-SEMANTIC-QUALITY-GATES.md`
   - 哪些 gate 要真正执行
   - 运行时判定标准
   - 失败时返回什么状态

---

## 7. 一句话结论

`Task Intake 已通过；下一阶段不是继续发任务，而是补一个专用 SEO 执行 agent，并把语义质量门真正落到运行时。`
