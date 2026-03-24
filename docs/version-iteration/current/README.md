# Current Version Iteration

Version: `v0.9`
Date: `2026-03-24`
Status: `Active — 编译器升级 + Module D 数据积累`
Owner: `Matrix post-v1`

---

## 已归档

1. `v0.1` ~ `v0.8` — see `../archive/`
2. `v0.9-reset-task` — Issue-006 reset-task 端点（PR #16, 2026-03-24 merged + deployed）

## 已关闭

- **Issue-006**: `POST /api/admin/reset-task` → resolved (PR #16, 2026-03-24)

## 活跃需求

### Room Compiler：skill → room 声明式编译器

- **文档**：`ROOM-COMPILER.md` v0.1
- **状态**：Draft — 技术方案已写，待 review + 实现
- **目标**：统一 compile_seo_engine.py 和 compile_deliverable_package.py 为四阶段管线（Parse → Validate → Resolve → Freeze）
- **优先级**：P1（Minecraft 模式的基础设施）

### Module D：评定轨 shadow → enforced（被动）

- **状态**：数据积累中
- **quality-gate 服务**：`matrix-quality-gate.fly.dev` 已上线
- **决策条件**：30+ 条评定轨数据 + 相关性 > 0.7
- **预计**：2-4 周

## 开发规则

1. 新文档必须带 Version / Date / Status / Owner
2. 引用历史结论应指向归档目录
3. 当前轮次完成后整体归档
