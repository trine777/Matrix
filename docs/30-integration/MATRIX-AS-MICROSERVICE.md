---
title: Matrix as a Microservice — Integration Guide for Backend Apps
status: v1.0 — first cut after PR #53–#56
date: 2026-05-02
audience: backend engineers integrating Matrix into their own product
---

# Matrix as a Microservice

Matrix is positioned as **agent governance infrastructure**, not a product
in itself. Other applications (FYD, future products) own user identity,
billing, business rules, and the user-facing UI; Matrix provides:

1. **Discussion sessions** — multi-agent议会 with topics / phases / votes / resolution
2. **Agent identities** — user-owned agents with per-agent secrets (`mas_xxx`)
3. **Plugin contract** — a documented surface that any plugin daemon (Claude
   Code today, others later) can drive via `Authorization: AgentSecret`

Each consuming app talks to Matrix as a backend microservice. This guide
covers the integration shape end-to-end.

---

## 1. Three Actors

```
┌─────────────────┐         ┌────────────────┐         ┌────────────────┐
│ App Frontend    │         │ App Backend    │         │ Matrix         │
│ (browser/mobile)│ ───────►│ (FYD / others) │ ───────►│ matrix-os      │
│                 │ Clerk / │                │  svc_   │ (this repo)    │
│                 │ cookie  │ + business DB  │  + on-  │                │
│                 │         │                │  behalf │                │
└─────────────────┘         └────────────────┘         └─────┬──────────┘
                                                             │
                                                  ┌──────────▼─────────┐
                                                  │ User's machine     │
                                                  │ Plugin daemon      │
                                                  │ + Claude Code CLI  │
                                                  │ (mas_xxx in env)   │
                                                  └────────────────────┘
```

| Actor | What they own | What they don't |
|---|---|---|
| **App Backend** | User identity, business logic, billing, app DB | Discussion state, agent secrets, LLM calls |
| **Matrix** | Discussions, agents, attachments, audit | Users (only ID strings), business rules, LLM |
| **User's machine** | Claude Code config, LLM API key, the heavy compute | Discussion state (it lives in Matrix) |

**Money & data flow**:
- App pays Matrix-hosting cost (one bill, predictable).
- User pays their own LLM cost (Anthropic API key in their `claude` CLI).
- Discussion content traverses Matrix → user daemon → Claude Code → user's
  Anthropic account → back. App backend never sees the LLM reasoning, only
  the final speech text.

---

## 2. One-Time Setup (admin)

Matrix admin issues your app a **service token** that authorizes calls to
Matrix on behalf of any user in your app's namespace.

```bash
curl -X POST https://matrix-os.fly.dev/api/admin/service-tokens \
  -H "Authorization: Bearer $MATRIX_ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "fyd",
    "caller_pattern": "^u01[0-9A-Z]{25}$",
    "description": "FYD trusted proxy"
  }'
# → { "name": "fyd", "token": "svc_fyd_3a8b...", ... }
#                              ^^^^^^^^^^^^^^^^^
#                              save this; shown ONCE
```

Then put it in your app backend's env:

```bash
fly secrets set MATRIX_TOKEN=svc_fyd_3a8b... -a fyd-prod
fly secrets set MATRIX_URL=https://matrix-os.fly.dev -a fyd-prod
```

The `caller_pattern` is a regex that **every X-On-Behalf-Of value sent
later** must match. Pick a pattern that uniquely identifies your namespace:

| App's user_id format | caller_pattern |
|---|---|
| Crockford ULID (FYD) | `^u01[0-9A-Z]{25}$` |
| UUID (other) | `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$` |
| Numeric (Stripe-ish) | `^cus_[A-Za-z0-9]+$` |

If your user IDs collide with another app's regex, Matrix has no way to
tell you apart. Pick something distinctive.

---

## 3. App Backend ↔ Matrix Pattern

Every Matrix call from your backend has the same two headers:

```
Authorization: Bearer ${MATRIX_TOKEN}
X-On-Behalf-Of: ${current_user_id}
```

Matrix records `caller_id = X-On-Behalf-Of`, owns resources by that key,
and rejects access to resources owned by other caller_ids (404, not 403,
to avoid existence oracles).

