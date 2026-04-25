---
aliases: [D33, "D33 Claude Code Plugin"]
tags: [design, status/v1.1, area/agent-mesh, organ-nail/harness_engineering]
date: 2026-04-25
status: v1.1
reference_run: 2026-04-25-S0.1-kimi-k2.5
prev: "[[D21-plugin-protocol-v2]]"
related: "[[D22-elemental-mcp]]"
---

# D33: Claude Code Plugin 接入方案 — 以 `harness_engineering` 器官钉产出为工程围栏

> 状态: Design (未实现)
> 日期: 2026-04-25
> 前置: D21 Plugin Protocol v2、D27 MCP Server (三元组身份)、D28 代码审计治理、artifact attestation gate (commit 0aedf29)
> 基座: **`tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/`** 15 文件 (Golden Principles + Harness + Observability)
> 目标读者: Claude Code plugin 实现者；Matrix 架构评审；Codex/Gemma reviewer
>
> **`reference_run`**: `2026-04-25-S0.1-kimi-k2.5`（accepted, see `tests/organ_nail/harness_engineering/_accepted.txt`）
>
> **标注语义兼容**: 本文档里 **`[baseline:<file>]`** 内联标记（116 处）读作 `[run:2026-04-25-S0.1-kimi-k2.5/outputs/<file>]`。路径从 `templates/baseline/` 迁到 `tests/organ_nail/harness_engineering/runs/<run-id>/outputs/`，语义不变。未来新文档用 `[run:...]` 直接写。

---

## 0. 执行摘要

- 把 Claude Code 做成与 OpenClaw 平级的 Matrix "一等公民 plugin"，**复用 D21 协议 + D27 身份 + attestation gate**，不动 `internal/` 一行。
- **Baseline 的 `Makefile.harness` + `scripts/harness/*.sh` + `docs/OBSERVABILITY.md` + `docs/golden-principles.md` 作为 plugin 仓库的工程围栏**，CI/审计/质量评分统一口径。
- OpenClaw 的 11 点硬化（dispatch limit、task tracker、session keyed by instanceId、self-schedule poll、heartbeat 409→terminate、needs_input、submit retry、provider error、poll 重入防护、每 node 幂等 request_ids、attestation D27 headers）逐条对齐 Claude Code 路径。
- 产出两条部署路径:
  - **Pull Daemon** (后台进程 + 主动 poll，对齐 OpenClaw 形态)
  - **Interactive MCP** (stdio MCP server + 单任务会话，对齐现有 `tools/mcp/claude-code-connector/` 桩)
- 抽出 `sdk/js/` 共享 SDK（MatrixClient、ContractTranslator、SessionActor、Attestation Builder），两条路径共用一套硬化逻辑。

---

## 1. Goals & Non-Goals

### 1.1 Goals

| ID | 目标 | 成功指标 |
|----|------|----------|
| G1 | Claude Code plugin 与 OpenClaw plugin **行为对齐**（同一 task 两条路径结果一致） | conformance 矩阵 11/11 通过 |
| G2 | 共享 SDK 抽取，两条路径 zero divergence | `sdk/js/` 被两个 plugin 同时 import，diff 只剩 transport 层 |
| G3 | 工程围栏以 baseline 为基座 | `make smoke/lint/check/ci/audit` 在 plugin 仓库可运行；CI 基于 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/.github/workflows/harness.yml|baseline:.github/workflows/harness.yml]]` |
| G4 | 符合 attestation gate 最新契约 (commit 0aedf29) | plugin 提交 artifact 默认带 `caller_id / framework / model / skills_used / task_relevance / honesty` |
| G5 | 两种后端（CLI / SDK / Agent SDK）可切换 | provider 抽象层，3 个实现各自独立测试 |
| G6 | 单一 session 状态模型 | sessions keyed by instanceId，跨进程/跨路径语义一致 |

### 1.2 Non-Goals

| 排除项 | 原因 |
|--------|------|
| 修改 `internal/api/http/plugin.go` (264 行) | 协议服务端已在 D21/D27 稳定；`[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#3]]` 要求严格边界 |
| 修改 `internal/service/plugin.go` (3317 行) / `internal/service/attestation.go` (329 行) | 同上 |
| 修改 `tools/openclaw-plugin/` | 只做共享 SDK 抽取后的 import 调整（下一个 PR） |
| 重写 `tools/mcp/claude-code-connector/` | 本 PR 扩展，不删不改已稳定文件 |
| 引入 WebSocket 推送 | 与 D21 § 8 一致，poll 够用 |
| 把 Claude Code 伪装成 OpenClaw 内的 "channel" | Claude Code 不是通讯渠道，是执行引擎，形态本质不同 |
| 要求服务端理解两种 plugin 的差异 | plugin 适配 Matrix，不是反过来（D15 原则） |

---

## 2. Baseline 盘点（`templates/baseline/` → 15 文件）

开工前已通读 15 文件，逐项记录关切:

| # | 文件 | 行数 | 用途 | Claude Code plugin 侧的对应关切 |
|---|------|------|------|--------------------------------|
| 1 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/AGENTS|baseline:AGENTS.md]]` | 22 | LLM 友好的 agent 目录（pointer-based） | plugin 自身需要一份 `AGENTS.md`，列 Pull Daemon + Interactive MCP 两个入口 |
| 2 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/ARCHITECTURE|baseline:ARCHITECTURE.md]]` | 25 | 3 层架构 Primitives / Services / Interfaces | plugin 应映射为: Primitives=Contract/Artifact schema · Services=SDK · Interfaces=Daemon + MCP Server |
| 3 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/PLANS|baseline:PLANS.md]]` | 16 | 迭代计划模板 (Goal/Constraints/Decision Log/Artifacts/Open Questions) | 每阶段一份 PLAN，驱动 Phase 1-4 |
| 4 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/Makefile.harness|baseline:Makefile.harness]]` | 28 | `smoke/lint/typecheck/check/ci/audit` 入口 | plugin 仓库根目录放一份 `Makefile`，`audit:` 路径需从 `harness-audit.sh` 改为 `audit_harness.sh`（baseline 自带瑕疵，必须修） |
| 5 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/smoke.sh|baseline:scripts/harness/smoke.sh]]` | 8 | <30s 连通性 smoke | plugin smoke = introspect Matrix token + 验 `scope_rooms` 非空；替换 python 部分 |
| 6 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/test.sh|baseline:scripts/harness/test.sh]]` | 5 | 全量测试（`find ... quality_check.py`） | 替换为 `node --test tests/`，保留 wrapper 形态 |
| 7 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/lint.sh|baseline:scripts/harness/lint.sh]]` | 5 | ruff 静态检查 | 替换为 `eslint`，保留 `set -euo pipefail` |
| 8 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/typecheck.sh|baseline:scripts/harness/typecheck.sh]]` | 5 | mypy 类型检查 | 替换为 `tsc --noEmit` (plugin 目标用 TypeScript) |
| 9 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/ci.sh|baseline:scripts/harness/ci.sh]]` | 5 | CI wrapper (`make ci`) | 原样复用 |
| 10 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/audit_harness.sh|baseline:scripts/audit_harness.sh]]` | 7 | entropy 审计（stale artifacts） | 改为: 扫 `sdk/js/` 中 ≥30d 未动的测试 fixture 警报 |
| 11 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/.github/workflows/harness.yml|baseline:.github/workflows/harness.yml]]` | 17 | GitHub Actions CI | 原样复用 + 修 L13 `astral.sh.sh` → `astral.sh`（baseline 瑕疵） + 切换 job 名为 `claude-code-plugin-ci` |
| 12 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` | 29 | trace_id + JSONL 日志规范 | **强制适用**：所有 plugin 日志行必须带 `trace_id`，JSONL 格式；trace_id 透传到 Matrix HTTP header `X-Trace-ID` |
| 13 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md]]` | 11 | 9 黄金原则 | conformance 评分直接引用；尤其 #3 严格边界、#4 Day-1 Observability、#6 BYO Harness、#8 Static Rigor |
| 14 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]` | 9 | 质量评分公式 = Practices×0.6 + Architecture×0.25 + PD×0.15 | plugin CI 里每个 PR 打一个 Quality Score 到 PR comment |
| 15 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/tech-debt-tracker|baseline:docs/tech-debt-tracker.md]]` | 6 | 债务追踪表 | plugin 自带一份，记录"baseline 带进来的瑕疵"（后述 § 12.3） |

### 2.1 Baseline 自带的三个瑕疵（我在方案中不传播）

| 位置 | 问题 | 处置 |
|------|------|------|
| `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/.github/workflows/harness.yml|baseline:.github/workflows/harness.yml]]` L13 | `curl -LsSf https://astral.sh.sh/uv/install.sh` (域名打字错) | plugin CI 复用时必须改为 `https://astral.sh/uv/install.sh`；上游 baseline 也应修 |
| `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/Makefile.harness|baseline:Makefile.harness]]` L27 `audit:` 目标 | 调用 `scripts/harness/harness-audit.sh` 但实际文件是 `scripts/audit_harness.sh` | plugin Makefile 复用时改为 `./scripts/harness/audit_harness.sh`（统一进 `scripts/harness/` 子目录） |
| `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/AGENTS|baseline:AGENTS.md]]` + `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/ARCHITECTURE|baseline:ARCHITECTURE.md]]` | 引用 `scripts/compile_forge.py` / `scripts/compile_ppt.py` / `governance/govern_warehouse.py` 等 NailForge 残留文件 | plugin 不能照搬文本；按 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]` "AGENTS.md ≤ 80 行 + pointer-based" 的结构重写 |

---

## 3. 两条路径 — Pull Daemon vs Interactive MCP

两条路径**不是二选一**，而是**同一 SDK 上的两种入口形态**。对照 OpenClaw 现状:

| 维度 | OpenClaw Plugin (基线) | Pull Daemon (本设计 路径 A) | Interactive MCP (本设计 路径 B) |
|------|------------------------|-----------------------------|--------------------------------|
| 参考代码 | `tools/openclaw-plugin/index.js` L160-339 | 新增 `tools/claude-code-plugin/daemon/` | 扩展 `tools/mcp/claude-code-connector/src/server.js` L60-214 |
| 运行形态 | 长驻 channel gateway | 长驻 Node/Bun 进程 | stdio MCP server（Claude Code 进程内启动） |
| 任务发现 | `client.pollTasks("accepted")` L237 | 同 — 主动 poll | 被动 — 用户在 Claude Code 里调 `matrix_get_task` |
| 并发模型 | 多 session (Map keyed by instanceId, L158) | 多 session (复用) | 单 session (MCP 只有一个 active task, 参考 L32-33) |
| Dispatch 触发方 | OpenClaw 自己的 brain | 外部 Claude Code CLI/SDK（provider 抽象） | Claude Code 本体直接执行（MCP tool 回传结果） |
| Heartbeat | self-schedule setTimeout L105 | 同 | `setInterval` (连接器现状 L39)，应改为 setTimeout |
| Session 持久化 | 内存，Gateway 重启后走 D21 § 3.6 recovery | 同 | Claude Code 进程退出即丢，recovery 靠下次 `matrix_list_rooms`/`matrix_get_task` |
| 适用场景 | 后台自动化（"7×24 跑 seo_engine"） | 同；Claude Code 用户不 must 在线 | 人在回路（"我用 Claude Code 手动跑一个 task"） |
| Attestation | 需由 brain 产出结构化字段 | 同 | 由 Claude Code 在 MCP tool `matrix_submit_result` 里填入 |

### 3.1 两条路径的强制共享部分

- 同一份 `sdk/js/MatrixClient`（D27 AgentToken + D21 endpoints + attestation headers）
- 同一份 `sdk/js/ContractTranslator`（避免两边翻译逻辑 drift —— 现在已有两份 `contract-translator.js`，分别 172 行/66 行，本设计强制合一）
- 同一份 `sdk/js/SessionActor` + `DispatchLimiter` + `TaskTracker`（OpenClaw L24-155 抽出）
- 同一份 `sdk/js/AttestationBuilder`（新增，对齐 `internal/service/attestation.go` Attestation struct L74-94）
- 同一份 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` trace_id 规范

