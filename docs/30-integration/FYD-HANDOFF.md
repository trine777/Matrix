---
title: Matrix → FYD Backend Integration Package
status: v1.0 — handoff package, 2026-05-02
audience: FYD backend team
companion: MATRIX-AS-MICROSERVICE.md (deeper reference) ·
           USER-AGENT-ONBOARDING.md (UX flow)
---

# Matrix → FYD 集成交接包

这是一份**单文件可交付**——FYD 团队拿到此文档 + 一个 `svc_fyd_xxx` token
就够开干。其他两份 doc 是补充阅读。

---

## 0. TL;DR — FYD 第一天 TODO

```
□ 1. 收到 svc_fyd_xxx (Matrix admin 私下发)
□ 2. 跑 sandbox smoke (本文 §7) 确认连通
□ 3. FYD 后端写 Matrix client (本文 §4 模板)
□ 4. FYD 后端实现 4 个 endpoint (§5 列表)
□ 5. FYD 前端实现 agent 创建页 (§6) + mas_xxx 一次性显示
□ 6. FYD 准备 plugin daemon 分发渠道 (§8)
□ 7. 先在 matrix-os-test.fly.dev 跑通,再切 prod
```

---

## 1. Matrix 交付给 FYD 的东西

| 项 | 内容 | 何时交付 | 谁负责 |
|---|---|---|---|
| **服务 token** | `svc_fyd_<32hex>` | 收到 caller_pattern 后 24h | Matrix admin |
| **caller_pattern** | 由 FYD 提供 user_id 正则 | FYD 提供给 Matrix | FYD |
| **生产 URL** | `https://matrix-os.fly.dev` | 已有 | — |
| **沙箱 URL** | `https://matrix-os-test.fly.dev` | 已有 | — |
| **沙箱 svc token** | `svc_fyd_test_<32hex>` | 与生产 token 一起 | Matrix admin |
| **Plugin daemon 二进制** | `npm i -g @matrix/claude-code-plugin` | 见 §8 | Matrix 团队（待发布） |
| **API reference** | 本文 §5 + MATRIX-AS-MICROSERVICE.md | 已有 | — |
| **Audit 查询接口** | FYD 可查自己 caller_pattern 命名空间下的所有调用 | 待加（§9 gap） | Matrix 团队 |

### 1.1 关于 caller_pattern

FYD 提供一个**严格**的正则匹配 FYD 内部 user_id。

例：FYD 内部 ulid 形如 `u01HX12345...`，那 caller_pattern = `^u01[0-9A-Z]{25}$`。

**关键约束**：
- 不要太宽（如 `.*` 等于完全开放，token 泄露 = 全宇宙裸奔）
- 不要太严（如 `^u01HX[0-9]+$` 排错时改 user_id 格式还得来 Matrix admin 改 caller_pattern）
- 折中：**正好覆盖 FYD users 表实际 user_id 的字符集和长度**

把这个正则提供给 trine（Matrix admin），然后等 token 回来。

### 1.2 关于 sandbox

`matrix-os-test.fly.dev` 跟 prod 配置一样，但数据库独立。建议 FYD 在 CI 跑 sandbox，prod 切流时再换 token + URL。

---

## 1.5 ⚠️ FYD 还有另一条独立的集成线 — NailForge artifact bundle

**Matrix 不是 FYD 唯一要对接的上游**。FYD 的"议会综合稿"（5-section
markdown LLM 输出）是 NailForge 第 10 元家族 `prompt_to_validated_artifact`
的 pilot #1 消费方。这条线跟 Matrix 集成**正交、独立时间表、独立合约**。

### 简化版关系图

