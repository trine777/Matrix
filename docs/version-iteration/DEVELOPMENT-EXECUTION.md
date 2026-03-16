# DEVELOPMENT-EXECUTION

Version: `v0.1`
Date: `2026-03-16`
Status: `Draft`
Owner: `Matrix post-v1`

---

## 1. Purpose

这份文档是 `version-iteration/` 目录的开发主文档。

目标不是重复完整规范，而是把：

- `ROOM-BUNDLE-SPEC.md`
- `ASSET-VERSIONING.md`
- `PUBLISH-WORKFLOW.md`

里的关键规则收敛成一份可直接指导实现的执行文档。

如果开发者只读一份文档就要开始实现，应先读这一份。

---

## 2. Scope

本文件回答 4 个开发问题：

1. 当前系统要实现的对象是什么
2. 当前实现必须遵守的核心规则是什么
3. 现阶段按什么 `v1-compatible` 口径落地
4. 下一步开发任务按什么顺序推进

本文件不替代三份支撑规范；遇到字段级定义或完整语义，回到原规范查看。

---

## 2.1 Decision Status

本文中的执行决策按当前版本视为：

- `Frozen for implementation`

含义：

1. 可直接据此开始开发
2. 不再作为开放讨论项反复往返
3. 若后续要修改，必须以新版本文档显式覆盖

---

## 3. Canonical Documents

执行开发时按以下优先级阅读：

1. `DEVELOPMENT-EXECUTION.md`
   作用：开发入口、实现边界、任务顺序

2. `ROOM-BUNDLE-SPEC.md`
   作用：bundle 结构、manifest、资产文件边界

3. `ASSET-VERSIONING.md`
   作用：key / id / version / supersedes 规则

4. `PUBLISH-WORKFLOW.md`
   作用：发布流程、失败处理、Room lifecycle

---

## 4. Implementation Target

当前阶段要落地的是：

`Workshop source -> RoomBundle -> Publish executor -> Matrix registry/release`

最小可用链路包含：

1. source validate
2. build bundle
3. bundle validate
4. dry-run register
5. staged publish
6. runtime smoke test
7. promote release

---

## 5. Core Decisions

### 5.1 Bundle is the only publishable unit

不允许散件直发。

发布对象只能是 `RoomBundle`，而不是单个：

- cell
- node
- workflow
- room

### 5.2 Definition assets are immutable

定义资产不得原地更新。

升级唯一合法路径：

1. 新 asset id
2. 新记录注册
3. `supersedes_id` 指向前代

### 5.3 Version layers are split

必须区分：

- `family_version`
- `bundle_version`
- `asset version`
- `release_id`

其中：

- `bundle_version` 可用 semver
- `asset version` 必须与 v1 registry 对齐，使用单调递增整数

### 5.4 Replay is not update

需要区分：

- `replay`: same id + same content
- `reject`: same id + different content
- `upgrade`: new id + supersedes

### 5.5 Room lifecycle affects new traffic only

定义资产状态：

`candidate -> stable -> deprecated -> archived`

运行语义：

- `deprecated / archived` 不再接收新的 `enter-room`
- 已绑定旧 RoomDefinition 的实例继续执行直到自然结束

### 5.6 Secrets do not enter bundle body

bundle 只能携带：

- `credentials_ref`
- secret placeholder

不能携带：

- 明文 credentials
- 运行态 secret 值

publish 阶段再将 `credentials_ref` 转成 `credential_hash` 发给 v1 Admin API。

---

## 6. Bundle Shape

当前实现必须支持目录式 bundle：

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
    *.yaml
  sources/
    inventory.yaml
    source_refs.yaml
  validation/
    source-validation.yaml
    bundle-validation.yaml