### 3.2 为什么两条路径都要

- Pull Daemon: 对齐 OpenClaw 形态，用户可以"装一个 daemon，Claude Code 当作 worker 池"。
- Interactive MCP: Claude Code 最自然的形态（MCP 是它的原生接口），用户在 Claude Code 会话里"顺手"领一个 task。
- 两者共享 SDK，**不是两套实现**，维护成本 ≈ 一份。

### 3.3 两条路径的生命周期对比

**Pull Daemon 生命周期（对应 OpenClaw `index.js` L207-339）**:

```
进程启动
  └─ 读 config（MATRIX_URL / MATRIX_TOKEN / CLAUDE_BACKEND）
  └─ MatrixClient.introspect()           # GET /api/agent/token-info
  └─ TaskTracker + DispatchLimiter init
  └─ 进入 poll 循环:
       schedulePoll() ─┐
                       │
       pollTasks("accepted,in_progress")  # D21 § 3.6 支持 in_progress
       for task in tasks:
         if !tracker.isProcessable(task) continue
         if hasActiveSession(task)       continue
         if !scope_rooms.includes(task.room) continue

         enterRoom() → SessionActor + startHeartbeat()
         dispatchTaskToAgent() (non-blocking):
           provider.dispatch(message) → text
           parse → artifact
           if needs_input: submit + block-instance + stop heartbeat
           else: submit(+attestation) + finishNode
       ─┘
abort signal:
  └─ 所有 session.terminate("failed")
  └─ limiter.stop()
```

**Interactive MCP 生命周期（对应 `tools/mcp/claude-code-connector/src/server.js` L60-225）**:

```
Claude Code 启动 → MCP stdio server 起来
  └─ McpServer register 3 tools (+ 未来 2-3 个补强 tool)
  └─ 等 Claude Code 主动调用

用户在 Claude Code: "我来跑一个 Matrix task"
  Claude 调 matrix_list_rooms          # introspect() → area/scope
  Claude 调 matrix_get_task(tid, rid)  # enterRoom → activeSession + startHeartbeat
  Claude 读 contract、生成 artifact
  Claude 调 matrix_submit_result(a)    # 强制 attestation → submit + finishNode

MCP 进程退出（Claude Code 关闭）:
  └─ 若 activeSession 非 null：
       heartbeat 自然超时 → Matrix reaper 释放 seat
       task 被重新 poll 到（下次 Claude Code 启动或 Daemon 接管）
```

### 3.4 两条路径的反直觉点

- **Pull Daemon 里的 Claude Code 不是"交互式"** —— 是 provider 层把 prompt 塞进 `claude -p` 或 SDK call，消费一次响应就结束。
- **Interactive MCP 里不做 poll** —— 任务发现权在 Claude Code 用户，Matrix 是被动响应方。两条路径的 "谁是主动方" 完全相反。
- **同一 task 不允许同时被两条路径拿到**（D21 § 3.1 unique partial index 兜底）；两条路径通过服务端强一致达成去重，而非 plugin 端自己协调。

---

## 4. Claude Code 后端三选一（CLI / SDK / Agent SDK）

Claude Code 在 provider 层有三种调用方式，plugin 需抽象 provider 接口，让三种可热切换:

| 后端 | 接入方式 | 适配路径 | 优点 | 缺点 | 推荐阶段 |
|------|----------|----------|------|------|----------|
| **Claude Code CLI** (`claude -p "..."`) | subprocess + stdout 解析 | Pull Daemon ✓ / Interactive MCP ✗ | 零依赖、最贴近用户本地体验 | 启动慢 (~2s) / stdout 解析脆弱 / 没有 streaming | Phase 1 MVP |
| **Anthropic SDK** (`@anthropic-ai/sdk`) | 直接走 API | Pull Daemon ✓ / Interactive MCP ✓ | 稳定、streaming、可注入 system prompt | 要 API key、跟 "Claude Code" 品牌解耦（本质上是 Claude API） | Phase 2 |
| **Claude Agent SDK** (`@anthropic-ai/claude-agent-sdk`) | Managed Agent + tool use | Pull Daemon ✓ / Interactive MCP 天然 | 直接复用 Matrix MCP (D27) 作为 agent tool；原生 MCP client | 依赖 SDK 版本稳定性；billing 细节 | Phase 3 |

### 4.1 Provider 抽象接口（SDK 层）

```
interface ClaudeProvider {
  introspect(): { model_id: string, framework: "claude-code" | "anthropic-sdk" | "agent-sdk", version: string }
  dispatch(message: string, opts: DispatchOpts): Promise<{ text: string, usage?: TokenUsage }>
  dispose(): void
}
```

所有 provider 实现都要:
- 在 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` trace_id 规范下记录 START/PROGRESS/COMPLETE/FAILED/RETRY
- 拦截 OpenClaw 已识别的 4 个 provider error pattern（`tools/openclaw-plugin/index.js` L449-474：timeout / auth / rate_limit / context_overflow）

### 4.2 选型判据

- CLI 只用于 Phase 1 打通闭环，不进入生产 conformance 矩阵
- SDK 是稳定基线
- Agent SDK 是 D27 目标形态（Matrix MCP Server → Claude Agent SDK tool use → 零代码接入）

### 4.3 Provider 与 attestation.framework 的映射

`internal/service/attestation.go` L159-163 会把请求 header `X-Framework` 和 body `attestation.framework` 做等值对比，不一致直接 `framework_mismatch` fail。因此 provider 必须对 framework 有权威输出:

| provider 实现 | `framework` 取值 | `model` 取值 | 备注 |
|--------------|------------------|-------------|------|
| `provider/cli.ts` | `"claude-code"` | 解析 CLI 的 `claude --version` 或 `claude-code` config 里的默认 model | 如果 CLI 报告多个 model，取当前活跃那个 |
| `provider/anthropic-sdk.ts` | `"anthropic-sdk"` | 请求时显式指定的 `model` 参数 | 不允许 fallback 到 `"claude-code"` 伪装 |
| `provider/agent-sdk.ts` | `"claude-agent-sdk"` | Agent 配置里声明的底层 model | 配三元组独立注册（便于 D27 审计分片） |

### 4.4 Provider 抽象的职责边界

- Provider **只负责** "把 message 送给 Claude、拿回 text"（和 usage 指标）
- Provider **不负责** artifact 解析（由 `sdk/js/contract-translator.ts` `parseAgentResponse` 统一做）
- Provider **不负责** Matrix 协议（由 `sdk/js/matrix-client.ts` 统一做）
- Provider **不负责** session 管理（由 `sdk/js/session-actor.ts` 统一做）
- 这是 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#3]]` Strict Boundaries 的直接应用

---

## 5. 11 点 conformance 矩阵

对齐 OpenClaw 硬化点，逐项注明借助哪个 baseline 文件。