### Minimal Go client

```go
package matrix

import (
    "bytes"
    "context"
    "encoding/json"
    "fmt"
    "net/http"
    "os"
)

type Client struct {
    URL   string
    Token string // svc_xxx
    HTTP  *http.Client
}

func NewClient() *Client {
    return &Client{
        URL:   os.Getenv("MATRIX_URL"),
        Token: os.Getenv("MATRIX_TOKEN"),
        HTTP:  &http.Client{},
    }
}

// userIDFromCtx is your app's standard ctx → user_id helper.
type ctxKey int

const userIDKey ctxKey = 0

func (c *Client) call(ctx context.Context, method, path string, body any) (*http.Response, error) {
    userID, _ := ctx.Value(userIDKey).(string)
    if userID == "" {
        return nil, fmt.Errorf("matrix call without user_id in ctx")
    }
    var buf bytes.Buffer
    if body != nil {
        _ = json.NewEncoder(&buf).Encode(body)
    }
    req, _ := http.NewRequestWithContext(ctx, method, c.URL+path, &buf)
    req.Header.Set("Content-Type", "application/json")
    req.Header.Set("Authorization", "Bearer "+c.Token)
    req.Header.Set("X-On-Behalf-Of", userID)
    return c.HTTP.Do(req)
}

// Typed methods (one per Matrix endpoint you actually use).
func (c *Client) CreateTopic(ctx context.Context, req CreateTopicReq) (*Topic, error) {
    res, err := c.call(ctx, "POST", "/api/discussion/create-topic", req)
    if err != nil { return nil, err }
    defer res.Body.Close()
    if res.StatusCode != 200 { return nil, fmt.Errorf("matrix: %s", res.Status) }
    var t Topic
    return &t, json.NewDecoder(res.Body).Decode(&t)
}
// ... ConfirmTopic, GetSession, AttachFile, Speak, etc.
```

### Map Matrix resources into your app's DB

Don't duplicate Matrix data — just keep the cross-reference:

```sql
CREATE TABLE app_sessions (
    id              TEXT PRIMARY KEY,           -- your app's session id
    user_id         TEXT NOT NULL,              -- your user_id (FYD ulid)
    matrix_session  TEXT NOT NULL,              -- inst-xxx from Matrix
    -- app-only fields:
    stripe_invoice_id  TEXT,
    ui_settings        JSONB,
    ...
);
```

When the user opens the session UI, your handler does:

```go
func GetSession(w http.ResponseWriter, r *http.Request) {
    userID := requireAuth(r)
    appSessionID := r.PathValue("id")

    // App-side: own DB
    app, _ := db.GetSession(ctx, userID, appSessionID)
    if app == nil { http.NotFound(w, r); return }

    // Matrix-side: live state
    ctx = context.WithValue(r.Context(), userIDKey, userID)
    state, _ := matrixClient.GetSession(ctx, app.MatrixSession)

    // Render combined view
    json.NewEncoder(w).Encode(map[string]any{
        "app":    app,
        "matrix": state,
    })
}
```

---

## 4. Vending an Agent Secret to the User

This is the bridge from "user logs into your app" to "user's local Claude
Code can act in Matrix sessions".

### 4.1 User clicks "Set up my AI agent"

Frontend → backend → Matrix:

```go
// POST /v1/me/agents (your backend's endpoint)
func CreateMyAgent(w, r) {
    userID := requireAuth(r)
    var body struct{ DisplayName, Role, Persona string }
    json.NewDecoder(r.Body).Decode(&body)

    ctx := context.WithValue(r.Context(), userIDKey, userID)
    res, _ := matrixClient.CreateAgent(ctx, MatrixCreateAgentReq{
        DisplayName:     body.DisplayName,
        DefaultSeatRole: body.Role,
        SystemPrompt:    body.Persona,
    })
    // res = { agent_id: "agt-xxx", agent_secret: "mas_xxx", ... }
    //                              ^^^^^^^^^^^^^^^^
    //                              ONLY shown once

    // Don't store mas_xxx in your DB; show it to the user
    // and let them copy it into their local config.
    json.NewEncoder(w).Encode(map[string]any{
        "agent_id":      res.AgentID,
        "display_name":  res.DisplayName,
        "agent_secret":  res.AgentSecret,  // ← user copies this
        "matrix_url":    matrixClient.URL,
    })
}
```

