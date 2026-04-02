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

### Discussion Room：讨论车间 — ✅ Closed

- **目录**：`discussion-room/`
- **状态**：✅ 后端实现完成，PR #18 merged，生产验证通过（2026-04-02）
- **产出**：9 文档 3×3 设计 + 后端实现 + 3 场生产讨论会（8 项 Area 架构决策）
- **后续**：DiscussionContract（D3 决策）+ Discussion Agent Worker

### Room Compiler：skill → room 声明式编译器

- **文档**：`ROOM-COMPILER.md` v0.4
- **状态**：✅ 实现完成（2026-03-30）
- **实现**：`internal/compiler/` (8 files) + `cmd/compile-room/main.go` + `manifests/`
- **验证**：SEO engine 57 assets zero diff vs Python 编译器；deliverable package 21 assets 通过；16 个单元测试全通过
- **CLI**：`go run cmd/compile-room/main.go -manifest manifests/seo-engine.yaml [-register URL] [-validate-only] [-json]`
- **待归档**：Python 脚本 `scripts/compile_*.py` 标记 deprecated

### Area：房间集群容器（港口模型）

- **文档**：`AREA.md` v0.1
- **状态**：Draft — 需求分析
- **目标**：Room 上层容器，提供跨 Room 编排（Governor）、外部接入（Dock）、产物流转（Flow）
- **核心隐喻**：港口 = Area，工厂 = Room，码头 = Dock，仓库 = Box，港务局 = Governor
- **优先级**：P1（解除 Room 孤岛 + 外部知识/工具接入）

### Box：产物仓库（独立存储 + 多下游交付）

- **目录**：`box/`（3×3 演进矩阵）
- **当前阶段**：构界列·定法 v0.1 进行中
- **核心**：Room 的运输车终点，独立建模的存储容器，兼容通用格式，支持多下游消费者
- **隐喻**：工厂（Room）→ 质检（Review）→ 集装箱（Box）→ 多个提货方
- **变更**：上线后关闭 `/review/deliverable/{id}/download`，交付职能由 Box API 接管
- **优先级**：P1（解除 Room = 工厂+仓库+交易窗口 的耦合）

### Module D：评定轨 shadow → enforced（被动）

- **状态**：数据积累中
- **quality-gate 服务**：`matrix-quality-gate.fly.dev` 已上线
- **决策条件**：30+ 条评定轨数据 + 相关性 > 0.7
- **预计**：2-4 周

## 开发规则

1. 新文档必须带 Version / Date / Status / Owner
2. 引用历史结论应指向归档目录
3. 当前轮次完成后整体归档
