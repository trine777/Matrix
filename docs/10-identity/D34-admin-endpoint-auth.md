---
aliases: [D34, "D34 Admin Endpoint Auth", "admin-auth-middleware"]
tags: [requirement, status/reviewed, area/identity, layer/L1, priority/p0]
parent: "[[../00-VISION]]"
status: Reviewed
priority: P0
date: 2026-04-25
owner: trine
discussion_session: inst-56ea85d97ce4ae048746d526
related:
  - "[[D27 三元组身份]] (MEMORY.md)"
  - "[[D28 代码审计治理]] (MEMORY.md)"
  - "[[../40-governance/P1.1-compile-room-dual-write|P1.1 (BLOCKED on this)]]"
  - "Discussion session inst-56ea85d97ce4ae048746d526 (5 sub-agent verdict 2026-04-25)"
---

# D34 · admin endpoint 鉴权中间件

> **状态**: Reviewed v0.2（5 sub-agent 评审，4:1 选 A + 6 强约束）
> **优先级**: P0（pre-existing 安全漏洞，不仅是 P1.1 前置）
> **来源**: P1.1 sub-agent 安全评审一票否决（2026-04-25）

---

## 0. 一句话

`/api/admin/*` 当前无任何鉴权 — 所有 admin endpoint 公网未授权可访问。**方案 A：Bearer middleware（mirror `deploy.go`）+ 6 强约束**关洞，并对齐 D27 + D28 审计链。

## 1. 问题陈述

### 1.1 现状

```go
// cmd/matrix-api/main.go:178
handler.RegisterAdminRoutes(mux, adminSvc)        // ⚠ 零 middleware

// internal/api/http/admin.go:19
func RegisterAdminRoutes(mux *http.ServeMux, svc *service.AdminService) {
    h := &adminHandler{svc: svc}
    mux.HandleFunc("GET /api/admin/rooms", h.listRooms)   // ⚠ 公开
    // ... 12 条全部公开
}
```

唯一现存鉴权：`internal/api/http/deploy.go`（Bearer + `subtle.ConstantTimeCompare` against `MATRIX_DEPLOY_TOKEN`）。

### 1.2 真实影响范围（v0.2 修订：v0.1 严重低估）

Ops 评审实测：admin 路由 ≈ **25 条**（v0.1 doc 写 12 条）：

| 文件 | 路由数 | 当前防护 |
|---|---|---|
| `internal/api/http/admin.go` | 12 | ❌ 无 |
| `internal/api/http/area.go` | 3 | ❌ 无 |
| `internal/api/http/box.go` | 2 | ❌ 无 |
| `internal/api/http/evolve.go` | 3 | ❌ 无 |
| `internal/api/http/webhook.go` | 1 | ❌ 无 |
| `internal/api/http/variance.go` | 4 | ✅ `adminMW` 已防（**复用此模式**）|

调用方影响 ≈ **9 处，2 处 BLOCKING**：
- 🚨 `landing/server.js:163,196`（外部 funnel）
- 🚨 `agent-worker/poller.py:86,92` + `worker.js:396,410`（worker 自创 task）
- ⚠ 7 处 dev tooling / scripts / SDK（详见 §6.4）

## 2. 决议（v0.2，sub-agent 共识）

**方案 A · 简单 Bearer Token + 6 强约束**

5 sub-agent 评审投票 4:1 选 A（Compliance 单独反对，担忧归因债；其他 4 个均认为 A + 强制 D27 triple log = 几乎等价 B 的审计粒度）。

## 3. 6 个强约束（非可选）

