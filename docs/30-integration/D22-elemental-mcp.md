---
aliases: [D22, "D22 Elemental MCP"]
tags: [design, status/reviewed, area/mcp, type/spec]
date: 2026-04-16
status: Reviewed
discussion_room: inst-41ff74d1bc52d9bb67506d89
---

# D22 四元素认知 MCP — Gemma 作为 Area 外置心智能力

> **Status**: Reviewed (讨论 room 5人11speeches，3/3 unique seats 全员同意)
> **Session**: inst-41ff74d1bc52d9bb67506d89 (production)
> **Date**: 2026-04-16

## Background

尝试用 minimax 等外部 LLM 做报告生成，发现不仅不能带来生产力反而恶化质量。
Gemma 本地推理零成本、低延迟，适合高频窄任务——但不该当通用 LLM 用。

核心洞察：Gemma 应该是**认知能力的载体**，不是"另一个 LLM"。

## Decision

### 1. 认知四元素分类

| 元素 | 中文 | 认知职能 | 本质 |
|------|------|----------|------|
| **Wind (风)** | 语言心智 | 理解、翻译、转译、意图结构化 | 感知层 |
| **Fire (火)** | 判断心智 | 评估、分类、裁决、质量打分 | 决策层 |
| **Earth (土)** | 构建心智 | 格式转换、模板填充、schema 强制 | 成形层 |
| **Water (水)** | 连接心智 | 上下文桥接、缺口检测、信息调和 | 流动层 |

命名用四元素（上位语），不用 gemma-nlp/gemma-transform（技术语）。
让 Area 设计者思考"我需要什么认知能力"，而非"我需要什么技术组件"。

### 2. MVP v0.1 Scope

**只实现风(Wind) + 土(Earth)**，火和水 defer 到 v0.2。

**Wind (风) — 4 tools**:

| Tool | Input | Output | Gemma 能力 |
|------|-------|--------|------------|
| `structure_intent` | {text, target_schema?} | {intent, entities[], structured} | 强 (JSON mode) |
| `translate` | {text, source_lang, target_lang} | {translated, confidence} | 良 (<2000字) |
| `extract_entities` | {text, entity_types?} | {entities[{name,type,value,span}]} | 强 (NER) |
| `summarize` | {text, max_length?, style?} | {summary, compression_ratio} | 中 (短文好) |

**Earth (土) — 3 tools**:

| Tool | Input | Output | Gemma 能力 |
|------|-------|--------|------------|
| `transform_format` | {data, from_format, to_format, mapping?} | {result, format} | 强 |
| `fill_template` | {template, variables, syntax?} | {rendered} | 强 |
| `enforce_schema` | {data, schema, fix_mode?} | {valid, fixed_data?, violations?} | 中 |

### 3. 技术架构

```
gemma-elemental-mcp/          # tools/ 目录下，与 openclaw-plugin 同级
├── server.py                 # FastMCP server, 单入口
├── elements/
│   ├── wind.py               # 风：感知层 tools
│   ├── earth.py              # 土：成形层 tools
│   ├── fire.py               # 火：决策层 (v0.2)
│   └── water.py              # 水：流动层 (v0.2)
├── prompts/
│   ├── wind_system.md        # 风的 system prompt
│   └── earth_system.md       # 土的 system prompt
└── config.yaml               # Ollama 连接配置
```

- **Runtime**: Python + FastMCP + Ollama SDK
- **Protocol**: HTTP (streamable)，兼容 area_mcps.mcp_type = 'http'
- **Backend**: 单 Ollama 进程，gemma2:9b 模型
- **部署**: 本地服务，跟 Worker 跑，不上 Fly.io

### 4. Area 挂载方式

每个元素一个 mcp_key，共享同一 server 不同 path：

```json
// POST /api/area/{area_id}/mount-mcp
{"mcp_key": "gemma-wind",  "mcp_type": "http", "endpoint": "http://localhost:8766/mcp/wind",  "config": {"persona": "wind",  "model": "gemma2:9b"}}
{"mcp_key": "gemma-earth", "mcp_type": "http", "endpoint": "http://localhost:8766/mcp/earth", "config": {"persona": "earth", "model": "gemma2:9b"}}
```

### 5. Worker 分工

- **Worker LLM (Qwen)** = 大脑：理解 contract、规划执行步骤、复杂推理
- **Gemma MCP** = 感官和工具：Worker 在执行过程中调用来完成特定子任务

类比：Worker 是工程师，gemma-wind 是翻译官，gemma-earth 是格式化工具。
Gemma **辅助** Worker，不替代 Worker。

### 6. 关键约束

- 每个 tool 内置 JSON schema 验证 + **3次重试**
- `GET /health` 健康检查端点（Ollama 状态 + 队列深度）
- tool 级别成功率/延迟日志（slog，v0.1 不用 Prometheus）
- **不 fallback 到付费模型**（token 安全原则，宁可失败也不意外花钱）
- area_mcps.config 增加 `required: bool` 字段区分必须/可选 MCP

### 7. 验收标准

- `structure_intent`: 自然语言 → 合法 JSON，成功率 > 95%（含重试）
- `transform_format`: CSV→JSON 转换，100% 格式正确
- 端到端: data-intake room task → Worker 调 gemma-wind → 结构化传下游

## Not Doing (v0.1)

- QoS / 请求优先级 → v0.2
- Fire (火) 和 Water (水) → v0.2
- Fallback 到付费模型 → 永远不做
- Fly.io 部署 → 本地服务

## Gemma 9B 能力边界

| 能力 | 表现 | 备注 |
|------|------|------|
| JSON 结构化输出 | 强 | JSON mode + schema constraint |
| 中英翻译 | 良 | <2000字 |
| 实体提取 (NER) | 强 | 基础能力 |
| 分类/规则匹配 | 强 | |
| 模板填充 | 强 | |
| 短文摘要 | 中 | >4K token 质量下降 |
| 长文推理 | 弱 | >4K token 不可靠 |
| 多步逻辑链 | 弱 | |
| 创意生成 | 弱 | |

## 延迟预算 (M3 Max local)

| 任务类型 | 延迟 |
|----------|------|
| 首 token | ~200ms |
| 风/土 典型任务 | 500-2000ms |
| 火 评估任务 | 1-3s |
| 水 桥接任务 | 2-5s |

## Discussion Record

Session `inst-41ff74d1bc52d9bb67506d89`, 5 participants, 11 speeches:
- **Chair** (trine): 提出四元素框架 + 回应质疑
- **Expert/architect** (agent-architect): 单 MCP Server + 路由层架构，mount 方案
- **Expert/infra** (agent-infra): Gemma 能力边界实测，延迟预算，FastMCP 选型
- **Expert/product** (agent-product): MVP scope，验收标准，仓库位置，命名价值
- **Critic** (agent-skeptic): 4 个质疑（过度设计/单点故障/JSON可靠性/Worker分工），全部得到回应后同意

Confirmations: 3/3 unique seats agree (chair + expert + critic)
