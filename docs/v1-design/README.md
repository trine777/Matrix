# v1 设计文档

> 技术栈无关的设计规范。意图驱动，通用化生产版本。
> 前身: Demo (Python/FastAPI/文件系统) → 归档于 `../demo-extract/`

---

## 文件清单

| 文件 | 内容 | 状态 |
|------|------|------|
| `concept-model.md` | **核心**: 概念模型定稿 — 所有对象、状态机、绑定关系、XingJi、编译管线 | **已定稿** |
| `system-engineering.md` | 系统工程：架构决策点、模块拆分、迁移阶段 | 待更新 |
| `contracts.md` | 边界契约：四层契约、XingJi 不变量、进化规则 | **已对齐** |
| `api-rules.md` | API 规则：版本绑定、路径选择、注册顺序、并发 | **已对齐** |
| `data-ownership.md` | 数据归属：五层模型 (Global/Room/Instance/Task/Session)、Workshop 数据 | **已对齐** |
| `nail-protocol.md` | 灵钉接入协议 (ONIP)：OrganNail→SkillSpec→CellSpec→Node 全管线 | **已对齐** |

## 核心决策 (concept-model.md)

- **运行时主链**: Workflow → Node → Cell → Skill (三层调度)
- **状态机**: Task (业务治理) + RoomInstance (运行生命周期) + Seat (执行承载)
- **XingJi**: 能力路由，与状态机正交 (WHEN vs HOW)，v1 实现 4/7 种
- **Room**: 7 固定槽位 + 三层表面 + 10 字段最小协议
- **编译管线**: OrganNail → SkillSpec → CellSpec (显式) → NodeTemplate → Workflow
- **Petal**: 保留为 Workshop 组织概念，不进 runtime 主链
- **Workshop**: 异步离线为主，v1 promote 需人工审批

## 下一步

1. 基于 `concept-model.md` 更新 `system-engineering.md` 的架构决策
2. 选定技术栈，开始 v1 实现