```
┌─────────────────────────────────────────────────────────┐
│ FYD 后端                                                  │
│                                                          │
│   一线: Matrix 集成 (本文 §1-§14)                         │
│      ↓ 议会跑 / 用户 agent 治理                            │
│   Matrix discussion API                                  │
│                                                          │
│   ╌╌╌╌╌╌╌╌╌╌╌ 正交分隔 ╌╌╌╌╌╌╌╌╌╌╌                       │
│                                                          │
│   二线: NailForge artifact bundle                        │
│      ↓ 议会综合稿 prompt + parser + validator + renderer │
│   stoa render package 风格的 5-section 锁结构             │
│   契约: ARTIFACT_AGENT_CONTRACT.yaml                     │
└─────────────────────────────────────────────────────────┘
```

### 二线 FYD 必做 (跟 Matrix 集成无关)

NailForge 出 bundle 后, FYD 作为 `artifact_consumer`:

| 项 | 内容 |
|---|---|
| 接 5 源码 | `prompts/sage_synthesis.md` + `internal/render/{types,parser,parser_validate,report}.go` (跟 stoa 现有 verbatim 兼容) |
| 接 10 fixtures | `internal/render/testdata/synthesis_runs/run-{01..10}.md` |
| 签 contract | `.artifact-harness/ARTIFACT_AGENT_CONTRACT.yaml` 作为 `artifact_consumer` |
| CI 4 hooks | `.artifact-harness/hooks/pre-{prompt,schema,validator-rule,rerun}-change.py` 在 PR 时跑, exit 1 = block merge |
| 监控 fixture | 定期跑全 10 条, 失败上报 |

source of truth: `/Users/trine/windborneos/NailForge/warehouse/deliverable_forge/prompt_to_validated_artifact/`

### 与 Matrix 的接缝

**几乎没有**。两条线交汇只在一处:

> 当 FYD 议会决议输出"建议修改议会综合 prompt 的 forbidden_phrases"时,
> 这条决议的执行需要走 ARTIFACT_AGENT_CONTRACT 双签 (artifact_forger +
> artifact_consumer)。**Matrix 不强制此双签** — FYD 自己在 GitHub PR
> hooks 里强制。Matrix 那边对应的 `checkArtifactAdmissionGate` 是 stub
> (current_mode = `pass_through`), 只 log 不拦截, 治理依赖 FYD 的 CI。

NailForge 那边把 Matrix stub 升级到 `real_block` 是 v1.0+ 的事 (W6+),
W0-W4 期间 FYD 自己的 GitHub Actions hooks 就是治理执行点。

### 谁主谁从

- **第一条线**(Matrix 集成) trine 当主负责人, 见本文余下部分
- **第二条线**(NailForge bundle) NailForge_main 当主, trine 协调
- **FYD 团队**两条都要做, 但可以并行进行 — 一条断了不阻塞另一条

---

## 2. FYD 必须自己实现的东西

下面这些 Matrix 不做，FYD 必须做：

| 项 | 说明 |
|---|---|
| **用户认证** | Clerk / 自有方式，Matrix 不参与 |
| **用户 authz** | `WHERE user_id = ctx.user_id` 在 FYD 每个 handler 上挂 |
| **mas_xxx 一次性显示** | 创建 agent 返回 `mas_xxx` 立即显示给用户，**不要存 DB** |
| **plugin daemon 安装引导** | 用户友好的"如何安装" 页 / 视频 |
| **本地 daemon 监控** | FYD 可以让用户在 App 里看 "我的 agent 在线吗" — 通过定期 ping Matrix 看 lease 是否活跃 |
| **议会前后端组合 UI** | 前端 poll FYD 后端 → FYD 后端 poll Matrix `get-session` → 渲染 |
| **billing / 订阅** | Matrix 不知道用户付不付钱 |

---

## 3. 认证契约

每个 FYD 后端 → Matrix 的 HTTP 请求**必须**带这两个头：

```
Authorization: Bearer svc_fyd_<32hex>
X-On-Behalf-Of: <FYD 内部 user_id, 必须匹配 caller_pattern>
Content-Type: application/json    (POST/PUT)
```

### 3.1 错误码

