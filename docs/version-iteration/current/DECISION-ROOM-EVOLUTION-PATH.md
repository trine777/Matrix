# DECISION: 房间演化路径选型

Version: `v0.1`
Date: `2026-03-17`
Status: `Frozen`
Owner: `Matrix post-v1`

---

## 1. Background

当前有四份相关需求文档，对"如何迭代 seo_engine_room"给出了不同层面的约束：

| 文档 | 关注点 | 核心主张 |
|------|--------|----------|
| CAPABILITY-GAPS | 缺什么能力 | P0 补 data_evidence + visual_enrichment |
| CONTENT-ROOM-EVOLUTION | 怎么升级 | 先胞式、再行技、再 node，不要直接加节点 |
| ROOM-ASSET-PACKAGING | 资产怎么管 | 细粒度沉淀，房间级打包，release 级生效 |
| ROOM-PATCH-MECHANISM | 用什么机制改 | 最轻量 API，dry-run 预览，直接写 registry |

四份文档在一个关键问题上存在张力：

**Room Patch 改完之后的资产，应该怎么生效？**

---

## 2. 张力描述

### ASSET-PACKAGING 说

> 外部交付统一按房间包：validate → publish → smoke → promote。
> 不直接对散资产做运行时切换。

### ROOM-PATCH 说

> 全量 compile → deploy 太重。
> 需要一个轻量 API，调一次就能让新 workflow 生效。

### EVOLUTION 说

> 不要直接从"加两个节点"开始。
> 先定义胞式和行技，再落 node。

### 三者的交汇点

改一个房间的 workflow，到底要走多重的流程？

---

## 3. 待决策事项

### Decision 1: Patch 生效路径

Room Patch 改完资产后，通过什么路径让新版本生效？

---

#### 方案 A: Patch = micro-release（走 deploy pipeline）

```
patch 指令
  → 从当前 stable 状态生成虚拟 bundle
  → validate（闭包检查）
  → publish（写 registry + 创建 release 记录）
  → promote（激活 release，deprecate 旧版本）
```

优点：

- 完全符合 ASSET-PACKAGING 原则
- 每次 patch 产出一条 release 记录，可回滚
- 与 deploy pipeline 共享同一套验证逻辑
- 可追溯：release 记录里有 bundle_id、版本链

缺点：

- 流程仍然偏重（validate + publish + promote 三步）
- 需要在 deploy pipeline 内部新增"从 patch 构造 bundle"的路径
- smoke test 环节可能不适用于 micro-release（没有物理 bundle 可测）

适合场景：

- 生产环境
- 需要审计和回滚保障
- 团队协作

---

#### 方案 B: Patch = 直接写 registry（绕过 deploy pipeline）

```
patch 指令
  → 读当前 stable room + workflow
  → 创建新 workflow + 新 room_definition（写 registry）
  → deprecate 旧版本
  → 直接生效
```

优点：

- 最轻量，一个 API 调用完成
- 不需要 bundle 概念
- dry-run 已经覆盖了验证需求
- 适合快速迭代

缺点：

- 没有 release 记录，回滚需要额外机制
- 不产出 bundle，无法与现有 deploy pipeline 复用
- 违反 ASSET-PACKAGING "不直接对散资产做运行时切换"
- 生产环境缺乏审计链

适合场景：

- 开发/测试环境
- 单人迭代
- 快速验证

---

#### 方案 C: Patch = registry 写入 + release 记录（混合）

```
patch 指令
  → 读当前 stable room + workflow
  → 闭包验证（所有引用的 node/cell/skill 都存在）
  → 创建新 workflow + 新 room_definition（写 registry）
  → 创建 release 记录（关联到新 room_definition）
  → deprecate 旧版本
  → 生效
```

优点：

- 轻量（一个 API 调用）
- 有 release 记录，可回滚
- 闭包验证保证引用完整性
- 不需要物理 bundle，但保留 release 级追溯

缺点：

- 不走完整 deploy pipeline（跳过 smoke）
- 没有物理 bundle 文件，无法离线比较或备份
- 是 deploy pipeline 之外的第二条生效路径，增加系统复杂度

适合场景：

- 需要回滚但不需要完整 CI 链的环境
- 中等迭代速度

---

#### 方案 D: Patch = 编译器扩展（走完整 compile → deploy）

```
patch 指令
  → 修改编译器源定义（inventory + workflow map）
  → 重新 compile → 产出新物理 bundle
  → 走完整 deploy pipeline（validate → publish → smoke → promote）
```

优点：

- 完全复用现有 pipeline，不新增任何路径
- 物理 bundle 可备份、可比较、可审计
- 最符合 ASSET-PACKAGING 原则

缺点：

- 最重（这正是 ROOM-PATCH 要解决的问题）
- 依赖编译器，改一个节点位置也要重新编译
- 需要源头灵钉家族目录存在且可访问

适合场景：

- 大版本升级
- 跨房间部署
- 正式发布

---

### Decision 2: upstream artifact 传递

当前 `buildContract` 只传递前一个节点的 artifact 给当前节点。workflow 步骤增多后，后续节点无法获取早期节点的输出。

---

#### 方案 2A: 只传前一个节点（保持现状）

每个 cell 的 skill 指令中要求"保留并转发上游数据"。

优点：

- 不改系统
- 每个 node 的输出自包含

缺点：

- cell 设计复杂度增加（每个 skill 都要写 data forwarding 逻辑）
- artifact 体积逐步膨胀
- 如果某个 cell 忘了转发，下游就丢数据

---

#### 方案 2B: 传递所有上游节点的 artifact

```go
// 改 buildContract：收集所有 position < current 的 artifact
var upstreamArtifacts []json.RawMessage
for _, st := range steps {
    if st.Position < currentStep.Position {
        if art, _ := s.store.GetLatestArtifact(...); art != nil {
            upstreamArtifacts = append(upstreamArtifacts, art.Content)
        }
    }
}
```

