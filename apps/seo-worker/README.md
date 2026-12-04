> **位置变更（2026-12-04）**：本目录原为仓库根目录的 `agent-worker/`，已移入 `apps/`。
> 它是用 Matrix 做的一个**示例应用**（SEO 文章生成），不属于治理运行时；
> `docs/10-identity/D34-admin-endpoint-auth.md` 中的旧路径即指此处。

# Matrix Agent Worker

Contract-driven AI agent that executes Matrix room tasks via Kimi k2.5 with web search.

## Architecture

```
Matrix (Go/PostgreSQL)          Agent Worker (Node.js)           Kimi k2.5 (LLM)
┌──────────────────┐           ┌───────────────────┐           ┌──────────────┐
│ Room definitions │           │                   │           │              │
│ Node contracts   │──read────▶│  Read contract    │           │              │
│ Skill prompts    │           │  Build prompt     │──call────▶│  Web search  │
│ Quality gates    │           │  Parse response   │◀─result──│  Generate    │
│ Lifecycle mgmt   │◀─submit──│  Submit artifact   │           │              │
└──────────────────┘           │  Handle retry     │           └──────────────┘
                               └───────────────────┘
```

**Matrix** defines WHAT to do (room → nodes → skills → gates).
**Agent** decides HOW to do it (read contract, call LLM, adapt on failure).
**Kimi** does the WORK (search, generate, cite).

## Features

### Contract-Driven Execution
Agent reads skill prompts from Matrix contract — works with ANY room, not just SEO.
No hardcoded domain knowledge in the agent.

### Two-Step Article Writing
1. **Search**: Call Kimi with `$web_search` to collect real sources (15+ URLs)
2. **Write**: Call Kimi WITHOUT web search, feeding collected sources as context
   - This solves the token budget problem: search eats tokens, leaving too few for writing

### Adaptive Retry
When quality gate rejects an article, failure reasons are fed back to the LLM:
- `min_word_count` → "Article TOO SHORT. Write at least 3000 words."
- `section_missing` → "MISSING ## HEADINGS. Include at least 6."
- `empty_content` → "Content too generic. Add specific data and citations."

### Skip LLM for Non-Creative Nodes
- `content-optimize`: Pass-through upstream article (~2s vs ~60s)
- `deliver`: Submit metadata only (~1s vs ~30s)

### Batch Execution with Concurrency
```bash
node worker.js --batch task-1 task-2 task-3 task-4 task-5
```
Runs tasks in parallel with configurable concurrency (default: 2).
Staggered starts (2s gap) to avoid rate limits.

### Poll Mode (Auto-Trigger)
```bash
node worker.js --poll
```
Watches landing server for:
- `paid` orders → executes immediately
- `revision_requested` orders → creates revision task with feedback + previous article

## Usage

### Single Task
```bash
MATRIX_API=https://matrix-os.fly.dev \
KIMI_API_KEY=sk-xxx \
node worker.js <task_id>
```

### Batch
```bash
MATRIX_API=https://matrix-os.fly.dev \
KIMI_API_KEY=sk-xxx \
CONCURRENCY=3 \
node worker.js --batch task-1 task-2 task-3
```

### Poll (Production)
```bash
MATRIX_API=https://matrix-os.fly.dev \
KIMI_API_KEY=sk-xxx \
LANDING_API=https://windborne-landing.fly.dev \
ADMIN_TOKEN=xxx \
POLL_INTERVAL=30 \
node worker.js --poll
```

## Env Vars

| Var | Default | Description |
|-----|---------|-------------|
| `MATRIX_API` | `https://matrix-os.fly.dev` | Matrix API URL |
| `KIMI_API_KEY` | — | Moonshot API key (required) |
| `AGENT_ID` | `agent-seo-writer` | Agent identity |
| `AGENT_CRED` | `seo-writer-hash` | Agent credential |
| `ROOM_ID` | `room-seo-engine-v1` | Room definition |
| `CONCURRENCY` | `2` | Max parallel tasks |
| `LANDING_API` | `https://windborne-landing.fly.dev` | Landing server (poll mode) |
| `ADMIN_TOKEN` | — | Admin token for orders API |
| `POLL_INTERVAL` | `30` | Seconds between polls |

## Performance

| Metric | Value |
|--------|-------|
| Single article | ~5 min |
| Batch of 5 (concurrency=2) | ~14 min |
| Quality gate pass rate | ~80% first attempt |
| Citations per article | 18-37 (real URLs from web search) |
| Kimi API calls per article | 3 (keyword search + source search + write) |

## Known Issues

1. **Kimi rate limit**: 429 at high concurrency. Handled with exponential backoff (15/30/45s).
2. **Topic drift**: Kimi occasionally ignores the topic. Needs prompt strengthening.
3. **Citation consistency**: Some articles get 0 citations when Kimi ignores the research data.
   Mitigation: adaptive retry with explicit "cite or rejected" instruction.
4. **Python agent (agent.py)**: SSL errors with Python 3.9/LibreSSL. Use Node.js worker instead,
   or upgrade to Python 3.13 (installed via brew).

## Files

- `worker.js` — Main agent (Node.js, production-ready)
- `agent.py` — LangGraph agent (Python, experimental, SSL issues on macOS)
- `poller.py` — Python poller (replaced by worker.js --poll)
- `requirements.txt` — Python dependencies
