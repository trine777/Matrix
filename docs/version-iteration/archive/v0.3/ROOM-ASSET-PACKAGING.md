# ROOM-ASSET-PACKAGING

Version: `v0.1`
Date: `2026-03-17`
Status: `Draft`
Owner: `Matrix post-v1`

---

## 1. Purpose

定义房间资产的沉淀与交付边界。

核心问题：

- 房间资产不能只散着沉淀，否则管理会过碎
- 但如果只保存整房间，又会失去复用与版本追踪能力
- 因此需要明确：资产如何细粒度沉淀，又如何以房间为单位打包交付

---

## 2. Core Decision

当前应明确采用：

`细粒度沉淀，房间级打包，release 级生效`

也就是：

1. 定义资产按 `Skill / Cell / Node / Workflow / Room` 分层沉淀
2. 对外发布与部署时，必须收敛成 `Room Bundle`
3. 运行环境只认 `Release`，不直接认散资产

---

## 3. Why Scattered Assets Are Not Enough

如果只沉淀散资产：

- 不知道一个房间究竟依赖哪些资产
- 升级一个 node 会影响哪些 room 不清楚
- 发布时只能手工拼资产
- 回滚时回不到“整套房间状态”

因此：

`只管理散资产，不能支撑房间级发布与回滚。`

---

## 4. Why Whole-Room-Only Is Also Wrong

如果只按整房间沉淀：

- skill / cell / node 无法形成复用库
- 每次小变更都要复制整套定义
- 无法清楚比较到底变的是哪一层
- 房间间共享能力会变得笨重

因此：

`只管理整房间，会损失能力复用和演化精度。`

---

## 5. Recommended Layering

### 5.1 Registry Layer: Fine-Grained Assets

Registry 中应继续管理：

- `Skill`
- `Cell`
- `Node`
- `Workflow`
- `Room`

这是房间能力沉淀的最小有效粒度。

### 5.2 Bundle Layer: Room Package

对外发布、部署、回滚时，不应操作散资产集合，而应操作：

- `Room Bundle`

Room Bundle 是：

`一个房间可运行所需的完整定义资产闭包`

### 5.3 Release Layer: Active Runtime State

运行环境最终生效的是：

- `Release`

不是：

- 某个 cell
- 某个 node
- 某个 workflow

因此最终激活边界应始终是：

`某个 Room Bundle 在某个环境中的 Release`

---

## 6. What A Room Bundle Must Contain

一个 `Room Bundle` 至少应包含：

- `room_definition`
- `workflow_templates`
- `node_templates`
- `cell_specs`
- `skill_specs`
- `quality_gates`
- `dispatch_rules`
- `xingji_specs`
- `review_policy`
- `compatibility`
- `publish_profile`

重点不是“把 room 文件放进去”，而是：

`把这个 room 所依赖的资产闭包一起打进包里。`

---

## 7. Closure Rule

房间包必须满足闭包规则：

1. Room 引用的 workflow 必须都在 bundle 内
2. Workflow 引用的 node 必须都在 bundle 内
3. Node 引用的 cell 必须都在 bundle 内
4. Cell 引用的 skill 必须都在 bundle 内
5. 质量、路由、行技相关定义必须与 room 同包

也就是说：

`Room Bundle 不是一个索引文件，而是一套可部署定义资产闭包。`

---

## 8. Management Rule

### 8.1 Internal Management

内部继续按细资产管理：

- version
- supersedes_id
- owner
- status

### 8.2 External Delivery

外部交付统一按房间包：

- validate bundle
- publish bundle
- smoke bundle
- promote release

### 8.3 Runtime Switching

运行时切换永远按 release 做：

- activate
- supersede
- rollback

不直接对散资产做运行时切换。

---

## 9. Product Implication

对当前 `seo_engine_room` 来说，这意味着：

1. `data_evidence_node`
2. `visual_enrichment_node`
3. 新 `article_path`
4. 新 `quality_gates`

这些变化都不应只作为零散资产存在。

最终必须收敛成：

`新的 seo_engine_room bundle`

只有这样：

- 才能部署
- 才能回滚
- 才能比较新旧版本差异
- 才能形成真正的房间资产沉淀

---

## 10. One-Sentence Rule

`房间资产应按细粒度沉淀，但必须以房间为单位打包交付。`

---

## 11. Micro-Release Exception

Room Bundle 是对外交付的标准路径，但存在一条受控的增量路径：**micro-release**。

### 11.1 What is a micro-release

通过 Room Patch API（`room-evolve` / `room-add-node` / `room-remove-node`）产出的轻量 release。
不产出物理 bundle 文件，但仍：

- 创建 release 记录（同一张 release ledger）
- 在 registry 中创建新版本 workflow + room definition（有 supersedes_id 链）
- 通过闭包验证（node -> cell -> skill 引用链完整）

### 11.2 Constraints

1. **只适用于已注册资产重组**。micro-release 不能引入 registry 中不存在的 skill / cell / node。新资产必须先通过 admin API 注册。
2. **staging/prod 不立即激活**。micro-release 在 staging/prod 环境创建时状态为 `staged`，需显式 promote 后才激活。dev 环境可立即激活。
3. **共享回滚能力**。micro-release 与 full release 使用同一套 promote/rollback service，回滚语义一致。
4. **不替代 Room Bundle**。micro-release 适合增量迭代（节点增删、workflow 调整）。跨房间部署、首次部署、大版本升级仍应走 compile -> bundle -> deploy pipeline。

### 11.3 Relationship to Room Bundle

```
Room Bundle (compile -> deploy)     标准路径：首次部署、大版本
         \                         /
          \__ 共享 registry ______/
          /   共享 release ledger  \
         /   共享 version chain     \
Micro-Release (patch API)          增量路径：节点增删、workflow 调整
```

一句话：`micro-release 是房间包交付之外的受控增量路径，且只适用于已注册资产重组。`

---

## 12. Next Step

后续如继续推进，应进一步定义：

- micro-release 的审计与比较机制（无物理 bundle，如何做 diff）
- 是否需要定期从 micro-release 回收成完整 bundle（snapshot）