```

最小 manifest 应包含：

- `bundle.bundle_key`
- `bundle.bundle_version`
- `bundle.bundle_id`
- `provenance.*`
- `assets.*`
- `compatibility.*`
- `publish.publish_profile`
- `publish.registration_order`
- `validation.*`

默认注册顺序：

1. `skills`
2. `cells`
3. `nodes`
4. `workflows`
5. `room`

---

## 7. v1-Compatible Implementation Mode

当前开发不得假设以下能力已经存在：

- Admin API dry-run
- bundle 级 batch register
- 自动 status transition API

因此首版按以下口径实现：

### 7.1 Dry-run

先做离线 dry-run validator，而不是直接依赖 Admin API。

至少检查：

- schema
- 引用完整性
- `supersedes_id` 可解析性
- 与现有 registry 的冲突

### 7.2 Staged publish

先做“顺序注册 + failure ledger”，而不是追求真正原子写入。

必须记录每个资产结果：

- `created`
- `replayed`
- `skipped`
- `failed`

### 7.3 Room lifecycle

首版 publish 先不自动回写旧 RoomDefinition 的状态。

允许：

- 新版本注册
- 新 release promote

暂不强制：

- 自动把旧版本标成 `deprecated`
- 自动 archive

### 7.4 Replay semantics

由于当前 v1 AdminStore 对同 ID 更偏向 `already exists`，首版 replay 建议由 publish 层完成：

1. 比较内容
2. 相同内容则跳过或复用结果
3. 不同内容则失败

---

## 8. Required Development Workstreams

建议按以下顺序开发。

### W1. Offline bundle validator

交付：

- bundle schema 校验
- 引用完整性校验
- compatibility 校验
- `supersedes_id` 校验
- 产出 `validation/bundle-validation.yaml`

输出契约：

1. 成功时：
   - 退出码 `0`
   - 在 bundle 目录下写入 `validation/bundle-validation.yaml`
2. 失败时：
   - 退出码非 `0`
   - 仍写入 `validation/bundle-validation.yaml`，其中包含失败项

`bundle-validation.yaml` 最小应包含：

- `validator_version`
- `bundle_id`
- `validated_at`
- `status` (`passed|failed`)
- `checks`（逐项结果）
- `errors`
- `warnings`

这是所有发布动作的前置件。

### W2. Replay / reject comparator

交付：

- 规范化 payload
- asset 内容哈希
- `replay / reject / upgrade` 判定器

### W3. Release ledger

交付：

- release record
- per-asset publish result
- failure ledger

### W4. Staged publish executor

交付：

- 按 `registration_order` 顺序执行注册
- 记录阶段结果
- 中途失败时写入完整失败结果

### W5. Smoke test runner

交付：

- 按 `publish_profile` 跑最小链路
- 最小支持：
  - `content_room_profile`
  - `review_room_profile`
  - `resumable_room_profile`

### W6. Promote / rollback executor

交付：

- active release 切换
- rollback release 创建
- `rolled_back / active / superseded` 状态更新

---

## 9. Frozen Execution Decisions

为了让团队可以直接开干，当前先固定 3 个实现决策。

### 9.1 Implementation language and delivery shape

当前冻结为：

- `W1 Offline bundle validator`
- `W2 Replay / reject comparator`

先实现为 `Python CLI`，放在 compiler 同侧。

原因：

1. 当前 bundle compiler 已是 Python
2. W1/W2 主要处理 YAML / manifest / 本地文件
3. 先做 CLI，最容易脱离 Matrix runtime 独立验证

推荐形态：

- `scripts/validate_room_bundle.py`
- `scripts/compare_room_bundle.py`

而：

- `W3 Release ledger`
- `W4 Staged publish executor`
- `W5 Smoke test runner`
- `W6 Promote / rollback executor`

冻结决定：

- `W3 Release ledger`
- `W4 Staged publish executor`
- `W5 Smoke test runner`
- `W6 Promote / rollback executor`

放在 Matrix 侧实现，优先 `Go`，因为它们会接数据库、registry 和 release 记录。

### 9.2 Release ledger minimal schema

W3 先按以下最小 schema 开发：

#### releases

- `release_id`
- `target_env`
- `bundle_id`
- `bundle_key`
- `bundle_version`
- `status`
- `lifecycle_action`
- `publish_profile`
- `created_at`
- `updated_at`
- `activated_at`
- `supersedes_release_id`
- `rollback_of_release_id`
- `failure_reason`

#### publish_results

- `publish_result_id`
- `release_id`
- `asset_type`
- `asset_id`
- `asset_key`
- `asset_version`
- `action`
- `result`
- `message`
- `created_at`

其中：

- `action ∈ {create, replay, skip, reject, supersede}`
- `result ∈ {created, replayed, skipped, failed}`

首版只要求这两张表，不先扩成复杂审计系统。

### 9.3 Replay comparator data source

首版冻结为两阶段策略：

#### Phase 1

`bundle-to-bundle / bundle-to-local-cache`

用途：

- 支持本地对比
- 支持重复编译结果判定
- 不依赖 Admin GET API

#### Phase 2

`bundle-to-registry`

用途：

- 对照已发布 registry 资产做 replay / reject 判定

前置：

- Admin GET 端点
- 或 Matrix 内部 store / repo 读接口

执行结论：

- `W1` 可直接开始
- `W2` 首版按 `bundle-to-bundle` 开始
- 若要做“对生产 registry 的精确 replay 判定”，再补读能力

---

## 10. Current Implementation Gaps

这些不是文档问题，而是当前代码尚未承接的缺口：

1. Admin API 没有正式 `dry-run`
2. Admin API 没有 bundle 级 `batch register`
3. replay 语义还未在 registry/store 层内建
4. status transition 通道尚未产品化
5. release object / release ledger 还未落地
6. Admin API 没有读端点，publish 层无法仅靠 HTTP 获取现有资产内容做 registry-level replay 判定

因此当前开发应优先补 publish 层，而不是先改 runtime。

---

## 11. Definition of Done

当以下条件同时满足时，这套 iteration 机制才算“可用”：

1. 编译器能稳定产出目录式 bundle
2. 同一输入可重复产出同形状 bundle
3. dry-run 能在不写 registry 的前提下发现冲突
4. staged publish 能记录完整的 per-asset 结果
5. smoke test 能按 profile 验证 bundle 可执行
6. release 可以 promote
7. rollback 可以通过新 release 或 re-activate 完成

---

## 12. Recommended Next Step

下一步不再继续扩散文档，直接进入代码实现：

1. 先开 `W1`：offline bundle validator
2. 再开 `W2`：bundle-to-bundle replay comparator
3. 然后补 `W3`：release ledger schema + queries

这是当前最小、最稳的推进路径。