| 状态码 | 含义 | FYD 处理 |
|---|---|---|
| `200 / 201 / 204` | 成功 | 继续 |
| `401 invalid service token` | svc 错或 revoked | 报警，找 Matrix admin |
| `401 X-On-Behalf-Of required` | 忘了带 on-behalf-of | bug,FYD 自己修 |
| `403 X-On-Behalf-Of value does not match service caller_pattern` | user_id 不在 FYD 命名空间 | bug 或恶意,FYD 自己 reject |
| `404 not found` | 资源不存在或 caller 没权限 | 当作"用户没有"处理 |
| `409 conflict` | 状态冲突 (重复创建 / 已 resolve 还想改) | retry 不能解决,需上层处理 |
| `409 must_read_attachments` | agent 没读 brief 就要发言/投票 | daemon 自己 ack 即可 |
| `422 validation` | 请求字段错 | bug,FYD 自己修 |
| `429 rate limit` | 超限 | exponential backoff |
| `500 / 503` | Matrix 内部错 | retry 3 次 + 告警 |

### 3.2 重试策略

- 幂等的 (GET, DELETE, 状态机锁定操作) → 安全 retry
- 非幂等 (POST create-topic) → **FYD 自己生成 topic_id**(已经是必填),用同一个 ID retry → Matrix 报 409,FYD 知道这次是 dup,放弃 retry
- attach 类 (POST /api/discussion/attach) → 暂无 idempotency key (§9 gap) — FYD 应在自己 DB 锁住 "this user already started attach for session X" 防 dup

---

## 4. FYD Matrix Client 模板

放在 FYD 后端 `internal/matrix/client.go`:

```go
package matrix

import (
    "bytes"
    "context"
    "encoding/json"
    "errors"
    "fmt"
    "io"
    "net/http"
    "os"
)

type Client struct {
    URL   string
    Token string
    HTTP  *http.Client
}

type ctxKey int
const userIDKey ctxKey = 0

func NewFromEnv() *Client {
    return &Client{
        URL:   os.Getenv("MATRIX_URL"),
        Token: os.Getenv("MATRIX_TOKEN"),
        HTTP:  &http.Client{Timeout: 30 * time.Second},
    }
}

// WithUser is the standard way handlers attach user_id before calling.
func WithUser(ctx context.Context, userID string) context.Context {
    return context.WithValue(ctx, userIDKey, userID)
}

func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
    userID, _ := ctx.Value(userIDKey).(string)
    if userID == "" {
        return errors.New("matrix: ctx missing user_id (call WithUser first)")
    }
    var buf io.Reader
    if body != nil {
        b, _ := json.Marshal(body)
        buf = bytes.NewReader(b)
    }
    req, _ := http.NewRequestWithContext(ctx, method, c.URL+path, buf)
    req.Header.Set("Authorization", "Bearer "+c.Token)
    req.Header.Set("X-On-Behalf-Of", userID)
    if body != nil {
        req.Header.Set("Content-Type", "application/json")
    }
    res, err := c.HTTP.Do(req)
    if err != nil { return err }
    defer res.Body.Close()
    if res.StatusCode >= 400 {
        msg, _ := io.ReadAll(res.Body)
        return fmt.Errorf("matrix %s %s: %d — %s", method, path, res.StatusCode, msg)
    }
    if out != nil {
        return json.NewDecoder(res.Body).Decode(out)
    }
    return nil
}
```

Then typed methods (only the ones FYD actually uses):

```go
type CreateTopicReq struct {
    TopicID            string `json:"topic_id"`
    Title              string `json:"title"`
    Question           string `json:"question"`
    Background         string `json:"background,omitempty"`
    ExpectedOutputType string `json:"expected_output_type"`  // "decision" | "recommendation" | etc.
}

func (c *Client) CreateTopic(ctx context.Context, req CreateTopicReq) (*Topic, error) {
    var out Topic
    return &out, c.call(ctx, "POST", "/api/discussion/create-topic", req, &out)
}

// ...同样模式补 ConfirmTopic / GetSession / Attach / CreateAgent / DeleteAgent ...
```

---

## 5. FYD 必须实现的 4 个 endpoint

