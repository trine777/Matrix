# Task Intake 交付计划

Version: `v0.1`
Date: `2026-03-18`
Status: `Completed`
Owner: `Matrix post-v1`
Depends on:
- `TASK-INTAKE.md`
- `TASK-INTAKE-TECH.md`

---

## 0. 目标

把任务发起前的人工拼装过程收成一条标准链：

```
Task Template → Context Assembly → Preview → create-task → accept-task
```

Phase 1 只交付最小闭环：

- 一个 `seo_content` 模板
- 一个 `sources/seo_engine/materials/` 素材目录
- 一个 `scripts/task_intake.py`
- 一条从模板到 `create-task + accept-task` 的可执行链

不包含：

- Web UI
- 自然语言意图解析
- Agent dispatch
- room adapter
- 多策略 room selector

---

## 1. Block A — 设计冻结

### 目标

冻结 Phase 1 的功能边界、输入输出形状、room 对接方式。

### 交付物

- `docs/version-iteration/current/TASK-INTAKE.md`
- `docs/version-iteration/current/TASK-INTAKE-TECH.md`

### 完成标准

- 明确 `Phase 1` 采用“内部四层 / 对外 flatten”模式
- 明确 `room_selector` 的 `Phase 1` 解析方式为 `registry mapping`
- 明确 `sources/` 为真相源目录，`build/` 不承载 intake 真相源
- 明确 `request / system_context / attachments / meta` 的职责边界

### 验收方式

- 文档无关键冲突
- 文档状态可切到 `Frozen` 或 `Ready for implementation`

### 依赖

- 无

---

## 2. Block B — Source 资产准备

### 目标

准备 Task Intake 的最小真相源集合。

### 交付物

- `sources/seo_engine/task_templates/seo_content.yaml`
- `sources/seo_engine/materials/registry.yaml`
- `sources/seo_engine/materials/project.yaml`
- `sources/seo_engine/materials/brand.yaml`

### 完成标准

- 模板字段与 `seo_engine_room` 当前 `input_schema` 对齐
- registry 能解析 `project_context`、`brand_constraints`
- `room_selector` 有明确可读的 room mapping
- 示例素材可支撑至少 1 条 `seo_content` 任务

### 验收方式

- 人工检查 YAML 完整性
- 脚本可成功读取模板和 registry

### 依赖

- Block A

---

## 3. Block C — Intake Core CLI

### 目标

交付可运行的 Task Intake 脚本。

### 交付物

- `scripts/task_intake.py`

### 功能范围

- 读取 Task Template
- 校验 `request_schema`
- 补 optional 默认值
- resolve `context_requirements`
- 读取并处理 `attachments`
- 组装四层内部 payload
- preview
- flatten 为 room-native payload
- 调用 `POST /api/admin/create-task`
- 调用 `POST /api/admin/accept-task`

### 完成标准

- 支持最小参数：
  - `--type`
  - `--topic`
  - `--field`
  - `--attach`
  - `--server`
  - `--yes`
  - `--dry-run`
- 错误路径、退出码、preview 行为符合技术方案

### 验收方式

- 可在 dry-run 模式下输出 preview 和 flattened payload
- 非 dry-run 模式下成功返回 `task_id`

### 依赖

- Block A
- Block B

---

## 4. Block D — 测试与样例

### 目标

证明 Intake Core 不只是 happy path 可用。

### 交付物

- CLI/函数级测试
- 一个固定样例任务，如 `task-seo-003`

### 测试最小集

- required 字段缺失 → 报错
- optional 默认值填充正确
- required context 缺失 → 报错
- optional context 缺失 → 警告
- attachment 小文件 inline / 大文件 truncate
- flatten 结果符合当前 room-native 字段要求
- `create-task + accept-task` 成功

### 完成标准

- 机制验收项 `A1-A8` 全部可验证
- 样例任务可稳定重复执行

### 验收方式

- 自动化测试通过
- 手工跑一条样例命令，输出符合预期

