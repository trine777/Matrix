# PUBLISH-WORKFLOW

Version: `v0.1`
Date: `2026-03-16`
Status: `Draft`
Owner: `Matrix post-v1`

---

## 1. Purpose

定义 RoomBundle 从 build 到 release 的发布流程。

原则：

1. 发布不是逐文件成功，而是整包成功。
2. 发布是 append-only event。
3. publish failure 不允许留下不可识别的半套资产。

---

## 2. Roles

### Compiler

负责：

- source validate
- build bundle
- bundle validate

### Registry

负责：

- dry-run register
- staged publish
- promote

### Runtime

负责：

- post-publish smoke test
- active release switch

---

## 3. Publish Stages

### Stage 1: Source Validate

检查：

- family_map 存在
- lineage 可解析
- extension_registry 合法
- source refs 完整

输出：

- `source_validation = passed|failed`

### Stage 2: Build Bundle

产出：

- `Build`
- `RoomBundle`

输出：

- `build_id`
- `bundle_id`

### Stage 3: Bundle Validate

检查：

- 资产目录完整
- 引用完整性
- workflow 合法
- compatibility 满足
- checksums 完整

输出：

- `bundle_validation = passed|failed`

### Stage 4: Dry-Run Register

目标：

- 不激活资产
- 只验证 registry 是否接受这套 bundle

检查：

- API payload 合法
- 资产顺序可注册
- 环境 feature 满足
- 现存 asset id 是否与本次 bundle 冲突
- `supersedes_id` 是否都可解析

实现前置条件：

- 当前 v1 Admin API 尚无正式 `dry-run` 语义
- 因此要实现本阶段，需补其一：
  1. `?dry_run=true`
  2. 独立 validate 端点
  3. publish 层的离线 registry 校验器

### Stage 5: Staged Publish

将资产写入 target environment 的 staging area。

规则：

- 资产可读
- 尚未 active
- 不影响现网 active release
- 若存在 asset id 冲突，必须按 replay / reject 规则处理

### Stage 6: Runtime Smoke Test

最小 smoke test：

1. `enter-room`
2. `get-contract`
3. `submit-artifact`
4. `finish-node`

如果 bundle 含 review / resume 要求，还应扩展：

5. `review-submit`
6. `resume-instance`

### Stage 7: Promote

smoke test 通过后：

- 将 staged release 标记为 active
- 原 active release 转为 superseded / historical

---

## 4. Canonical Flow

```text
validate source
  -> build bundle
  -> validate bundle
  -> dry-run register
  -> staged publish
  -> runtime smoke test
  -> promote active
```

即：

`validate -> build -> validate -> dry-run -> publish -> verify -> activate`

---

## 5. Transaction Boundary

发布必须有逻辑事务边界。

至少定义两层：

### 5.1 Registry transaction boundary

同一 bundle 的 assets 必须作为一个逻辑单元处理。

不允许：

- room 成功，workflow 失败，状态无人记录

允许：

- staged partial writes，但 release status 必须是 `failed`
- promote 前不可见给 active runtime

同时要求 publish 层记录每个 asset 的结果：

- `created`
- `replayed`
- `skipped`
- `failed`

实现缺口说明：

- 当前 v1 Admin API 以逐资产注册为主
- 除 `RegisterRoom` 内部 room + auth + ACL 外，并不存在 bundle 级原子提交

因此现阶段需要二选一：

1. publish 层实现 compensating transaction / failure ledger
2. 后续扩展 batch register 能力

### 5.2 Environment activation boundary

只有 smoke test 通过后，release 才能切 active。

---

## 6. Release Status Model

建议：

```yaml
release_status:
  - built
  - validated
  - dry_run_passed
  - staged
  - smoke_failed
  - active
  - superseded
  - rolled_back
  - failed
```

说明：

- `rolled_back` 标记在“被回滚替换掉的旧 active release”上
- 新创建的 rollback release 若成功接管流量，其状态应为 `active`，并以独立字段或 release metadata 标记 `lifecycle_action=rollback`

---

## 7. Failure Handling

### 7.1 Source validation failed

- 不生成 build
- 不生成 release

### 7.2 Bundle validation failed

- build 可存在
- bundle 不可发布
- 不生成 staged release

### 7.3 Dry-run failed

- 生成 release candidate 记录可选
- 不进入 staged
- 若失败原因是 asset id 冲突，必须明确区分：
  - `same id + same content` → replay
  - `same id + different content` → reject

### 7.4 Staged publish failed

- release status = `failed`
- 保留失败记录
- 不 promote

### 7.5 Smoke test failed

- release status = `smoke_failed`
- active release 保持旧版本
- 可手动重试或创建新 release

---

## 8. Rollback Workflow

回滚不是删除资产。

推荐两种方式：

### Option A: Reactivate previous release

