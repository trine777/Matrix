# Retro 003: 修复 PR 必须收敛范围，不能混入功能和旁路改动

Date: 2026-03-18
Severity: Medium
Phase: PR scope / review discipline
Related Branch: `version-iteration-w1`

---

## 1. 事实

本轮在处理 `49e355e` 误删 v2 资产问题时，分支一度同时包含：

- 误删资产恢复
- integration test 语义修正
- CI 手动 deploy 入口
- Docker/GIT_SHA 注入
- health/pixel API 版本信息暴露
- issue 文档新增

其中只有前两类属于“修复误删资产”的直接范围，其余属于：

- 新增功能
- 旁路工程增强
- 独立文档工作

后续分支通过额外提交把无关改动拆掉，最终只剩：

- [tests/integration_test.go](/Users/trine/windborneos/Matrix/tests/integration_test.go)
- [004-revision-round-context-gap.md](/Users/trine/windborneos/Matrix/docs/issues/004-revision-round-context-gap.md)

才恢复成可接受的 fix PR 形态。

## 2. 根因

根因不是单点代码错误，而是：

`修复工作开始后，分支继续承载顺手想到的改进项。`

具体表现：

1. 以“反正都在改这一条线”为理由，把不相干增强顺手带进来
2. 没有坚持 fix PR 的最小边界
3. review 初期更多在看“改得对不对”，而不是先问“这些改动该不该在同一条 PR 里”

## 3. 失误模式

典型失误模式是：

`fix PR 先为了解决一个问题开出来，随后逐渐长成功能分支。`

这会带来三类问题：

1. review 目标漂移
2. 回归风险上升
3. 合并后很难解释“这条 PR 到底修了什么”

## 4. 应有的做法

fix PR 必须满足一个简单规则：

`只包含修复该问题所必需的代码、测试和最小文档。`

可接受：

- 修复代码
- 回归测试
- 解释问题的 retro / issue / note

不可顺手带入：

- 新功能
- 运行时增强
- CI/CD 改造
- Docker / observability 顺手优化
- 不影响当前问题闭环的产品文档

## 5. 后续动作

- [x] 本 retro 存档
- [ ] 后续 fix PR 在 review 首轮先检查“范围是否纯净”，再看实现细节
- [ ] 若 PR 中出现“顺手优化”，默认要求拆分

## 6. 检查清单（fix PR 必过）

1. 这条 PR 的唯一问题定义是什么？
2. 每个改动文件是否都能直接回答“为什么它是修复这个问题所必需的”？
3. 是否混入了 CI / Docker / health / observability / docs polish 之类旁路改动？
4. 是否包含最小回归测试？
5. 是否能用一句话解释“这条 PR 修复了什么”，而不需要列多个主题？

## 7. 一句话结论

`修复 PR 的关键不是“改对”，而是“只改该改的”；一旦把 fix、feature、旁路增强混在一起，review 和回归成本都会上升。`
