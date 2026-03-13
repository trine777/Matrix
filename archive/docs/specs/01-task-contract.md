# Task Contract Draft

## 当前状态

**后置实现草案，不是当前阶段主规范。**

Matrix 当前主目标是：

- Phase 1：单房间、单 Agent、单节点 Task
- Phase 2：单房间、单 Agent、多节点 Task Workflow

在这两个阶段完成前，不应该先冻结完整的 `Task Contract` 结构。

## 为什么后置

`Task Contract` 一旦写成稳定格式，就会提前冻结很多实现细节，例如：

- 数据结构
- 权限表达方式
- 输入输出声明格式
- 结果状态表达

但当前项目还在确认最小闭环是否成立，所以此时更重要的是功能边界，而不是完整 schema。

## 这个文档未来要解决什么

当 Phase 1 和 Phase 2 通过后，`Task Contract` 才重新激活，用于定义：

- 房间或节点的边界如何序列化
- 输入、输出、skill 限定如何表达
- 执行状态如何标准化
- 重试、失败、完成如何落盘

## 重新激活条件

满足下面条件后，再回到本草案：

1. 单节点执行闭环已经稳定跑通
2. 单 Task 内多节点工作流已经稳定跑通
3. 房间、节点、artifact、状态这些概念已经稳定
4. 团队已经准备从功能定义进入接口冻结

## 当前替代入口

在进入实现冻结前，应该优先使用下面两个文档：

- [phase-01-single-room-single-agent.md](./phase-01-single-room-single-agent.md)
- [phase-02-single-room-workflow.md](./phase-02-single-room-workflow.md)