- 把旧 active release 重新置为 active

### Option B: Create rollback release

- 新建一个 release
- 指向历史 bundle
- 记录 rollback reason

建议优先 B，因为审计更清楚。

---

## 9. Environment Model

每个环境独立维护：

- active release
- staged releases
- failed releases

建议：

```yaml
environments:
  - dev
  - staging
  - prod
```

同一 bundle 可被多环境引用。

---

## 9.1 Replay / Reject / Upgrade Rules

publish 必须显式区分三类动作：

### Replay

同一个 bundle 对同一目标环境的幂等重放。

允许：

- 资产已存在且内容一致
- release 记录按幂等策略复用或返回已有结果

### Reject

同 asset id 但内容不同。

必须：

- 拒绝注册
- 标记 release 为 `failed`
- 不允许隐式覆盖

### Upgrade

新 bundle / 新 asset id / 新 release 进入环境。

建议要求：

- 新版本 RoomDefinition 使用新 `room_definition_id`
- 如存在前代，带 `supersedes_id`

---

## 9.2 Room Lifecycle During Publish

发布流程必须同时定义 RoomDefinition 的生命周期切换。

建议规则：

1. 新 RoomDefinition 发布并 promote 后：
   - 新版本转 `stable`
   - 被替换的旧版本转 `deprecated`
2. `deprecated` RoomDefinition：
   - 不再接收新 `enter-room`
   - 允许历史实例继续执行
3. `archived` RoomDefinition：
   - 仅保留查询与审计
   - 不再接收新执行
4. `deprecated -> archived` 不应自动立即发生
   - 应由显式 admin/archive 动作触发
   - 且建议确认无需要新进入的流量窗口

这保证“发布切换”和“运行中实例收敛”不互相打架。

实现前置条件：

- 当前 v1 已有 `status` 作为定义资产唯一可变字段的模型
- 但若 publish 要自动执行 `stable -> deprecated -> archived` 联动，仍需明确的 status transition API 或等价 admin 通道

---

## 10. Secrets Injection

publish 阶段才允许注入环境 secret。

规则：

1. bundle 不含明文 secrets
2. dev/staging/prod secret refs 可不同
3. release record 应记录注入的是哪组 secret refs，而不是 secret 值

---

## 10.1 Publish Preconditions

publish 前至少满足：

1. source validation 通过
2. bundle validation 通过
3. 目标环境兼容性满足
4. 所有 `supersedes_id` 在 registry 中可解析
5. release actor / automation 有权限执行 promote

---

## 11. Runtime Smoke Test Levels

建议分两层：

### 11.1 Registration sanity check

检查：

- assets 可读取
- 引用闭合
- dispatch 可解析

### 11.2 Execution smoke test

检查：

- enter-room
- contract
- artifact
- finish-node
- review
- resume

不是每个 bundle 都要全跑，但必须有 profile。

---

## 12. Minimal Publish Profiles

### content_room_profile

- enter-room
- get-contract
- submit-artifact
- finish-node

建议：

- publish profile 可与 bundle manifest 中的 `compatibility.required_features` 联动
- profile 决定 smoke test 的最小执行面，不替代 feature compatibility 校验

### review_room_profile

- content_room_profile
- review-submit
- close-task

### resumable_room_profile

- content_room_profile
- heartbeat
- resume-instance

---

## 13. Current Implementation Mode

为使本规范能直接指导当前开发，现阶段先定义一套 `v1-compatible` 实现口径：

### 13.1 Dry-run

在 v1 Admin API 尚未提供正式 dry-run 之前：

- `dry-run register` 先由 publish 层离线完成
- 内容包括：
  - asset schema 校验
  - 引用完整性校验
  - supersedes 可解析性校验
  - 与现有 registry 的冲突预检查

### 13.2 Staged publish

在无 bundle 级原子注册 API 之前：

- staged publish 先实现为“带 failure ledger 的顺序注册”
- registry 记录每个 asset 的 `created / replayed / skipped / failed`
- 若中途失败，release 标记为 `failed`，并保留完整失败清单

### 13.3 Room lifecycle transition

在 status transition API 尚未实现前：

- publish 流程可以先只完成新版本注册与 release promote
- `stable -> deprecated -> archived` 的自动切换先作为显式 admin 操作
- 不要求首版 publish 自动回写旧 RoomDefinition 状态

### 13.4 Recommended development order

当前建议的实现顺序：

1. offline dry-run validator
2. replay / reject 判定器
3. failure ledger + release record
4. staged publish executor
5. smoke test runner
6. 后续再补 batch register / status transition API
---

## 14. Current Recommendation

当前阶段先做：

1. `dry-run register`
2. `staged publish`
3. `runtime smoke test`
4. `promote`

不要一开始就做复杂多 bundle 编排。
