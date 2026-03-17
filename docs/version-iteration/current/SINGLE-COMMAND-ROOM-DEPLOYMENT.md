# SINGLE-COMMAND-ROOM-DEPLOYMENT

Version: `v0.1`
Date: `2026-03-16`
Status: `Frozen for implementation`
Owner: `Matrix post-v1`

---

## 1. Purpose

这份文档定义一个新的 `post-v1` 需求：

`单命令房间部署`

目标是把已经完成的 `W1-W6` 管道收敛成一个开发者可直接调用的部署入口。

---

## 2. Background

当前系统已经具备：

- `W1` bundle validator
- `W2` replay / reject / upgrade comparator
- `W3` release ledger
- `W4` staged publish
- `W5` smoke test
- `W6` promote / rollback

但开发者拿到一个编译好的 bundle 目录后，仍然不能通过一个统一入口完成：

`validate -> staged publish -> smoke test -> promote`

同时，当前 `seo_engine` draft bundle 也尚未完全对齐正式 `RoomBundle` 格式。

---

## 3. User Story

作为 Matrix 开发者，我希望执行一个部署入口，指定：

- `bundleDir`
- `targetEnv`
- `releaseID`

系统自动完成：

1. `validate`
2. `staged publish`
3. `smoke test`
4. `promote`

并在每一步给出结构化的通过/失败反馈。若中途失败，我能明确看到失败步骤和原因。

---

## 4. Scope

本需求只覆盖：

1. `seo_engine` bundle 收口到正式管道可读格式
2. 一个统一的 Go 入口，把 `W1/W4/W5/W6` 串成单次部署链
3. 结构化部署结果输出
4. 一条集成测试跑通完整链路

本需求不覆盖：

- 新增真实数据库依赖
- 新增 CLI flag parsing
- 改写 `W1-W6` 现有接口语义
- 引入新的 bundle 规范版本

---

## 5. Acceptance Criteria

### 5.1 Bundle compatibility

`seo_engine` bundle 必须满足：

1. `manifest.yaml` 对齐 `BundleManifest`
2. asset YAML 对齐各自 `RegisterXxxReq`
3. 能被现有 validator / publish / smoke / promote 链直接加载

### 5.2 Single entrypoint

必须存在一个 Go 入口，接受：

- `bundleDir`
- `targetEnv`
- `releaseID`

并按顺序调用：

1. `W1 validate`
2. `W4 staged publish`
3. `W5 smoke test`
4. `W6 promote`

### 5.3 Structured result

部署结果必须结构化返回，至少包含：

- 总体状态
- 每一步状态
- 每一步错误信息
- 最终 `release_id`

### 5.4 Full-chain integration test

必须有一条集成测试：

- 使用 `seo_engine` bundle
- 跑完整部署链
- 最终断言 release 状态为 `active`

---

## 6. Frozen Decisions

### 6.1 Do not modify W1-W6 interfaces

本需求只做组装，不重写：

- validator
- staged publish
- smoke test
- promote

### 6.2 Go entrypoint, not Python wrapper

统一部署入口必须在 Matrix 侧实现，优先 Go。

原因：

- `W4-W6` 已在 Go service/store 层
- 不应再把部署主链拆回 Python 胶水层

### 6.3 Bundle must be fixed at source

如果 `seo_engine` bundle 与 `BundleManifest` 不匹配，应修：

- 编译器
- bundle draft

不应让 publish 逻辑兼容旧 draft manifest。

### 6.4 Step order is fixed

部署顺序冻结为：

1. validate
2. staged publish
3. smoke test
4. promote

若任一步失败：

- 后续步骤不执行
- 返回当前步骤失败结果
- 不吞错误

---

## 7. Target API

首版不要求 CLI parsing，函数入口即可。

建议目标形状：

```go
type DeployRoomBundleReq struct {
    BundleDir string
    TargetEnv string
    ReleaseID string
}

type DeployStepResult struct {
    Step    string
    Passed  bool
    Skipped bool
    Detail  string
}

type DeployRoomBundleResult struct {
    ReleaseID string
    Active    bool
    Steps     []DeployStepResult
}

func (s *DeploymentService) DeployRoomBundle(ctx context.Context, req DeployRoomBundleReq) (*DeployRoomBundleResult, error)
```

允许实际命名不同，但必须保留这三个输入和逐步结果输出语义。

---

## 8. Execution Semantics

### 8.1 Validate

输入：

- `bundleDir`

要求：

- 调用现有 `W1`
- 若验证失败，部署立即失败

输出：

- 记录 `validate` step 结果
- 保留 validator 的错误摘要

### 8.2 Staged publish

输入：

- `bundleDir`
- `targetEnv`
- `releaseID`

要求：

- 调用现有 `W4`
- 若发布失败，部署立即失败

输出：

- 记录 `publish` step 结果
- 带上 `publish_results` 摘要

### 8.3 Smoke test

输入：

- `releaseID`
- 从 release 或 bundle 得到的 `publish_profile`

要求：

- 调用现有 `W5`
- 若 smoke 失败，部署立即失败

输出：

- 记录 `smoke` step 结果
- 带上失败步骤摘要

### 8.4 Promote

输入：

- `releaseID`

要求：

- 调用现有 `W6`
- 成功后 release 应为 `active`

输出：

- 记录 `promote` step 结果

---

## 9. Bundle Fix Requirement

`seo_engine` bundle 当前是首个真实部署样本，因此本需求包含 bundle 收口工作。

至少修复：

1. `manifest.yaml` 从旧 draft 结构改为正式 `BundleManifest`
2. `assets.skills` 字段显式存在，可为空数组
3. `publish.publish_profile` 存在
4. `publish.registration_order` 存在
5. `bundle.bundle_key / bundle_id / bundle_version` 存在

说明：

- 这属于部署前置条件，不属于 publish 兼容性开发
- 若 bundle 不合规，应修编译器，而不是放宽部署入口

---

## 10. Test Strategy

### 10.1 Integration mode

本需求的集成测试可使用：

- mock store
- mock admin/plugin/review dependencies

不要求真实数据库。

### 10.2 Required assertions

至少断言：

1. `validate` 通过
2. `publish` 通过
3. `smoke` 通过
4. `promote` 通过
5. 最终 release 状态为 `active`

### 10.3 Failure path

建议至少覆盖一个失败用例：

- `validate` fail
  或
- `smoke` fail

用于断言：

- 后续步骤被跳过
- 错误被结构化返回

---

## 11. Implementation Order

开发顺序固定为：

1. 修 `seo_engine` bundle / compiler 输出
2. 实现部署入口 service
3. 写完整链路集成测试
4. 如有必要，再补 CLI 包装层

不要先做 CLI，再补 service。

---

## 12. Definition of Done

满足以下条件视为完成：

1. `seo_engine` bundle 能被现有 `BundleManifest` 直接加载
2. 存在单个 Go 部署入口，串起 `validate -> publish -> smoke -> promote`
3. 每一步结果结构化返回
4. 至少一条完整集成测试通过
5. 最终 release 状态断言为 `active`

---

## 13. Out of Scope

以下内容明确不在本需求内：

- `bundle-to-registry` comparator 升级
- 真实 CI/CD workflow 编排
- 面向外部的 publish API
- 自动 rollback orchestration
- 多 bundle 编排发布
