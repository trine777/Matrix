# D36 · 共享账户体系 + Magic Link Auth

Status: `decided / implementing`
Date: `2026-04-29`
Owner: `trine`
Trigger: Discussion Room L1 公共上线 + FYD W2（5月5-11）需 Magic Link

---

## 1. 一句话

Matrix 提供**共享 user 体系 + Magic Link 登录**，两个第一方产品（Discussion Room 公共版 / FYD 12 周陪跑）使用同一套账户，避免用户分裂 + 跨产品身份重复实现。

---

## 2. 决策（拍板版）

| # | 项 | 决策 | 否决项 |
|---|---|---|---|
| D1 | Email provider | **Resend** | Postmark / SendGrid / 自托 SMTP |
| D2 | Session 凭证 | **DB-backed session（cookie）** | JWT 无状态（无法强制 logout） |
| D3 | 第一形态部署 | **test env 验证** → prod | 直 prod |
| D4 | 现有 password auth 处置 | **保留并行**，不替换 | 全替换为 magic link |
| D5 | FYD billing | FYD-side（Stripe），不进 Matrix | 共享订阅表 |

---

## 3. 不做

- 不替换现有 `/api/auth/{register,login,bootstrap}`（保留 password+JWT 路径）
- 不为 Magic Link 单独建 user 表（复用 migration 008 `users`）
- 不引入 OAuth provider（GitHub OAuth 暂不做）
- 不做用户管理 UI（dashboard 推后到 L2）
- 不做 tenant/multi-tenancy（D37 议题，本 D36 内不动）

---

## 4. 范围

### 4.1 新增表（migration 023）

```sql
-- DB-backed sessions: 替换 JWT 的可撤销选项
sessions (
  session_id    TEXT PRIMARY KEY,    -- 长随机；写入 cookie
  user_id       TEXT REFERENCES users,
  expires_at    TIMESTAMPTZ,
  created_at    TIMESTAMPTZ DEFAULT now(),
  revoked_at    TIMESTAMPTZ,         -- logout 标记
  user_agent    TEXT,
  ip_addr       INET
)

-- Magic link 一次性 token
magic_link_tokens (
  token_hash    TEXT PRIMARY KEY,    -- HashToken(raw); raw 仅出现在 email
  email         TEXT NOT NULL,
  expires_at    TIMESTAMPTZ,
  used_at       TIMESTAMPTZ,         -- single-use 守恒
  ip_addr       INET,
  created_at    TIMESTAMPTZ DEFAULT now()
)
```

### 4.2 新增端点

```
POST /api/auth/magic-link-request    body: {email}
  → 生成 token, 写 magic_link_tokens, 发邮件
  → 返回 {ok:true}（不泄露 email 是否注册）
  → rate limit: 5 / hour / IP

GET  /api/auth/magic-link-verify?token=...
  → 校验 token (未过期 + 未使用) → mark used_at
  → 找 / 创建 user (按 email)
  → 创建 session → Set-Cookie matrix_session=...
  → 302 redirect to ?return_to=

POST /api/auth/logout                 (cookie required)
  → revoke session

GET  /api/auth/me                     (cookie required)
  → 返回 {user_id, email, display_name}

# D36 P1 — agent registry view (cookie required)

GET  /api/agents/mine
  → 返回 {user_id, email, agents:[{agent_id, capabilities, rooms:[...]}]}

POST /api/agents/grant                body: {agent_id, room_definition_id, credential_hash}
  → 自助把 agent_id 注册到 room；写 auth_registry.owner_user_id = me
  → 与 /api/admin/grant-plugin-auth 区别：本端点不需要 area 拥有，但仅写 owner=me
```

### 4.3 现有端点行为

- `/api/auth/register` 保持不变（password + JWT）
- `/api/auth/login` 保持不变
- `/api/auth/bootstrap` 保持不变
- 新加 middleware `getUserFromCookie(r)` 优先于 `parseJWT(r)`，两者返回同一 `*UserInfo` 给 handler

### 4.4 Agent ↔ user 归属（migration 024）

