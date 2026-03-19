# Retro 002: 文档归档与运行资产清理边界失守，误删 v0.3 运行资产

Date: 2026-03-18
Severity: High
Phase: 归档 / Cleanup
Related Commit: `49e355e` (`feat: task intake mechanism + remote agent + v2 asset cleanup`)
Fix Commit: `c2b561c` (`fix: restore v2 bundle assets (9 files) removed in cleanup`)

---

## 1. 事实

在提交 `49e355e` 中，开发在推进 `Task Intake` 与远端 agent 工作时，同时执行了一次 `v2 asset cleanup`。

该 cleanup 删除了 `seo_engine_room article_path v2` 相关的 9 个运行资产：

- 5 个 skill
- 2 个 cell
- 2 个 node

并同步裁掉了 [manifest.yaml](/Users/trine/windborneos/Matrix/build/seo_engine/manifest.yaml) 中对应条目。

被删资产不是无主文件，而是 `v0.3 SEO room evolution / article_path v2` 的正式交付物，对应文档：

- [SEO-CONTENT-ROOM-EVOLUTION.md](/Users/trine/windborneos/Matrix/docs/version-iteration/archive/v0.3/SEO-CONTENT-ROOM-EVOLUTION.md)
- [SEO-ARTICLE-PATH-V2.md](/Users/trine/windborneos/Matrix/docs/version-iteration/archive/v0.3/SEO-ARTICLE-PATH-V2.md)
- [SEO-ROOM-EVOLUTION-DELIVERY-PLAN.md](/Users/trine/windborneos/Matrix/docs/version-iteration/archive/v0.3/SEO-ROOM-EVOLUTION-DELIVERY-PLAN.md)

删除后很快又在 `c2b561c` 中恢复，原因是：

- 当前 bundle 仍需要这些资产
- integration tests 仍直接依赖这些资产
- `room-evolve / article_path v2` 的验证链仍然存活

因此，这不是一次“合理清理后需求回滚”，而是一次：

`把仍在使用的运行资产误判为可删除历史资产。`

## 2. 根因

### 2.1 把“文档已归档”误读成“运行资产已退役”

`v0.3` 文档已经归档，表示：

- 该轮需求文档进入历史冻结状态
- 后续不应继续在归档文档上演化

但这**不等于**：

- 对应 runtime assets 可以删除
- 对应 build fixtures 可以删除
- 对应 integration tests 可以不再支持

本次失误本质上是：

`把文档生命周期和运行资产生命周期混为一谈。`

### 2.2 没有区分三类资产状态

清理时只看了“当前 v1 基线路径是否直接引用”，没有区分：

1. `active assets`
   - 当前基础运行链直接使用
2. `evolve assets`
   - 通过 `room-evolve / micro-release` 间接使用
3. `test fixtures`
   - 虽不直接跑在线路径，但测试与验证链仍依赖

本次被删的 9 个文件属于：

- `evolve assets`
- 同时也是 `test fixtures`

因此不能按“当前 v1 room 不直接用”来判断为死资产。

### 2.3 把不相干变更混进一个提交

`49e355e` 同时包含：

- Task Intake
- Remote agent
- v2 asset cleanup
- 文档归档

这样做的直接问题是：

- review 很难聚焦边界
- cleanup 风险被功能改动掩盖
- 依赖回归不容易被单独要求

## 3. 失误模式

本次失误的模式可以概括为：

`归档文档时，顺手把“看起来属于旧需求”的运行资产也一起清掉。`

这是错误模式，因为：

- 文档归档只处理需求文档的状态
- 运行资产是否可删，取决于 manifest、runtime、tests、evolve path 的真实依赖
- 不能由“这轮需求已经归档”直接推出“这批资产已经退休”

## 4. 应有的做法

在执行类似 cleanup 前，应先做三件事：

### 4.1 先判定资产类型

每个候选删除文件必须先标记为：

- `active runtime asset`
- `evolve/runtime asset`
- `test fixture`
- `historical artifact only`

只有最后一种，才可直接清理。

### 4.2 先查依赖，再删除

至少要检查：

- [manifest.yaml](/Users/trine/windborneos/Matrix/build/seo_engine/manifest.yaml) 是否仍引用
- [integration_test.go](/Users/trine/windborneos/Matrix/tests/integration_test.go) 是否仍引用
- 是否仍被 `room-evolve / article_path v2` 路径消费

### 4.3 cleanup 必须独立提交

功能提交和资产清理不得混在一个提交中。

正确顺序应为：

1. 功能提交
2. 单独 cleanup 提交
3. cleanup 提交附依赖证明和回归结果

## 5. 后续动作

- [x] 恢复误删的 9 个 v2 资产与 manifest 条目（`c2b561c`）
- [x] 本 retro 存档
- [ ] 为 `build/seo_engine` 资产清理补一条显式规则：`archive docs != retire runtime assets`
- [ ] 后续任何 bundle/runtime cleanup 都必须附：
  - manifest 依赖检查
  - integration test 依赖检查
  - evolve path 依赖检查

## 6. 检查清单（后续归档 / cleanup 必过）

1. 本次归档的是文档，还是运行资产？
2. 若要删资产，是否已明确它属于 `historical artifact only`？
3. manifest 是否仍引用该资产？
4. integration tests 是否仍引用该资产？
5. room-evolve / micro-release 路径是否仍引用该资产？
6. cleanup 是否与功能提交分离？
7. review 结论里是否显式写明：`文档归档不代表运行资产可删`？

## 7. 一句话结论

`49e355e` 的问题不在“删错了几个文件”，而在于把“需求文档归档”和“运行资产退役”错误地绑定在了一起；后续必须把文档生命周期与运行资产生命周期分开治理。`