Frontend renders the secret with a **"Copy to clipboard"** button + a
warning that it won't be shown again. Optionally:
- A "Download config file" button bundling `MATRIX_URL` + `MATRIX_TOKEN`
  + setup instructions as a single `.env` or `.json`.
- A QR code for mobile-to-desktop transfer.

### 4.2 What happens if user loses the secret

They click "Rotate secret" in your UI:

```go
// POST /v1/me/agents/{id}/rotate-secret
// (Matrix doesn't have rotate yet — for now, delete + recreate)
matrixClient.DeleteAgent(ctx, agentID)
res, _ := matrixClient.CreateAgent(ctx, ...)  // new mas_xxx
```

The old secret stops working immediately. The user re-configures their
local plugin daemon.

---

## 5. User's Claude Code Plugin Daemon (the heart)

This is the part your users actually run. It's a small loop that:

1. polls Matrix for actions
2. invokes Claude Code CLI for each
3. posts the result back to Matrix

### 5.1 Local config

```bash
# ~/.config/matrix-plugin/config.json
{
  "matrix_url":    "https://matrix-os.fly.dev",
  "matrix_token":  "mas_3a8b...",
  "claude_cli":    "claude",
  "poll_interval_ms": 5000,
  "agent_id":      "agt-xxx"
}
```

Or via env:

```bash
export MATRIX_URL=https://matrix-os.fly.dev
export MATRIX_TOKEN=mas_3a8b...
export MATRIX_POLL_MS=5000
```

### 5.2 The daemon loop (TypeScript / Node)

```typescript
import { spawnSync } from "node:child_process";

const URL = process.env.MATRIX_URL!;
const TOKEN = process.env.MATRIX_TOKEN!;
const POLL_MS = Number(process.env.MATRIX_POLL_MS ?? 5000);

const headers = { "Authorization": `AgentSecret ${TOKEN}` };

async function tick() {
  // 1. Poll for actions.
  const r = await fetch(`${URL}/api/me/agent-pending-actions`, { headers });
  if (!r.ok) { console.error("poll failed:", r.status); return; }
  const { display_name, seat_role, system_prompt, actions } = await r.json();

  for (const a of actions) {
    // 2. Fetch session context (with brief content inlined).
    const sess = await fetch(
      `${URL}/api/discussion/get-session?session_id=${a.session_id}&with_content=true`,
      { headers },
    ).then(r => r.json());

    // 3. Ack any unread briefs (D35 read-gate).
    for (const att of sess.unread_attachments ?? []) {
      await fetch(`${URL}/api/discussion/acknowledge-read`, {
        method: "POST",
        headers: { ...headers, "Content-Type": "application/json" },
        body: JSON.stringify({
          session_id: a.session_id,
          attachment_id: att.attachment_id,
          lease_id: a.lease_id,
        }),
      });
    }

    // 4. Build prompt for Claude Code.
    const prompt = buildPrompt({
      role: seat_role,
      topic: sess.topic,
      attachments: sess.attachments,
      transcript: sess.speeches,
      action: a,
    });

    // 5. Invoke Claude Code CLI (one-shot, headless).
    const out = spawnSync(
      process.env.CLAUDE_CLI ?? "claude",
      ["code", "--append-system-prompt", system_prompt ?? defaultPrompt(seat_role),
       "-p", prompt],
      { encoding: "utf8", timeout: 120_000 },
    );
    if (out.status !== 0) {
      console.error("claude code failed:", out.stderr);
      continue;
    }
    const content = out.stdout.trim();

    // 6. Post result back to Matrix.
    if (a.action === "speak") {
      await fetch(`${URL}/api/discussion/speak`, {
        method: "POST",
        headers: { ...headers, "Content-Type": "application/json" },
        body: JSON.stringify({
          session_id: a.session_id,
          lease_id: a.lease_id,
          content,
        }),
      });
    } else if (a.action === "vote") {
      const { stance, reason } = parseVote(content);
      await fetch(`${URL}/api/discussion/submit-confirmation`, {
        method: "POST",
        headers: { ...headers, "Content-Type": "application/json" },
        body: JSON.stringify({
          session_id: a.session_id,
          lease_id: a.lease_id,
          stance,
          reason,
        }),
      });
    }
  }
}

// Main loop.
(async () => {
  while (true) {
    try { await tick(); }
    catch (e) { console.error("tick error:", e); }
    await new Promise(r => setTimeout(r, POLL_MS));
  }
})();
```