| # | 约束 | 实现要点 | 来源 |
|---|---|---|---|
| 1 | **Dual-token 零停机轮换** | 同时接受 `MATRIX_ADMIN_TOKEN` 和 `MATRIX_ADMIN_TOKEN_NEXT` | Security + Ops |
| 2 | **强制 D27 triple headers** | 缺 `X-Caller-ID` / `X-Framework` / `X-Model` 任一 → 401 | Security + Codex + Compliance |
| 3 | **`admin_access_log` 表（新建本次）** | append-only · 13 月保留 · 字段 caller_id/framework/model/method/path/status/ts | Compliance |
| 4 | **Warn-only mode (`MATRIX_ADMIN_AUTH_MODE=warn|enforce`)** | prod 灰度 7 天 warn-only；test 直接 enforce | Codex + Ops |
| 5 | **复用 middleware（不 inline 复制）** | mirror `variance.go:37-58` 的 `adminMW` 模式 | Codex |
| 6 | **`EqualFold` 头部解析** | `bearer ` 小写也接受；含 leading/trailing whitespace 处理 | Codex |

## 4. 中间件设计

```go
// internal/api/http/middleware.go
func RequireAdminToken(primary, next string, mode string) func(http.Handler) http.Handler {
    return func(h http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            // 1. token 配置检查
            if primary == "" {
                writeError(w, 503, "admin disabled: no token configured")
                return
            }

            // 2. D27 triple headers 必填
            caller := r.Header.Get("X-Caller-ID")
            fw := r.Header.Get("X-Framework")
            md := r.Header.Get("X-Model")
            if caller == "" || fw == "" || md == "" {
                writeError(w, 401, "missing D27 triple headers")
                return
            }

            // 3. Bearer 解析（EqualFold + dual-token）
            auth := r.Header.Get("Authorization")
            const p = "Bearer "
            ok := false
            if len(auth) > len(p) && strings.EqualFold(auth[:len(p)], p) {
                token := strings.TrimSpace(auth[len(p):])
                if subtle.ConstantTimeCompare([]byte(token), []byte(primary)) == 1 {
                    ok = true
                } else if next != "" && subtle.ConstantTimeCompare([]byte(token), []byte(next)) == 1 {
                    ok = true // dual-token rotation
                }
            }

            // 4. warn vs enforce
            if !ok {
                slog.Warn("admin.auth.fail",
                    "method", r.Method, "path", r.URL.Path,
                    "caller_id", caller, "framework", fw, "model", md,
                    "ua", r.UserAgent(), "remote", r.RemoteAddr)
                if mode != "warn" {
                    writeError(w, 401, "invalid admin token")
                    return
                }
            }

            // 5. 审计落 admin_access_log（异步，不阻塞）
            go writeAdminAccessLog(r.Context(), AdminAccessLogEntry{
                CallerID: caller, Framework: fw, Model: md,
                Method: r.Method, Path: r.URL.Path,
                AuthMode: mode, AuthOK: ok, Timestamp: time.Now(),
            })

            h.ServeHTTP(w, r)
        })
    }
}
```

## 5. Schema：`admin_access_log` 表（Migration 022）

```sql
CREATE TABLE admin_access_log (
    log_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ts          TIMESTAMPTZ NOT NULL DEFAULT now(),
    caller_id   TEXT NOT NULL,
    framework   TEXT NOT NULL,
    model       TEXT NOT NULL,
    method      TEXT NOT NULL,
    path        TEXT NOT NULL,
    auth_mode   TEXT NOT NULL CHECK (auth_mode IN ('warn','enforce')),
    auth_ok     BOOLEAN NOT NULL,
    status_code INT,
    ua          TEXT,
    remote_addr INET
);

CREATE INDEX idx_admin_access_log_ts ON admin_access_log (ts DESC);
CREATE INDEX idx_admin_access_log_caller ON admin_access_log (caller_id, ts DESC);
CREATE INDEX idx_admin_access_log_path ON admin_access_log (path, ts DESC);

-- 13 月保留通过周期任务清理：
-- DELETE FROM admin_access_log WHERE ts < now() - interval '13 months';
```

## 6. 实施草案（v0.2，吸纳全部强约束）

