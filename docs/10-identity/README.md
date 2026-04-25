# L1 · 身份层（Identity）

Status: `placeholder — 当前无独立设计文档，决策与实现已落，文档待回灌`
Date: `2026-04-25`

---

## 关注

- 三元组身份：`caller × framework × model`（D27，废弃 agent_id）
- RBAC：Admin / User 双角色（D17）
- 审计链：artifact `created_by_agent_id` + `seat_id` 校验 + `commit_sha`（D28）
- 业务文档 ACL：Collection ACL + read 审计 + HMAC + PII 扫描（D30）
- 第三方接入身份：plugin-auth + grant 端点（PR #37）

## 当前位置

| 决策 | 状态 | 实现位置 |
|---|---|---|
| D27 三元组身份 + MCP server | ✓ shipped | PR #27 · `internal/api/http/mcp_*.go` · MEMORY.md |
| D28 审计治理 | ✓ shipped (P0) | PR #29 · `internal/service/{submit_artifact,finish_node}.go` · 最近 attestation gate commit `0aedf29` |
| D30 业务文档 + 信息泄露防护 | 设计完成，待实现 | MEMORY.md · 待写至 `10-identity/D30-business-doc-acl.md` |
| 第三方接入身份 | ✓ shipped | PR #37 grant-plugin-auth |
| D17 RBAC 双角色 | 设计完成 | MEMORY.md inst-24c18ead |

## TODO

把 D27/D28/D30 从 MEMORY 落成独立 Markdown 进本目录。