```sql
ALTER TABLE agent_lineages ADD COLUMN owner_user_id TEXT REFERENCES users;
ALTER TABLE auth_registry  ADD COLUMN owner_user_id TEXT REFERENCES users;
```

NULL = 系统/legacy agent（不出现在 /api/agents/mine）。新写入由
`/api/agents/grant` 自动 stamp 为当前 user。Trine 的现存 agent 上线后通过一次性
SQL 反填即可 (`UPDATE auth_registry SET owner_user_id='usr-trine' WHERE ...`)。

### 4.5 Discussion Room 接入（同 PR）

```sql
ALTER TABLE topics ADD COLUMN created_by_user_id TEXT REFERENCES users;
ALTER TABLE topics ADD COLUMN visibility         TEXT DEFAULT 'public';
-- 注：discussion session 实际存 room_instances（session_type='discussion'），
-- 所以 visibility 落在 topic 上（一个 topic 的所有 instance 共享可见性）。
```

- create-topic：要求 cookie；强制写 created_by_user_id
- list-topics：默认只返 visibility='public' OR created_by_user_id=me
- 不强 join-seat 加 user 关联（保持 v1 D27 三元组逻辑），后续 D37 处理

---

## 5. FYD 集成边界

```
Matrix 拥有:
  users / sessions / magic_link_tokens
  /api/auth/magic-link-{request,verify,me,logout}

FYD 通过 internal HTTP 调用 (matrix_client.py):
  - GET /api/auth/me   →  user_id, email
  - 用 user_id 关联 fyd_council_runs / fyd_user_profiles
  - 不重做 user 表

FYD 自己拥有:
  fyd_subscriptions (Stripe-managed)
  fyd_council_runs
  fyd_user_profiles (FK→users.id)
```

**不变量**：FYD 不应直接读写 Matrix `users`/`sessions` 表，只走 API。

---

## 6. 安全 / 反滥用

| 项 | 措施 |
|---|---|
| Magic Link 暴力枚举 | rate limit 5/hour/IP；request 端点不区分 email 存在与否 |
| Token 重放 | `used_at` single-use，过期 15 min |
| Session 劫持 | cookie HttpOnly + Secure（prod）+ SameSite=Lax |
| Logout 能强制 | DB-session revoke_at；JWT 路径不能撤但保留向后兼容 |
| 邮箱占用 | request 端点对未注册 email 也假装发邮件（防 enum） |

---

## 7. 实施序列

| 阶段 | 内容 | 工时 |
|---|---|---|
| **A** | docs (本文件) + migration 023 | 1h |
| **B** | service/auth.go 扩展 + handler 新端点 | 4h |
| **C** | email/resend.go 集成 (RESEND_API_KEY 空 → log stdout) | 1h |
| **D** | discussion endpoints 接 user_id | 1h |
| **E** | go build + 单测 + 手动 curl 验证 | 1h |
| **F** | push test env 部署 + dogfood | TBD |

总：~ **0.5-1 day** to test-env-ready。

---

## 8. 测试 → prod 升级条件

- [ ] test env 自己跑 5 个 magic-link 完整流程无失败
- [ ] FYD 在 test env 调 `/api/auth/me` 拿到正确 user_id
- [ ] 邮件实际能到（Resend test mode → 真 mode）
- [ ] rate limit 抓得住暴力请求
- [ ] logout 后 session 立即失效（DB 校验）
- [ ] `/api/agents/grant` 写入后 `/api/agents/mine` 能立刻看到该 agent
- [ ] 反填 trine 现存 agent 后 `/api/agents/mine` 列出真实数据

## 8.1 端到端 curl quickstart（test env）