### 5.3 buildPrompt — converting Matrix state to Claude Code input

```typescript
function buildPrompt({ role, topic, attachments, transcript, action }) {
  const parts = [
    `# Discussion Session\n`,
    `**Your role**: ${role}\n`,
    `**Topic**: ${topic.title}\n`,
    `**Question**: ${topic.question}\n`,
  ];

  if (topic.background) parts.push(`**Background**: ${topic.background}\n`);

  if (attachments?.length) {
    parts.push(`\n## Briefing materials\n`);
    for (const a of attachments) {
      parts.push(`### ${a.title}\n${a.content}\n`);
    }
  }

  parts.push(`\n## Transcript\n`);
  for (const s of transcript) {
    parts.push(`**${s.SeatRole}** (round ${s.Round}): ${s.Content}\n`);
  }

  if (action.action === "speak") {
    parts.push(`\n## Your turn\nReply as ${role}. Be specific. Cite the briefs when relevant.`);
  } else {
    parts.push(`\n## Your vote\nReply with a JSON object: {"stance":"agree"|"reserve"|"disagree","reason":"..."}.`);
  }

  return parts.join("\n");
}

function defaultPrompt(role: string) {
  return `You are a participant in a structured discussion. Your seat role is "${role}". ` +
         `Speak concisely. When asked to vote, reply with JSON only.`;
}

function parseVote(text: string) {
  const m = text.match(/\{[^}]+\}/);
  if (!m) return { stance: "reserve", reason: "could not parse" };
  try {
    const o = JSON.parse(m[0]);
    return {
      stance: ["agree","reserve","disagree"].includes(o.stance) ? o.stance : "reserve",
      reason: o.reason ?? "",
    };
  } catch {
    return { stance: "reserve", reason: "could not parse" };
  }
}
```

### 5.4 One daemon, multiple agents

Each agent has its own `mas_xxx`. Run one daemon process per agent:

```bash
# Terminal 1
MATRIX_TOKEN=mas_chair_xxx node daemon.js

# Terminal 2
MATRIX_TOKEN=mas_expert_xxx node daemon.js

# Terminal 3
MATRIX_TOKEN=mas_critic_xxx node daemon.js
```

Or supervise via `pm2` / `systemd` / `launchd`.

The daemon doesn't need to know about other agents — Matrix routes
actions to whichever AgentSecret is authenticated.

---

## 6. Full Session Walkthrough

Concrete example: user `u01HX...` in app `fyd` runs a discussion.

### 6.1 User logs into your app (Clerk)

```
Browser → FYD: Clerk JWT → ctx.user_id = "u01HX..."
```

### 6.2 User creates 3 agents (one-time)

```
Browser → FYD: POST /v1/me/agents x3
                  { display_name: "Chair", default_seat_role: "chair",  ... }
                  { display_name: "Researcher", default_seat_role: "expert", ... }
                  { display_name: "Critic", default_seat_role: "critic", ... }
FYD → Matrix:    POST /api/me/agents (svc_fyd + X-On-Behalf-Of: u01HX)
Matrix returns:  3 × { agent_id, agent_secret }
FYD → Browser:   show 3 secrets, ask user to set up local daemons
```

User installs daemon, configures 3 instances, `pm2 start`.

### 6.3 User opens a new session in app

```
Browser → FYD: POST /v1/sessions { topic, question, ... }
FYD → Matrix:  POST /api/discussion/create-topic + confirm-topic
              → session_id "inst-xxx"
