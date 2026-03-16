# v1 设计文档

> 意图驱动，通用化生产版本。
> 前身: Demo (Python/FastAPI) → branch `demo` / tag `demo-final`

---

## 目录结构

```
v1-design/
├── PROJECT.md             # 项目计划、里程碑、当前进度
├── concept/               # 概念层 (已定稿)
│   ├── concept-model.md   # 核心: 所有对象、状态机、绑定、XingJi、编译管线
│   ├── contracts.md       # 边界契约、不变量、进化规则
│   ├── api-rules.md       # 版本绑定、路径选择、并发、幂等
│   ├── data-ownership.md  # 五层数据模型、归属规则、守卫者
│   ├── nail-protocol.md   # 灵钉接入协议 (ONIP) 全管线
│   └── system-engineering.md  # 历史讨论稿 (informational, 非规范来源)
│
└── engineering/           # 工程层 (可执行级)
    ├── state-machines.md  # 三套转换表: from→trigger→guard→to→side_effect
    ├── plugin-api.md      # Plugin API 精确 schema + 错误码
    ├── review-api.md      # Review API 精确 schema + 错误码
    ├── main-chains.md     # 主链伪代码: create-task / enter-room / finish-node / review-submit / resume-instance
    └── persistence.md     # 持久化模型: 每字段分类 + 幂等键 + 不可变标记
```

## 开发入口

- 先看 [`PROJECT.md`](./PROJECT.md) 了解当前阶段、里程碑和执行顺序
- 规范实现以 `concept/{concept-model,contracts,api-rules,data-ownership}.md` + `engineering/*.md` 为准
- `concept/system-engineering.md` 是历史讨论稿，不作为实现依据

## 核心决策 (concept/concept-model.md)

- **运行时主链**: Workflow → Node → Cell → Skill (三层调度)
- **状态机**: Task (业务治理) + RoomInstance (运行生命周期) + Seat (执行承载)
- **XingJi**: 能力路由，与状态机正交 (WHEN vs HOW)，v1 实现 4/7 种
- **Room**: 7 固定槽位 + 三层表面 + 10 字段最小协议
- **编译管线**: OrganNail → SkillSpec → CellSpec (显式) → NodeTemplate → Workflow
- **Workshop**: 异步离线为主，v1 promote 需人工审批
