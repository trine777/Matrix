# ROOM-BUNDLE-SPEC

Version: `v0.1`
Date: `2026-03-16`
Status: `Draft`
Owner: `Matrix post-v1`

---

## 1. Purpose

`RoomBundle` 是工坊产物进入 Matrix 的唯一可发布单元。

它位于：

- 上游：Workshop source families / techniques
- 下游：Matrix Admin Registry / Release system

原则：

1. Bundle is the only publishable unit.
2. Bundle is immutable once built.
3. Matrix consumes bundles but never rewrites workshop sources.

---

## 2. Scope

本规范定义：

- RoomBundle 的目录结构
- manifest 字段
- asset 组成
- provenance / compatibility / validation 字段
- immutable 规则

本规范不定义：

- 发布流程细节
- 回滚流程细节
- 工坊内部锻造协议

这些由：

- `PUBLISH-WORKFLOW.md`
- `ASSET-VERSIONING.md`

负责。

---

## 3. Core Objects

### 3.1 SourceFamily

工坊源对象。

关键字段：

- `family_key`
- `family_version`
- `family_type`

### 3.2 Build

一次编译过程对象。

关键字段：

- `build_id`
- `compiler_version`
- `build_config`
- `source_snapshot`
- `output_bundle_id`

### 3.3 RoomBundle

Build 的不可变产物。

关键字段：

- `bundle_key`
- `bundle_version`
- `bundle_id`

### 3.4 Release

某个环境中的一次发布记录。

关键字段：

- `release_id`
- `target_env`
- `bundle_id`
- `status`

---

## 4. Bundle Identity

建议区分稳定键和版本实例：

```yaml
identity:
  bundle_key: seo_engine_room
  bundle_version: 0.1.0
  bundle_id: seo_engine_room-0.1.0+build.20260316.1
  package_type: matrix_room_bundle
```

规则：

1. `bundle_key` 是稳定包名。
2. `bundle_version` 是语义版本。
3. `bundle_id` 是一次具体不可变构建实例。
4. `bundle_version` 可使用 semver，但 bundle 内 definition asset 的 `version` 应与 v1 registry 对齐为单调递增整数。

---

## 5. Canonical Layout

建议目录式 bundle：

```text
room_bundle/
  manifest.yaml
  room/
    room-definition.yaml
  cells/
    *.yaml
  nodes/
    *.yaml
  workflows/
    *.yaml
  skills/
    *.yaml                # optional
  sources/
    inventory.yaml
    source_refs.yaml
  validation/
    source-validation.yaml
    bundle-validation.yaml
```

理由：

- 更适合 diff
- 更适合人工审阅
- 更适合后续签名与校验

---

## 5.1 Canonical Asset Files

bundle 内每类资产对应一个明确目录，不允许“混装”：

- `room/room-definition.yaml`
- `cells/*.yaml`
- `nodes/*.yaml`
- `workflows/*.yaml`
- `skills/*.yaml`（可选）

规则：

1. 一个 bundle 最多包含一个 `room-definition.yaml`
2. `cells / nodes / workflows / skills` 可为 `0..n`
3. 每个资产文件必须只描述一个 Matrix 资产对象
4. 文件名应与资产 ID 对齐，便于 diff 与 registry 对照

示例：

```text
cells/cell-seo-article-writer-v1.yaml
nodes/node-seo-article-draft-v1.yaml
workflows/wf-seo-article-v1.yaml
room/room-seo-engine-v1.yaml
```

---

## 5.2 Bundle vs Register Payload Boundary

bundle 不是原始工坊文件，也不是运行态数据库行。

它应是：

- 对工坊源材料的编译产物
- 对 Matrix Admin API 的标准化载荷集合

边界规则：

1. bundle 内资产文件应尽量接近 `register-*` 请求形状
2. bundle 可携带 `supersedes_id / version / status` 等定义资产元数据
3. bundle 不应携带运行态对象：
   - `Task`
   - `RoomInstance`
   - `Seat`
   - `Artifact`
   - `ReviewRecord`
4. bundle 不应携带环境相关 secret 值

若 bundle 内使用 secret ref，例如：

```yaml
authorized_agents:
  - agent_id: agent-seo-writer
    credentials_ref: secret://matrix/dev/agent-seo-writer
```

则 publish 层负责：

1. 解析 `credentials_ref`
2. 获取明文 credential（仅在 publish 环节内存中使用）
3. 计算 `credential_hash`
4. 向 v1 Admin API 发送 `authorized_agents[].credential_hash`

也就是说：

`credentials_ref` 属于 bundle 表达

`credential_hash` 属于 registry payload

换句话说：

`bundle = definition assets + build metadata`

不是：

`bundle = workshop source + runtime state`

---

## 5.3 Registration Dependency Order

bundle 目录是并列的，但注册顺序不是并列的。

默认依赖顺序：

1. `skills`
2. `cells`
3. `nodes`
4. `workflows`
5. `room`

原因：

- `cell.skill_refs -> skill_spec_id`
- `node.main_cell_id / fallback_cell_id -> cell_spec_id`
- `workflow.steps[].node_template_id -> node_template_id`
- `room.workflow_paths[].workflow_template_id -> workflow_template_id`

publish / registry 层必须按依赖顺序注册，而不是按目录遍历顺序任意发送。

---

## 6. Required Manifest Fields