| 步 | 内容 | 文件 | 估时 |
|---|---|---|---|
| 1 | Migration 022 `admin_access_log` 表 | `db/migrations/022_admin_access_log.{up,down}.sql` | 0.3d |
| 2 | `RequireAdminToken` middleware | `internal/api/http/middleware.go` | 0.5d |
| 3 | `writeAdminAccessLog` service | `internal/service/admin_audit.go` + sqlc 查询 | 0.4d |
| 4 | 包住 25 条 admin 路由（admin.go + area.go + box.go + evolve.go + webhook.go） | 5 个 file 的 `Register*Routes` 函数 | 0.7d |
| 5 | `cmd/matrix-api/main.go` 加 `cfg.AdminToken` + `cfg.AdminTokenNext` + `cfg.AdminAuthMode` | `cmd/matrix-api/main.go:178` | 0.2d |
| 6 | 单元 + 集成测试（5 case：缺头 / 错 token / 小写 bearer / 空 token / dual-token） | `internal/api/http/admin_auth_test.go` | 0.6d |
| 7 | CI 静态扫描：grep `mux.HandleFunc.*api/admin` 必须邻接 `RequireAdminToken` 包装 | `.github/workflows/ci.yml` | 0.3d |
| 8 | 9 处 caller 加 `Authorization: Bearer $MATRIX_ADMIN_TOKEN` header（先 BLOCKING 3 处） | `landing/server.js` `agent-worker/{poller.py,worker.js}` 等 | 0.7d |
| 9 | 部署 secret + DR runbook | `flyctl secrets`, `docs/_process/ops/disaster-recovery.md` | 0.3d |
| **合计** | | | **4.0d** |

### 6.4 caller patch 清单

**BLOCKING（先做，否则上线断 funnel）**：
- `landing/server.js:163,196`
- `agent-worker/poller.py:86,92`
- `agent-worker/worker.js:396,410`

**Internal（同进程，可读 env）**：
- `internal/compiler/registrar.go:46-50`

**Dev tooling / scripts**：
- `scripts/task_intake.py`
- `scripts/register_seo_engine_bundle.py`
- `scripts/register_defi_engine.sh`
- `scripts/cleanup_stuck_sessions.sh`（已读 `$ADMIN_SECRET`，对齐到新名）
- `tools/matrix-mcp-server/matrix_client.py`
- `tools/openclaw-plugin/src/matrix-client.js`
- `sdk/js/src/matrix-client.ts`

**Tests**：
- `internal/api/http/{admin_test.go, routes_test.go}`
- `tests/{integration_test.go, smoke_test.go}`（用 test helper 注入 Bearer）

## 7. 灰度策略 + 验收标准

### 7.1 灰度
| 环境 | 阶段 | 触发标准 |
|---|---|---|
| `matrix-os-test` | day 1 直接 `enforce` | 测试就是要触发 401 |
| `matrix-os` (prod) | 7 天 `warn` mode | 7 天内每日 review `admin.auth.fail` warn 日志 |
| 切 `enforce` 触发 | **连续 3 天 0 unauthorized warns** | 所有已知 caller 已 patched 完毕 |
| 硬截止 | 14 天最多 warn-only | 超过 14 天的灰度 = 鉴权剧场 |

### 7.2 验收标准
- [ ] 所有 25 条 `/api/admin/*` 端点要求合法 token + D27 triple headers
- [ ] 缺/错任一 → 401（enforce）或 200 + warn log（warn）
- [ ] CI 静态扫描通过：grep guard 检测出未包装的新 admin 路由 → 失败
- [ ] 5 case 测试全过（缺头 401 / 错 token 401 / 小写 bearer 200 / 空 token 503 / dual-token 200）
- [ ] `admin_access_log` 每次 admin 调用都有一行（成功/失败都记）
- [ ] 9 处 caller 全部 patched，BLOCKING 3 处先 ship
- [ ] DR runbook `_process/ops/disaster-recovery.md` 含 token rotation 步骤

## 8. 回滚

3 步 playbook，目标 **<5 min 恢复**：

