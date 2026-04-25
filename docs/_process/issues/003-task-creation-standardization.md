# ISSUE-003: 任务发起流程无标准化，素材录入和意图表达缺失

Created: 2026-03-18T00:15+08:00
Status: closed — addressed by v0.5 Task Intake (create-task + accept-task endpoints)
Severity: High
Component: 任务发起链路（Admin API 上游）

---

## 现象

task-seo-001 和 task-seo-002 的发起过程完全手工：
- task-seo-001：input_payload 缺项目信息，Agent 写出泛化内容（73 分）
- task-seo-002：手动从设计文档摘抄架构信息塞入 input_payload（89 分），但过程不可复现

发起人的意图（"写一篇 Matrix 架构介绍文章"）到最终 input_payload 之间没有标准化衔接。

## 影响

- 任务质量完全依赖发起人的手工组装能力
- 项目信息每次重新整理，重复劳动
- 素材散落在设计文档中，无结构化入口
- 无法让非技术人员发起任务

## 根因

当前 Matrix 只覆盖了 create-task 之后的治理链路，create-task 之前的"素材 → 意图 → 任务参数"链路完全空白。

## 完整链路（6 步）

```
素材录入 → 意图表达 → 意图解析 → 上下文组装 → create+accept → Agent 下发
   0          1          2            3            4             5
  缺失      缺失       缺失         缺失       两步curl      手写prompt
```

### 步骤 0：素材录入
- 项目信息（架构、技术栈、设计原则）
- 品牌规范（术语表、语气、禁用词）
- 已有内容（已发文章、避免重复）
- 领域知识（竞品信息、行业数据）

### 步骤 1：意图表达
- 发起人用自然语言描述需求："写一篇介绍 Matrix 四层架构的技术文章，面向平台工程师"
- 应支持：自然语言 / 表单 / CLI 参数

### 步骤 2：意图解析
- 自然语言 → task_type + topic + keywords + target_audience + tone
- 可由 LLM 辅助，结合 Room 的 dispatch_rules 和 input_schema 校验

### 步骤 3：上下文组装
- 从素材库自动注入 project_context
- 合并发起人意图参数
- 按 Room input_schema 校验完整性
- 生成最终 input_payload

### 步骤 4：create + accept
- 自动生成 task_id、idempotency_key
- 根据 task_type 匹配 room_definition_id
- 一步完成（当前需两步 curl）

### 步骤 5：Agent 下发
- 从 Room 的 authorized_agents + API 地址自动生成执行指令
- 包含凭证、7 步协议、instance_id

## 修复方向

1. **素材层**：`build/seo_engine/context/` 存放项目信息、品牌规范等静态素材，YAML/JSON 格式
2. **任务模板**：`build/seo_engine/task_templates/seo_content.yaml` 定义每个 task_type 的必填/可选/自动注入字段
3. **发起 CLI**：`matrix-cli create-task --type seo_content --topic "..." --site "..."` 自动走完步骤 2-5
4. **意图解析**：可选 LLM 辅助，把自然语言转成结构化参数