```yaml
manifest_version: v0.1
bundle:
  bundle_key: string
  bundle_version: string
  bundle_id: string
  package_type: matrix_room_bundle
  created_at: datetime

provenance:
  source_system: workshop
  source_family_ref: object
  source_snapshot: object
  compiler_version: string
  build_id: string
  build_config_hash: string

assets:
  room: [string]
  cells: [string]
  nodes: [string]
  workflows: [string]
  skills: [string]   # optional

checksums:
  files: [object]

compatibility:
  matrix_runtime: string
  compiler: string
  required_features: [string]

publish:
  publish_profile: string
  registration_order: [string]

validation:
  source_validation: string
  bundle_validation: string

release_hints:
  supersedes_bundle_id: string?
  rollback_to_bundle_id: string?
```

说明：

- `publish.publish_profile` 用于声明最小 smoke test profile
- `publish.registration_order` 是 compiler 显式产出的注册顺序，默认应与 `skills -> cells -> nodes -> workflows -> room` 一致
- registry 若未收到该字段，可退回默认依赖顺序

---

## 6.1 Required Asset Metadata

每个资产文件至少应包含：

- 稳定 key
- 版本化 asset id
- `version`
- `status`
- `supersedes_id`（首版可空）

例如：

```yaml
room_definition_id: room-seo-engine-v1
room_key: seo_engine_room
version: 1
status: candidate
supersedes_id: null
```

说明：

- `bundle_version`：可使用 semver，例如 `0.1.0`
- `asset version`：与 v1 registry 对齐，使用单调递增整数，例如 `1`

这保证 compiler 与 registry 对“新版本 = 新记录”语义一致。

---

## 6.2 Deterministic Build Rule

同一份 source snapshot 在同一 compiler version 与 build config 下，必须产出同一组 bundle 内容。

至少要求：

1. asset 文件排序稳定
2. manifest 中 `assets.*` 顺序稳定
3. checksums 按固定路径顺序生成
4. 未显式变化的字段不得漂移

允许变化的仅限：

- `build_id`
- `created_at`
- 与这些值直接相关的 provenance 字段

这是 diff / 审计 / rollback 成立的前提。

---

## 7. Provenance Rules

Bundle 必须能回答：

1. 它来自哪批 workshop source。
2. 它由哪个 compiler 版本生成。
3. 它使用了什么 build config。
4. 它与哪些输入文件内容绑定。

最小要求：

```yaml
provenance:
  source_system: workshop
  source_snapshot:
    root: /path/to/source
    refs:
      - family_key: seo_production_line
        family_version: S0.1-E0-A0-L1
  compiler_version: 0.1.0
  build_id: build-20260316-001
  build_config_hash: sha256:...
```

说明：

- `source_snapshot.root` 这类路径仅属于 build-time provenance 元数据
- registry 不应消费或持久化这类本地绝对路径作为运行依赖

---

## 8. Compatibility Rules

Bundle validate 时必须检查：

1. runtime version 是否匹配
2. compiler version 是否匹配
3. required feature 是否都已实现

示例：

```yaml
compatibility:
  matrix_runtime: ">=1.0.0 <2.0.0"
  compiler: ">=0.1.0 <1.0.0"
  required_features:
    - entry_xingji
    - quality_gates
    - resume_instance
```

---

## 9. Immutability Rules

Build 成功后：

1. 不允许原地修改 bundle 内容。
2. 不允许覆写已有 `bundle_id`。
3. 新变更必须生成新 `bundle_id`。

回滚不是修改旧 bundle，而是：

- 重新激活历史 bundle
- 或生成新的 rollback release

---

## 10. Validation Layers

### 10.1 Source Validation

检查 workshop 输入是否完整：

- family_map 是否存在
- lineage 是否可解析
- extension_registry 是否合法

### 10.2 Bundle Validation

检查 bundle 是否可发布：

- 引用完整性
- asset 完整性
- workflow 合法
- room 字段完整
- compatibility 满足
- 资产文件与 manifest 声明一致
- 同一 bundle 内 asset id 不冲突
- `supersedes_id` 引用不指向 bundle 内未来对象

### 10.3 Runtime Validation

发布后检查：

- assets 可读
- path dispatch 可解析
- 执行链可 smoke test

---

## 11. Secrets Boundary

Bundle 里不得包含明文 secrets。

规则：

1. source secrets 不进入 bundle。
2. runtime credentials 在发布时注入。
3. bundle 里只能保留 secret placeholder / secret ref。

例如：

```yaml
authorized_agents:
  - agent_id: agent-seo-writer
    credentials_ref: secret://matrix/dev/agent-seo-writer
```

---

## 12. Environment Model

Bundle 与环境解耦。

同一个 bundle 可以发布到：

- `dev`
- `staging`
- `prod`

但 `Release` 必须记录 target env。

Bundle 本身不应内嵌环境特定值，除非显式声明为 overlay。

---

## 12.1 Environment Overlay Rule

默认 bundle 必须是环境无关的。

若确需环境差异，只允许通过独立 overlay 注入：

- secret refs
- publish target labels
- environment-specific reviewer / agent refs

禁止把 `dev/staging/prod` 的明文配置直接烘进同一个 bundle 主体。

---

## 13. Non-Goals

本规范当前不覆盖：

- bundle 签名
- 远程制品仓库
- 多 bundle 事务编排

这些留到后续版本。

---

## 14. Current Recommendation

当前仓库先使用目录式 draft bundle。

正式化路径：

1. 固定 manifest schema
2. 固定 asset file schema
3. 固定 checksums 规则
4. 固定 compatibility 规则
5. 再做 registry / release 产品化
