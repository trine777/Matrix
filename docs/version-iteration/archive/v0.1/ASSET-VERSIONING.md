# ASSET-VERSIONING

Version: `v0.1`
Date: `2026-03-16`
Status: `Draft`
Owner: `Matrix post-v1`

---

## 1. Purpose

定义工坊资产、bundle、Matrix 注册资产、release 四层对象的版本语义。

目标：

- 不混用“身份”和“版本”
- 保证 supersede / rollback / diff 可成立

---

## 2. Version Layers

### 2.1 Workshop Layer

```yaml
family_key: seo_article_writer
family_version: S0.1-E0-A0-L1
```

含义：

- `family_key`：稳定家族身份
- `family_version`：工坊内部演化版本

### 2.2 Build Layer

```yaml
build_id: build-20260316-001
compiler_version: 0.1.0
```

含义：

- `build_id`：一次编译过程实例
- `compiler_version`：构建器版本

### 2.3 Bundle Layer

```yaml
bundle_key: seo_engine_room
bundle_version: 0.1.0
bundle_id: seo_engine_room-0.1.0+build.20260316.1
```

含义：

- `bundle_key`：稳定可发布包名
- `bundle_version`：语义版本
- `bundle_id`：一次不可变产物实例

### 2.4 Matrix Asset Layer

```yaml
room_definition_id: room-seo-engine-v1
cell_spec_id: cell-seo-article-writer-v1
workflow_template_id: wf-seo-article-v1
```

含义：

- 这些是 Matrix registry 内的版本化资产 ID
- 不直接等于 workshop family key
- 其 `version` 字段应与 v1 registry 对齐，使用单调递增整数

### 2.5 Release Layer

```yaml
release_id: rel-prod-20260316-001
target_env: prod
bundle_id: seo_engine_room-0.1.0+build.20260316.1
```

---

## 3. Rules

### Rule A: Stable key and versioned id must be separate

不能让一个值同时承担：

- 稳定身份
- 版本身份

### Rule B: Bundle version and Matrix asset version are not the same

同一个 bundle 可以生成多类 Matrix asset。

不要假设：

- `bundle_version == room_definition version`

建议：

- `bundle_version` 使用 semver，表示可发布包版本
- `asset version` 使用整数，表示同一 asset key 下的定义版本序号

### Rule C: Release never mutates history

Release 只能追加。

回滚应通过：

- 激活旧 release
- 或创建新 rollback release

### Rule D: Supersede is explicit

每层对象如需 supersede，必须显式记录前代引用。

### Rule E: No in-place definition update

定义资产不得通过“原 ID 覆盖”升级。

升级唯一合法路径：

1. 生成新 asset id
2. 新记录写入 registry
3. `supersedes_id` 指向前代 asset id

这与 v1 Admin Registry 的不可变定义资产模型一致。

### Rule F: Asset version increments on definition change

对同一稳定 asset key：

1. 若 definition payload 未变化，可复用既有 asset id / version 作为 replay
2. 若 definition payload 变化，必须生成新 asset id，并将 `version` 递增

因此：

- bundle 升级不必然导致所有 asset version 增加
- 只有定义内容变化的 asset 才应递增 version

推荐算法：

1. 按稳定 asset key 聚合同类资产
2. 对规范化后的 definition payload 计算内容哈希
3. 与前代 stable / latest published asset 的内容哈希比较
4. 若相同：
   - 视为 replay
   - 复用现有 asset id / version
5. 若不同：
   - 生成新 asset id
   - `version = previous_version + 1`
   - `supersedes_id = previous_asset_id`

因此 asset version 的来源应是：

`content change against previous asset`

而不是：

`bundle_version bump`

---

## 4. Recommended ID Patterns

### Workshop family

```text
family_key: seo_article_writer
family_version: S0.1-E0-A0-L1
```

### Build

```text
build_id: build-20260316-001
```

### Bundle

```text
bundle_key: seo_engine_room
bundle_version: 0.1.0
bundle_id: seo_engine_room-0.1.0+build.20260316.1
```

### Matrix assets