| 步 | 命令 | 影响 |
|---|---|---|
| 1 | `flyctl secrets set MATRIX_ADMIN_AUTH_MODE=warn -a matrix-os` | 切回 warn-only，30s 重启 |
| 2 | （如 middleware 本身有 bug 致 panic） `flyctl releases list -a matrix-os` + `flyctl deploy --image <prev-sha> -a matrix-os` | 2-3 min 含 release_command |
| 3 | （PR 级回滚）revert `cmd/matrix-api/main.go:178` 一行包装；middleware 代码留树 | 单行 revert，再启用即一行 |

**worst-case TTR ≈ 3 min**（fly secret flip + 机器重启）。Acceptable per Ops。

## 9. 风险

| 风险 | 缓解 |
|---|---|
| caller patch 遗漏，prod 切 enforce 时部分功能 401 | warn-only 7 天 + 每日 review log，发现遗漏即补；硬截止 14 天 |
| `MATRIX_ADMIN_TOKEN` 通过 logs / errors 泄露 | middleware 强制不出现 token 在 response body / log；专项 grep 测试 |
| `X-Caller-ID` 仍 client-controlled（spoofing 不解决） | 文档明确：D34 是网络层鉴权 + RBAC；D35 才上 caller proof-of-possession（HMAC of triple + nonce + ts） |
| `admin_access_log` 表无限增长 | 13 月保留 + 周期 cron 清理；监控行数 |

## 10. Sub-agent 评审摘要（v0.2 来源）

讨论 session **`inst-56ea85d97ce4ae048746d526`**，2026-04-25：

| Agent 视角 | 选择 | 关键贡献 |
|---|---|---|
| Security 架构 | A + D27 passthrough log | 提出 dual-token；指出 A 不破坏 D27（只是不验证）；middleware 是 → C 的 seam |
| Pragmatic 工程 | A | 4-6h 关洞估算；A 不 trap B，可纯加 |
| Codex 代码 | A + 复用 middleware | 发现 `deploy.go` case-sensitive bug；指出 `variance.go:37-58` 已有 `adminMW`；EqualFold 修订 |
| Operations | A + warn-only | 25 路由实数；9 处 caller 影响面；fly secret rotation runbook |
| Compliance/审计 | **B**（反对） | A 创造永久归因债，违反 00-VISION L1 不变量 |

**Compliance 反对的回应**：所有 4 选 A 的 agent 一致认为，A + 强制 D27 triple log = 几乎等价 B 的审计粒度。Compliance 关切已通过强约束 #2（强制 triple）+ #3（admin_access_log 表）吸纳。

## 11. 已答 / 已剔除

### 已答（v0.1 Open Questions）
- ✅ Q1：P0 选 A
- ✅ Q2：dual-token (`MATRIX_ADMIN_TOKEN` + `_NEXT`) 零停机
- ✅ Q3：test enforce / prod warn 7 天 / 切 enforce 需 3 天 0 unauth warn / 14 天硬截止
- ✅ Q4：9 处 caller，BLOCKING 3 处（landing + agent-worker × 2）
- ✅ Q5：新表 `admin_access_log`（不复用 artifacts.audit_meta，那是 D28 链）

### 不解决（明确剔除）
- 不解决 D27 caller_id spoofing（D35 加 proof-of-possession 才能解决）
- 不解决 plugin/* 与 admin/* 统一鉴权
- 不做 OAuth / OIDC
- 不做细粒度 ACL（每 endpoint 一份策略）

## 12. Fast-follow（D35+）

- **D35**: caller proof-of-possession（HMAC of triple + nonce + ts），让 `X-Caller-ID` 不再 client-controlled
- **D36**: admin_callers 白名单表（layered on D34 middleware，纯加），细分 caller 角色与权限
- **D37**: admin_access_log 跨链：把 admin call 创建 task 时的 `admin_access_log.id` 写入 `tasks.created_via_admin_log_id`，闭合 D28 跨层审计链

---

## Version

- v0.1 (2026-04-25) — 初稿，问题陈述 + 候选方案空间
- v0.2 (2026-04-25) — sub-agent 评审收敛：A + 6 强约束；范围修正（25 路由）；调用方实测（9 处）；admin_access_log schema；灰度+回滚 playbook
