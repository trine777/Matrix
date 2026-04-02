# Area：房间集群容器

> 法定其真，义定其名，序定其形；三者互校互促，涌现其场。

**当前阶段**：3×3 文档完成，待代码实现。

---

## 3×3 演进矩阵

```
         构界(定)        铸形(造)        行世(运)
内核      定法 ✓          成器 ✓          入世 ✓
产品      显义 ✓          成路 ✓          成式 ✓ (v1 纯 API)
外观      立序 ✓          成场 ✓ (v1 无前端) 成相 ✓ (v1 无前端)
```

✓ = 完成  ◐ = 进行中  ○ = 待开

---

## 输入：讨论会决策（D1-D8）

| # | 决策 | 核心结论 |
|---|------|---------|
| D1 | Room 统一抽象 | 共享 5 张表，引擎独立 service |
| D2 | 产物 output_type | 扩展 artifacts 表，Flow 按 output_type 匹配 |
| D5 | Flow v1 手动触发 | Owner 调 trigger-flow，不自动化 |
| D6 | Area/Room Owner 分权 | Area Owner 管路由，Room Owner 入站否决 |
| D7 | Area 无状态机 | 命名容器，不聚合 Room 健康 |
| D8 | API ≤5 端点 | register-room / deregister-room / define-flow / list-flows / trigger-flow |

不直接影响 Area 但相关：
| D3 | DiscussionContract | 讨论车间 Agent 统一合约（P2 独立需求） |
| D4 | Agent 身份最小对齐 | 延后到 Area v2 |

**旧文档**：`../AREA.md` v0.4 已标记 SUPERSEDED。旧文档说"Area 是定义层对象，不参与运行时"——**讨论会推翻了这一点**：Area v1 的 `trigger-flow` 是实例级操作（Owner 手动触发具体产物流转），因此 Area 同时参与定义层（注册蓝图+定义 Flow 规则）和运行层（触发具体 Flow）。

## 组装模型

- Area 注册**蓝图**（room_definitions），管理**实例**（room_instances）
- Flow 规则在蓝图级（source_room_key + output_type → target_room_key + task_type）
- Flow 触发在实例级（具体 artifact → 按规则创建具体 task）

## 依赖

| 依赖 | 状态 | 影响 |
|------|------|------|
| D2 (output_type) | **P0 待实现** | Flow 匹配前提 |
| Box | P1 构界中 | Flow 可路由到 Box |

---

## 目录结构

```
area/
├── README.md
├── construction/
│   ├── KERNEL.md        ← 内核·定法
│   ├── PRODUCT.md       ← 产品·显义
│   └── APPEARANCE.md    ← 外观·立序
├── engineering/
│   ├── KERNEL.md        ← 内核·成器
│   ├── PRODUCT.md       ← 产品·成路
│   └── APPEARANCE.md    ← 外观·成场
└── runtime/
    ├── KERNEL.md        ← 内核·入世
    ├── PRODUCT.md       ← 产品·成式
    └── APPEARANCE.md    ← 外观·成相
```