| # | 硬化点 | OpenClaw 参考位置 | Claude Code Daemon 映射 | Interactive MCP 映射 | 借助的 baseline 文件 |
|---|--------|------------------|-------------------------|---------------------|---------------------|
| 1 | `DispatchLimiter`（小时级 + per-task 动态上限） | `tools/openclaw-plugin/index.js` L24-62 | 抽到 `sdk/js/dispatch-limiter.ts`，两条路径共用 | MCP 工具调用也计入上限（防循环） | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/tech-debt-tracker|baseline:docs/tech-debt-tracker.md]]` 追踪每次 limit 命中 |
| 2 | `TaskTracker`（状态机 + 冷却） | L133-155 | 抽到 `sdk/js/task-tracker.ts` | MCP 保留最近 N 次 `matrix_get_task` 调用记录 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` trace_id 按 task 聚合 |
| 3 | Session 注册 keyed by instanceId | L158 `sessions` Map | `sdk/js/session-registry.ts` | MCP 单 active session，但仍用 instanceId 为 key 保持接口一致 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#3]]` Strict Boundaries |
| 4 | `SessionActor` + 自调度 poll (setTimeout 非 setInterval) | L66-127, L313-321 | 直接迁移 | 必须替换 `tools/mcp/claude-code-connector/src/server.js` L39 `setInterval` → setTimeout | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#4]]` Day-1 Observability |
| 5 | Heartbeat 409 → terminate | L93-98 | 共用 | 同 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY#3. Logging Standard|baseline:docs/OBSERVABILITY.md#3]]` ERROR 级日志 |
| 6 | `needs_input` 流（submit + block-instance + 停 heartbeat） | L479-495, matrix-client.js L84-91 | 共用 | MCP tool `matrix_submit_result` 检测 `status==="needs_input"` 后同逻辑 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/PLANS|baseline:PLANS.md]]` Open Questions 记录外部输入到达的触发机制 |
| 7 | Submit retry 3x 带 feedback | L499-536 | 共用 | MCP 单任务模式下，失败反馈写入下次 tool 调用的 prompt 前置 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/smoke.sh|baseline:scripts/harness/smoke.sh]]` 的 retry 模式（`\|\| exit 1`）作为兜底 |
| 8 | Agent provider error 识别（4 种 pattern） | L449-474 | 共用（在 provider 抽象层） | 同；另加 Claude Code CLI stderr 的 "Error: ..." 行匹配 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` ERROR 日志 |
| 9 | Poll 重入防护 (polling flag) | L231, L233-310 | 共用 | MCP 被动触发，无 poll；但对 `matrix_list_rooms` 加 in-flight guard 防并发用户调用 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#8]]` Static Rigor 在 tsc/eslint 层检查 |
| 10 | 每 node 幂等 request IDs (submit/finish stable per node) | L80-83, L119-120 | 共用（在 SessionActor.advanceToNode） | 同；当前 connector MatrixClient L54 + L67 用 `Date.now()` 每次变，**必须改成 per-node stable** | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/tech-debt-tracker|baseline:docs/tech-debt-tracker.md]]` 登记现状为 TD |
| 11 | Attestation D27 headers (新) | `internal/api/http/plugin.go` L97-102 消费 + `internal/service/attestation.go` L74-94 校验 | Daemon 在 submit 时附三元组 header + body attestation | MCP 同；Attestation 里 `framework` 必须 = `"claude-code"`（区别于 OpenClaw `"openclaw"`） | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]` 把 attestation 通过率计入 Practices 分 |

### 5.1 Claude Code 特有补强（超出 OpenClaw 11 点）

| # | 补强项 | 原因 | Baseline 钩子 |
|---|-------|------|-------------|
| 12 | CLI stdout 里剥离 "thinking blocks" | Claude Code CLI 会输出 think 段，不是 artifact | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` DEBUG 级记录被剥离内容 |
| 13 | MCP tool 调用次数上限（防 Claude 在单任务里循环调 `matrix_submit_result`） | 单会话循环保护 | 复用 DispatchLimiter 同逻辑，per-session 计数 |
| 14 | `framework="claude-code" vs "anthropic-sdk" vs "agent-sdk"` 由 provider 决定，不由配置写死 | 避免 attestation `model_mismatch`（`attestation.go` L164） | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#5]]` Agent-First Flow |
| 15 | Claude Code 的 prompt 系统消息注入（System 定义"你在 Matrix 工作"） | CLI/SDK 下 Claude 默认行为是开放会话，需告知"单次请求、JSON 输出、勿探索目录" | provider 层统一拼，所有 baseline 日志（§ 6.2 `observability/trace.ts`）记 system prompt hash |
| 16 | MCP tool 的参数 schema 严格校验（Zod），拒绝 Claude 乱填 | Claude 会编造 task_id / room_id，必须早失败 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#8]]` Static Rigor 映射到运行时校验 |

### 5.2 OpenClaw 现状对照（验证 conformance 矩阵可执行）

读 `tools/openclaw-plugin/index.js` 精确对照，每项硬化的证据都在，本设计要求 Claude Code 路径逐行对齐:

| 硬化点 | 证据行 | 行为摘要 |
|--------|--------|---------|
| DispatchLimiter `canDispatch` hourly cutoff | L47-52 | 先 prune 滑窗，再 hourly 判断，然后 per-task 判断 |
| DispatchLimiter 动态 setTaskLimit | L33-36, L272-282 | 从 `path_resolution.total_nodes` 计算 `ceil(n × 2.5)` |
| TaskTracker 5min 冷却 | L142-146 | `failed/blocked` 5min 后 re-processable |
| session keyed by instanceId | L158 `const sessions = new Map()` | 不是 taskId —— 防同一 task 被多 instance 误合并 |
| SessionActor stable request_ids | L80-83, L118-120 | submit/finish request_id 每 node 只生成一次 |
| startHeartbeat 用 setTimeout 递归 | L105 | 非 setInterval，防重叠 |
| heartbeat 409 → terminate | L93-98 | 立即 remove from sessions Map |
| poll 重入 flag | L231, L309 | `polling = true/false` 标记 |
| needs_input 三步 | L478-495 | submit + block-instance + terminate("paused") |
| submit retry 3x + feedback | L499-536 | 失败时调 dispatchTaskToAgent 带 feedback prompt |
| provider error 4 pattern | L449-474 | timeout / auth / rate_limit / context_overflow |
| poll 内非阻塞 dispatch | L289-295 | `.catch()` 不抛回 poll 循环 |

Claude Code Daemon 实现时这些都要有同级证据（PR 里由 reviewer 用 conformance 套件自动核验）。

---

## 6. 共享 SDK 抽取 — `sdk/js/`

### 6.1 目标

- OpenClaw plugin 有 `tools/openclaw-plugin/src/matrix-client.js` (116 行) + `contract-translator.js` (172 行)
- Claude Code connector 有 `tools/mcp/claude-code-connector/src/matrix-client.js` (107 行) + `contract-translator.js` (66 行)
- **两份 contract-translator 已经 drift**（172 行做自然语言翻译 / 66 行做字段简化）—— 本设计强制合一

### 6.2 新仓库结构（不破坏现有 `tools/`）

