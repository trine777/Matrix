# ISSUE-005: Node 完成验收只验结构，不验交付物质量

Created: 2026-03-19T18:10+08:00
Updated: 2026-03-19
Status: open
Severity: High
Component: Plugin API / finish-node / quality gate

---

## 现象

当前 `finish-node` 的质量门只做结构校验（字段存在性检查）。一个字段齐全但内容空洞的 artifact 可以通过质量门，推进到下一节点或进入 `pending_review`。

已观察到的实际问题：

- Agent 完全跳过 Skill 链，直接写出一篇文章，finish-node 放行
- Agent 按 Skill 链执行但产出质量低，finish-node 同样放行
- 两种情况在结构门面前没有区别

## 核心判断

**问题的本质不是"Agent 有没有跑 Skill"，而是"交付物质量够不够"。**

- Skill 是手段，不是目的。执行了全部 Skill 不等于产物合格；没执行 Skill 也不等于产物不合格。
- 验过程（Skill 执行校验）容易被绕过且不保证质量。验结果（交付物评定）直接判断产出物本身。
- 产物不会撒谎。空洞的文章无论配上什么执行声明，内容本身就暴露了问题。

Skill 的正确角色是**提示**——告诉 Agent "按这个流程做更容易达标"，但质量门评的是产物本身。

## 影响

- 节点质量门被绕过，结构正确但语义空洞的产物进入后续链路
- Review 承担了本该由运行时完成的质量判断
- TaskContract 的 Skill 定义退化为"参考建议"（这实际上是正确的定位，但缺少配套的质量评定）
- 运行成功率数据失真——"节点通过"不反映产出质量

## 根因

`finish-node` 的 `runQualityGate()` 只检查：

- artifact 已提交
- content 是 JSON object
- `output_required_fields` 字段存在

不检查：

- 字段内容是否有意义
- 产物与上游 artifacts 是否一致
- 产物是否达到 Node 定义的质量标准

## 修复方向

需要在结构门之上增加**交付物质量评定层**。

详见需求文档：`docs/version-iteration/current/NODE-QUALITY-GATE.md`

关键设计点：

1. 质量门评的是产物，不是过程
2. 评定标准由 Room/Node 的 `quality_gate_policy` 定义
3. 评定由独立服务完成（MCP server），Matrix 不直接执行
4. Skill 执行情况作为加分信号，不作为硬性前提
5. 评定不通过时返回 retry + 具体维度反馈

## 不在本 issue 范围

- Skill 执行强制校验（已否定，手段导向不解决根本问题）
- Agent 行为审计 / tool call trace
- Review 流程改造
- 通用语义评分引擎