优点：

- cell 设计更简单，不需要手动转发
- 每个 node 都能看到全部上游产物
- 改动很小（几行代码）

缺点：

- contract 中 upstream_artifacts 从单个变成数组，是 breaking change
- artifact 传输量增大
- 需要定义 upstream_artifacts 的结构（按 node_id 索引？还是按 position 排列？）

---

#### 方案 2C: 传递所有上游，按 node_id 索引

```json
{
  "upstream_artifacts": {
    "node-keyword-research": { "keyword_clusters": [...] },
    "node-data-evidence": { "evidence_pack": [...] }
  }
}
```

优点：

- cell 可以按名字精确取用上游产物
- 不需要关心 position
- 语义清晰

缺点：

- upstream_artifacts 结构从 `json.RawMessage` 变成 `map[string]json.RawMessage`
- 需要更新 contract 定义和所有消费方

---

### Decision 3: 文档顺序

是否需要先完成 SEO-ARTICLE-PATH-V2（定义 data_evidence cell 的完整 schema 和 skill 设计），再实现 Room Patch 机制？

---

#### 方案 3A: 先 PATH-V2，再 Room Patch

```
PATH-V2（设计 cell）→ Room Patch（实现机制）→ 应用 patch
```

优点：

- 符合 EVOLUTION 的优先级（先胞式，再 node）
- cell 设计就绪后，Room Patch 的第一次使用就有明确的目标

缺点：

- 串行，慢

---

#### 方案 3B: 并行

```
PATH-V2（设计 cell）  ──┐
                        ├→ 应用 patch
Room Patch（实现机制） ──┘
```

优点：

- 快
- 两个工作流独立，不互相阻塞

缺点：

- Room Patch 实现时没有真实 case 驱动，可能做偏

---

#### 方案 3C: Room Patch 先行，用现有节点验证

```
Room Patch（实现机制）→ 用现有 node 做一次 add/remove 验证 → PATH-V2 → 用 patch 插入 data_evidence
```

优点：

- 快速验证机制可用性
- 不依赖新 cell 设计就能跑通

缺点：

- 第一次 patch 没有实际业务价值（只是验证机制）

---

## 4. Decision

```
Decision 1: C
Decision 2: 2C
Decision 3: 3C
```

### 补充约束

1. **C 必须补最小 smoke/activation check**，否则只是带 release 记录的 B。具体要求：patch 提交后、release 激活前，至少验证新 room_definition 的 workflow 可以被 `buildContract` 正常组装（即 node → cell → skill 引用链完整且可加载）。这是区分 C 和 B 的关键门槛。

2. **2C 的 upstream_artifacts 结构**应为 `map[node_id] → {artifact_id, artifact_type, version, content}`，而不是裸 content。带上 artifact_id 和 version 可以支持后续的 artifact 引用追踪和缓存。

3. **3C 的执行节奏**：先用现有已注册节点验证 patch 机制可用性，再拿 PATH-V2 做第一笔有业务价值的 patch。这最符合当前"先建路再放货"的节奏。

4. **生产与开发共享 C 路径，但激活语义分层**：

   | 环境 | patch 后状态 | 激活方式 | deprecate 旧版本时机 |
   |------|-------------|---------|---------------------|
   | dev | `active` | 立即生效 | patch 执行时立即 deprecate |
   | staging | `staged` | 需显式 `POST /api/deploy/promote` | promote 时才 deprecate |
   | prod | `staged` | 需显式 promote + 人工确认 | promote 时才 deprecate |

   也就是说：dev 环境 patch 后直接切换；staging/prod 环境 patch 只创建 staged micro-release 和新版本资产，但不激活、不 deprecate 旧版本，直到显式 promote。

---

## 5. 定位关系

决策确认后，各文档的定位如下：

```
CAPABILITY-GAPS            诊断层 — 缺什么、补什么顺序
         ↓
CONTENT-ROOM-EVOLUTION     产品层 — cell/行技/contract/gate 怎么升级
         ↓
SEO-ARTICLE-PATH-V2        执行层 — 新 cell 的 schema/skill/artifact 设计（v0.2）
         ↓
ROOM-ASSET-PACKAGING       管理层 — 资产沉淀与交付规则
         ↓
ROOM-PATCH-MECHANISM       机制层 — patch API + micro-release 路径
         ↓
DECISION (本文档)           决策层 — 选型与约束
```

### 两条部署路径并存

| 路径 | 入口 | 适用场景 | 产物 |
|------|------|----------|------|
| compile → deploy | 编译器 + deploy API | 首次部署、大版本升级、跨房间 | 物理 bundle + full release |
| room patch | patch API | 增量迭代、节点增删、workflow 调整 | micro-release（registry + release 记录） |

两条路径共享：

- registry 存储（同一套 definition 表）
- release 记录（同一张 release_ledger 表）
- 版本链（supersedes_id）
- 回滚能力（promote/rollback service）

---

## 6. Next Step

1. ~~更新 ROOM-PATCH-MECHANISM — 按 Decision 1:C 重写生效路径，补 micro-release + smoke check~~ (done)
2. ~~更新 ROOM-PATCH-MECHANISM — 按 Decision 2:2C 明确 upstream_artifacts 结构~~ (done, implemented in plugin.go:UpstreamArtifactRef)
3. ~~实现 Room Patch（Decision 3:3C — 先验证机制）~~ (done, add/remove/evolve verified)
4. ~~出 SEO-ARTICLE-PATH-V2 — 定义 data_evidence cell 完整设计~~ (done, v0.2)
5. 用 Room Patch 插入 data_evidence，验证端到端效果 — **CURRENT**
