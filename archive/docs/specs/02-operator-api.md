# Operator API Draft

## 当前状态

**后置实现草案，不是当前阶段主规范。**

Matrix 目前不应该先冻结通用 `Operator API`。

当前优先级是先验证：

- 一个 Agent 是否能在单房间单节点 Task 中稳定执行
- 一个房间是否能在单 Task 的多节点工作流中稳定流转

如果这两个问题还没稳定，先定义完整 API 只会把实现绑死。

## 为什么后置

`Operator API` 的形状取决于前面两个阶段是否已经稳定回答这些问题：

- Agent 进入房间后到底需要读到什么
- 节点边界是按房间级还是节点级暴露
- skill 调用是声明式限制还是运行时检查
- artifact 提交是按节点提交还是按流程提交
- 状态、日志、重试信息以什么粒度暴露

在这些问题没有稳定前，API 不应该提前定型。

## 这个文档未来要解决什么

当 Phase 1 和 Phase 2 通过后，`Operator API` 才重新激活，用于定义：

- Agent 如何进入房间
- Agent 如何读取当前节点定义
- Agent 如何提交 artifact 和状态
- Agent 如何查询当前流程位置
- 系统如何向 Agent 暴露可用 skill

## 重新激活条件

满足下面条件后，再回到本草案：

1. 单节点执行闭环已经稳定
2. 单 Task 内工作流流转已经稳定
3. 节点级输入、输出、状态已经明确
4. 团队准备冻结统一交互接口

## 当前替代入口

在进入接口设计前，应该优先使用下面两个文档：

- [phase-01-single-room-single-agent.md](./phase-01-single-room-single-agent.md)
- [phase-02-single-room-workflow.md](./phase-02-single-room-workflow.md)