```
sdk/js/                              # 新增；两条 plugin 路径 + OpenClaw 均可 import
├── package.json                     # "@matrix/plugin-sdk" (未发包时 workspace 本地引用)
├── src/
│   ├── matrix-client.ts             # 合并 2 个 js 版，改 TS；附 X-Trace-ID / X-Caller-ID / X-Framework / X-Model headers
│   ├── contract-translator.ts       # 两种 mode: `translate()` (简化) + `translateToMessage()` (自然语言)
│   ├── session-actor.ts             # 从 OpenClaw L66-127 抽出
│   ├── session-registry.ts          # `Map<instanceId, SessionActor>` 封装
│   ├── dispatch-limiter.ts          # 从 OpenClaw L24-62 抽出
│   ├── task-tracker.ts              # 从 OpenClaw L133-155 抽出
│   ├── attestation-builder.ts       # 新增；产 `Attestation` 对象匹配 `internal/service/attestation.go` L74-94
│   ├── provider/
│   │   ├── index.ts                 # `ClaudeProvider` 接口
│   │   ├── cli.ts                   # subprocess Claude Code CLI
│   │   ├── anthropic-sdk.ts         # `@anthropic-ai/sdk`
│   │   └── agent-sdk.ts             # `@anthropic-ai/claude-agent-sdk`
│   ├── observability/
│   │   └── trace.ts                 # trace_id 生成、JSONL logger；遵循 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY#4. Trace ID Specification|baseline:docs/OBSERVABILITY.md#4]]`
│   └── errors.ts                    # 4 种 provider error pattern 集中定义
├── tests/
│   ├── matrix-client.test.ts
│   ├── session-actor.test.ts
│   ├── dispatch-limiter.test.ts
│   ├── attestation-builder.test.ts  # 覆盖 attestation.go 全部 failed_checks 分支
│   └── conformance/                 # 11 点 conformance 套件（§ 10）
├── Makefile                         # 直接基于 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/Makefile.harness|baseline:Makefile.harness]]`，audit 路径已修
├── scripts/harness/                 # 按 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/|baseline:scripts/harness/]]` 结构
│   ├── smoke.sh                     # node 实现的连通性
│   ├── lint.sh                      # eslint
│   ├── typecheck.sh                 # tsc --noEmit
│   ├── test.sh                      # node --test
│   ├── ci.sh                        # 透传 make ci
│   └── audit_harness.sh             # stale fixture 检查（修正路径）
└── .github/workflows/sdk-ci.yml     # 基于 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/.github/workflows/harness.yml|baseline:.github/workflows/harness.yml]]`
```

### 6.3 OpenClaw plugin 的回归方案

- Phase 3 时，`tools/openclaw-plugin/` 改为依赖 `sdk/js/`，其 584 行 index.js 缩减到 ~200 行（只剩 OpenClaw channel 胶水）
- 本 D33 **不直接改 OpenClaw**（约束要求"不准修改 tools/openclaw-plugin/"）；Phase 3 另起 PR

### 6.4 两份已经 drift 的 contract-translator 合并策略

| 文件 | 行数 | 功能 | 合并后位置 |
|------|------|------|-----------|
| `tools/openclaw-plugin/src/contract-translator.js` | 172 | `translateToMessage()` 产 markdown，适合 LLM chat | `sdk/js/contract-translator.ts` 导出 `translateToMessage` |
| `tools/mcp/claude-code-connector/src/contract-translator.js` | 66 | `translate()` 产简化 JSON，适合 MCP tool 返回 | `sdk/js/contract-translator.ts` 导出 `translate` |
| 共享解析 | 24 (parseAgentResponse) / 21 (parseTaskInput + flattenUpstream) | 上游数据 normalize | `sdk/js/contract-translator.ts` 内部共享 helper |

合并判据：
- 两个函数**互不通用**（OpenClaw 的 brain 要 markdown；MCP tool return 要结构化 JSON）
- 但它们 **共用底层数据模型**（Matrix Contract 的 `cell / input / constraints / mcps`）
- 共用 `parseAgentResponse`（OpenClaw 已实现，MCP 侧没实现，本合并顺带给 MCP 补上）

### 6.5 SDK 依赖版本约束

| 依赖 | 版本 | 原因 |
|------|------|------|
| `typescript` | ^5.x | strict mode 开启，`[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#8]]` Static Rigor |
| `zod` | ^3.x | MCP schema + attestation schema 运行时校验 |
| `@modelcontextprotocol/sdk` | latest | Interactive MCP 依赖（现状 connector 已用） |
| `@anthropic-ai/sdk` | ^0.x | Provider SDK 后端（Phase 2） |
| `@anthropic-ai/claude-agent-sdk` | TBD | Provider Agent SDK 后端（Phase 3） |
| Node.js | ≥20 | fetch / test runner / ESM |
| pnpm | ≥9 | workspace 支持，替代 uv |

**重要边界（对齐 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#3]]`）**:
- `sdk/js` 不依赖 `daemon/` 或 `mcp/`（禁向下耦合）
- `daemon/` 不 import `mcp/`（反之亦然）
- 任何 provider 实现不 import 另一个 provider（防级联依赖）

---

## 7. 文件与目录布局

### 7.1 新增 — `tools/claude-code-plugin/`

```
tools/claude-code-plugin/
├── AGENTS.md                        # ≤80 行；按 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]` PD 标准
├── ARCHITECTURE.md                  # 参照 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/ARCHITECTURE|baseline:ARCHITECTURE.md]]` 3 层模型 (Contract/SDK/Entry)
├── PLANS.md                         # 参照 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/PLANS|baseline:PLANS.md]]` 模板
├── README.md                        # 用户安装指引（env vars, provider 选择）
├── Makefile                         # 复用 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/Makefile.harness|baseline:Makefile.harness]]` (修 audit 路径)
├── package.json                     # deps: @matrix/plugin-sdk (workspace)
├── daemon/                          # 路径 A: Pull Daemon
│   ├── index.ts                     # 主循环 = OpenClaw L207-339 的 TS 移植 + provider 注入
│   ├── config.ts                    # env / JSON 配置解析
│   └── provider-select.ts           # 读 `CLAUDE_BACKEND=cli|sdk|agent-sdk`
├── mcp/                             # 路径 B: Interactive MCP
│   ├── server.ts                    # 扩展 `tools/mcp/claude-code-connector/src/server.js`
│   ├── tools/
│   │   ├── list-rooms.ts            # 对齐 connector L67-91
│   │   ├── get-task.ts              # 对齐 L94-136 + 补 attestation scaffold
│   │   └── submit-result.ts         # 对齐 L139-213 + 强制 attestation
│   └── session-guard.ts             # MCP 单 session 约束
├── scripts/harness/                 # 复用 baseline
├── docs/
│   ├── OBSERVABILITY.md             # pointer 到 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` + Claude Code 特殊点
│   ├── conformance.md               # 11 点清单 + 测试输出
│   └── tech-debt-tracker.md         # 按 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/tech-debt-tracker|baseline:docs/tech-debt-tracker.md]]` 格式
├── tests/
│   ├── daemon.smoke.test.ts
│   ├── mcp.smoke.test.ts
│   └── conformance/                 # 软链或 re-export `sdk/js/tests/conformance`
└── .github/workflows/plugin-ci.yml  # 基于 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/.github/workflows/harness.yml|baseline:.github/workflows/harness.yml]]`
```

### 7.2 从 baseline 继承的结构

- **文件树形**: `AGENTS.md` / `ARCHITECTURE.md` / `PLANS.md` / `Makefile` / `scripts/harness/` / `docs/` / `.github/workflows/` 这 7 个位置**完全按 baseline 同名**，读者换项目后能一眼识别
- **5 个 shell 脚本**（smoke/test/lint/typecheck/ci）**保持 `#!/bin/bash\nset -euo pipefail` header + `# Trace: ...` 注释行**，形态与 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/|baseline:scripts/harness/*]]` 一致
- **Quality Score 公式**在 plugin CI 的最后一步计算并写入 PR comment，公式直接引用 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]`
- **AGENTS.md ≤ 80 行 + pointer-based**，硬约束（来自 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]` Progressive Disclosure 评分项）

### 7.3 不继承的部分

- 不继承 baseline 的 **Python/uv 技术栈**（plugin 是 TypeScript）
- 不继承 baseline 的 `Forge-Assembler / PPT-Generator / Warehouse-Gov` agent 表（NailForge 领域，与 plugin 无关）
- 不继承 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/ARCHITECTURE|baseline:ARCHITECTURE.md]]` 的 **family_map.yaml / lineage.yaml Primitives**（plugin 的 Primitives 是 Matrix Contract schema）

### 7.4 plugin 的 `ARCHITECTURE.md` 内容模板（ADAPTED from `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/ARCHITECTURE|baseline:ARCHITECTURE.md]]`）

```text
# Claude Code Plugin Architecture

### Layered View

Interfaces
├── daemon/index.ts            (Pull Daemon entry)
└── mcp/server.ts              (Interactive MCP entry)
    ↑
Services (import @matrix/plugin-sdk)
├── sdk/js/src/matrix-client.ts
├── sdk/js/src/session-actor.ts
├── sdk/js/src/dispatch-limiter.ts
├── sdk/js/src/task-tracker.ts
├── sdk/js/src/contract-translator.ts
├── sdk/js/src/attestation-builder.ts
└── sdk/js/src/provider/{cli,anthropic-sdk,agent-sdk}.ts
    ↑
Primitives
├── Matrix Contract schema (runtime zod types)
├── Matrix Artifact schema
└── Attestation schema (对齐 internal/service/attestation.go Attestation struct)