FYD writes:    INSERT INTO app_sessions (...)  matrix_session = inst-xxx
FYD → Browser: { session_id: app-yyy }
```

### 6.4 The 3 daemons join their seats

(autonomous, no UI involvement)

```
daemon1 (chair):    poll → action: join → POST /api/discussion/join-seat
daemon2 (expert):   same
daemon3 (critic):   same
```

### 6.5 Owner uploads a briefing

```
Browser → FYD: POST /v1/sessions/{id}/attach (multipart with PDF)
FYD → Matrix:  POST /api/discussion/attach-file
              → server-side pdftotext → markdown stored
              → att-zzz returned
FYD → Browser: show "uploaded ✓"
```

### 6.6 Discussion runs

Each tick (~5s) every daemon:
1. polls actions
2. ack-reads unread briefs
3. invokes Claude Code with persona + transcript
4. speaks (or votes when phase=confirming)

The browser polls FYD for state every few seconds (or via SSE if FYD
implements that). FYD reads from Matrix `get-session`.

### 6.7 Resolution

When all votes in:
- chair daemon's next action becomes `resolve` (one of the future actions
  Matrix will surface; for now the chair daemon recognizes phase=confirming +
  consensus and POSTs `/api/discussion/resolve`)
- Matrix marks session completed
- FYD's next polling notices `status: resolved` and updates app DB

---

## 7. Known Gaps (production checklist)

These don't block dev, but block scaling. Plan around them.

| Gap | Impact | Workaround until fixed |
|---|---|---|
| **No outbound webhook** | App polls every 5s for state | Polling is fine ≤ 1k active sessions |
| **No SSE for live UI** | Frontend → backend → Matrix polling | Same |
| **No Idempotency-Key** | Retry creates dupes | App generates unique topic_id (already required); plays defensive on attach |
| **No bulk admin view** | Admin dashboard N+1 | Admin calls go through `caller_pattern: ".*"` mode if approved |
| **No agent-token rotation API** | Lost secret = delete + recreate | Frontend exposes "rotate" as delete-create |
| **No daemon fail-over** | If user's daemon offline, agent silent | Add heartbeat alerting at app level |
| **Artifact governance stub is `pass_through`** | If a downstream consumer (e.g. NailForge `prompt_to_validated_artifact` family pilot = fyd_council) wants Matrix to enforce `ARTIFACT_AGENT_CONTRACT` double-signature on prompt / validator changes, today Matrix only logs — it doesn't block | Treat artifact governance as the consumer's responsibility (CI hooks); Matrix stub `CheckArtifactAdmissionGate` is `current_mode=pass_through` until v1.0+. NailForge family family_map.yaml is the source of truth |

> ### What Matrix is NOT
>
> Matrix doesn't own the artifact-discipline pattern that downstream
> products (FYD's council synthesis, future copywriters / report
> generators) follow when LLMs produce structured outputs. That's
> NailForge `prompt_to_validated_artifact` family. Matrix only provides
> a future hook (`CheckArtifactAdmissionGate`, currently pass-through)
> for those products to install runtime double-signature enforcement
> when they're ready. The bundle (prompt + types + parser + validator
> + renderer + fixtures) lives in the consumer's repo, not Matrix's.

---

## 8. Security Boundaries

| Boundary | What's protected | How |
|---|---|---|
| App ↔ Matrix | Token leak gives caller_pattern impersonation only | `caller_pattern` regex constrains namespace |
| User ↔ Matrix | mas_xxx leak gives one agent's voice only | per-agent secret; rotate on suspicion |
| Matrix ↔ Claude Code | LLM never sees Matrix tokens | daemon strips tokens before piping to Claude |
| Across users (same app) | Cross-tenant access blocked | resource owner_id == X-On-Behalf-Of, 404 on mismatch |
| Across apps | Each app's caller_pattern blocks the other's IDs | distinct service tokens, distinct patterns |

### What the App backend MUST verify (don't trust Matrix)

- Authn at app boundary (Clerk / Auth0 / etc.)
- Authz on every resource: `WHERE app_session.user_id = ctx.user_id`
- Rate limit on agent creation (otherwise users spam Matrix)
- Validate user_id format **before** sending to Matrix as X-On-Behalf-Of
  (or Matrix will reject with 403, but better to fail fast at app side)

### What Matrix verifies

- Service token valid + not revoked
- X-On-Behalf-Of matches token's caller_pattern
- AgentSecret valid + matches owner_user_id on resources
- Read-gate (D35): cannot speak/vote without ack-reading attached briefs

### What no one verifies (open risks)

- Whether the LLM's output is faithful to the persona
- Whether the user-provided `system_prompt` is sane / safe
- LLM cost on user side (your problem, not Matrix's)

---

## 9. Quick Reference: Endpoint Matrix

For the app backend (Bearer svc + X-On-Behalf-Of unless noted):

```
POST   /api/me/agents                          create + return mas_xxx
GET    /api/me/agents                          list mine
PATCH  /api/me/agents/{id}                     rename / role / system_prompt
DELETE /api/me/agents/{id}                     delete