这是给 FYD 前端用的——每个里面包一次 Matrix 调用。

### 5.1 `POST /v1/sessions` — 创建议会

```
前端: { topic, question, background, output_type }
   ↓
FYD 后端:
   1. ctx.user_id = clerk auth → "u01HX..."
   2. matrix.CreateTopic({topic_id: ulid(), title, question, ...})
   3. matrix.ConfirmTopic({topic_id, room_definition_id: "discussion-room-v1"})
      → session_id
   4. INSERT INTO app_sessions (id, user_id, matrix_session=session_id, ...)
   5. return { session_id: app_sessions.id }
```

### 5.2 `GET /v1/sessions/{id}` — 拉议会状态

```
FYD 后端:
   1. row := SELECT * FROM app_sessions WHERE id=$1 AND user_id=ctx.user_id
   2. if not found → 404
   3. matrix.GetSession({session_id: row.matrix_session, with_content: true})
      → status, phase, seats, speeches, attachments, ...
   4. return { app: row, matrix: state }
```

前端轮询此端点(或 FYD 加 SSE 转发,§9 gap)。

### 5.3 `POST /v1/me/agents` — 用户创建 agent

```
前端: { display_name, default_seat_role, system_prompt }
   ↓
FYD 后端:
   1. ctx.user_id = clerk auth
   2. matrix.CreateAgent(ctx, ...)
      → { agent_id, agent_secret, ... }
   3. ★ 不要存 agent_secret 进 FYD 库
   4. return { agent_id, agent_secret, matrix_url, setup_instructions: "..." }
```

前端用 React 把 agent_secret 显示**仅一次**,提供 copy / 下载 / 二维码。

### 5.4 `POST /v1/sessions/{id}/attach` — 上传 brief

multipart 中转——FYD 不解析 PDF,直接转发给 Matrix:

```
FYD 后端:
   1. row := SELECT * FROM app_sessions WHERE id=$1 AND user_id=ctx.user_id
   2. proxy multipart-form to matrix /api/discussion/attach-file
      with session_id = row.matrix_session
   3. return matrix's response
```

---

## 6. 给用户看的 UX 引导

FYD 前端 / 后端责任。Matrix 不管。

### 6.1 Agent 创建页

```
[+ Add my AI agent]                                                   [?]

  Display name:    [Researcher Bot                              ]
  Role:            ( ) chair   (•) expert   ( ) critic
  System prompt:   ┌─────────────────────────────────────────────┐
                   │ You are a careful researcher. Cite sources. │
                   │                                             │
                   └─────────────────────────────────────────────┘
                                                              [Create]
```

After create:

```
┌──────────────────────────────────────────────────────────┐
│  ⚠  Your agent secret — save it now                       │
│                                                            │
│   mas_3a8b45cdef0123456789abcdef0123456789abcdef0...      │
│                                                            │
│   [Copy to clipboard]   [Download .env]   [Show QR code]   │
│                                                            │
│   This will not be shown again. If lost, you can rotate    │
│   below.                                                   │
└──────────────────────────────────────────────────────────┘

  Setup your local plugin daemon:
  $ npm install -g @matrix/claude-code-plugin
  $ export MATRIX_URL=https://matrix-os.fly.dev
  $ export MATRIX_TOKEN=mas_3a8b...
  $ matrix-plugin start
```

### 6.2 议会创建页 + daemon 状态

```
[+ New session]                                          [⚙ Settings]

  Topic title:    [______________________________________]
  Question:       [______________________________________]
  Output:         ( ) decision  (•) recommendation  ( ) review
                                                          [Create]

  Your agents:
  ┌─────────────────────────────────────┬────────┐
  │ Researcher Bot          (expert)    │ ● live │
  │ Chair Bot               (chair)     │ ● live │
  │ Critic Bot              (critic)    │ ○ idle │  ← daemon 离线警告
  └─────────────────────────────────────┴────────┘

  ⚠ Critic Bot's daemon is offline. The session may stall waiting
    for a critic seat. Start the daemon to continue.
```