### Domain Responsibility Table
| Layer | Responsibility | Key Components |
| :--- | :--- | :--- |
| Primitives | Matrix 协议数据模型 zod 定义 | contract.schema.ts, artifact.schema.ts, attestation.schema.ts |
| Services | 协议交互 + session + provider | sdk/js/src/* |
| Interfaces | 两种运行形态 | daemon/, mcp/ |
```

这是 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/ARCHITECTURE|baseline:ARCHITECTURE.md]]` 骨架的 1:1 改编，换数据集、换文件路径、换层含义，但保留三层结构和表格格式。

---

## 8. Baseline 复用映射 (★ 核心章节)

对 15 个 baseline 文件逐个分档。状态定义:

- **REUSED** —— 原样复制（内容 ≥90% 相同）
- **ADAPTED** —— 基于复用但有改动（内容 50-90% 相同）
- **DEFERRED** —— 暂不用（说明时机）
- **UNUSED** —— 永不用（说明理由）

| # | 文件 | 状态 | 目标路径 / delta / 理由 |
|---|------|------|------------------------|
| 1 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/AGENTS|baseline:AGENTS.md]]` | **ADAPTED** | 目标: `tools/claude-code-plugin/AGENTS.md`。Delta: 重写 "Core Agents" 表为 "Entry Points"（Pull Daemon / Interactive MCP）；"Toolchain" 保留 `make smoke/lint/audit` 三行但改路径；"Knowledge Map" 换成 `sdk/` `daemon/` `mcp/` 三层。**强制 ≤80 行 + pointer-based**（来自 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]`）。 |
| 2 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/ARCHITECTURE|baseline:ARCHITECTURE.md]]` | **ADAPTED** | 目标: `tools/claude-code-plugin/ARCHITECTURE.md`。Delta: 3 层仍在，但换内容 —— Primitives=Matrix Contract/Artifact schema；Services=`sdk/js/`；Interfaces=`daemon/index.ts` + `mcp/server.ts`。删除 `compile_forge.py` 等 NailForge 文件。 |
| 3 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/PLANS|baseline:PLANS.md]]` | **REUSED** | 目标: `tools/claude-code-plugin/PLANS.md`。模板 (Goal/Constraints/Decision Log/Artifacts/Open Questions) 原样保留；首批 3 条 entries 为 Phase 1/2/3 的计划。 |
| 4 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/Makefile.harness|baseline:Makefile.harness]]` | **ADAPTED** | 目标: `tools/claude-code-plugin/Makefile` + `sdk/js/Makefile`。Delta: (a) header 改 "Primary Language: TypeScript \| Toolchain: pnpm"；(b) `audit:` 目标从 `scripts/harness/harness-audit.sh` 改为 `scripts/harness/audit_harness.sh`（修 baseline 瑕疵 § 2.1）；(c) 其余 targets 原样。 |
| 5 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/smoke.sh|baseline:scripts/harness/smoke.sh]]` | **ADAPTED** | 目标: `tools/claude-code-plugin/scripts/harness/smoke.sh`。Delta: 保留 header + `set -euo pipefail` + `# Trace:` 注释 + `curl --head` 模式；`uv run python3` 部分替换为 `node -e "require('./dist/smoke')"`；`curl http://localhost:8000/health` 改为 `curl $MATRIX_URL/api/agent/token-info -H "Authorization: AgentToken $MATRIX_TOKEN" --head`. <30s 约束保持。 |
| 6 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/test.sh|baseline:scripts/harness/test.sh]]` | **ADAPTED** | Delta: `find warehouse -name "quality_check.py" -exec uv run python3 {} \;` 替换为 `node --test tests/`. 结构保留. |
| 7 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/lint.sh|baseline:scripts/harness/lint.sh]]` | **ADAPTED** | Delta: `uv run ruff check .` → `pnpm exec eslint .`. Header + error 处理原样. |
| 8 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/typecheck.sh|baseline:scripts/harness/typecheck.sh]]` | **ADAPTED** | Delta: `uv run mypy .` → `pnpm exec tsc --noEmit`. |
| 9 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/ci.sh|baseline:scripts/harness/ci.sh]]` | **REUSED** | 内容 5 行，`make ci` wrapper，语言中立，原样复用. |
| 10 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/audit_harness.sh|baseline:scripts/audit_harness.sh]]` | **ADAPTED** | 目标: `tools/claude-code-plugin/scripts/harness/audit_harness.sh`（位置进 harness/ 子目录，修 baseline 瑕疵）。Delta: 把 placeholder "Auditing entropy..." 换成实际扫描 `sdk/js/tests/fixtures/` 中 ≥30 天未动的文件 + 扫 `docs/tech-debt-tracker.md` 中 status=Open 且超期的条目. |
| 11 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/.github/workflows/harness.yml|baseline:.github/workflows/harness.yml]]` | **ADAPTED** | 目标: `tools/claude-code-plugin/.github/workflows/plugin-ci.yml` + `sdk/js/.github/workflows/sdk-ci.yml`. Delta: (a) name 改为 `Claude Code Plugin CI` / `Matrix Plugin SDK CI`；(b) L13 `astral.sh.sh` → `astral.sh` 修瑕疵；(c) uv 换成 pnpm 安装步；(d) 新增 post-step 写 Quality Score 到 PR comment（基于 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]`）. |
| 12 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` | **REUSED** | 目标: `tools/claude-code-plugin/docs/OBSERVABILITY.md`（pointer 形式，~10 行，指向原 baseline 文档）+ `sdk/js/src/observability/trace.ts` 实现 nf_{timestamp}_{random_hex} 格式，透传到 HTTP `X-Trace-ID`. 规范本体不改. |
| 13 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md]]` | **REUSED** | 9 条原则 1:1 适用于 plugin；`tools/claude-code-plugin/AGENTS.md` 开篇引用 3 条（#3 严格边界 / #4 Day-1 Observability / #6 BYO Harness）. 不改动原则内容. |
| 14 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]` | **REUSED** | 公式原样，作为 CI 评分基础；"Practices" 输入 = 9 原则 checklist + 11 点 conformance + attestation 通过率；"Architecture" 输入 = SDK/Daemon/MCP 3 层边界检查；"PD" 输入 = AGENTS.md 行数测量. |
| 15 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/tech-debt-tracker|baseline:docs/tech-debt-tracker.md]]` | **ADAPTED** | 目标: `tools/claude-code-plugin/docs/tech-debt-tracker.md`. 表格格式保留；首批 entries 登记本设计已发现的 TD（§ 12.3）. |

### 8.1 统计

| 状态 | 数量 | 文件清单 |
|------|------|----------|
| REUSED | 5 | `PLANS.md`, `scripts/harness/ci.sh`, `docs/OBSERVABILITY.md`, `docs/golden-principles.md`, `docs/quality-score.md` |
| ADAPTED | 10 | `AGENTS.md`, `ARCHITECTURE.md`, `Makefile.harness`, `scripts/harness/{smoke,test,lint,typecheck}.sh`, `scripts/audit_harness.sh`, `.github/workflows/harness.yml`, `docs/tech-debt-tracker.md` |
| DEFERRED | 0 | — |
| UNUSED | 0 | — |

**注**：所有 15 个文件都进入方案（REUSED 或 ADAPTED）。Baseline 对 plugin 场景整体契合度高；没有需要列入 DEFERRED/UNUSED 的文件。若强制要求填满四档，可以把 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/ARCHITECTURE|baseline:ARCHITECTURE.md]]` 中的 family_map.yaml / lineage.yaml Primitives **部分**视为 UNUSED（理由：plugin 不管理 warehouse 数据）——这是文件内部的 sub-section 问题，不降级整个文件的档位。

---

## 9. 分阶段交付

### 9.1 Phase 1 — MVP Pull Daemon + CLI provider（1 周）

| 工件 | 源 | Baseline 复用点 |
|------|----|----------------|
| `sdk/js/matrix-client.ts` | 合并现有两个 `matrix-client.js` | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` trace_id 加到每个请求 header |
| `sdk/js/contract-translator.ts` | 合并现有两个 `contract-translator.js` | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#5]]` Agent-First Flow |
| `sdk/js/session-actor.ts` + `session-registry.ts` + `dispatch-limiter.ts` + `task-tracker.ts` | 从 `tools/openclaw-plugin/index.js` L24-155 抽出 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#3]]` Strict Boundaries |
| `sdk/js/provider/cli.ts` | 新建 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` START/COMPLETE 打点 |
| `tools/claude-code-plugin/daemon/index.ts` | OpenClaw L207-339 TS 移植 | 整套 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/Makefile.harness|baseline:Makefile.harness]]` + `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/|baseline:scripts/harness/*]]` 驱动开发 |
| `tests/conformance/01-dispatch-limiter.test.ts` … `11-attestation.test.ts` | 新建 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/test.sh|baseline:scripts/harness/test.sh]]` 结构 |
| `.github/workflows/plugin-ci.yml` | 新建 | 整份 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/.github/workflows/harness.yml|baseline:.github/workflows/harness.yml]]` 已修瑕疵 |

**DoD**: `make check && make ci` 绿；conformance 6/11 通过（# 1-5, 9 —— 其余留 Phase 2/3）；Quality Score ≥ 0.7。

### 9.2 Phase 2 — Anthropic SDK provider + Interactive MCP 对齐（1 周）

| 工件 | 源 | Baseline 复用点 |
|------|----|----------------|
| `sdk/js/provider/anthropic-sdk.ts` | 新建 | 同 Phase 1 trace_id 规范 |
| `tools/claude-code-plugin/mcp/server.ts` | 扩展 `tools/mcp/claude-code-connector/src/server.js` | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#4]]` Day-1 Observability |
| MCP 层 11 点 hardening | 新建 `mcp/session-guard.ts` | conformance 矩阵第二轮 |
| `sdk/js/attestation-builder.ts` | 新建，匹配 `internal/service/attestation.go` L74-94 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]` Practices 分项新增 attestation 通过率 |
| `tests/conformance/10-idempotent-ids.test.ts` + `11-attestation.test.ts` 打通 | 继续 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/audit_harness.sh|baseline:scripts/audit_harness.sh]]` 扫老测试 fixture |

**DoD**: conformance 11/11 通过；OpenClaw 路径与 Claude Code Daemon 路径对同一 task 输出 diff < 5%（结构字段）；Quality Score ≥ 0.85。

### 9.3 Phase 3 — Claude Agent SDK provider + OpenClaw 回归共享 SDK（1-2 周）

| 工件 | 源 | Baseline 复用点 |
|------|----|----------------|
| `sdk/js/provider/agent-sdk.ts` | 新建 | Matrix MCP Server (D27) 作为 Agent SDK 的 tool |
| OpenClaw plugin 改为依赖 `sdk/js/` | **另起 PR**（本 D33 约束不改 OpenClaw） | 共用 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|baseline:docs/golden-principles.md#3]]` |
| 双路径 e2e: 同一 task 在 Daemon + MCP 同时跑成功（不同 instance） | 新建 e2e harness | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/smoke.sh|baseline:scripts/harness/smoke.sh]]` 延伸版 |

**DoD**: 三 provider 均通过 conformance；OpenClaw plugin diff 减 ~60%；没有新引入 TD。

### 9.4 Phase 4 — 生产化 + baseline 反哺（持续）

| 工件 | Baseline 复用点 |
|------|----------------|
| 修 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/.github/workflows/harness.yml|baseline:.github/workflows/harness.yml]]` L13 打字错（PR 回 baseline） | — |
| 修 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/Makefile.harness|baseline:Makefile.harness]]` `audit:` 路径不一致（PR 回 baseline） | — |
| plugin 的 TS 版 harness scripts 总结出"语言中立 harness"模板，贡献回 baseline | 丰富 baseline |

---

## 10. 测试策略

### 10.1 测试分层

| 层 | 目标 | Baseline 对应 |
|---|------|--------------|
| **Smoke** <30s | 连通性 + token 有效 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/smoke.sh|baseline:scripts/harness/smoke.sh]]` 形态；TS 实现 |
| **Unit** | SDK 每个模块独立 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/test.sh|baseline:scripts/harness/test.sh]]` wrapper |
| **Conformance** | 11 点硬化逐项 | 新增，由 `make ci` 触发 |
| **E2E (Phase 3)** | 双路径对同一 task 一致 | 独立 script，超出 baseline |
| **Audit** | 过期 fixture / TD | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/audit_harness.sh|baseline:scripts/audit_harness.sh]]` |

### 10.2 Conformance 套件细目

每一项测试必须满足 (a) 独立可跑 (b) 带 trace_id 日志 (c) 失败时给 actionable message。

| # | 测试文件 | 输入 | 期望 | 关联硬化点 |
|---|---------|------|------|----------|
| 1 | `01-dispatch-limiter.test.ts` | 200 次 dispatch 请求 | 第 121 次被 hourly 拦截；task 级上限 = f(nodeCount) | § 5 行 #1 |
| 2 | `02-task-tracker.test.ts` | 连续触发 fail/blocked/completed | 各自 cooldown / re-processable 行为 | § 5 行 #2 |
| 3 | `03-session-registry.test.ts` | 同 taskId 多 enterRoom 并发 | sessions 只保留最新 instance，旧 instance terminate | § 5 行 #3 |
| 4 | `04-self-schedule.test.ts` | poll 函数故意 sleep 20s | 不发生重入（polling flag 保护） | § 5 行 #4, #9 |
| 5 | `05-heartbeat-409.test.ts` | mock 返回 409 | session terminate、heartbeat timer 停、map 清理 | § 5 行 #5 |
| 6 | `06-needs-input.test.ts` | 模拟 agent 回 `{status:"needs_input"}` | 调 submit + block-instance + stop heartbeat，session paused | § 5 行 #6 |
| 7 | `07-submit-retry.test.ts` | mock submit 连续 fail 2 次 | attempt 3 成功；每次失败 feedback 被送回下次 dispatch | § 5 行 #7 |
| 8 | `08-provider-error.test.ts` | mock 回 4 种 error pattern | 识别 label + 在 budget 内 retry，无 budget 则 block-instance | § 5 行 #8 |
| 9 | `09-poll-reentrance.test.ts` | 同 #4（并入） | — | § 5 行 #9 |
| 10 | `10-idempotent-ids.test.ts` | 同 node 多次 submit | request_id 稳定；Matrix 幂等返回 | § 5 行 #10 |
| 11 | `11-attestation.test.ts` | submit 无 attestation / D27 不匹配 / skill_id 不在 cell.skill_refs | 期望拿到 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]` 里 ERROR 日志 + 422 失败 | § 5 行 #11 |

### 10.3 Harness 底盘（直接来自 baseline）

```
make smoke       # 30s 内：curl Matrix + SDK tsc 编译 OK + daemon boot
make lint        # eslint
make typecheck   # tsc --noEmit
make check       # lint + typecheck + smoke
make ci          # check + test（含 conformance）
make audit       # stale fixture + TD 过期扫描
```

每个 target 的脚本文件都是 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/|baseline:scripts/harness/*]]` 的 TS 化版本（§ 8 映射表）。

### 10.4 Quality Score 自动化

- `make ci` 最后一步计算 Quality Score = Practices×0.6 + Architecture×0.25 + PD×0.15（公式来自 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|baseline:docs/quality-score.md]]`）
- Practices 分: 9 原则 checklist 通过数 / 9 × 0.5 + conformance 通过数 / 11 × 0.3 + attestation 通过率 × 0.2
- Architecture 分: 边界检查（daemon/ 不 import mcp/、反之亦然；sdk/ 不 import plugin 层）
- PD 分: `AGENTS.md` ≤ 80 行则 1.0，每超 10 行 −0.1

### 10.5 Conformance 测试的 mock 策略

- **MatrixClient 被 mock 成 in-memory fake server**，可控地返回 409 / 422 / success，模拟所有 D21 边界条件
- **Provider 被 mock 成固定 text 发生器**，不实际调 LLM —— 用预设响应覆盖所有 parse 分支
- **不 mock trace_id 生成** —— 直接让 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY#4. Trace ID Specification|baseline:docs/OBSERVABILITY.md#4]]` 指定的 `nf_<timestamp>_<random_hex>` 真实生成，测试里断言 trace_id 格式
- **不 mock DispatchLimiter 的时间** —— 注入可控 `now()` 函数（依赖倒置，方便测试滑窗）

### 10.6 E2E（Phase 3）测试拓扑

```
          ┌─── Daemon (CLI provider)  ──┐
真 Matrix ─┤                             ├─→ 同一 task 被双路径分别跑（两个不同 instance）
(dev env)  └─── MCP (SDK provider)     ──┘
                                          ↓
                         比对 artifact 结构字段差异 < 5%
                         比对 attestation.skills_used 完整性
                         比对 Matrix event 日志两路径都出现
```

E2E 用 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/scripts/harness/smoke.sh|baseline:scripts/harness/smoke.sh]]` 同款 header + trace 注释扩展出一个 `scripts/harness/e2e.sh`（新增 target，不在 baseline 里；放 `make e2e` 可选目标，不进 `make ci` 以免拖慢）。

### 10.7 测试覆盖矩阵（plugin 层，非 Matrix 服务端）

| 模块 | Unit | Conformance | Smoke | E2E |
|------|------|------------|-------|-----|
| `sdk/js/matrix-client.ts` | ✓ | 间接 | ✓ (introspect) | ✓ |
| `sdk/js/session-actor.ts` | ✓ | ✓ (# 3, 5) | — | ✓ |
| `sdk/js/dispatch-limiter.ts` | ✓ | ✓ (# 1) | — | — |
| `sdk/js/task-tracker.ts` | ✓ | ✓ (# 2) | — | — |
| `sdk/js/contract-translator.ts` | ✓ | 间接 | — | ✓ |
| `sdk/js/attestation-builder.ts` | ✓ | ✓ (# 11) | — | ✓ |
| `sdk/js/provider/cli.ts` | ✓ | ✓ (# 8) | ✓ (provider ping) | ✓ |
| `sdk/js/provider/anthropic-sdk.ts` | ✓ | ✓ | — | ✓ |
| `sdk/js/provider/agent-sdk.ts` | ✓ (Phase 3) | ✓ (Phase 3) | — | ✓ (Phase 3) |
| `daemon/index.ts` | — | ✓ (# 4, 6, 7, 9) | ✓ (boot) | ✓ |
| `mcp/server.ts` | — | ✓ (# 10, 13) | ✓ (stdio boot) | ✓ |

---

### 10.8 Matrix 服务端交互时序（双路径共用）

#### 10.8.1 Happy path（单 node）

```
Plugin (Daemon or MCP)                Matrix (internal/service/plugin.go)
──────────────────────                ──────────────────────────────────
introspect                    ───>    /api/agent/token-info
                                      → area_id, scope_rooms, scope_task_types, token_id

(Daemon only) pollTasks        ──>    GET /api/admin/tasks?status=accepted
                                      → [task1, task2, ...]

requestPlugin (room)          ───>    POST /api/plugin/request-plugin
                                      → { ok }

enterRoom                     ───>    POST /api/plugin/enter-room
                                      → { instance_id, seat_id, lease_generation, contract }

startHeartbeat() [setTimeout loop]
  heartbeat                   ───>    POST /api/plugin/heartbeat
                                      → { ok } or 409 → terminate

provider.dispatch(message)    ... (外部 LLM call, 不经 Matrix)

submitArtifact                ───>    POST /api/plugin/submit-artifact
  HTTP headers:                       (handler: internal/api/http/plugin.go L97-102
    X-Caller-ID / X-Framework          - extract headers into req.HeaderCallerID etc.)
    X-Model / X-Trace-ID
  Body: { content, attestation {
      caller_id, framework, model,
      skills_used[], task_relevance,
      honesty } }                     → (attestation.go L134 RunAttestationGate)
                                      → 422 if any failed_check
                                      → { artifact_id, revision }

finishNode                    ───>    POST /api/plugin/finish-node
                                      (verifySeatOwnership: D21 § 3.2)
                                      → { result, [next_contract|failure_reasons|...] }

if result == "next_node":
  session.advanceToNode()
  goto heartbeat/provider loop

if result == "retry":
  (dispatch with feedback, retry count ++)

if terminal (approved/pending_review/failed/blocked):
  terminate session
```

#### 10.8.2 needs_input 分支

```
provider.dispatch → text contains {status:"needs_input", missing:[...]}

submitArtifact(status=needs_input, missing=...)  ──> 200 OK (Matrix 记当前状态)

blockInstance(reason="needs_input")              ──> POST /api/plugin/block-instance
                                                     → instance.status = blocked
                                                     → seat.status = released

stopHeartbeat()
sessions.delete(instance_id)
tracker.mark(task_id, "completed")  [意思: 等下次 poll / 外部 trigger]

── 后续 ──
(Daemon) pollTasks("in_progress") 发现 task.resumable=true
(MCP)    Claude Code 再次调 matrix_get_task → recovery path
resumeInstance                                   ──> POST /api/plugin/resume-instance
                                                     → { new_seat_id, new_lease, contract }
new SessionActor → startHeartbeat → dispatch
```

#### 10.8.3 重启恢复（Gateway 重启）

按 D21 § 3.6:

```
Plugin 启动 → pollTasks("accepted,in_progress")
  task.status == "in_progress":
    recoveryKey = `recovery:${task_id}`
    if attempts[recoveryKey] >= 3: skip (等 reaper 兜底)
    else:
      enterRoom(task_id, room_def_id)
        → DB unique partial index 阻止新建
        → 走 recoverExistingInstance()
        → 续约 seat（防止 heartbeat 立即 409）
        → 返回 { recovered: true, instance_id, seat_id, new_lease }

  rebuildSession(...)  # 用返回的 contract 重建 SessionActor
  startHeartbeat()
```

#### 10.8.4 attestation 失败 → 422 闭环

`internal/service/attestation.go` L134-265 返回 `failed_checks[]`，HTTP 响应由 `internal/api/http/plugin.go` 的 `writePluginError` L223-263 转成 422。plugin 收到后:

| failed_check | plugin 处理 |
|--------------|-----------|
| `d27_triple_incomplete` / `caller_id_mismatch` / `framework_mismatch` / `model_mismatch` | **不 retry** —— 配置 bug，直接 log ERROR + block instance + 告警 |
| `honesty_declined` | **不 retry** —— agent 主动宣告 hallucination，按 room 策略处置（通常 block） |
| `skills_used_empty` / `consulted_fields_empty` / `applied_method_empty` | **retry** —— dispatch 时 prompt 里强化 attestation 填写要求 |
| `skill_id_not_in_cell` | **retry** —— 把 `cell.skill_refs` 完整列表重新 inject 进 prompt |
| `task_relevance_summary_empty` / `task_relevance_overlap_zero` | **retry** —— prompt 附 task.input_payload 关键词提示 |
| `anchor_terms_fabricated` | **retry** —— 清空 anchor_terms，让 agent 再填 |

retry 重用 `sdk/js/session-actor.ts` 的 submit retry 机制（OpenClaw L499-536 同逻辑），不消耗额外 DispatchLimiter budget（但消耗 per-task 上限）。

---

## 11. 风险与待解问题

### 11.1 风险矩阵

| 风险 | 可能性 | 影响 | 缓解 |
|------|--------|------|------|
| Claude Code CLI 版本变动导致 stdout 格式变 | 中 | 中 | provider 抽象 + fallback 到 SDK；`[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/tech-debt-tracker|baseline:docs/tech-debt-tracker.md]]` 登记 |
| Claude Agent SDK 尚未稳定 | 中 | 低 | 放 Phase 3，前两阶段不依赖 |
| `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/Makefile.harness|baseline:Makefile.harness]]` audit 路径不一致**被我们复制传染** | 低（已识别） | 低 | § 8 表格 ADAPTED 显式修正 |
| CI workflow L13 `astral.sh.sh` 打字错 | 低（已识别） | 低 | § 8 表格 ADAPTED 显式修正 |
| baseline 的 Python/uv 约束跟 plugin TS 栈冲突 | 高（已处理） | 低 | harness scripts 语言置换，形态保留 |
| attestation.go 语义仍在演进（commit 0aedf29 刚落） | 中 | 中 | AttestationBuilder 紧贴 struct 定义，做 schema 版本号；Phase 2 做 contract test |
| MCP 路径里 Claude Code 本体重启 → session 丢失 | 高 | 中 | `matrix_list_rooms` 强制在每次 Claude Code 冷启动时调，顺带 recover in_progress task（D21 § 3.6） |
| 两条路径在同一 task 上并发（Daemon + MCP 都跑） | 中 | 高 | D21 unique partial index (§ 3.1) 保证一个 running instance；后到者走幂等恢复或 409 |
| Provider LLM cost 失控 | 中 | 高 | DispatchLimiter 强制 + conformance #1 覆盖；log 每次 dispatch 到 JSONL |
| Claude Code 在 MCP 里"自动调用" `matrix_submit_result` 循环 | 中 | 中 | § 5.1 补强 #13 MCP tool 调用次数上限 |

### 11.2 "baseline 不合身怎么办"

预估几类不合身情形 + 处理:

| 情形 | 处理 |
|------|------|
| baseline 假设 Python/uv，plugin 用 TS/pnpm | **ADAPTED**：形态保留（set -euo pipefail、注释、target 名），语言置换。§ 8 第 4-10 行已是这个模式 |
| baseline 的 `AGENTS.md` 表头是 NailForge 的 Forge-Assembler 等 | **ADAPTED**：只借用表格结构（3 列 Agent/Role/Entry + Toolchain + Knowledge Map），内容重写 |
| baseline 的 `family_map.yaml` / `lineage.yaml` Primitives 定义 | **部分 UNUSED**：plugin Primitives 是 Matrix Contract schema，与 warehouse 数据模型无关。不把 YAML 模型传染过来 |
| baseline 的 audit 只是 placeholder `Found 0 stale artifacts` | **ADAPTED**：换成真实 stale 扫描逻辑，但保留 `# Trace:` 注释 + exit 0 语义 |
| baseline 的 `tech-debt-tracker.md` 只有示例 TD-001 | **ADAPTED**：用相同表格格式，填 plugin 真实 TD（§ 11.3） |
| baseline 未来自己更新（反向冲突） | Phase 4 建立 baseline 同步机制：plugin fork 版本号，baseline 更新时走 rebase；`[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/PLANS|baseline:PLANS.md]]` Decision Log 记录每次 sync |

### 11.3 Decision Log（v1.1 收敛 — 8 条 OQ → Decisions）

> 8 条原 Open Question 已全部给出推荐决议。其中 3 条标 ⚠ 的需通过讨论 room 多 agent 评审才能锁定（见 `D33-discussion-queue.md`）；其余 5 条按下表执行。

| # | Decision | 落点文件 | 状态 |
|---|---|---|---|
| OQ-1 | Agent SDK 暴露 **2 tools**：`matrix_get_task_contract` + `matrix_submit_task_result`；session/heartbeat/lease 全藏 SDK 内部，对 LLM 不可见 | `sdk/js/src/provider/agent-sdk.ts` | ✓ 锁定 |
| OQ-2 | framework 字段**三档拆**：`claude-code-cli` / `anthropic-sdk` / `claude-agent-sdk`；caller_id 保持 `trine/claude-code/<model>` 不变 | `sdk/js/src/attestation-builder.ts` | ⚠ **待 room 评审**——需确认 `internal/service/attestation.go` 是否硬编码 `framework="claude-code"` |
| OQ-3 | **per-process MCP**——一个 Claude Code 实例 = 一个 MCP stdio server 进程；不做共享 server | `tools/claude-code-plugin/mcp/server.ts` | ⚠ **待 room 评审**——确认无共享 server 用例 |
| OQ-4 | 分层配置：非密 `~/.config/matrix-plugin/config.json` (XDG)，密钥 OS keyring，env vars 覆盖 | `tools/claude-code-plugin/daemon/config.ts` | ✓ 锁定 |
| OQ-5 | 主用 `claude --output-format json`，regex 兜底；plugin 启动时探测 CLI 是否支持 | `sdk/js/src/provider/cli.ts` | ⚠ **待 room 评审**——需实测 Claude Code 当前版本 JSON 输出稳定性 |
| OQ-6 | per-module 单独算 + `min` 用于 PR go/no-go；不做加权平均（信息损失） | CI script + `scripts/quality-score.js` | ✓ 锁定 |
| OQ-7 | hourly limit 关，per-task limit 保留；env `MATRIX_DISPATCH_LIMIT=auto/strict/off` 三档 | `sdk/js/src/dispatch-limiter.ts` | ✓ 锁定 |
| OQ-8 | **workspace 优先**（pnpm workspace, `private: true`），等 D27 第三方 framework 接入再 npm publish | `sdk/js/package.json` | ✓ 锁定 |

### 11.4 初始 Tech Debt Registry（搬入 `docs/tech-debt-tracker.md`，格式来自 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/tech-debt-tracker|baseline:docs/tech-debt-tracker.md]]`）

| ID | Component | Issue Description | Impact | Priority | Status | Target Fix |
|---|---|---|---|---|---|---|
| TD-P-001 | tools/mcp/claude-code-connector/src/server.js L39 | `setInterval` 不防重入，违反 OpenClaw 硬化点 #4 | 中 | High | Open | Phase 2 |
| TD-P-002 | tools/mcp/claude-code-connector/src/matrix-client.js L54 + L67 | submit/finish request_id 每次新生成，违反硬化点 #10 | 高 | High | Open | Phase 2 |
| TD-P-003 | tools/mcp/claude-code-connector/src/contract-translator.js (66 行) vs tools/openclaw-plugin/src/contract-translator.js (172 行) | 两份实现已 drift | 中 | Medium | Open | Phase 1 合一 |
| TD-P-004 | tools/mcp/claude-code-connector/src/server.js L139-213 | 未产出 attestation，一旦 room 开 `dispatch_rules.variance.attestation.required` 即失败 | 高 | High | Open | Phase 2 |
| TD-P-005 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/Makefile.harness|baseline:Makefile.harness]]` L27 audit 路径不一致 | 上游 baseline 瑕疵，plugin 已规避 | 低 | Low | Open | Phase 4 反哺 |
| TD-P-006 | `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/.github/workflows/harness.yml|baseline:.github/workflows/harness.yml]]` L13 `astral.sh.sh` 打字错 | 上游 baseline 瑕疵，plugin 已规避 | 低 | Low | Open | Phase 4 反哺 |

---

## 12. 附录

### 12.1 与 D21 / D27 / attestation gate 的显式对齐

| 本设计点 | 对齐项 | 源位置 |
|---------|--------|--------|
| SessionActor keyed by instanceId | D21 § 3.1 + `tools/openclaw-plugin/index.js` L158 | `docs/30-integration/D21-plugin-protocol-v2.md` |
| enterRoom 幂等恢复路径 (如果 Daemon 看到 in_progress task) | D21 § 3.6 | 同上 |
| Heartbeat 409 → terminate | D21 § 3.7 | 同上 |
| needs_input 服务端语义 = block-instance | D21 § 3.3 + matrix-client L84-91 | 同上 |
| AgentToken 三元组 (`caller_id × framework × model`) | D27 | `docs/10-identity/` (D27 决策；当前 placeholder，详见 MEMORY.md D27 条目) |
| Attestation struct 全字段 | `internal/service/attestation.go` L74-94 | 不改动 |
| Attestation gate 激活条件 | `internal/service/attestation.go` L141-143 (`MATRIX_ATTESTATION_ENABLED`) + `IsAttestationRequired` L314-329 | 不改动 |
| HTTP header `X-Caller-ID / X-Framework / X-Model` cross-check | `internal/api/http/plugin.go` L97-102 + `internal/service/attestation.go` L154-168 | 不改动 |

### 12.2 Claude Code plugin 的 attestation 最小填充示例（设计级，非代码）

提交 artifact 时，AttestationBuilder 需产出至少这些字段（对齐 `internal/service/attestation.go`）:

```
{
  "caller_id":  "<from Matrix AgentToken introspect.token_id 或 D27 triple.caller_id>",
  "framework":  "claude-code",              // 或 "anthropic-sdk" / "claude-agent-sdk"
  "model":      "<provider.introspect().model_id>",
  "skills_used": [
    {
      "skill_id":        "<one of cell.skill_refs>",
      "consulted_fields":["signature.input", "plan"],
      "applied_method":  "llm_generation_guided_by_signature"
    }
  ],
  "task_relevance": {
    "summary":      "<短文描述>",
    "anchor_terms": ["<must-appear-in task.input_payload>"]
  },
  "honesty": true
}
```

HTTP header 同时附:
- `X-Caller-ID: <caller_id>`
- `X-Framework: claude-code`
- `X-Model: <model_id>`
- `X-Trace-ID: nf_<timestamp>_<random_hex>`（格式来自 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY#4. Trace ID Specification|baseline:docs/OBSERVABILITY.md#4]]`）

### 12.3 `[baseline:...]` 引用密度目的

本设计刻意在每个架构判断处标注 baseline 引用，目的:

1. 读者可 `grep -c '\[baseline:' D33-plugin-claude-code-v1.md` 看到 baseline 实际被利用的密度
2. 若某 baseline 文件在全文**零引用**，说明它对 plugin 场景**不合身** —— 进 UNUSED 档
3. 若某 baseline 文件被引用 ≥ 3 次，说明它是**强复用核心** —— 值得在实现层固化为硬依赖（例如 `[[tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|baseline:docs/OBSERVABILITY.md]]`）

### 12.4 Baseline 引用精确索引（v1 实测）

15 个 baseline 文件逐一映射到本文档内所有 `[baseline:...]` 标注的**真实行号**。数据由 `grep -n '\[baseline:'` 统计得出，非预估。

| # | baseline 文件 | 次数 | 出现行号（章节） | 强度 |
|---|--------------|------|----------------|------|
| 1 | `templates/baseline/AGENTS.md` | 4 | L56(§2) · L78(§2.1) · L449(§8) · L846(§12.4) | 弱 |
| 2 | `templates/baseline/ARCHITECTURE.md` | 9 | L57(§2) · L78(§2.1) · L360(§7) · L399(§7.3) · L401(§7.4) · L434(§7.4) · L450(§8) · L474(§8) · L846(§12.4) | 强 |
| 3 | `templates/baseline/PLANS.md` | 7 | L58(§2) · L230(§5 row 6) · L361(§7) · L451(§8) · L754(§11.2) · L756(§11.3) · L845(§12.4) | 中 |
| 4 | `templates/baseline/Makefile.harness` | 10 | L59(§2) · L77(§2.1) · L305(§7) · L363(§7) · L452(§8) · L488(§9) · L521(§9.3) · L734(§11.1) · L777(§11.4) · L841(§12.4) | 强 |
| 5 | `templates/baseline/scripts/harness/smoke.sh` | 7 | L60(§2) · L231(§5 row 7) · L453(§8) · L512(§9.2) · L532(§10) · L595(§10.3) · L842(§12.4) | 强 |
| 6 | `templates/baseline/scripts/harness/test.sh` | 5 | L61(§2) · L454(§8) · L489(§9) · L533(§10) · L842(§12.4) | 中 |
| 7 | `templates/baseline/scripts/harness/lint.sh` | 3 | L62(§2) · L455(§8) · L842(§12.4) | **弱（疑挂名）** |
| 8 | `templates/baseline/scripts/harness/typecheck.sh` | 3 | L63(§2) · L456(§8) · L842(§12.4) | **弱（疑挂名）** |
| 9 | `templates/baseline/scripts/harness/ci.sh` | 3 | L64(§2) · L457(§8) · L842(§12.4) | **弱（疑挂名）** |
| 10 | `templates/baseline/scripts/audit_harness.sh` | 5 | L65(§2) · L458(§8) · L502(§9) · L536(§10) · L847(§12.4) | 中 |
| 11 | `templates/baseline/.github/workflows/harness.yml` | 10 | L31(§1) · L66(§2) · L76(§2.1) · L313(§7) · L385(§7) · L459(§8) · L490(§9) · L520(§9.3) · L778(§11.4) · L848(§12.4) | 强 |
| 12 | `templates/baseline/docs/OBSERVABILITY.md` | **17** | L67(§2) · L104(§3) · L190(§4) · L226/229/232/241(§5 rows 2/5/8/12) · L297(§7) · L378(§7) · L460(§8) · L484/487(§9) · L554(§10) · L580(§10) · L825(§12) · L833(§12.3) · L839(§12.4) | **核心** |
| 13 | `templates/baseline/docs/golden-principles.md` | **16** | L40(§1) · L68(§2) · L215(§4) · L227/228/233/243/245(§5 rows 3/4/9/14/16) · L338/346(§7) · L461(§8) · L485/486/499/511(§9) · L840(§12.4) | **核心** |
| 14 | `templates/baseline/docs/quality-score.md` | 13 | L69(§2) · L78(§2.1) · L235(§5 row 11) · L359/392/393(§7) · L449/459/462(§8) · L501(§9) · L571(§10) · L765(§11.3) · L843(§12.4) | 强 |
| 15 | `templates/baseline/docs/tech-debt-tracker.md` | 8 | L70(§2) · L225(§5 row 1) · L234(§5 row 10) · L380(§7) · L463(§8) · L732(§11.1) · L769(§11.4) · L844(§12.4) | 中 |

**强度判定阈值**:
- 核心（≥15）：实现层应固化为硬依赖，CI 里强制校验
- 强（7-14）：PR 审查 checklist 必查项
- 中（5-6）：方案中显式存在，但可延迟落实
- 弱（≤4）：评估是否仅为"挂名引用"

**三条观察**:

1. **两个核心文件**（`docs/OBSERVABILITY.md` + `docs/golden-principles.md`）合计 33 次引用，约占全文 baseline 引用的 29% — 是 baseline 对 plugin 设计的**真实价值锚点**，它们决定了 plugin 的 trace_id 规范和边界原则。

2. **三个 shell 脚本**（`lint.sh` / `typecheck.sh` / `ci.sh`）各 3 次，且三次全部在固定位置（§2 盘点 / §8 复用映射 / §12.4 本表）— 没有一次进入架构论证的正文。这是**强挂名嫌疑**：它们的存在不影响设计，只是被顺带列入。实现阶段建议：
   - 评估是否合并为一个共享 `scripts/harness/` 模板
   - 或至少在 v2 刻意验证它们是否**真的驱动**了某个硬化决策
   - 若答案是否，应退档为 UNUSED

3. **无零引用文件** — 这符合 §8 "全部 ADAPTED/REUSED，无 DEFERRED/UNUSED" 的判断，但也意味着 baseline 盘点 prompt 存在"强塞"倾向；实际实现阶段需再校验。

---

## 13. 变更记录

| 日期 | 变更 | 作者 |
|------|------|------|
| 2026-04-25 | 初稿 —— 以 `templates/baseline/` 为围栏 + 11 点 conformance 矩阵 + 两条路径 + 三后端 provider 抽象 | Architect |
| 2026-04-25 | v1 定版：nobaseline 对照稿删除；§12.4 从预估改为实测行号索引；3 个 shell 脚本（lint/typecheck/ci）标记"疑挂名"待 v2 验证 | Architect |
| 2026-04-25 | baseline 路径迁移：`templates/baseline/` → `tests/organ_nail/harness_engineering/runs/2026-04-25-S0.1-kimi-k2.5/outputs/`。加 `reference_run` frontmatter + 兼容注释；116 处 `[baseline:X]` 标记保留不改，语义自动重定向到 accepted run | Architect |
| 2026-04-25 | Obsidian 集成（重档）：YAML frontmatter（aliases/tags/refs）+ 116 处 `[baseline:X]` 全部转 `[[full-path\|baseline:X]]` wikilink 形式，display 文本保留原 tag 可读；run 输出文件**不动**（保 accepted 不可编辑原则）。仓库根加 INDEX.md MOC + `.obsidian/app.json` exclude 大目录。**注**: §12.4 引用密度表的 `templates/baseline/X` 路径与行号未跟随更新（frontmatter 9 行 shift），后续若需精确定位重新 grep 即可 | Architect |
| 2026-04-25 | **v1.1**: §11.3 从 8 个 Open Questions 收敛为 8 个 Decisions；其中 5 条锁定（OQ-1/4/6/7/8），3 条入讨论 room 评审（OQ-2/3/5）；3 条待评审项见 `D33-discussion-queue.md`。**Phase 1 sdk/js skeleton 起步** | Architect |