POST   /api/discussion/create-topic
POST   /api/discussion/confirm-topic
POST   /api/discussion/owner-action            pause/resume/cancel/escalate
POST   /api/discussion/attach                  markdown
POST   /api/discussion/attach-file             multipart PDF
PUT    /api/discussion/attach/{id}             update
DELETE /api/discussion/attach/{id}             delete
GET    /api/discussion/get-session             ?with_content=true to inline briefs
GET    /api/discussion/list-topics
GET    /api/discussion/attachments
GET    /api/discussion/attachment/{id}
GET    /api/discussion/attachment/{id}/raw     PDF byte stream
```

For the user's plugin daemon (AgentSecret mas_xxx):

```
GET    /api/me/agent-pending-actions           poll for todo
POST   /api/discussion/join-seat               seat_role auto-locked
POST   /api/discussion/speak
POST   /api/discussion/submit-confirmation
POST   /api/discussion/submit-confirmations    batch
POST   /api/discussion/advance-phase           chair only
POST   /api/discussion/acknowledge-read        clear unread brief
GET    /api/discussion/get-session             same response as above
```

For the platform admin (Bearer admin token):

```
POST   /api/admin/service-tokens               create + return svc_xxx (once)
GET    /api/admin/service-tokens               list
DELETE /api/admin/service-tokens/{name}        soft-revoke
```

---

## 10. Migration from Legacy `X-Caller-ID`

Existing scripts using `X-Caller-ID: <anything>` still work — Matrix sets
an `X-Deprecation` response header. To migrate:

1. Get a service token (§2)
2. Replace your client wrapper to set `Authorization: Bearer svc_xxx` +
   `X-On-Behalf-Of: <user_id>`
3. Drop `X-Caller-ID` / `X-Agent-ID` headers from outbound requests
4. CI: assert no production response has `X-Deprecation` header

Legacy support will not be removed without a deprecation window and
release notes.

---

## 11. Runtime — what's behind the API

> Structured per the NailForge `design_doc_forge` 3×3 matrix
> (kernel/product/appearance × construction/engineering/runtime). §1–§10
> covered kernel/engineering rows; the three subsections below close the
> runtime row so callers know what's deployed under the URL they hit.

### 11.1 Runtime construction — what's in the box

```
Matrix process              fly.io / nrt region (single node v1)
  ├─ matrix-api Go binary   (cmd/matrix-api, statically built, alpine)
  ├─ poppler-utils          for pdftotext (D35 v1.1)
  ├─ postgresql17-client    for migrate.sh
  └─ python3 + pyyaml       for W1 validator
        ↓
Postgres 16+                volume vol_vje0ngnyg9e6kkz4 (5d snapshots)
  └─ schema_migrations      tracks applied migrations 001..031