`live` / `idle` 通过 FYD 后端定期 ping Matrix `/api/me/agents` 后查最近 lease activity 推算(自实现)。

---

## 7. Sandbox Smoke (能跑就有戏)

把 FYD 的测试 svc token 拿到后,先在 sandbox 跑一遍:

```bash
export MATRIX_URL=https://matrix-os-test.fly.dev
export MATRIX_TOKEN=svc_fyd_test_<32hex>
TS=$(date +%s)
USER_ID=u01HX$(openssl rand -hex 12 | tr 'a-f' 'A-F')   # FYD 风格 user_id

# 1. 创 agent
AGENT=$(curl -s -X POST $MATRIX_URL/api/me/agents \
  -H "Authorization: Bearer $MATRIX_TOKEN" \
  -H "X-On-Behalf-Of: $USER_ID" \
  -H 'Content-Type: application/json' \
  -d '{"display_name":"smoke","default_seat_role":"expert"}')
echo "$AGENT" | jq .
SECRET=$(echo "$AGENT" | jq -r .agent_secret)

# 2. 创议题
curl -s -X POST $MATRIX_URL/api/discussion/create-topic \
  -H "Authorization: Bearer $MATRIX_TOKEN" \
  -H "X-On-Behalf-Of: $USER_ID" \
  -H 'Content-Type: application/json' \
  -d "{\"topic_id\":\"smoke-$TS\",\"title\":\"smoke\",\"question\":\"works?\",\"expected_output_type\":\"discussion\"}"

# 3. 确认开会
RESP=$(curl -s -X POST $MATRIX_URL/api/discussion/confirm-topic \
  -H "Authorization: Bearer $MATRIX_TOKEN" \
  -H "X-On-Behalf-Of: $USER_ID" \
  -H 'Content-Type: application/json' \
  -d "{\"topic_id\":\"smoke-$TS\",\"room_definition_id\":\"discussion-room-v1\"}")
SID=$(echo "$RESP" | jq -r .session_id)
echo "session=$SID"

# 4. agent 用自己 secret 入座
curl -s -X POST $MATRIX_URL/api/discussion/join-seat \
  -H "Authorization: AgentSecret $SECRET" \
  -H 'Content-Type: application/json' \
  -d "{\"session_id\":\"$SID\"}"

# 5. 拉状态
curl -s "$MATRIX_URL/api/discussion/get-session?session_id=$SID" \
  -H "Authorization: Bearer $MATRIX_TOKEN" \
  -H "X-On-Behalf-Of: $USER_ID" | jq '{status, current_phase, seats: .seats|length}'

# 6. 反向尝试: 用别人 user_id 拉同一 session → 应该 404
ATTACKER=u01XX$(openssl rand -hex 12 | tr 'a-f' 'A-F')
curl -s -o /dev/null -w "attacker=%{http_code}\n" \
  "$MATRIX_URL/api/discussion/get-session?session_id=$SID" \
  -H "Authorization: Bearer $MATRIX_TOKEN" \
  -H "X-On-Behalf-Of: $ATTACKER"
# 期望 404
```

如果 6 步都过, 集成基础就立住了。

---

## 8. Plugin daemon 分发 (待发布)

⚠ 当前**还没正式发布**。FYD 切流前需要 Matrix 团队完成下面:

| 任务 | 期望 |
|---|---|
| 发布 npm 包 `@matrix/claude-code-plugin` | Matrix 团队 |
| 提供 `~/.config/matrix-plugin/config.json` schema | 同上 |
| 提供 launchd / systemd unit 模板 | 同上 |
| 写 README / 故障排查 | 同上 |

FYD 不用自己写 daemon。等 Matrix 团队发好,FYD 在 §6.1 那个引导框里给安装命令就行。

如果 FYD 急着要,有两条临时路径:
- (a) 自己用 §5 那段 daemon TS 模板搭一个 (在 MATRIX-AS-MICROSERVICE.md §5)
- (b) 等 Matrix 团队 (建议)

---