```text
room_definition_id: room-seo-engine-v1
cell_spec_id: cell-seo-keyword-researcher-v1
workflow_template_id: wf-seo-article-v1
```

### Release

```text
release_id: rel-dev-20260316-001
release_id: rel-staging-20260316-002
release_id: rel-prod-20260316-003
```

---

## 5. Upgrade Policy

### 5.1 Workshop upgrade

工坊版本升级不自动触发 Matrix 升级。

必须经过：

1. build
2. bundle validate
3. release publish

### 5.2 Bundle upgrade

bundle 新版本发布后：

- 老 bundle 仍保留
- 新 bundle 通过 new release 生效

### 5.3 Matrix asset upgrade

新资产通过新的 versioned asset id 或 supersedes relation 表达。

运行中的实例默认继续绑定旧资产。

新 task 才切换到新资产。

---

## 5.4 Supersedes Semantics

当前建议把 `supersedes_id` 解释为：

- `语义前代引用`
- 不是“覆盖更新许可”

因此 publish 规则应为：

1. 同 asset id 再注册：
   - 相同内容：可视为 replay，由 publish 层决定 `skip` 或 `already_exists`
   - 不同内容：必须拒绝
2. 新版本发布：
   - 必须使用新 asset id
   - 如有前代，必须带 `supersedes_id`

即：

`same id != update`

`new id + supersedes_id = upgrade`

实现缺口说明：

- 当前 v1 AdminStore / register API 语义仍偏向 `same id -> already exists`
- 若要支持“same id + same content -> replay”这一体验，需由 publish 层显式实现内容比对，或扩展 registry 能力

因此本条目前属于：

- `target semantic`：版本迭代规范目标语义
- `implementation gap`：现有 v1 registry 尚未完全承接

---

## 6. Rollback Policy

回滚不是删除新版本，而是：

1. 重新激活旧 release
2. 或创建新 rollback release，指向历史 bundle

禁止：

- 覆盖旧 bundle
- 覆盖旧 release
- 重写历史 event

---

## 6.1 Release Replay vs Upgrade

需要区分两种动作：

### Replay

同一 bundle、同一 release 意图的重放。

特点：

- asset ids 不变
- 内容不变
- 仅用于失败恢复、幂等重试

### Upgrade

新 bundle / 新 release 进入环境。

特点：

- release_id 变化
- 至少部分 asset ids 变化
- 可能带 `supersedes_id` 链

不要把 replay 和 upgrade 混成一个动作。

---

## 7. Live Instance Policy

发布新版本后：

1. 已运行的 `RoomInstance` 默认继续跑旧定义
2. 新建 task 才绑定新 release 对应资产
3. 不做运行中强制迁移

后续若要支持强制迁移，必须单独设计。

---

## 7.1 Definition Status Lifecycle

定义资产的状态建议保持：

`candidate -> stable -> deprecated -> archived`

语义：

- `candidate`：已注册但未成为当前生产推荐版本
- `stable`：当前可供新 task / publish target 使用
- `deprecated`：不再接收新进入流量，但保留读取与历史实例执行
- `archived`：不再用于新执行，仅保留历史查询与审计

对 RoomDefinition 的运行语义建议与 v1 保持一致：

- `deprecated / archived` 默认不接受新的 `enter-room`
- 已绑定旧版本的实例继续执行直到自然结束

---

## 8. Environment Policy

同一 bundle 可多环境复用，但 release 分环境独立。

规则：

1. `bundle_id` 跨环境不变
2. `release_id` 按环境独立
3. `active release` 也按环境独立

---

## 9. Minimum Metadata

每个 bundle 至少携带：

- source family refs
- compiler version
- build id
- bundle version
- supersedes bundle id

每个 release 至少携带：

- target env
- bundle id
- publish time
- publish result
- replaced active release id
- lifecycle action（activate / supersede / rollback）

---

## 10. Current Recommendation

先把三层版本固定住：

1. `family_version`
2. `bundle_version`
3. `release_id`

Matrix asset 的细粒度版本先保持简单命名，不要过早做复杂自动生成。

Workshop 如何触发 build / publish（手动、CI、webhook）留给 `WORKSHOP-INTEGRATION.md` 处理。