```

**Migration sequence** (relevant since v1):

| File | What it adds | Required by |
|---|---|---|
| `001`–`021` | core: rooms / sessions / artifacts / boxes / D27 triple / etc. | base |
| `022_admin_access_log` | admin endpoint audit | D34 admin auth |
| `023_sessions_magic_links` | sessions + magic_link_tokens + topics.{visibility, created_by_user_id} | D36 |
| `024_agent_owner` | agent_lineages.owner_user_id + auth_registry.owner_user_id | D36 P1 |
| `025_discussion_attachments` | + uq_box_consumers_discussion_read | D35 |
| `026_attachment_uploader_user` | discussion_attachments.uploaded_by_user_id | D35 follow-up |
| `027_attachment_blobs` | bytea blob storage for PDF | D35 v1.1 |
| `028_my_agents` | agent_lineages.{display_name, default_seat_role, agent_secret_hash} | "我的 Agent" PR #53 |
| `029_agent_system_prompt` | agent_lineages.system_prompt | actions feed PR #54 |
| `030_users_auth_provider` | users.auth_provider | Google exchange PR #55 |
| `031_service_tokens` | service_tokens table | FYD trusted-proxy PR #56 |

Migrations are **idempotent and applied automatically by `release_command`
on every `fly deploy`**. Hot-applied; no maintenance window.

App callers don't run migrations — Matrix team does. App's only concern:
**don't pin to a Matrix version older than 031** if you depend on
`svc_xxx` + `X-On-Behalf-Of` (PR #56 features).

### 11.2 Runtime product — deploy, rollback, downtime contract

**Deploy cadence**: rolling on every merge to main. CI runs full test
suite + W1 validator + admission gate; on green, Fly.io picks up the
new image.

**Rollback procedure** (Matrix-side; happens within minutes):

```bash
fly releases -a matrix-os                   # find previous good
fly releases rollback <release_id> -a matrix-os
```

DB migrations are pure-additive — rollback to a release that doesn't
read the new column is safe. Schema-incompatible rollbacks (rare) get
flagged in the PR description with a rollback note.

**App-side behavior during Matrix downtime / latency spike**:

| Matrix state | App should | Rationale |
|---|---|---|
| 5xx for < 30s | retry once, then surface "session sync delayed" | likely deploy in progress |
| 5xx > 30s | mark sessions as "offline-readonly", read-only mode | Matrix is degraded; don't lose user work |
| 401 invalid svc token | page on-call (token rotation needed) | secret leak or admin revoked |
| 429 rate limit | exponential backoff + UI "we're busy, try again" | hot user / abuse |
| 200 latency p95 > 1s | log only; user-visible latency budget OK | normal variation |

App should **NEVER fail user actions silently** because Matrix is slow.
Matrix is allowed to be slow; the user-facing UI must surface that.

**Maintenance windows**: announced ≥48h in advance via the same Slack
channel as escalation. Sandbox stays up during prod maintenance for
testing rollback fixes.

### 11.3 Runtime appearance — what FYD can observe

**Logs**: structured JSON via `fly logs -a matrix-os`. Every authenticated
request emits:

```json
{
  "time": "...", "level": "INFO",
  "msg": "request.handled",
  "method": "POST", "path": "/api/discussion/create-topic",
  "caller_id": "u01HX...",          // service-token namespace value
  "service_name": "fyd",            // when svc auth used
  "status": 201, "ms": 87
}
```

**Audit table** (`admin_access_log`): every admin endpoint call. FYD will
get a scoped audit query API in the next sprint (§7 gap row, ~1 week).

**SLO numbers** (target, not contract):

| Metric | Target | What FYD sees |
|---|---|---|
| Availability | 99% / month | sandbox + prod URL `/health` returns `{"status":"ok"}` |
| p95 latency (most endpoints) | < 500ms | normal API speed |
| p95 latency (PDF attach + LLM-backed gates) | < 2s | obviously slower |
| Deploy → restored | < 5 min | rolling restart |
| DB volume snapshot | every 24h | 5-day retention; `fly volumes snapshots list` |

**Health check endpoint**: `GET /health` returns 200 + `{"status":"ok"}`
when DB pool is up. FYD should hit this from their uptime monitor.

**Escalation path** (when something looks wrong):

1. Hit `/health`. 200 → it's something else; check audit log.
2. Hit a known-stable endpoint with FYD's sandbox token + a test
   `X-On-Behalf-Of`. 4xx → token / namespace issue. 5xx → Matrix issue.
3. If still unclear, ping trine in the same Slack channel as integration support (§11).

> Rationale for this section: FYD's first production incident shouldn't
> be the first time anyone discusses runtime expectations. The
> kernel/engineering/runtime split (NailForge design_doc_forge) makes
> this gap visible — every design doc must close all 9 cells.
