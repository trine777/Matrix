# SEO-ROOM-EVOLUTION-DELIVERY-PLAN

Version: `v0.1`
Date: `2026-03-17`
Status: `Completed`
Owner: `Matrix post-v1`
Depends on: `DECISION-ROOM-EVOLUTION-PATH.md`, `ROOM-PATCH-MECHANISM.md`, `SEO-ARTICLE-PATH-V2.md`

---

## 1. Purpose

把 `seo_engine_room` 的本轮演化需求拆成可交付的生产项目排期，并记录交付完成状态。

核心问题：

- 当前设计已经基本冻结，如何按任务块推进交付
- 哪些工作应先做，哪些工作依赖前置
- 每一块的产物、验收标准、风险是什么

---

## 2. Delivery Goal

本轮项目目标不是“完成完整 SEO 专家房间”，而是完成：

`seo_engine_room article_path v2 的 Phase 1 升级`

具体包括：

1. 引入 `data_evidence_node`
2. 升级 `node-article-write-v2` 以消费证据
3. 通过 `room-evolve` 生成 `micro-release`
4. 在 `dev/staging` 环境完成一次真实可回滚的房间升级验证

不包括：

- `visual_enrichment_node` 正式落地
- CMS / refresh / performance tracking
- 多语言 / 本地 / 视频 / 外链专项

当前结论：

`Block A-F 已全部完成，本轮 Phase 1 需求关闭。`

---

## 3. Delivery Principles

1. **先冻结执行设计，再写代码**
2. **先做最小可运行链，再做增强**
3. **所有生产变更必须可回滚**
4. **增量迭代走 micro-release，不走手工散改**
5. **以任务块交付，不以零散文件交付**

---

## 4. Work Breakdown

### Block A: 设计冻结

目标：

- 把当前需求、机制、路径、资产边界收成可执行基线

输入：

- `SEO-CONTENT-ROOM-EVOLUTION.md`
- `SEO-ROOM-CAPABILITY-GAPS.md`
- `ROOM-ASSET-PACKAGING.md`
- `ROOM-PATCH-MECHANISM.md`
- `DECISION-ROOM-EVOLUTION-PATH.md`
- `SEO-ARTICLE-PATH-V2.md`

交付物：

- 冻结后的执行文档集
- 当前排期文档（本文）

完成标准：

- D1 / D2 / D3 已冻结
- `PATH-V2` 可直接指导开发
- 不再存在生效路径冲突

状态：

- `PASS` — 全部文档冻结

---

### Block B: Room Patch 机制实现

目标：

- 落地 `room-evolve / room-add-node / room-remove-node`
- 支持 `micro-release`
- 支持环境分层激活语义

交付物：

- `EvolveService`
- `EvolveStore`
- room patch HTTP routes
- `micro-release` release record 写入
- activation check

完成标准：

- `dry_run` 可返回 changeset
- `target_env=dev` 时 patch 后可直接 active
- `target_env=staging/prod` 时 patch 后仅创建 staged release
- 可调用现有 promote/rollback 完成切换

验收：

- patch 机制独立测试通过
- 至少一条已有节点的 add/remove/evolve 测试通过

依赖：

- Block A

状态：

- `PASS` — env-layered activation 实现 + 3 个集成测试通过（AddRemoveNode / StagedPromote / ArticlePathV2）

---

### Block C: upstream_artifacts 2C 落地

目标：

- 把 contract 传递升级到 `map[node_id] -> ArtifactRef`

交付物：

- `plugin.go buildContract` 升级
- `TaskContractInput.UpstreamArtifacts` 类型升级
- 对应 mock / test 适配

完成标准：

- 当前节点可按 `node_id` 读取任意上游 artifact
- 不依赖前一个节点转发

验收：

- 旧主链测试仍通过
- 新结构测试通过

依赖：

- Block A

状态：

- `PASS` — 已在 v1 实现中落地

---

### Block D: 新资产定义与注册

目标：

- 按 `SEO-ARTICLE-PATH-V2` 生成并注册 Phase 1 所需新资产

范围：

- `seo_data_evidence.*` 4 个 skill
- `cell-seo-data-evidence`
- `node-data-evidence`
- `seo_article_writer.write_seo_body_v2`
- `cell-seo-article-writer-v2`
- `node-article-write-v2`

交付物：

- 新 skill YAML
- 新 cell YAML
- 新 node YAML
- 注册请求或注册脚本