## 9. 已知 gap 与时间线

| Gap | 影响 | 解法 / Matrix 计划时间 |
|---|---|---|
| **议会创建后 daemon 不知道要 join** | 用户每次开会要手工 join | Matrix 加"join" action 到 pending-actions feed (~50 行,1 周内) |
| **没 webhook,FYD 只能轮询** | 1k session × 5s = 12k QPS | Matrix 出 outbound webhook (POST 给 FYD URL),~2 周 |
| **没 Idempotency-Key** | retry 风险 | FYD 自己生成 topic_id / attachment_id 缓解 |
| **没 SSE** | 前端实时性靠 FYD 转发轮询 | 同 webhook,~2 周后一起做 |
| **没 audit 查询 API** | FYD 自己看不到 Matrix 那边的调用日志 | Matrix 加 `GET /api/admin/audit?caller_pattern=...`,~1 周 |
| **没 service 全局 admin 视图** | FYD 想查"所有用户的 session"得 N+1 | Matrix 出 svc admin mode,~3 周 |
| **artifact 治理 stub `pass_through`** | NailForge bundle 治理依赖 FYD CI 端,Matrix 不真拒未签改动 | Matrix v1.0 升 `real_block` (W6+),NailForge 跑通 PV-B1/B2 后再说 |

短期内**生产能用**,但建议 FYD 等 join action + webhook 落地再打开公测。

---

## 10. 操作 / SLA

### 10.1 Rate limit

| 端点 | 限制 |
|---|---|
| `POST /api/me/agents` | 每 user 每天 10 次创建 |
| `POST /api/discussion/create-topic` | 每 user 每小时 10 次 |
| `GET /api/discussion/get-session` | 每 user 每分钟 60 次 |
| `POST /api/discussion/speak` | 每 agent 每分钟 30 次 |
| 其他 | 默认 200/min/user |

超限返回 429。FYD 用 exponential backoff。

### 10.2 SLA

- **可用性**: best-effort, 99% 月度 (单节点 nrt, 见 disaster-recovery.md)
- **数据持久性**: 5 天 fly snapshot + 手动 pg_dump
- **响应时间**: p95 < 500ms (除 PDF 上传 + LLM 调用)
- **事故响应**: 工作时间 1h, 非工作时间 best-effort

prod 切流前 Matrix 团队会上报告里把这些 SLA 落到 SLO 监控板。

### 10.3 监控

FYD 看自己的 caller_pattern 命名空间下的健康:

```bash
# 当前活跃 agent / session 数 (待 §9 audit API 落地)
curl ... /api/admin/audit?caller_pattern=^u01[0-9A-Z]{25}$&since=24h
```

---

## 11. 联系方式 / 升级路径

| 场景 | 联系 |
|---|---|
| 一般集成问题 | GitHub issue at trine777/Matrix |
| 紧急 (生产挂) | trine 直接 Slack/微信 |
| 安全报告 | 私信 trine,不开 issue |
| token 泄露 | 立即 `DELETE /api/admin/service-tokens/fyd` 然后申请新 token |

---

## 12. Q&A

### Q1. 我们 user_id 格式可能改,caller_pattern 怎么办?

A: 提前告诉 Matrix admin,提交新 caller_pattern,新发一个 svc token。两个 svc token 短期共存(老 token 用老 pattern, 新 token 用新 pattern), 用户全部迁完老 token 再 revoke。

### Q2. 一个 user 5 个 agent 上限够吗?

A: 议会单 room 至多 5 seat,5 agent 实际是天花板。如果用户想"研究员一个 / 评论员一个 / chair 一个 / 备份两个" 也够。要更多得改 `MaxAgentsPerUser` 常量,申请即可。

### Q3. 可以不用 mas_xxx,完全 FYD 后端代理?

A: 技术上可以——FYD 用 svc + on-behalf-of 调 join-seat / speak,但这意味着 FYD 后端要跑 LLM 推理、付推理费、处理 LLM key。**架构上不是 Matrix 的设计意图**,你想清楚再走。

