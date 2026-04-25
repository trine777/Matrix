---
aliases: [D33-discussion-queue]
tags: [design, status/draft, area/agent-mesh, type/discussion-queue]
parent: "[[D33-plugin-claude-code-v1]]"
status: pending_room_review
date: 2026-04-25
---

# D33 讨论队列 — 3 条待 room 评审决议

> 由 D33 v1.1 §11.3 收敛过程产出。每条都有架构师推荐答案，但**需要多 agent 视角验证**（特别是涉及 internal/ 服务端代码或外部环境依赖的部分）。
>
> 评审完成后：决议进 D33 §11.3 表格 status 列由 ⚠ → ✓；本文件归档。

## 怎么用本文件

1. 在 Matrix discussion room 创建 session（建议 5 seats 涵盖：架构 / Codex / Gemma / 实施 / 安全）
2. 每条按"问题 / 推荐 / 反方观点 / 验证步骤 / 决议"五段式讨论
3. 决议达成共识后回写 D33 §11.3

---

## ⚠ 议题 1 · OQ-2: framework 字段三档拆 vs 单值

**架构师推荐**：拆成三个独立 framework 值
- `claude-code-cli`（CLI subprocess 路径）
- `anthropic-sdk`（@anthropic-ai/sdk 直连）
- `claude-agent-sdk`（Claude Agent SDK）

**理由**：D27 三元组（caller_id × framework × model）的 framework 维度本就是为了区分调用路径；硬塞一个 `claude-code` 浪费了这个维度，且审计要查"是 CLI 还是 SDK 出的事"是真需求。

**反方可能观点**：
1. 三档拆会让现有调用方（如 OpenClaw plugin 当前 framework=`openclaw`）不一致——是否所有 framework 都要类似细分？
2. 三个值是否是稳定的最小集？未来加 fourth provider（如 deepseek-claude-bridge）会不会再拆？

**验证步骤**：
1. 读 `internal/service/attestation.go` 确认是否硬编码 `framework="claude-code"` 字符串字面量
2. 读 `internal/service/auth.go` 看 token 注册时的 framework 字段是否做过 enum 校验
3. 跑现有 attestation_test.go 看是否会因新 enum 值失败
4. 设计 migration：现有 token 的 `framework` 字段如果是 `claude-code`，迁到哪个新值？

**决议格式**：
- [ ] 接受：拆三档，落点 `sdk/js/src/attestation-builder.ts`
- [ ] 改：保留单值 `claude-code`，dispatch_path 单独存为 attestation sub-field
- [ ] 改：分两档（cli vs sdk-family），后者覆盖 anthropic-sdk + agent-sdk
- [ ] 推迟：先用单值上线 Phase 1，Phase 2 看实际审计需求

---

## ⚠ 议题 2 · OQ-3: MCP 多用户并发 — per-process vs shared server

**架构师推荐**：**per-process MCP**
- 一个 Claude Code 实例 = 一个 MCP stdio server 子进程
- 不做共享 MCP server + 凭证注入

**理由**：
- MCP stdio 协议默认就是 1:1（client 启子进程 server）
- 共享 server + 凭证注入：认证空间混乱、debug 痛苦、单点故障 + DoS 风险
- 用户隔离已经由"不同 Claude Code 实例 = 不同 OS 进程"自然实现

**反方可能观点**：
1. 如果未来要做"团队共享 Matrix 接入"（多用户对同一 Matrix area），per-process 模型怎么扩？
2. server 资源（如已建立的 token introspect cache）每进程重建是否浪费？
3. 是否有"网关型 MCP"用例（一个 server 服务多个 LLM client）？

**验证步骤**：
1. 调研 MCP 协议规范是否有"shared server"模式（看 modelcontextprotocol.io）
2. 看现有 `tools/mcp/claude-code-connector` 是否已支持 stdio 之外的 transport（如 SSE / WebSocket）
3. 用例调研：当前用户场景是否有"一个 server 多个 user"需求？

**决议格式**：
- [ ] 接受：per-process MCP（默认）
- [ ] 改：支持 per-process + 可选 shared（feature flag 控）
- [ ] 改：默认 shared，per-process 可选
- [ ] 推迟：Phase 2 实测 per-process 是否够用

---

## ⚠ 议题 3 · OQ-5: Claude Code CLI JSON 输出稳定性

**架构师推荐**：主用 `claude --output-format json`，regex 兜底
- plugin 启动时探测 CLI 是否支持该 flag
- 不支持 / JSON parse 失败 → 回落到 regex 剥 thinking 块

**理由**：CLI 2024 Q4 起支持 `--output-format json`，比正则解析更稳定；regex 仍保留是因为 CLI 版本可能旧。

**反方可能观点**：
1. `--output-format json` 在 Claude Code 当前版本是否真稳定？字段命名是否会变？
2. JSON 解析失败时回落 regex 是否会被识别为同一份输出（避免双解析双 dispatch）？
3. Claude Code CLI 可能没有"标准接口契约"，依赖某 flag 等于把 plugin 与 CLI 版本耦合——是否要 lock CLI 版本作为 plugin requirement？

**验证步骤**（**这一条必须实测**）：
1. 当前用户机器跑 `claude --version` 看版本
2. 跑 `claude --print --output-format json "hello"` 看是否输出有效 JSON
3. 跑 5-10 次复杂提示，看 JSON schema 是否稳定（字段是否齐全）
4. 跑一次"手动中断"（Ctrl+C）看是否 JSON 还是部分 JSON
5. 看 Claude Code 文档是否承诺 `--output-format json` 的稳定性

**决议格式**：
- [ ] 接受：主 JSON / 兜底 regex
- [ ] 改：纯 regex（CLI JSON 不可靠）
- [ ] 改：纯 JSON + lock CLI 版本（Phase 1 README 注明 `requires claude-cli >= X.Y`）
- [ ] 推迟：Phase 1 先 regex 上线，Phase 2 看 CLI JSON 实测情况升级

---

## 评审 SOP

1. 创建 discussion room session 时挂本文件链接（相对路径 `docs/30-integration/D33-discussion-queue.md`）
2. 给每条议题分配 1 个 owner（实施 seat），由该 owner 触发"验证步骤"中的可测项（特别是议题 3 的 CLI 实测）
3. 评审达成共识后，回到 D33 §11.3 把 ⚠ 改为 ✓，并把对应行的"落点文件"补具体决议
4. 本文件 status 改为 `resolved`，相关讨论结论合入 D33 主文档；本议题 queue 全部 resolved 后整文件移出仓库归档至 `~/_archive/`

## 关联

- 父文档：[[D33-plugin-claude-code-v1]] §11.3 Decision Log
- 协议参考：[[D21-plugin-protocol-v2]]
- 身份模型：[[D22-elemental-mcp]]（MCP）+ D27 三元组
- 服务端代码（议题 1 验证用）：`internal/service/attestation.go`
