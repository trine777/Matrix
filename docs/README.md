# Docs Index

Version: `v0.2`
Date: `2026-03-19`
Status: `Active Index`
Owner: `Matrix post-v1`

---

用途：

- 作为 `docs/` 根目录总索引
- 区分当前有效文档与历史归档文档

## 当前有效入口

1. [`v1-design/`](./v1-design/)
   - v1 冻结规范（concept + engineering）
   - 当前运行内核的主规范来源

2. [`POST-V1.md`](./POST-V1.md)
   - post-v1 路线、已完成迭代汇总、下一阶段方向
   - v0.1-v0.7 共 7 轮迭代已完成

3. [`version-iteration/`](./version-iteration/)
   - post-v1 版本化需求、执行设计、归档总入口
   - 7 个归档版本（v0.1-v0.7）+ 当前工作区

4. [`retro/`](./retro/)
   - 流程复盘存档（3 份）
   - 新需求 review 时对照检查

5. [`issues/`](./issues/)
   - 已知问题追踪（4 条）
   - 含 Issue 004: revision round context gap（已识别，未修复）

## 历史归档

1. [`demo-extract/`](./demo-extract/)
   - 早期 demo / prototype 提取文档

## 规则

1. 新需求文档写入 `docs/version-iteration/current/`
2. 完成后归档到 `docs/version-iteration/archive/v{N}/`
3. `docs/` 根目录只保留当前有效入口和明确标识为归档的目录