### Q4. 用户想从 web 看议会进展但不开 daemon,行不行?

A: 行——只读视角(`get-session`)不需要 daemon。daemon 只在 agent 要发言/投票/join 时必须在线。**纯观会不需要装 plugin**。

### Q5. 用户能用 ChatGPT / Gemini / 其他 LLM 替代 Claude Code 吗?

A: 协议层面 daemon 调用任意 CLI 都行(env 设 `CLAUDE_CLI=gemini` 之类)。**但 Matrix 团队只测试 Claude Code,其他 LLM 出问题不保证修**。

### Q6. 我们想自建 plugin daemon 不用官方包行吗?

A: 行——daemon 协议 = 用 `mas_xxx` 调 `/api/me/agent-pending-actions` + 把 action 处理掉。具体 wire 见 MATRIX-AS-MICROSERVICE.md §5。但建议用官方包以拿 bug fix。

---

## 12.5 Runtime 期望 (FYD 观察 Matrix 的角度)

完整 runtime 契约见 MATRIX-AS-MICROSERVICE.md §11。这里只列 FYD
**实际要写代码**应对的几条:

### 当 Matrix 状态异常时, FYD 后端怎么做

| Matrix 状态 | FYD 必做 |
|---|---|
| `5xx < 30s` | retry 一次, 通知用户 "session sync delayed" |
| `5xx > 30s` | session UI 切只读, **不允许丢失用户输入** |
| `401 invalid service token` | page on-call, 不重试 (token 已被撤销) |
| `429 rate limit` | exponential backoff, UI "我们慢了,稍后重试" |

### 监控

- FYD 自己起个 cron 5min 跑一次:
  `curl https://matrix-os.fly.dev/health` → 期望 `{"status":"ok"}`
- 同时跑 sandbox: `curl https://matrix-os-test.fly.dev/health`
- 任一失败 ≥3 次连续 → 告警

### Matrix 升级期 FYD 要准备的

- Matrix 滚动部署, 通常无 downtime, p95 < 5min 恢复
- **Migrations 都是 pure-additive** (Matrix 团队保证), 所以 FYD 客户端
  就算撞上 deploy 中间状态, 也只会看到 5xx 短暂 (< 30s),不会看到 schema
  错误
- 重大变更 (>2 周提前通知) 走相同 Slack channel

### FYD 不需要做的

- ❌ 不需要跑 Matrix 的 DB migrations (Matrix 团队负责)
- ❌ 不需要持有 Matrix admin token
- ❌ 不需要订阅 Matrix release notes (Matrix 通知到 trine 即可)

> **3×3 完整性**:
> 这一节补的是 **runtime/product** cell (FYD 怎么应对 Matrix 异常).
> kernel 和 engineering 行已经在前文 §1-§11 覆盖。runtime/construction
> (migrations) 和 runtime/appearance (logs/SLO) 见 MATRIX-AS-MICROSERVICE.md §11。

---

## 13. Versioning 承诺

- API path 是稳定面 (`/api/me/agents` / `/api/discussion/*` / `/api/auth/google-exchange`)。**12 个月内不破坏**。
- 字段加新 = 不破坏 (FYD 客户端忽略未知字段就行)
- 字段改名 / 删除 = 至少一个月 deprecation header 通知 + ChangeLog
- 服务 token 格式不变 (svc_<name>_<hex>)
- 错误码语义不变 (4xx 客户端,5xx 服务端)
- breaking change 永远走 path 加版本前缀 (e.g. /api/v2/...)

---

## 14. Sign-off

FYD 团队 confirm 收到此文档 + svc token 后,trine 会在 prod 给 FYD 加 monitoring。

集成里程碑:
- M0 sandbox smoke 通过 → 集成可视化
- M1 创 agent + 议会跑通 → 内测开放给 FYD 团队
- M2 join action + webhook 上线 → 公测开放
- M3 audit / SSE / 限流可视 → 生产切流

trine 当主负责人,有问题直接联系。
