# Version Iteration Docs

Version: `v0.1`
Date: `2026-03-16`
Status: `Draft`
Owner: `Matrix post-v1`

---

用途：

- 承接 `v1` 之后的系统演进设计
- 把“编译、打包、发布、升级、回滚”这类跨版本议题从 `v1-design/` 里分离出来
- 作为工坊产物接入 Matrix 的长期文档目录

边界：

- `docs/v1-design/` 只描述 `v1` 冻结规范
- `docs/POST-V1.md` 只描述路线与优先级
- 本目录只描述“如何演进系统”的正式设计文档

当前文档：

1. `DEVELOPMENT-EXECUTION.md`
开发主文档。

核心问题：
- 现在团队按什么口径直接开始实现
- 哪些规则已经冻结，哪些属于当前实现缺口
- 开发任务应该按什么顺序推进

2. `ROOM-BUNDLE-SPEC.md`
定义 bundle 的结构契约：
- 目录布局
- 每层 YAML / manifest 的字段边界
- 编译元数据与 Matrix 注册载荷的分界

核心问题：
- 什么才算一个可发布的 `RoomBundle`
- 不同编译器如何产出同一种 bundle 形状
- 哪些信息属于 bundle，哪些信息只能在 publish/runtime 阶段注入

3. `ASSET-VERSIONING.md`
定义版本层次与身份规则：
- workshop family version
- build / bundle version
- Matrix asset version
- release version

核心问题：
- 稳定身份和版本实例如何分开
- supersede / rollback / promote 分别作用在哪一层
- 新版本发布后，运行中的实例如何继续绑定旧资产

4. `PUBLISH-WORKFLOW.md`
定义 bundle 的发布流程与运行态切换：
- validate / build / dry-run / staged publish / smoke test / promote
- failure handling / rollback
- room deprecate / archive 的生命周期归属

核心问题：
- 注册不是调几次 API，而是一整包资产如何安全进入 Matrix
- dry-run、重试、失败恢复、回滚如何成立
- Room Definition 发布后，`deprecated / archived` 与 live instance 的关系如何处理

后续候选文档：

5. `WORKSHOP-INTEGRATION.md`
说明工坊如何内建调用编译器/注册器，而不污染 Matrix 运行内核。

核心问题：
- 工坊侧需要满足什么输入契约与目录结构
- compiler / registry / Matrix runtime 三者的边界怎么切

说明：
- 若后续内容同时覆盖“工坊输入契约”和“编译器到 Matrix 的接口边界”，可再拆成两份文档
- 当前先保留为候选文档，不提前扩张目录

当前状态：

- 目录已建立
- 核心三份迭代规范草案已落地
- `DEVELOPMENT-EXECUTION.md` 作为当前开发主入口
- 阻断开发的执行决策已冻结，可直接按文档开工
- `Room lifecycle` 目前先并入 `PUBLISH-WORKFLOW.md`，后续若内容膨胀再拆 `ROOM-LIFECYCLE.md`

当前实现缺口：

1. `dry-run register`
- 规范已定义，但当前 v1 Admin API 尚无正式 dry-run 能力
- 首版按 `offline validator` 落地

2. `bundle-level staged publish`
- 规范已定义，但当前 v1 仍以逐资产注册为主
- 首版按 `顺序注册 + failure ledger` 落地

3. `replay semantics`
- 规范已定义 `same id + same content = replay`
- 当前 v1 registry/store 仍偏向 `same id -> already exists`
- 首版由 publish 层完成内容比对与 replay / reject 判定

4. `definition status transition`
- `candidate / stable / deprecated / archived` 语义已定义
- 当前自动化 status transition 通道尚未产品化
- 首版 publish 不强制自动回写旧 RoomDefinition 状态
