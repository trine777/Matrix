# Version Iteration Docs

Version: `v0.4`
Date: `2026-03-17`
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

## 当前结构

1. `archive/v0.1/`
已归档的第一轮版本迭代文档。

包含：
- `DEVELOPMENT-EXECUTION.md`
- `ROOM-BUNDLE-SPEC.md`
- `ASSET-VERSIONING.md`
- `PUBLISH-WORKFLOW.md`

定位：
- 作为历史决策与已完成发布链设计的归档
- 供后续需求参考，不再作为当前主入口直接扩写

2. `archive/v0.2/`
已归档的第二轮版本迭代需求。

包含：
- `SINGLE-COMMAND-ROOM-DEPLOYMENT.md`

定位：
- 作为“单命令房间部署”需求的冻结归档
- 供后续部署入口产品化、CLI、CI/CD 接入时引用

3. `current/`
当前需求工作区。

定位：
- 承接新的版本迭代需求
- 放新的执行文档、方案草案、任务拆解
- 避免和 `v0.1` 历史结论混写

4. `archive/v0.3/`
已归档的第三轮版本迭代需求。

包含：
- `SEO-CONTENT-ROOM-EVOLUTION.md`
- `SEO-ROOM-CAPABILITY-GAPS.md`
- `ROOM-ASSET-PACKAGING.md`
- `ROOM-PATCH-MECHANISM.md`
- `DECISION-ROOM-EVOLUTION-PATH.md`
- `SEO-ARTICLE-PATH-V2.md`
- `SEO-ROOM-EVOLUTION-DELIVERY-PLAN.md`

定位：
- 作为 `seo_engine_room article_path v2 Phase 1` 的冻结归档
- 供后续 room patch、micro-release、SEO 内容房间继续演化时引用

## 归档说明

`archive/v0.1/` 对应的是第一轮迭代设计，核心主题是：

- `RoomBundle`
- `asset versioning`
- `publish workflow`
- `development execution`

`archive/v0.2/` 对应的是第二轮实现需求，核心主题是：

- `single-command room deployment`
- `seo_engine bundle as first deployable room sample`

`archive/v0.3/` 对应的是第三轮房间演化需求，核心主题是：

- `seo_engine_room` 内部升级，而不是新开房间
- `room patch / micro-release`
- `upstream_artifacts 2C`
- `article_path v2`
- `SEO 内容房间 Phase 1 交付`

以上文档已完成其阶段性使命，现归档保存。

后续若需要引用其中结论，应在新文档中显式引用归档版本，而不是直接在归档文档上继续改写。

## 新需求规则

新的版本需求从 `current/` 开始，建议遵守：

1. 每份文档必须带：
- `Version`
- `Date`
- `Status`
- `Owner`

2. 新文档优先写成：
- 一个主执行文档
- 若干支撑规范

3. 若新需求推翻 `v0.1` 的冻结决策，必须在新文档中明确写：
- 覆盖了哪个归档版本
- 覆盖了哪条历史决策

## 当前状态

- `v0.1` 版本迭代文档已归档
- `v0.2` 单命令房间部署需求已归档
- `v0.3` SEO room evolution Phase 1 已归档
- `current/` 已恢复为空工作区
- 下一步应在 `current/` 下建立新的需求文档，而不是继续改历史文档