完成标准：

- 所有新资产都可通过 admin API 注册
- 引用完整
- 无 dangling `skill_refs`

验收：

- admin 注册成功
- 新增资产可被读取

依赖：

- Block A
- Block C（建议先完成，避免 contract 假设失效）

状态：

- `PASS` — 9 个新资产文件创建，bundle validation 574/574 通过，deploy 注册 67 assets

---

### Block E: article_path v2 业务切换

目标：

- 用 `room-evolve` 将 `article_path` 从 v1 切到 Phase 1 v2

切换内容：

- 插入 `node-data-evidence`
- 替换 `node-article-write` 为 `node-article-write-v2`

交付物：

- `room-evolve` 请求 payload
- 新 `wf-seo-article-v2`
- 新 `room-seo-engine-v2`
- 新 `micro-release`

完成标准：

- `dry_run` 结果正确
- `dry_run=false` 后生成新 workflow + room version
- `staging/prod` 不立即激活

验收：

- release 记录存在
- 新 room/workflow 版本链正确
- 旧版本未被错误破坏

依赖：

- Block B
- Block D

状态：

- `PASS` — dry_run + real evolve + rollback 集成测试通过（TestIntegration_RoomEvolve_ArticlePathV2）

---

### Block F: 端到端验证

目标：

- 验证 article_path v2 真正提升房间产物

范围：

- `dev` 环境立即激活验证
- `staging` 环境 staged -> promote 验证
- 回滚验证

交付物：

- 一条真实任务验证记录
- smoke / patch / promote / rollback 验证结果

完成标准：

- `node-data-evidence` 正常产出 `evidence_pack`
- `node-article-write-v2` 正常消费 `evidence_pack`
- 最终文章正文包含证据整合
- rollback 后恢复到不含 evidence 的旧 path

验收：

- dev 激活成功
- staging promote 成功
- rollback 成功

依赖：

- Block E

状态：

- `PASS` — dev 激活 + 5 节点 E2E 走通 + rollback 验证（TestIntegration_ArticlePathV2_E2E）

---

## 5. Suggested Sequence

建议按以下顺序推进：

1. `Block A` — 设计冻结
2. `Block C` — upstream_artifacts 2C
3. `Block B` — Room Patch 机制
4. `Block D` — 新资产定义与注册
5. `Block E` — article_path v2 切换
6. `Block F` — 端到端验证

原因：

- `Block C` 是 `PATH-V2` 的真实输入前提
- `Block B` 是房间微迭代的生效机制
- `Block D` 依赖新 contract 语义
- `Block E/F` 是业务落地与验证

---

## 6. Milestones

### M1: Patch Base Ready

包含：

- Block B
- Block C

达成标准：

- patch 机制可用
- upstream_artifacts 2C 已落地

### M2: Evidence Assets Ready

包含：

- Block D

达成标准：

- 新 skill/cell/node 均已注册

### M3: article_path v2 Live

包含：

- Block E

达成标准：

- dev/staging 可生成 `micro-release`

### M4: Business Validation Complete

包含：

- Block F

达成标准：

- evidence 路径真实可用
- promote / rollback 完成验证

---

## 7. Risks

### R1. Room Patch 与 release 语义实现不一致

影响：

- staging/prod 激活时机错误

控制：

- 先实现 `staged -> promote`
- 不允许生产环境 patch 后直接生效

### R2. upstream_artifacts 改动引发旧链回归

影响：

- 现有内容链被打断

控制：

- 先补 contract 兼容测试
- 保证旧路径回归测试全部通过

### R3. data_evidence 产物不稳定

影响：

- evidence_pack 质量低
- writer 无法稳定消费

控制：

- 先做 shape gate
- 先不引入复杂 cross-artifact semantic gate

### R4. 资产注册成功但 patch 切换失败

影响：

- 新资产存在但业务路径未完成

控制：

- Block D 与 Block E 分开验收
- patch 前必须先 dry_run

---

## 8. Delivery Unit Definition

本轮项目每个任务块都应按这 4 个单位交付：

1. 代码或资产变更
2. 对应文档更新
3. 测试或验证记录
4. 可回滚说明

没有这 4 项，不算完成。

---

## 9. One-Sentence Plan

`先把 patch 机制和 upstream artifact 通路打通，再注册 evidence 资产，随后用 room-evolve 做 article_path v2 的 micro-release，并完成 promote/rollback 业务验证。`
