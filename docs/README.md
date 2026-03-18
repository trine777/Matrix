# Docs Index

Version: `v0.1`
Date: `2026-03-17`
Status: `Active Index`
Owner: `Matrix post-v1`

---

用途：

- 作为 `docs/` 根目录总索引
- 区分当前有效文档与历史归档文档
- 避免历史设计稿继续被误当成当前主入口

## 当前有效入口

1. [`v1-design/`](./v1-design/)
定位：
- `v1` 冻结规范
- 当前运行内核与工程实现的主规范来源

2. [`POST-V1.md`](./POST-V1.md)
定位：
- `post-v1` 路线与优先级
- 不承载具体需求执行细节

3. [`version-iteration/`](./version-iteration/)
定位：
- `post-v1` 版本化需求、执行设计、排期、归档总入口
- 当前所有新增需求应优先从这里开始

4. [`retro/`](./retro/)
定位：
- 流程复盘存档（需求分析、实现、review 环节的失误案例）
- 每份复盘带根因分析和后续检查清单
- 新需求 review 时必须对照 retro 检查清单

## 历史归档

1. [`demo-extract/`](./demo-extract/)
定位：
- 早期 demo / prototype 提取文档
- 只做历史参考，不作为当前实现依据

2. [`version-iteration/archive/v0.3/supporting/`](./version-iteration/archive/v0.3/supporting/)
定位：
- `seo_engine_room article_path v2 Phase 1` 的支持材料归档
- 包含：
  - `SEO-ENGINE-INVENTORY.yaml`
  - `SEO-ENGINE-ROOM-MAPPING.md`
  - `seo_engine_room_definition.draft.yaml`
- 这些文档仍可作为编译输入与历史参考，但不再是 `docs/` 根目录当前入口

## 规则

1. 新需求文档优先写入 `docs/version-iteration/current/`
2. 历史版本文档优先归档到 `docs/version-iteration/archive/`
3. `docs/` 根目录只保留：
- 当前有效入口
- 明确标识为归档的目录