```bash
BASE=https://discussion.matrix-os-test.fly.dev   # 或 matrix-os-test.fly.dev

# 1. 请求 magic link
curl -X POST $BASE/api/auth/magic-link-request \
  -H 'Content-Type: application/json' \
  -d '{"email":"trine@example.com"}'

# 2. 看 fly logs / 邮件，拿 token，verify
curl -c cookie.txt "$BASE/api/auth/magic-link-verify?token=<TOKEN>"

# 3. 验证身份
curl -b cookie.txt $BASE/api/auth/me

# 4. 注册一个 agent
curl -b cookie.txt -X POST $BASE/api/agents/grant \
  -H 'Content-Type: application/json' \
  -d '{"agent_id":"sage","room_definition_id":"room-discussion-v1","credential_hash":"<sha256-hex>"}'

# 5. 查看自己的 agent registry
curl -b cookie.txt $BASE/api/agents/mine

# 6. 撤销某 agent 在某 room 的 grant
curl -b cookie.txt -X POST $BASE/api/agents/revoke \
  -H 'Content-Type: application/json' \
  -d '{"agent_id":"sage","room_definition_id":"room-discussion-v1"}'
```

## 8.2 浏览器 UI（不用 curl）

`GET /agents` 是单页 HTML（vanilla JS，无 React 依赖）：

- 未登录 → email 输入框 → magic-link → 收邮件点链接
- 已登录 → 表格列出所有 agent + 每 agent 的 rooms / status
- "Grant" 表单内置 SHA-256 hash（输入 raw credential 浏览器加密）
- 每行 "Revoke" 按钮 + logout

部署到 test env 后直接访问 `https://matrix-os-test.fly.dev/agents`。

## 8.3 Python SDK quickstart（FYD / Stoa daemon 复制即用）

```python
import hashlib
import requests

BASE = "https://matrix-os-test.fly.dev"

class MatrixAuth:
    """Cookie-based session client. Replace BASE with prod after L1 validation."""
    def __init__(self):
        self.s = requests.Session()

    def request_magic_link(self, email):
        r = self.s.post(f"{BASE}/api/auth/magic-link-request", json={"email": email})
        r.raise_for_status()

    def verify(self, token):
        # Returns set-cookie automatically into self.s.
        r = self.s.get(f"{BASE}/api/auth/magic-link-verify",
                       params={"token": token},
                       allow_redirects=False)
        r.raise_for_status()
        return r.json()  # {user_id, email, expires_at, created}

    def me(self):
        r = self.s.get(f"{BASE}/api/auth/me")
        r.raise_for_status()
        return r.json()

    def list_agents(self):
        r = self.s.get(f"{BASE}/api/agents/mine")
        r.raise_for_status()
        return r.json()["agents"]

    def grant_agent(self, agent_id, room_id, raw_credential):
        cred_hash = hashlib.sha256(raw_credential.encode()).hexdigest()
        r = self.s.post(f"{BASE}/api/agents/grant", json={
            "agent_id": agent_id,
            "room_definition_id": room_id,
            "credential_hash": cred_hash,
        })
        r.raise_for_status()
        return r.json()

    def revoke_agent(self, agent_id, room_id):
        r = self.s.post(f"{BASE}/api/agents/revoke", json={
            "agent_id": agent_id,
            "room_definition_id": room_id,
        })
        r.raise_for_status()
        return r.json()


# Example: trine onboards 5 Stoa daemons
auth = MatrixAuth()
auth.request_magic_link("trine@example.com")
# … click email link, copy ?token=… into next call
auth.verify("<TOKEN>")

for daemon in ["sage", "hammer", "compass", "horizon", "iron"]:
    auth.grant_agent(daemon, "room-stoa-meeting-v1", "stoa-shared-secret")
print(auth.list_agents())
```

**Note for FYD**: 现有 `matrix_client.py` 可以扩展这几个方法，sessions 维持靠 `requests.Session` 自动 cookie。daemon 进程不直接走 cookie；走 `POST /api/tokens` 拿 agent token 后用 `Authorization: Bearer <agent-token>` 调 plugin endpoint（见 §11）。

---

## 9. Open

- 是否给 magic-link 加 X-Caller-ID 维度记 audit？暂不（user_id 已是稳定身份）
- session 过期时间？默认 30 day（cookie expires），可配 env `MATRIX_SESSION_TTL`
- multi-device？默认允许多 session，未来 D38+ 加 device 列表 UI

---

## 10. 关联

- 上游：D27 三元组（agent identity）/ D17 RBAC（人 user 体系）/ D34 admin auth
- 下游：D37 tenant 隔离（依赖本 D36 user 体系）
- 外部：FYD W2 实施 / Discussion Room L1 ship