### 依赖

- Block C

---

## 5. Block E — 业务验证

### 目标

验证 Task Intake 能稳定提升任务输入质量，而不是只完成技术闭环。

### 交付物

- 一条基准任务对比记录
- 一条业务验证记录

### 验证方式

- 用 intake 发起 `seo_content` 任务
- 进入既有 room 链执行
- 对比历史基线：
  - `task-seo-001`
  - `task-seo-002`

### 完成标准

- 产出不低于 `task-seo-002`
- 内容能体现：
  - 项目定位
  - 品牌术语
  - 约束条件

### 验收方式

- 人工评分
- 产物抽样复核

### 依赖

- Block C
- Block D

---

## 6. 推荐顺序

```
A → B → C → D → E
```

依赖关系：

- `B` 依赖 `A`
- `C` 依赖 `A + B`
- `D` 依赖 `C`
- `E` 依赖 `C + D`

---

## 7. 当前状态

| Block | 状态 | 说明 |
|------|------|------|
| A | **PASS** | TASK-INTAKE.md v0.7 + TASK-INTAKE-TECH.md v0.1 评审通过 |
| B | **PASS** | 4 YAML 文件创建，验证全部通过 |
| C | **PASS** | `scripts/task_intake.py` 实现，类型校验 + A8 集成验证通过 |
| D | **PASS** | `tests/test_task_intake.py` 26 tests，A1-A8 全覆盖 + 固定样例 task-seo-003 |
| E | **PASS** | task-seo-003 完整执行，4 节点全通过，B1-B3 验证通过，记录见 `docs/validation/block-e-task-seo-003.md` |

---

## 8. 主要风险

| 风险 | 说明 | 控制方式 |
|------|------|----------|
| room_selector 漂移 | 若不先固定解析策略，脚本会反复改 | Block A 冻结 Phase 1 为 registry mapping |
| flatten 映射不稳定 | request/context 到 room-native 的映射容易漂 | Block A / C 固定映射表 |
| source/build 混用 | 真相源和编译产物再次混在一起 | Block B 全部落到 `sources/` |
| 范围膨胀 | 提前加入 agent dispatch / NL parse / Web UI | 严格按“不在范围”控制 |

---

## 9. 补充测试用例

### E2 — Remote Runtime Agent

目标：
- 验证 `Task Intake` 发起的任务，可以由另一台机器上的 runtime agent 拉取并完成。

范围：
- 不改变 `Block E` 的通过结论
- 作为 `Task Intake` 的补充验证 case
- 重点验证“跨机器 runtime agent 仍能正确消费 intake 注入的 payload”
- 远端 agent 必须实现 Matrix Plugin API 协议，不依赖本仓库里的验证 runner 脚本

最小链路：
1. 在机器 A 上运行 Matrix API
2. 用 `task_intake.py` 发起 `task-seo-003`
3. 在机器 B 上运行独立 runtime agent
4. 机器 B 上的 agent 完成：
   - `request-plugin`
   - `enter-room`
   - `get-contract`
   - `submit-artifact`
   - `finish-node`
5. 任务最终进入 `pending_review`

验收标准：
- 远端 agent 不依赖本机文件系统里的 room/workflow 定义
- 远端 agent 仅依赖 Matrix API 返回的 contract 和本地 runtime
- 远端 agent 不要求复制 `scripts/run_task_seo_003.py`
- 远端执行结果与本机 case 等价：
  - 4 个节点全部推进
  - 文章仍包含项目定位、品牌术语、附件带来的竞品对比

建议交付物：
- 一条远端执行记录
- 一份独立验证文档：`docs/validation/block-e-remote-runtime-agent.md`

---

## 10. 关单条件

本需求可关闭，当且仅当：

1. Block A-E 全部完成
2. `A1-A8` 机制验收通过
3. 至少一条 `seo_content` 样例任务完成真实发起
4. 业务效果不低于 `task-seo-002`
